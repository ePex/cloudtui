# Plan: mq-proxy returns a browsed message's correlation ID

## Approach

One additive field, carried end to end: mq-proxy → wire → both clients.

### mq-proxy (Kotlin)

- `api/model/MessageSummary.kt`: add `val correlationId: String?`, after
  `jmsType` (the JSON order clients see in `openapi.yaml`).
- `service/BrokerService.kt` `toSummary`: `correlationId =
  jmsCorrelationID`. JMS returns `null` when unset; it stays `null` on
  the wire rather than `""`, matching `body`'s convention and letting the
  clients tell "none" from an empty value.
- `MessageSummary` is built only in `toSummary` (browse/list) — every
  other response uses its own DTO — so nothing else changes.
- `mq-proxy/openapi.yaml`: regenerate with `task openapi:proxy` against a
  running instance (spec/38's workflow) rather than hand-edit, so the
  file stays exactly what springdoc emits.

### TUI proxy client (Go)

- `internal/queue/proxy/proxy.go`: `proxyMessage` gets
  `CorrelationID *string `json:"correlationId"`` (a pointer, like
  `Body`, so a missing field from an older mq-proxy and `null` both read
  as "none").
- `toQueueMessage` sets `queue.Message.CorrelationID` and adds
  `"jMSCorrelationID"` to `RawFields` only when present. That key is the
  one the detail view (`queue.HeaderFields`) and the export look up; with
  it absent they behave exactly as today for messages without one.
- Nothing else in the TUI changes: the Corr.ID column, quick search
  (cr-quick-search-full-body) and export already read
  `Message.CorrelationID`.

### Web console (JS)

- `mq-proxy-web/index.html`: a `<th>Correlation ID</th>` between JMS
  Type and Timestamp.
- `mq-proxy-web/src/messages.js`: the row and the detail panel are built
  inline today with no tests. Extract two pure, exported functions, like
  `queues.js`'s `filterQueues`/`purgeTitle`:
  - `messageRowCells(m)` — the five text cells after the checkbox
    (Message ID, JMS Type, Correlation ID, Timestamp, Body preview).
  - `messageDetailFields(message, fallbackQueue)` — the `[label,
    value]` pairs for Queue, Message ID, JMS Type, Correlation ID,
    Timestamp.
  `renderMessages`/`openMessageDetail` render from them (escaping stays
  where it is). A missing `correlationId` renders blank.
- `export.js` already writes `correlationId` when present; only its
  comment ("the API's list-messages has no correlationId at all") is
  corrected.

## Files touched

- `mq-proxy/src/main/kotlin/.../api/model/MessageSummary.kt`
- `mq-proxy/src/main/kotlin/.../service/BrokerService.kt`
- `mq-proxy/src/test/kotlin/.../service/BrokerServiceTest.kt`,
  `.../api/QueueControllerTest.kt`
- `mq-proxy/openapi.yaml` (regenerated)
- `tui/internal/queue/proxy/proxy.go`, `proxy_test.go`
- `mq-proxy-web/index.html`, `src/messages.js`, new `src/messages.test.js`,
  `src/export.js` (comment)
- At merge-back: spec/11 (field documented, known-gap note rewritten to
  the remaining headers), spec/21 (column and detail field), spec/08 and
  spec/23 only if their proxy notes mention the gap.

## Tests

- **Kotlin:** `browseMessages` maps `jmsCorrelationID` to
  `correlationId`, and `null` when unset (the mock stub gains a
  `correlationId` parameter); the controller test asserts
  `$.data[0].correlationId` in the JSON.
- **Go:** a browse response with `"correlationId": "corr-1"` yields
  `Message.CorrelationID == "corr-1"` and `RawFields["jMSCorrelationID"]`;
  `null` and a missing field both yield `""` and no `RawFields` key.
- **JS:** `messageRowCells`/`messageDetailFields` include the
  correlation ID in the right position, blank when absent; an export
  test that a browsed message's `correlationId` reaches the record.
- Mutation checks on each side: dropping the mapping must fail a test.

## Live check

Local broker, temp HOME, disposable queue, mq-proxy built from the
branch: send one message with a correlation ID and one without (Jolokia
`sendTextMessage` with `JMSCorrelationID`); `curl list-messages` shows
`correlationId` / `null`; the TUI on the proxy connection shows it in the
Corr.ID column and detail view, finds it with `/`, and exports it; the
web console shows the column and detail field and exports it.

## Trade-offs

- `null` vs. `""` for "none": `null` matches `body`, and the Go pointer
  handles both an older mq-proxy (field absent) and a newer one.
- Only the correlation ID, not all missing JMS headers: keeps the API
  change small and reviewed; the rest stays a recorded gap in spec/11.
