package com.github.epex.mqproxy.service

import com.github.epex.mqproxy.api.model.DeletedMessageDto
import com.github.epex.mqproxy.api.model.MessageSummary
import com.github.epex.mqproxy.api.model.MovedMessageDto
import com.github.epex.mqproxy.api.model.QueueMessageFilter
import com.github.epex.mqproxy.api.model.QueueSummary
import com.github.epex.mqproxy.api.model.SendMessageRequest
import jakarta.jms.MapMessage
import jakarta.jms.Session
import jakarta.jms.TextMessage
import org.apache.activemq.ActiveMQConnection
import org.apache.activemq.ActiveMQConnectionFactory
import org.slf4j.LoggerFactory
import org.springframework.stereotype.Service
import java.time.Instant
import java.time.ZoneOffset
import java.time.format.DateTimeFormatter

@Service
class BrokerService(private val connectionFactory: ActiveMQConnectionFactory) {

    companion object {
        /**
         * Timeout for [deleteMessages]/[moveMessages]'s receive loop.
         * `receiveNoWait()` is unreliable immediately after creating a
         * selector-based consumer: the broker dispatches matching messages
         * to a new consumer's prefetch buffer asynchronously, so
         * `receiveNoWait()` can return null even though matching messages
         * exist and are visible via `list-messages` — confirmed live
         * (spec/47-bugfix-mq-proxy-delete-move-receive-race). A bounded
         * `receive(timeout)` waits for that dispatch instead of racing it.
         */
        private const val RECEIVE_TIMEOUT_MS = 2000L

        /**
         * Header names governed by [SendMessageRequest]'s own dedicated
         * fields (jmsType/correlationId/groupId) — never settable via the
         * free-form `headers` map, see [sendMessage].
         */
        private val RESERVED_HEADER_KEYS = setOf("JMSType", "JMSCorrelationID", "JMSXGroupID")
    }

    private val log = LoggerFactory.getLogger(BrokerService::class.java)

    // -------------------------------------------------------------------------
    // Queue listing
    // -------------------------------------------------------------------------

    fun listQueues(): List<QueueSummary> {
        log.info("broker: listQueues")
        val connection = connectionFactory.createConnection() as ActiveMQConnection
        connection.start()
        return try {
            val session = connection.createSession(false, Session.AUTO_ACKNOWLEDGE)
            // Give the advisory-based DestinationSource a moment to populate
            // after the connection starts.
            Thread.sleep(200)
            connection.destinationSource.queues
                .filter { !it.physicalName.startsWith("ActiveMQ.") }
                .map { queue ->
                    val stats = fetchStats(session, queue.physicalName)
                    QueueSummary(
                        name = queue.physicalName,
                        messageCount = stats?.getOrDefault("size", -1L) ?: -1L,
                        consumerCount = stats?.getOrDefault("consumerCount", -1L) ?: -1L,
                        enqueuedCount = stats?.getOrDefault("enqueueCount", -1L) ?: -1L,
                        dequeuedCount = stats?.getOrDefault("dequeueCount", -1L) ?: -1L,
                        producerCount = stats?.getOrDefault("producerCount", -1L) ?: -1L,
                    )
                }
                .sortedBy { it.name }
        } finally {
            connection.close()
        }
    }

    // -------------------------------------------------------------------------
    // Message browsing
    // -------------------------------------------------------------------------

    /**
     * Pages through [browseMessages] starting just after [QueueMessageFilter.afterMessageId]
     * (spec/11's pagination). [hasMore] is true when at least one more matching
     * message exists beyond this page - another page can be fetched. [truncated]
     * is true when the browse ended before maxCount only because the broker cut
     * it short (see [isBrowseWindowTruncated]): the queue holds messages this
     * browse couldn't see, and paging can't reach them either. Kept apart so a
     * "Load more" paging on [hasMore] doesn't keep offering empty pages.
     */
    data class BrowseResult(val data: List<MessageSummary>, val hasMore: Boolean, val truncated: Boolean = false)

    /**
     * One [doBrowse] pass: its [result], whether the cursor was found, and how
     * many messages the browser enumerated in total (skipped ones included).
     */
    private data class BrowsePass(val result: BrowseResult, val foundCursor: Boolean, val enumerated: Int)

    fun browseMessages(queueName: String, filter: QueueMessageFilter, returnBody: Boolean = true): BrowseResult {
        log.info("broker: browseMessages queue={} filter={} returnBody={}", queueName, filter, returnBody)
        val connection = connectionFactory.createConnection()
        connection.start()
        return try {
            val session = connection.createSession(false, Session.AUTO_ACKNOWLEDGE)
            val first = doBrowse(session, queueName, filter, returnBody, filter.afterMessageId)
            // The cursor message is gone (a page raced a concurrent purge/consume) -
            // silently restart from the beginning rather than surfacing an error to
            // a non-technical user (spec-wip/fe-list-messages-pagination).
            val pass = if (first.foundCursor) first else doBrowse(session, queueName, filter, returnBody, null)
            if (pass.result.hasMore || !isBrowseWindowTruncated(session, queueName, filter, pass.enumerated)) {
                pass.result
            } else {
                pass.result.copy(truncated = true)
            }
        } finally {
            connection.close()
        }
    }

    /**
     * One JMS QueueBrowser pass: skips messages up to and including [afterMessageId]
     * (if set), then collects up to [QueueMessageFilter.maxCount] after it.
     * [BrowsePass.foundCursor] false means [afterMessageId] is stale/gone, and the
     * caller should retry unfiltered.
     */
    private fun doBrowse(
        session: Session,
        queueName: String,
        filter: QueueMessageFilter,
        returnBody: Boolean,
        afterMessageId: String?,
    ): BrowsePass {
        val browser = session.createBrowser(session.createQueue(queueName), filter.toSelector())
        try {
            val enum = browser.enumeration
            var skipping = afterMessageId != null
            var foundCursor = afterMessageId == null
            val messages = mutableListOf<MessageSummary>()
            var hasMore = false
            var enumerated = 0
            while (enum.hasMoreElements()) {
                val msg = enum.nextElement() as? jakarta.jms.Message ?: continue
                enumerated++
                if (skipping) {
                    if (msg.jmsMessageID == afterMessageId) {
                        skipping = false
                        foundCursor = true
                    }
                    continue
                }
                if (filter.maxCount != null && messages.size >= filter.maxCount) {
                    hasMore = true
                    break
                }
                messages += msg.toSummary(queueName, returnBody)
            }
            return BrowsePass(BrowseResult(messages, hasMore), foundCursor, enumerated)
        } finally {
            browser.close()
        }
    }

    /**
     * Whether the broker stopped the browser before the end of the queue. A JMS
     * QueueBrowser on ActiveMQ never sees more than the broker's
     * `maxBrowsePageSize` (default 400) messages, and its enumeration just ends
     * there, indistinguishable from reaching the end of the queue - so compare
     * the browse window with the queue depth from the statistics plugin. An
     * unfiltered pass's [enumerated] count *is* the window; a filtered pass's
     * isn't (the broker applies the selector itself), so count the window with a
     * separate unfiltered pass. Without the statistics plugin this can't be
     * told, and stays false.
     */
    private fun isBrowseWindowTruncated(
        session: Session,
        queueName: String,
        filter: QueueMessageFilter,
        enumerated: Int,
    ): Boolean {
        val depth = fetchStats(session, queueName)?.get("size")?.takeIf { it >= 0 }
        if (depth == null) {
            log.warn("broker: can't tell whether browsing '{}' was cut short - queue depth unavailable", queueName)
            return false
        }
        if (depth <= enumerated) return false
        val window = if (filter.toSelector() == null) enumerated else countBrowseWindow(session, queueName)
        return depth > window
    }

    /** Counts the messages an unfiltered QueueBrowser on [queueName] gets to see. */
    private fun countBrowseWindow(session: Session, queueName: String): Int {
        val browser = session.createBrowser(session.createQueue(queueName))
        try {
            val enum = browser.enumeration
            var count = 0
            while (enum.hasMoreElements()) {
                enum.nextElement()
                count++
            }
            return count
        } finally {
            browser.close()
        }
    }

    // -------------------------------------------------------------------------
    // Message write operations
    // -------------------------------------------------------------------------

    fun sendMessage(request: SendMessageRequest): String {
        log.info(
            "broker: sendMessage queue={} jmsType={} bodyLength={}",
            request.targetQueue, request.jmsType, request.body.length,
        )
        val connection = connectionFactory.createConnection()
        connection.start()
        try {
            val session = connection.createSession(false, Session.AUTO_ACKNOWLEDGE)
            val producer = session.createProducer(session.createQueue(request.targetQueue))
            val message = session.createTextMessage(request.body)
            message.jmsType = request.jmsType
            request.correlationId?.let { message.jmsCorrelationID = it }
            request.groupId?.let { message.setStringProperty("JMSXGroupID", it) }
            // Custom headers are appended, never allowed to override a reserved
            // key already governed by jmsType/correlationId/groupId above — a
            // colliding entry is dropped rather than applied.
            request.headers
                ?.filterKeys { it !in RESERVED_HEADER_KEYS }
                ?.forEach { (key, value) -> message.setStringProperty(key, value) }
            producer.send(message)
            producer.close()
            return message.jmsMessageID
        } finally {
            connection.close()
        }
    }

    fun deleteMessages(sourceQueue: String, filter: QueueMessageFilter): List<DeletedMessageDto> {
        log.info("broker: deleteMessages queue={} filter={}", sourceQueue, filter)
        val connection = connectionFactory.createConnection()
        connection.start()
        try {
            val session = connection.createSession(false, Session.AUTO_ACKNOWLEDGE)
            val consumer = session.createConsumer(session.createQueue(sourceQueue), filter.toSelector())
            val deleted = mutableListOf<DeletedMessageDto>()
            while (filter.maxCount == null || deleted.size < filter.maxCount) {
                val msg = consumer.receive(RECEIVE_TIMEOUT_MS) ?: break
                deleted += DeletedMessageDto(messageId = msg.jmsMessageID ?: "")
            }
            consumer.close()
            return deleted
        } finally {
            connection.close()
        }
    }

    fun moveMessages(sourceQueue: String, targetQueue: String, filter: QueueMessageFilter): List<MovedMessageDto> {
        log.info("broker: moveMessages queue={} to={} filter={}", sourceQueue, targetQueue, filter)
        val connection = connectionFactory.createConnection()
        connection.start()
        try {
            val session = connection.createSession(true, Session.SESSION_TRANSACTED)
            val consumer = session.createConsumer(session.createQueue(sourceQueue), filter.toSelector())
            val producer = session.createProducer(session.createQueue(targetQueue))
            val moved = mutableListOf<MovedMessageDto>()
            while (filter.maxCount == null || moved.size < filter.maxCount) {
                val msg = consumer.receive(RECEIVE_TIMEOUT_MS) ?: break
                producer.send(msg)
                moved += MovedMessageDto(messageId = msg.jmsMessageID ?: "")
            }
            session.commit()
            producer.close()
            consumer.close()
            return moved
        } finally {
            connection.close()
        }
    }

    // -------------------------------------------------------------------------
    // Private helpers
    // -------------------------------------------------------------------------

    /**
     * Builds a JMS message selector from this filter's fields, or `null` if
     * none are set (matching everything — the "purge"/"move all" case).
     * `JMSType`, `JMSMessageID`, and `JMSTimestamp` are all selectable per
     * the JMS spec, so criteria can be pushed down to the broker instead of
     * fetched-then-filtered client-side. `maxCount` isn't expressible in a
     * selector and is enforced by the caller's receive loop instead.
     */
    private fun QueueMessageFilter.toSelector(): String? {
        val clauses = mutableListOf<String>()
        jmsType?.let { clauses += "JMSType = '${it.replace("'", "''")}'" }
        messageId?.let { clauses += "JMSMessageID = '${it.replace("'", "''")}'" }
        fromDate?.let { clauses += "JMSTimestamp >= ${Instant.parse(it).toEpochMilli()}" }
        toDate?.let { clauses += "JMSTimestamp <= ${Instant.parse(it).toEpochMilli()}" }
        return clauses.takeIf { it.isNotEmpty() }?.joinToString(" AND ")
    }

    private fun jakarta.jms.Message.toSummary(sourceQueue: String, returnBody: Boolean = true) = MessageSummary(
        sourceQueue = sourceQueue,
        messageId = jmsMessageID ?: "",
        jmsType = jmsType ?: "",
        correlationId = jmsCorrelationID,
        body = if (returnBody) (this as? TextMessage)?.text else null,
        timestamp = epochMillisToIso(jmsTimestamp),
        headers = stringProperties(),
    )

    private fun jakarta.jms.Message.stringProperties(): Map<String, String> {
        val result = mutableMapOf<String, String>()
        val names = propertyNames
        while (names.hasMoreElements()) {
            val key = names.nextElement().toString()
            result[key] = getStringProperty(key) ?: getObjectProperty(key)?.toString() ?: ""
        }
        return result
    }

    private fun epochMillisToIso(millis: Long): String =
        DateTimeFormatter.ISO_INSTANT.format(Instant.ofEpochMilli(millis).atOffset(ZoneOffset.UTC))

    /**
     * Fetches queue statistics via the ActiveMQ Statistics Plugin.
     * Sends an empty JMS message to `ActiveMQ.Statistics.Destination.<name>`
     * and reads the reply properties. Returns null if the plugin is not
     * enabled on the broker or the reply times out.
     */
    private fun fetchStats(session: Session, queueName: String): Map<String, Long>? {
        val replyTo = session.createTemporaryQueue()
        val consumer = session.createConsumer(replyTo)
        val producer = session.createProducer(
            session.createQueue("ActiveMQ.Statistics.Destination.$queueName")
        )
        return try {
            val request = session.createMessage()
            request.jmsReplyTo = replyTo
            producer.send(request)
            val reply = consumer.receive(3_000)
            if (reply == null) {
                log.warn("Stats plugin timeout for queue '{}' — is statisticsBrokerPlugin enabled and broker restarted?", queueName)
                return null
            }
            if (reply !is MapMessage) {
                log.warn("Stats plugin reply for queue '{}' is not a MapMessage (got {})", queueName, reply::class.simpleName)
                return null
            }
            mapOf(
                "size" to runCatching { reply.getLong("size") }.getOrDefault(-1L),
                "consumerCount" to runCatching { reply.getLong("consumerCount") }.getOrDefault(-1L),
                "enqueueCount" to runCatching { reply.getLong("enqueueCount") }.getOrDefault(-1L),
                "dequeueCount" to runCatching { reply.getLong("dequeueCount") }.getOrDefault(-1L),
                "producerCount" to runCatching { reply.getLong("producerCount") }.getOrDefault(-1L),
            )
        } finally {
            producer.close()
            consumer.close()
            runCatching { replyTo.delete() }
        }
    }
}
