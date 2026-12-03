# Bugfix: mq-proxy doesn't return a browsed message's correlation ID

Date: 2026-12-03

## What and why

mq-proxy's `list-messages` response (`MessageSummary`) has no correlation
ID: it carries `sourceQueue`, `messageId`, `jmsType`, `body`, `timestamp`
and `headers` (the message's string properties) only. `JMSCorrelationID`
is a JMS header, not a property, so it isn't in `headers` either. The
value is on the broker (a message sent with one keeps it), it just never
leaves mq-proxy when browsing.

On the proxy backend that leaves, for every browsed message:

- the messages view's **Corr.ID** column empty (spec/08);
- the message detail view's `JMSCorrelationID` line empty;
- the quick search unable to find a message by correlation ID (seen live
  while verifying cr-quick-search-full-body);
- the NDJSON export without `correlationId` (spec/23), in the TUI and in
  the web console (spec/21), whose export already writes the field when
  the API supplies it;
- the web console's message table and detail panel without it (they
  show Message ID, JMS Type and Timestamp only).

spec/11 records the gap as known ("`list-messages`'s response has no
`correlationId` field at all"). The Jolokia backend shows all of these.

## Desired behavior

- `list-messages` returns `correlationId` on each message: the message's
  `JMSCorrelationID`, or `null` when it has none. The field is additive;
  clients that don't know it ignore it (spec/11).
- The TUI's proxy backend reads it into `queue.Message.CorrelationID`,
  and exposes it under the key the detail view looks up
  (`jMSCorrelationID`), so the Corr.ID column, the detail view, quick
  search and export show it as they do on Jolokia.
- The web console (spec/21) shows it too, in the same order as the TUI:
  a **Correlation ID** column in the message table between JMS Type and
  Timestamp, and a **Correlation ID** field in the message detail panel
  after JMS Type. Both are blank for a message without one. Its export
  already writes the field when present.
- The committed `mq-proxy/openapi.yaml` lists the new field.
- spec/11 drops the known-gap note and documents the field; spec/21
  lists the new column and detail field.

## Out of scope

- The other JMS headers the detail view shows empty on the proxy backend
  (`JMSDeliveryMode`, `JMSExpiration`, `JMSPriority`, `JMSRedelivered`,
  `JMSReplyTo`, …). spec/11 lists them with the same gap; each would be a
  further additive field, not needed for the correlation ID.
- Filtering by correlation ID (the filter form, purge/move-all, or a
  `filter.correlationId` on the wire).
