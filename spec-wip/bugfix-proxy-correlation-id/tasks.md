# Tasks: mq-proxy returns a browsed message's correlation ID

1. [x] mq-proxy: add `correlationId` to `MessageSummary`, set it in
   `BrokerService.toSummary` from `jmsCorrelationID` (`null` when unset).
   Tests: `BrokerServiceTest` (mapped, and `null` when unset; the
   `stubTextMessage` mock gains a `correlationId` parameter) and
   `QueueControllerTest` (`$.data[0].correlationId` in the JSON).
   Regenerate `mq-proxy/openapi.yaml` with `task openapi:proxy`.
   Mutation-check the mapping.

   Done 2026-12-03. `correlationId` sits after `jmsType`, so the two
   positional `MessageSummary(...)` calls in `QueueControllerTest` gained
   an argument. Mutation (`correlationId = null` in `toSummary`) fails
   the new `BrokerServiceTest`. `task openapi:proxy` added the field and
   also swapped the order of the 400/500 responses on five endpoints
   (springdoc's ordering isn't stable between runs); only the
   `correlationId` hunk is kept, checked to be line-for-line what was
   generated apart from that order.
2. [x] TUI proxy client: `proxyMessage.CorrelationID *string`;
   `toQueueMessage` sets `Message.CorrelationID` and, when present,
   `RawFields["jMSCorrelationID"]`. Tests in `proxy_test.go`: a value
   maps to both; `null` and a missing field map to `""` and no key.
   Mutation-check.

   Done 2026-12-03 (`TestBrowseMessagesCorrelationID`, table-driven).
   Mutations — `CorrelationID` left empty, the `RawFields` key never set,
   the key always set — each fail a case.
3. [x] Web console: extract `messageRowCells(m)` and
   `messageDetailFields(message, fallbackQueue)` in `messages.js` and
   render from them; add the Correlation ID column (`index.html`, between
   JMS Type and Timestamp) and detail field (after JMS Type); correct
   `export.js`'s comment. Tests in a new `messages.test.js` (position,
   blank when absent) and `export.test.js` (a browsed message's
   `correlationId` reaches the record). Mutation-check.

   Done 2026-12-03. The table's "Loading…" placeholder row now spans 6
   columns (was 5). Mutations — the row without the correlation ID, a
   `null` one not blanked, the detail field dropped, the export line
   dropped — each fail a test. The HTML rendering itself (escaping, the
   header cell) has no DOM test; it is covered by task 4's live check.
   `task build:mq-proxy-web` bundles it (needed `npm ci` locally).
4. [x] Live check (verify-live skill, temp HOME, disposable queue,
   mq-proxy built from this branch): one message with a correlation ID,
   one without; `list-messages` via `curl` shows `correlationId` /
   `null`; the TUI on the proxy connection shows it in the Corr.ID
   column and detail view, finds it with `/`, and exports it; the web
   console shows the column and detail field and exports it. Record what
   was checked here.

   Checked 2026-12-03: local broker, temp HOME, disposable queue
   `cr-pcid-a` (removed afterwards), mq-proxy built from this branch.
   Two messages sent via Jolokia: `with-corr` (JMSCorrelationID
   `CORR-PCID-42`) and `without-corr` (none).

   - `curl list-messages`: `"correlationId": "CORR-PCID-42"` and
     `"correlationId": null`.
   - TUI on the proxy connection: the Corr.ID column shows
     `CORR-PCID-42` (blank for the other); `/` finds it (`pcid-42`,
     `corr-pcid`, case ignored); the detail view shows
     `JMSCorrelationID: CORR-PCID-42` (the other JMS headers stay
     `<nil>`, out of scope); `e` exports `"correlationId":"CORR-PCID-42"`
     for one record and no field for the other, not repeated in
     `headers`.
   - Web console (`task build:mq-proxy-web`, served on localhost with
     mq-proxy started with `CORS_ALLOWED_ORIGINS` for that origin): the
     table header reads Message ID, JMS Type, Correlation ID, Timestamp,
     Body preview, with `CORR-PCID-42` and a blank cell; the detail panel
     lists Correlation ID after JMS Type; the export (captured in the
     page instead of downloaded) has `correlationId` on one record and
     none on the other.
