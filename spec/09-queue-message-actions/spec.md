# Queue and message actions: purge, move, send

_Condensed from spec/13, spec/14, spec/15, spec/16, spec/17 — see those folders for the incremental history._

## Purpose

Operational actions on queues and messages, so common ActiveMQ admin tasks
(clearing a DLQ, requeuing a message, draining a queue, injecting a test
message) don't require the ActiveMQ web console. Builds on the queue list
(spec/07) and message browser/detail (spec/08). Saving messages to a file
is covered separately in spec/23.

## Behavior / user flow

### Purge

- **Queues list**: `p` on a queue row purges it.
- **Messages list**: `p` purges the currently open queue — the exact same
  flow, through the same code (`purgeFlow`, see Implementation notes), so
  the two entry points can't drift apart.
- **Message detail view**: `d` removes only the single message being
  viewed, then returns to the messages list. The removal (like the
  detail view's single move below) runs as a stoppable operation in the
  progress modal (spec/24) — `Deleting message from "<queue>"` /
  `Moving message from "<queue>" to "<target>"` — with the spinner; one
  request, so Esc only says it's stopping.

Both `p` entry points first open the **filter prompt** (title `Purge
"<queue name>" — filter (optional)`) — a JMS Type and a time range; see
"Optional filter" below for its shared shape with move-all. From the
messages list it starts from the list's active filter (type and time
range, spec/08); from the queue list it starts empty. Continuing with
neither purges every message. A filter narrows what's purged and
changes the wording below. The chosen filter is resolved once, when the
prompt is continued: a relative range ("last 1h") becomes one fixed
window, used in the question, the purge and the status line alike.

Purge then shows a confirmation dialog (`" Confirm "` title) with **No**
as the default focus (prevents accidental deletion) and **Yes** to
proceed. **No**/Esc dismisses without changes. The question names what's
selected — the type, then the window in parentheses, labelled as the
time range modal does (spec/19), in local time:

- `Purge "orders"? All messages will be deleted.`
- `Purge "orders"? All TypeB messages will be deleted.`
- `Purge "orders"? All TypeB messages (2026-12-01 14:30 → 2026-12-01
  15:30) will be deleted.`
- `Purge "orders"? All messages (from 2026-12-01 14:30) will be
  deleted.`

On **Yes**, the purge runs in the background. On success the status bar
shows how many messages were deleted — `Purged <n> message(s) from
"<queue name>"`, or with a filter e.g. `Purged <n> TypeB message(s)
(2026-12-01 14:30 → 2026-12-01 15:30) from "<queue name>"` — and the
view it was started from (queue list or messages list) reloads. A
filtered purge (by type, time range or both) may add a warning that
matching messages further back weren't reached (see "Broker limits on
filtered purge/move-all" below). On error, the view shows the error
instead.

While it runs, the purge is a stoppable operation in the progress modal
(spec/24): after 250 ms a spinner `Purging "<queue>"…` (with a filter,
e.g. `Purging TypeB messages (from 2026-12-01 14:30) from "<queue>"…`)
blocks the keys. A request that's
been sent is never cut off: Esc changes the modal's last line to
`Stopping after the current request…`, and a purge that runs in rounds
(proxy backend, spec/11) stops before the next round. Its result line
then ends in ` (cancelled)` — unless it was unfiltered and the queue's
pending count reads 0 afterwards (mq-proxy usually empties the queue in
its first request, so the stop only skipped the check for more): then it
reports as complete. A Jolokia purge is one call per tier and runs to
the end.

### Move single message

1. From the message detail view, `m` opens a queue-picker overlay listing
   all queues from the broker (loaded fresh at open time, current queue
   excluded).
2. Ordering is four-tier (each tier sorted alphabetically within itself),
   because DLQ requeue is the dominant real workflow:
   1. `⭐` **Preferred** — when the source queue is `dlq.*` or `imq.*`, the
      corresponding stripped-prefix queue (`dlq.foo.bar`/`imq.foo.bar` →
      `foo.bar`) is pinned first.
   2. **Regular** — everything else.
   3. `➖` **DLQ/imq** — queues themselves prefixed `dlq.`/`imq.`, shown but
      de-prioritized.
   4. `❓` **System** — queues prefixed `activemq.` or `statistics.*`,
      de-prioritized to the bottom.
   DLQ detection is a name-prefix heuristic only — no broker metadata check.
3. `/` opens an inline `tview.InputField` filter at the bottom of the
   picker; typing narrows the list live by case-insensitive substring
   match. Esc clears the filter and refocuses the list; Enter (with the
   filter active) selects the first visible item.
4. `j`/`k`/arrows navigate, Enter confirms, Esc cancels without moving.
5. On confirm, the message moves via the backend's move operation; on
   success the overlay closes, the messages list reloads.

### Move all messages (drain a queue)

- `M` (capital) — in the queues view for the selected queue, or in the
  messages list for the open queue — first opens the filter prompt
  (title `Move All "<queue name>" — filter (optional)`), then the same
  move-picker overlay (with the same DLQ-priority ordering and `/`
  search), then moves either every message on it (no filter) or only the
  matching ones (a JMS Type, a time range, or both) to the chosen target.
  As for purge, the messages list prefills the prompt from its active
  filter, the queue list starts empty, and the filter is resolved once
  when the prompt is continued. Both views go through the same code
  (`moveAllFlow`, see Implementation notes).
- No confirmation dialog beyond the target selection itself — picking a
  target *is* the confirmation, matching the single-message move's UX.
  The prompt ahead of it is not itself a confirmation either — it's the
  filter-entry step, same role it plays for purge.
- On success: the view it was started from reloads, and the status bar
  shows the count moved — `Moved <n> message(s) from "<src>" to "<dst>"`,
  or with a filter e.g. `Moved 3 TypeB message(s) (from 2026-12-01
  19:16) from "<src>" to "<dst>"` — plus, when filtered, the same
  possible warning as purge (see "Broker limits on filtered
  purge/move-all" below). On error: status bar shows the error.
- While it runs: a stoppable operation in the progress modal (spec/24),
  titled `Moving all messages from "<src>" to "<dst>"` (with a filter,
  e.g. `Moving TypeB messages (… → …) from "<src>" to "<dst>"`); Esc
  behaves exactly as for purge above, including ` (cancelled)` and the
  empty-queue exception (which applies to unfiltered runs only).
- On the proxy backend a moved message arrives on the target with a new
  ID (spec/11) and a new timestamp (seen live); a time window selects by
  the source queue's timestamps.

### Broker limits on filtered purge/move-all

ActiveMQ only matches a consumer with a JMS selector — which is what a
filtered purge or move-all (by type, time range or both) uses on the proxy
backend — against the
messages it has paged into memory from the head of the queue (broker
policy `maxPageSize`, default 200). Matching messages further back than
that are never handed out: with 800 × TypeA followed by 800 × TypeB,
purging `TypeB` deletes 0. How many it reaches varies with how much of
the queue the broker happens to have paged in. (The Jolokia backend's
filtered path browses first and acts per message, so it's bounded by the
broker's browse limit, `maxBrowsePageSize`, default 400, instead — the
same kind of limit, and the same warning applies.) JMS offers no
side-effect-free way around this (see Implementation notes), and Amazon
MQ exposes no JMX, so the TUI makes the limit visible instead:

- After a successful **filtered** purge or move-all (type, time range or
  both), the TUI reads
  the queue's pending count. If more than 200 messages remain
  (`filteredWindowWarnAt`, ActiveMQ's default `maxPageSize`), the result
  line gets the suffix `— <m> message(s) remain; matching messages
  further back may not have been reached`, e.g. `Purged 0 TypeB
  message(s) from "orders" — 1600 message(s) remain; matching messages
  further back may not have been reached`.
- "May": the TUI can't tell whether the remaining messages include
  matches. The threshold is a heuristic — on a broker configured with a
  larger window the warning shows more often than needed, with a smaller
  one it can miss.
- Unfiltered purge/move-all never warn: an unfiltered consumer reaches
  every message.
- If the pending count can't be read, there's no warning (logged); the
  operation itself still succeeded.
- **Remedy** for a queue that really needs filtered operations beyond
  the window: raise the broker's `maxPageSize` policy for that
  destination. Neither the TUI nor mq-proxy changes broker
  configuration.

### Optional filter (purge and move-all)

Both `p` and `M` share one prompt type (`JMSTypePrompt`) for narrowing
what they act on:

- A small bordered `tview.Form`: **JMS Type**, **Time range (Enter)** and
  Continue/Cancel buttons. The Time range row is the same read-only row
  as the message filter's (spec/08): Enter opens the shared time range
  modal (spec/19) with **any time** offered, and the modal closes back
  onto the prompt. `Esc` anywhere in the prompt cancels.
- JMS Type keys:
  - `Enter` continues with **exactly what's typed** (trimmed; blank means
    no type) and the Time range row's selection — **immediately,
    regardless of whether the automatic scan below has finished**.
  - `Tab` keeps the typed text in the field and moves on to the Time
    range row.
  - Neither ever starts a scan or picks a suggestion on its own: a
    suggestion is only accepted after the user chooses it with the
    arrow keys (or clicks it). Then `Enter`/`Tab` put that type in the
    field (a second `Enter` continues), or, on the "↻ Scan up to …"
    entry, start the wider scan. See "JMS Type autocomplete" in
    Implementation notes.
  - **The highlight means "Enter takes this".** No suggestion is drawn
    in the selection colors until the user chooses one: the first
    `↑`/`↓` (or `PgUp`/`PgDn`) highlights the entry `Enter` would take
    (the first suggestion starting with the typed text, else the first
    one) without moving, and opens the drop-down if it was closed;
    further arrow keys move the highlight. Any other key (typing,
    `Backspace`, `←`/`→`, `Esc`) removes it again, so the typed text is
    what counts. This includes a one-entry list (often just the scan
    entry).
  - `Esc` cancels the whole purge/move-all operation.
- Text typed while a scan runs stays; the scan's types become
  suggestions for it.
- Autocomplete, styled like the message filter overlay's own JMS Type
  field (spec/08). Unlike the Messages view, the Queues view hasn't
  necessarily browsed any messages for the selected queue, so there's
  nothing already-loaded to suggest from for free — so `Show()` instead
  runs a scan **automatically, the moment the prompt opens**, capped at
  `jmsTypeAutoScanCount` (500), to populate real JMS Type suggestions
  without requiring any action. This runs regardless of whether the user
  ends up wanting a filter at all — leaving the field blank and pressing
  Enter still proceeds immediately with no filter (see below), the
  automatic scan's result is simply discarded in that case. The
  always-present "↻ Scan up to 5,000 messages for JMS types" entry
  (`jmsTypeScanCount`, shared constant with `MessageFilter`) remains as
  an **opt-in way to widen the search further** if the automatic pass
  didn't surface the type wanted — same completeness caveat as spec/08's
  own scan tier applies to both (never guaranteed exhaustive; mq-proxy
  requires a positive `maxCount` on every `list-messages` call, so a
  truly unbounded scan isn't possible on that backend either). Either
  scan stops at the broker's browse limit (400 by default) however much
  it asks for; when the queue holds more, the status line says so —
  `Scanned the first <n> messages — the queue holds more; types further
  back aren't listed` (spec/08). This
  design was revised from an initially opt-in-only autocomplete after
  live feedback that a fresh prompt showing only that sentinel — with no
  indication it was an interactive entry rather than a static
  message — read as "nothing is here," not as "select this to see
  available types."
- With a JMS Type, a time range or both, purge routes through
  `DeleteMessages(ctx, queueName, filter)` and move-all through
  `MoveMessages(ctx, sourceQueue, targetQueue, filter)`, with the
  resolved `queue.MessageFilter` (type plus `FromDate`/`ToDate`) — both
  implemented and tested on both backends (`internal/queue/jolokia/filter.go`,
  `internal/queue/proxy/proxy.go`). **With neither, purge/move-all keep
  using `PurgeQueue`/`MoveAllMessages`** (the pre-existing, faster,
  native-selector calls — see the gotcha below for why this distinction
  is deliberate, not an oversight).

### Send message

- `c` in either the queues view or the messages view opens a send overlay:
  a bordered `tview.Form` with fields for JMS Type, Correlation ID, Group
  ID, Headers, and Body, plus Submit/Cancel/**Load snippet…** buttons.
- **Load snippet…** opens the snippet picker. Picking a snippet fills in
  JMS Type and Body only, asking first if either already holds text; see
  spec/22.
- **JMS Type** and **Body** are mandatory; submitting with either blank
  shows a status-bar error and keeps the overlay open (mirroring
  `MessageFilter.apply`'s pattern) rather than sending.
- **Correlation ID** is pre-filled with a freshly generated RFC 4122 v4
  UUID every time the overlay opens — visible and editable, not a hidden
  default. Clearing it and submitting anyway regenerates a fresh UUID
  right before sending rather than sending it blank.
- **Group ID** is optional and blank by default — unset means no
  `JMSXGroupID` is set on the outgoing message.
- **Headers** is an optional, free-form `key: value`-per-line text area
  for custom message properties. Blank lines are skipped; a line with no
  `:` separator (or an empty key) is a validation error, same treatment
  as a blank JMS Type/Body. **A header entry named `JMSType`,
  `JMSCorrelationID`, or `JMSXGroupID` is dropped, never applied** — those
  three already have their own dedicated field, and a header can only add
  to the message, never override what the dedicated fields set.
- On submit: message is sent, overlay closes, the queues list (and the
  messages list, if open) reload, status bar confirms.
- On cancel/Esc: overlay closes, focus returns to the caller.

## Data & config

```go
// queue.Backend interface additions
PurgeQueue(ctx context.Context, queueName string) (int, error) // returns count deleted (on error: deleted so far)
DeleteMessage(ctx context.Context, queueName, messageID string) error
MoveMessage(ctx context.Context, queueName, messageID, targetQueue string) error
MoveAllMessages(ctx context.Context, sourceQueue, targetQueue string) (int, error) // returns count moved
SendMessage(ctx context.Context, queueName string, req SendMessageRequest) error

// SendMessageRequest: JMSType and Body are required; CorrelationID,
// GroupID, and Headers are optional — a zero value means "don't set
// this" on the outgoing message.
type SendMessageRequest struct {
	JMSType       string
	Body          string
	CorrelationID string
	GroupID       string
	Headers       map[string]string
}

// Also on queue.Backend (pre-existing — see spec/08 for MessageFilter's
// shape — but this is their first UI entry point, via the optional JMS
// Type filter above):
DeleteMessages(ctx context.Context, queueName string, filter MessageFilter) (int, error) // returns count deleted
MoveMessages(ctx context.Context, sourceQueue, targetQueue string, filter MessageFilter) (int, error) // returns count moved
```

No config additions — send reuses the same Jolokia connection config as
every other queue operation (spec/07).

## Implementation notes

- **Purge**: `purgeQueue()` is not available on all ActiveMQ deployments
  (some return Jolokia 400 "No operation purgeQueue found"). The Jolokia
  backend's `PurgeQueue` tries, in order: `purgeQueue()` JMX operation,
  then `removeMatchingMessages("TRUE")`, then a manual browse-and-remove
  loop via `removeMessage(java.lang.String)` — the last resort works
  universally and is fast enough in practice for the queue sizes this tool
  manages. It checks the context before each tier, since a failed tier
  otherwise means "try the next one" and a stop must not lead to a purge
  by another route.
- **Mutations are never cut off mid-request** (spec/24): in both
  backends, every request inside a mutation (purge — including its
  `QueueSize` read —, move-all, remove, move, the filtered delete/move)
  runs with `context.WithoutCancel(ctx)` (Jolokia's `sendCtx`); the
  caller's context is checked only between steps. The browse-and-remove
  fallback and the filtered `DeleteMessages`/`MoveMessages` loops check
  it before each message and, on a stop or an error, return the count so
  far alongside it.
- **Purge count per Jolokia tier**: `purgeQueue()` reports nothing, so
  the queue's `QueueSize` attribute is read just before it; a message
  arriving in between makes the count off by that many. If `QueueSize`
  can't be read, tier 1 is skipped so the count is never made up.
  `removeMatchingMessages` returns the number it removed (Jolokia
  `value`); browse-and-remove counts successful removals and, on a
  failed one, returns the count so far with the error. The proxy
  backend's count is the number of distinct message IDs its rounds
  reported, minus any it kept reporting at the end (spec/11). A proxy
  purge or move-all that stops for lack of progress shows the
  "incomplete" error (with both numbers) instead of the result line.
- **Single move**: Jolokia operation `moveMessageTo(java.lang.String,
  java.lang.String)` on the source queue MBean, args `[messageID,
  targetQueueName]` — reliable across deployments.
- **Move all**: Jolokia operation `moveMatchingMessagesTo(java.lang.String,
  java.lang.String)` with selector `"TRUE"` (matches everything).
- **Send**: implemented via the Jolokia `exec` operation
  `sendTextMessage(java.util.Map,java.lang.String,java.lang.String,java.lang.String)`
  on the destination's Broker MBean, args `[headers, body, username,
  password]` — **not** the single-arg `sendTextMessage(java.lang.String)`
  overload, which fails with `User name [null]` because it never receives
  credentials. The `Map`+3-string-arg overload is what actually creates a
  real JMS `TextMessage`, fully browsable afterward, with the broker's own
  credentials enforced. No STOMP, no separate transport/port — this reuses
  the same Jolokia HTTP connection as every other queue operation.
- **The headers `Map` argument is where JMS Type/Correlation ID/Group
  ID/custom headers all get set** (confirmed live against a real broker,
  not just inferred from ActiveMQ's public API): `headers["JMSType"]` is
  always set from `SendMessageRequest.JMSType`; `"JMSCorrelationID"`/
  `"JMSXGroupID"` are set only when `CorrelationID`/`GroupID` are
  non-empty; `SendMessageRequest.Headers`' custom entries are copied in
  last, **except** the three reserved key names above, which are dropped
  rather than applied — the dedicated field always wins, a header can
  only add to the message, never override what a dedicated field set
  (`sendMessageHeaders`, `internal/queue/jolokia/mutate.go`). mq-proxy's
  `BrokerService.sendMessage` (spec/11) enforces the same rule, so the two
  backends behave identically on a colliding header name.
- **Side effect**: sending via `sendTextMessage` embeds a stale
  VM-transport connection reference into the sent message. The next
  `browseMessages()` call against *that queue* then throws
  `IllegalStateException: Error while extracting clientID` for the whole
  queue, not just the sent message — this is exactly why `BrowseMessages`
  (spec/08) falls back to the simpler `browse()` JMX operation
  whenever `browseMessages()` errors, rather than surfacing the error.
  On ActiveMQ 5.18+ `browse()` returns full message objects with a real
  `JMSMessageID`, so delete and move keep working on the fallback path.
  Only older brokers' plain-string `browse()` results carry no ID. For
  those, the messages list shows a yellow "limited message info" note,
  and individual move/delete/mark are unavailable (spec/08).
- **Remove and move report "not found" in the result, not the status**:
  `removeMessage` and `moveMessageTo` return a JSON boolean in Jolokia's
  `value`, with HTTP/Jolokia status still 200 when the message wasn't
  found. The backend treats `value == false` as an error ("message not
  found in queue"), rather than as success.
- The queue picker (shared by single-move and move-all) is a `tview.List`
  overlay using the same centered pattern as the confirm dialog; queue
  names are loaded via `backend.List()` in a goroutine, showing
  `"Loading…"` while in flight.
- Files: `tui/internal/dialog/movepicker.go` (see spec/03) for the picker;
  purge/move/send wiring lives alongside `QueuesView`/`MessagesView`/
  `MessageDetailView` (spec/07, 08); Jolokia implementations in
  `internal/queue/jolokia/`.
- `tui/internal/dialog/jmstypeprompt.go` — `JMSTypePrompt`, the filter
  prompt shared by purge and move-all. Enter in its JMS Type field is
  handled in the field's input capture, in front of the autocomplete's:
  as a done func, `tview.Form` would move focus to its next item after
  the prompt had closed, taking it from wherever `onClose` put it.
- `tui/internal/view/purge.go` — `purgeFlow`, the purge action both
  `QueuesView` and `MessagesView` call for `p`: filter prompt →
  confirm → backend call → status line. `messagesPhrase` builds the
  shared "TypeB messages (… → …)" wording, and "filtered" means
  `narrowsMessages` (spec/08) — type, message ID or either date. Each view passes its own
  callbacks for closing the prompt (restore focus and shortcut hints),
  success (reload) and error (show it). A purge inside an open queue
  used to skip the prompt and always purge everything, while the queue
  list's `p` asked for a type; one shared flow keeps them identical.
  `purgeFlow.finish` (the result handling) is split out of the
  background goroutine so it's unit-tested directly; `filteredRemainderWarning`
  and `pendingCount` (also used by move-all and the message browser's
  title, spec/08) live there too.
- `tui/internal/view/moveall.go` — `moveAllFlow`, the move-all action
  both views call for `M`: filter prompt → move picker → stoppable
  operation → status line, with the same per-view callbacks as
  `purgeFlow`.
- `purge`/`doMoveAll` are the small, directly unit-tested dispatch
  functions that branch between the native unfiltered calls and the
  filtered ones — separated out specifically so that branch is testable
  without driving the confirm dialog or move-picker's own async
  selection flow. The flows themselves are verified by driving the real
  binary against a real broker (spec/13).
- **Why filtered purge/move-all don't work around the broker's limits**
  (verified live): browsing sees only the first `maxBrowsePageSize`
  (400) messages, filtered or not; consuming everything and
  acknowledging only matches (ActiveMQ's individual-acknowledge mode)
  stalled after 800 of 1,600 messages and handed every other message
  back flagged as redelivered and out of order; moving everything to a
  temporary queue and moving the rest back would give every kept
  message a new ID and timestamp. All change or risk real data, so none
  is attempted; the limit is reported instead (see "Broker limits on
  filtered purge/move-all").
- **Why a blank JMS Type filter still calls `PurgeQueue`/
  `MoveAllMessages`, not `DeleteMessages`/`MoveMessages` with an empty
  filter.** The unfiltered calls use a single native JMX selector call
  each (`removeMatchingMessages("TRUE")` / `moveMatchingMessagesTo("TRUE",
  target)`, with `PurgeQueue`'s further fallback tiers above) —
  `DeleteMessages`/`MoveMessages` instead browse every message and act
  on each individually, much heavier on a large queue. The filtered path
  is a genuinely new, slower-per-message capability layered on top; the
  existing fast path for the common (unfiltered) case is untouched by
  this feature.
- **Considered, not implemented: a native-selector-based *filtered*
  purge/move for Jolokia.** `removeMatchingMessages`/
  `moveMatchingMessagesTo` already accept an arbitrary JMS selector
  string, not just the hardcoded `"TRUE"` used today — a filtered
  purge/move could in principle also use one native call (e.g. selector
  `JMSType = '<type>'`) instead of browse-then-act-per-message, matching
  the unfiltered path's efficiency. Not pursued: it would mean either
  changing `PurgeQueue`/`MoveAllMessages`'s signatures to accept an
  optional filter (a breaking interface change touching every
  implementation and call site) or adding new interface methods just for
  this — both bigger changes than this feature's UI gap warranted, given
  `DeleteMessages`/`MoveMessages` already existed, tested, on both
  backends. A candidate follow-up if filtered purge/move turns out to be
  common on large queues.
- **`JMSTypePrompt`'s overlay must be tall enough to leave room for the
  autocomplete drop-down below the JMS Type field, or the drop-down
  draws on top of the box's own bottom border — found live when the
  prompt was a single field.** `tview.InputField.Draw` positions the
  drop-down exactly one row below the field's own content row,
  regardless of the box's declared height. The form needs 9 rows; its
  overlay (`ui.Centered(a.jmsTypePrompt.Primitive(), 64, 14)` in
  `app.go`) leaves 10 rows from the field to the border. `tview.Form`
  draws the focused item last, so the drop-down covers the rows below
  it.
- **JMS Type autocomplete** (`tui/internal/dialog/jmstypeautocomplete.go`,
  shared with the message filter's JMS Type field, spec/08). Two tview
  v0.42 behaviors made the plain wiring lose what the user typed:
  - While the drop-down is open, `InputField` treats **Tab exactly like
    Enter**: "accept the highlighted entry", before the field's own
    Enter/Tab handling runs.
  - When it rebuilds the drop-down it **keeps whichever entry was
    highlighted before**. The scan entry is the only entry on the very
    first build, so it stayed highlighted until the user used the arrow
    keys.

  So Enter or Tab on an empty field, an unlisted type, or even a
  matching prefix started a 5,000-message scan and lost the text. Even
  after that was fixed, the drop-down still drew one entry in the
  selection colors that Enter would ignore, so it wasn't clear whether
  a purge would be filtered. The shared `jmsTypeAutocomplete` handles
  both:
  - It tracks `chosen`: an entry chosen with the arrow keys since the
    last other keystroke. Its `SetAutocompletedFunc` callback records
    navigation (tview's `AutocompletedNavigate`) and leaves the text
    alone, so tview doesn't rebuild the drop-down and it stays open
    (tview only rebuilds when a key changed the text).
  - Its input capture, on Enter/Tab without `chosen`, closes the
    drop-down — tview has no public "close", but `Autocomplete()` with
    no entries removes it — and lets the key through to its normal job.
  - With `chosen`, the callback puts a real type in the field (tview
    leaves setting the text to the callback) or calls the dialog's
    `onScan` for the scan entry. Accepting uses up the choice: the scan
    entry leaves the text alone, so the changed func wouldn't reset it.
  - **The look follows `chosen`.** tview always has a current entry and
    draws it in the autocomplete's `selected` style, with no public way
    to say "none". So while nothing is chosen, `selected` is the plain
    row style (`ui.AutocompleteStyles`' row style) and no entry looks
    selected; when chosen, it's the theme's selection colors. tview
    copies the styles only into a newly built drop-down, so switching
    means setting the styles and then dropping and rebuilding the
    drop-down (`setChosen`).
  - The first `↑`/`↓`/`PgUp`/`PgDn` without `chosen` switches to the
    chosen look and swallows the key, so the highlight appears on the
    entry tview already had current (a new drop-down starts on the
    first entry starting with the typed text, else the first,
    `firstMatch`) instead of silently moving it. That also covers a
    one-entry list, where tview can't move the current entry and
    reports no navigation (typically the scan entry alone, when there
    are no types to suggest yet; found live). Since the capture can't
    tell whether a drop-down is open, `↑` on a closed one opens it too,
    as `↓` always did.
  - Any other key with `chosen` (except Enter/Tab) switches back to the
    plain look before tview handles it. The changed func does the same
    for any text change (including `SetText`), but only sets the styles:
    it runs inside tview's key handling, which holds the drop-down's
    lock, so it can't call `Autocomplete()` (deadlock).
  - `reset()` (when a dialog opens) and `applyPalette` (a live theme
    switch, blurring an unfocused field like
    `ui.StyleInputFieldAutocomplete`) keep the look in step. The dialogs
    style the field only through it.
  - The scan entry's text never goes into the field. That retired three
    workarounds: an Enter-on-empty input capture, clearing the field
    after every scan (which wiped text typed during the automatic scan),
    and refusing to continue while the field held the scan entry.
- **`startScan` reads the queue name on the UI goroutine**, before
  starting the scan's goroutine. It used to read `jp.queueName` inside
  the goroutine, racing with a reopened prompt's `Show` writing it
  (caught by `go test -race`).
- **Tests that let a scan start need a non-returning fake
  `ScanJMSTypes`** (`blockForever`) unless they wait for completion
  through a channel: the test host runs `QueueUpdateDraw` inline, so a
  scan that completes runs its result handler on the scan's goroutine,
  concurrently with the test. A theming test missed this and failed
  under `-race`; CI now runs the TUI tests with `-race` on Linux
  (spec/02). Key behavior is tested by sending real key events through
  the field's input handling (`press`/`navigateTo` in
  `jmstypeautocomplete_test.go`), input capture included.

## Out of scope (deliberate)

- Progress indicators for large purges/moves; no undo.
- Reaching matching messages beyond the broker's paging/browse limits
  for filtered purge/move-all (see "Broker limits on filtered
  purge/move-all"), and changing broker configuration.
- Bulk-purge of multiple queues at once.
- Creating a new destination queue on the fly from the picker.
- Message templates or send history.
- A JMS Type autocomplete/picker on send, mirroring purge/move-all's
  `JMSTypePrompt` above — a plain text field only.
- Validating header keys/values against JMS naming restrictions beyond
  the three reserved keys handled above — anything else is sent through
  as typed.
- Editing headers/properties on an *existing* message — this is
  compose-only; the message detail view (spec/08) remains read-only.
- Filtering purge/move-all by anything other than JMS Type and time
  range (e.g. Max Count) — not a general bulk-filter builder.
- A preview of how many messages a filter would affect before confirming.
- The native-selector optimization for filtered Jolokia purge/move
  described above.
