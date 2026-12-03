# Message browser and detail view

_Condensed from spec/07, spec/08, spec/12, spec/24, spec/46 — see those folders for the incremental history._

## Purpose

Let the user inspect the messages sitting in a queue: a list view for
scanning many messages at once, and a detail view for reading one message's
full headers and body. Built on top of the queue list (spec/07);
opened by pressing Enter on a queue row.

## Behavior / user flow

### Messages view

1. User moves the cursor to a queue row in the Queues view and presses
   **Enter** — the Messages view opens, titled with the queue name, and
   loads messages asynchronously. The load (and every reload) runs as an
   abortable operation in the progress modal (spec/24): after 250 ms a
   spinner `Loading messages from "<queue>"…` blocks the keys; Esc
   cancels the request, the list drops its messages and marks (they may
   be another queue's), and the table shows `Loading cancelled — press r
   to retry`.
2. Table columns: a narrow **mark** column (blank, or `✓` when marked),
   **ID**, **Type**, **Corr.ID**, **Timestamp**, **Preview** (first
   2000 chars of the body — plenty for the vast majority of messages;
   the full body is what's already fetched, so this bound is a display/
   memory cap, not a network one). Column widths aren't equal:
   **ID**/**Corr.ID** are capped at 20 characters (`…` if longer — full
   values are only ever needed in the Message Detail view, not the
   list) and get no extra width on a wider terminal; **Preview** gets
   by far the largest share of any extra space (found live, CR 92: with
   every column claiming equal weight, **Preview** — the one column
   actually worth reading in this list — was consistently the most
   cramped, especially as the terminal widened).
3. **Escape**/**Backspace** returns to the Queues view. **r** refreshes.
4. **Enter** on a message row opens the Message Detail view for that row.
5. **w** toggles word-wrap on the Preview column, per-session (not
   persisted), off by default (spec-wip/92): when on, a preview
   that doesn't fit on one line word-wraps into non-selectable
   continuation rows directly below the message's row, up to
   `maxWrapLines` (50) — a preview whose wrapping would need more than
   that ends with a `"… N more line(s)"` indicator row rather than
   silently truncating with no sign anything was cut, protecting the
   list from one very long preview burying every other message.
   Wrapping preserves the preview's own line breaks — a multi-line body
   (e.g. formatted XML/JSON, a stack trace pasted into a text message)
   wraps line-by-line rather than being flattened into one re-flowed
   paragraph, so it still reads as its original structure. `tview.Table`'s
   own up/down navigation already skips non-selectable rows (the same
   mechanism the header row uses), so `j`/`k`/arrow navigation, marks,
   and `Enter` all keep landing on the right message with no special
   handling. Unlike a genuine reload, toggling wrap does **not** clear
   marks or reset scroll position — it only re-renders the current
   rows, since a purely cosmetic toggle has no logical reason to
   invalidate either.

**The title says when the list shows only part of the queue.** The
broker stops browsing at its browse limit (`maxBrowsePageSize`, default
400) whatever `max=` asks for, so without this a 1,600-message queue
would silently show 400:

- **Unfiltered** (no JMS type, message ID or time range — `max=` alone
  doesn't count): `Load` fetches the queue's pending count via `List`
  concurrently with the browse, and the title gets `(showing <n> of
  <pending>)` whenever fewer messages are shown than are pending, e.g.
  ` Messages — orders (filter: max=500) (showing 400 of 1600) `. This
  doesn't depend on the backend's `hasMore`, so it also works where
  `hasMore` is unavailable (Jolokia, or `mq-proxy` without the
  statistics plugin).
- **Filtered**: the pending count isn't comparable, so the title relies
  on `hasMore` (spec/11) and shows `(first <n> browsed, more on queue)`.
- If the pending count can't be read, an unfiltered load falls back to
  the filtered wording when `hasMore` is true, and to no note otherwise.
- The note sits between the filter description and the quick search, is
  cleared at the start of every load (so it never shows for the wrong
  queue or filter), and costs one extra `List` call per unfiltered load.

Multi-select, independent of the table cursor:

- **space** — toggle the mark on the row under the cursor, then advance the
  cursor (so repeated presses mark a run of rows quickly).
- **a** — mark every message that has an ID (some limited-info Jolokia
  responses lack one and can't be marked, same restriction single
  delete/move already have).
- **n** — clear all marks. The shortcut panel lists both as one `a/n`
  entry (`mark all/none`), to stay within its 12 rows.
- Marks do not survive a reload/refresh — `repaint()` always clears them,
  since a refreshed list may reorder or drop rows and a mark keyed by an ID
  that no longer matches its row would be confusing.
- Marker glyph is `✓`/`" "`, not `"[x]"`/`"[ ]"` — `tview.Table` interprets
  any `[...]` in cell text as a color/region tag with no per-cell opt-out,
  so bracketed glyphs are silently swallowed.

Delete (`d`) and move (`m`) act on the marked set when one exists, and fall
back to the single message under the cursor when nothing is marked (so
`d`/`m` double as a single-item shortcut without requiring an explicit mark
first) — see spec/09 for the actions themselves. Only a genuinely
empty target (empty list, or a cursor row with no ID) is a no-op. Both
run in a goroutine as stoppable operations in the progress modal
(spec/24): a marked set as a counted rainbow bar (`3 of 10`, one request
per message), the cursor row with the spinner. They tolerate partial
failure — one bad message doesn't abort the rest of the batch. Esc
stops before the next message. The status bar reports the outcome:
`Deleted 10 message(s)` (`Deleted message` for one), `Deleted 9/10
message(s); 1 failed`, `Deleted 3 of 10 message(s); cancelled` (plus
`; 1 failed` before `; cancelled` when some failed); moves say `Moved …
to "<queue>"`.

Export (`e`) likewise uses the marked set when one exists, but falls
back to every message currently shown rather than the cursor row — see
spec/23.

### Message Detail view

1. **Enter** on a message row opens a scrollable `tview.TextView` with three
   sections:
   - **Summary** — Queue, ID, Type, Timestamp (label in accent
     color, value in text color).
   - **Headers** — all captured JMS fields as sorted `Key: value` lines.
   - **Body** — full message text, pretty-printed if valid JSON, or
     `(binary)` for non-text messages.
2. **`S`** saves the message as a snippet: its raw body plus its JMS Type,
   only when that's a real `JMSType` header, not an inferred one. It opens
   the Save as Snippet dialog; see spec/22. A message without a text body
   shows a status-bar error instead. **`c`** copies a plain-text record to
   the system clipboard: queue name, ID, Type, Timestamp, every header and
   property shown in the Headers section, and the full body (pretty-printed
   when it is valid JSON, or `(binary)` without a text body). Property
   names are sorted. It reports success in the status bar and leaves the
   detail view open. Backend fields not shown by the detail view are not
   included. `m` (move) and `d` (delete) are described in spec/09.
3. **Escape**/**Backspace** returns to the Messages view via
   `pages.SwitchToPage("messages")` — not `pages.ShowPage("messages")`.
   `ShowPage` only makes the target visible without hiding others; because
   "message-detail" is added to the pages stack *after* "messages" it would
   sit on top in z-order and stay visible, so a first Esc would move focus
   but not the visible page, and a second Esc would fall through to the
   messages table's own Esc handler and jump all the way to the queue list.
   `SwitchToPage` hides every other page before showing the target, which is
   the pattern used everywhere else in the app and the one to follow for any
   new overlay/page.

### Server-side browse filtering

Two complementary, composable filter mechanisms (both persist across
reloads and are reflected in the table title):

- **Quick search** (`/`) — a live, client-side substring filter over the
  *currently loaded* rows, ignoring case. A row matches when the text
  occurs in its JMS type, its correlation ID or anywhere in its **full
  body** (not just the 2000-character preview); a match never spans two
  of these fields. A message without a text body matches on type and
  correlation ID only — the `(binary)` placeholder is not searchable.
  No network round trip; narrows what's already on screen. Same mechanic
  as the queue list's `/` filter (spec/07). On mq-proxy a correlation ID
  search finds nothing, because mq-proxy's browse response doesn't carry
  the correlation ID (`bugfix-proxy-correlation-id` fixes that).
- **Filter form** (`f`) — a `tview.Form` overlay (JMS Type / Time range /
  Max Count, Apply/Clear/Cancel) that builds a `ui.MessageQuery` and
  re-fetches via `BrowseMessages` — the actual server-side-pushed-down
  filter. This is the one that bounds how much is fetched for large
  backlogs. The query is turned into a `queue.MessageFilter` on every
  load and refresh (`MessageQuery.Resolve(time.Now())`), so a relative
  range moves with each `r`.

  The **JMS Type** field has two-tier autocomplete (colored by
  `ui.AutocompleteStyles`, same accent-tinted panel as the `:` command
  prompt): typing prefix-filters distinct `JMSType` values seen
  among the messages already loaded (`Host.LoadedJMSTypes()`, free — no
  network call), and a permanent, always-present entry ("↻ Scan up to
  5,000 messages for JMS types", regardless of what's typed — it's an
  action, not a data suggestion) triggers an opt-in wider browse
  (`Host.ScanJMSTypes`) with no `JMSType` filter and `MaxCount: 5000`,
  purely to surface types the already-loaded set might be missing
  (`Message.JMSType` values are only ever what fits under the currently
  loaded/filtered set). **Neither tier is a
  guaranteed-complete list of every JMS type on the queue**: mq-proxy's
  `list-messages` endpoint requires a positive `maxCount` on every call
  (spec/11), so an unbounded browse isn't possible there, and an
  unbounded Jolokia fetch risks real latency on a very large queue — the
  scan can only ever widen the sample. It also stops at the broker's
  browse limit (400 by default) however much it asks for; when the
  backend reports `hasMore`, the status line says `Scanned the first <n>
  messages — the queue holds more; types further back aren't listed`
  (shared with the purge/move-all prompt, spec/09), so a type that's
  only further back isn't silently missing. `Host.ScanJMSTypes` returns
  a `ui.JMSTypeScan{Types, Scanned, HasMore}` for this. The scanned set is dialog-local,
  merged into suggestions only for the rest of that dialog session, and
  reset on every `Show()` (never persisted or cached across queues/opens).

  **Keys in the JMS Type field** follow the same rule as the
  purge/move-all prompt (spec/09, "JMS Type autocomplete"): `Enter` and
  `Tab` keep exactly what's typed and move on to the next form field, so
  a type that isn't among the suggestions can be applied; a suggestion
  is only accepted after the user chooses it with the arrow keys (or
  clicks it), and only the scan entry chosen that way starts the scan.
  Only a chosen suggestion is drawn highlighted, so the highlight always
  shows what `Enter` takes. The scan entry's text never goes into the
  field, so Apply works while a scan is still running.

  The **Time range** row (label `Time range (Enter)`) shows the current
  range — `any time` (the default), `last 1h`, `2026-12-01 15:30 →
  2026-12-01 16:00`, `from 2026-12-01 15:30`, `until …` — and is
  read-only: typing does nothing, Tab/Backtab move on. **Enter** opens
  the shared time range modal (spec/19) with an extra first Relative
  entry, **any time** (no time filter); on its Absolute tab either field
  may be blank for an open-ended window, but not both (`Enter a From or
  Until date, or pick "any time" on the Relative tab`). Typed dates follow
  spec/19: `YYYY-MM-DD HH:MM` local time, a bare `YYYY-MM-DD` the whole
  local day (From at its start, Until at its end, inclusive), or RFC3339.
  The modal closes back onto the form; the picked range only takes effect
  with **Apply** (Cancel/Esc drops it), **Clear** resets it to any time,
  and reopening the form shows the active range, so re-applying
  unchanged keeps the window exactly.

  The table title shows the active filter the same way, e.g. ` Messages —
  orders (filter: type=order-created last 1h max=100) ` or `(filter:
  2026-12-01 → 2026-12-01 max=500)`, in local time like the table's
  timestamps.

  The form **always opens with focus on the JMS Type field**: `Show()`
  calls `form.SetFocus(0)`, because `tview.Form` remembers its focused
  item across `Show` calls — without it the filter reopened wherever it
  was left (e.g. on Apply) and typing went nowhere (tui/CLAUDE.md).

Both hotkeys appear in `MessagesView.Shortcuts()`/the context panel.

## Data & config

```go
// queue package
type Message struct {
    ID             string
    JMSType        string
    CorrelationID  string
    Timestamp      int64 // epoch millis
    Preview        string
    RawFields      map[string]interface{} // full Jolokia map, for the detail view
    // JMSTypeInferred: JMSType was inferred ("text"/"bytes"/"other") because
    // the message carried no JMSType header. Set by every backend; used so
    // saving a snippet (spec/22) never stores an inferred type.
    JMSTypeInferred bool
}

type MessageFilter struct {
    JMSType   string
    MessageID string // no UI for this today — see below
    FromDate  time.Time // zero = unbounded; inclusive
    ToDate    time.Time // zero = unbounded; inclusive
    MaxCount  int
}

// ui package — what the filter form (and the purge/move-all prompt,
// spec/09) selects. Unlike queue.MessageFilter it can hold a relative
// range; Resolve turns it into the absolute filter right before a
// backend call. The zero value matches everything.
type MessageQuery struct {
    JMSType  string
    Range    TimeRange // spec/19; zero = TimeRangeAny
    MaxCount int
}
func (q MessageQuery) Resolve(now time.Time) queue.MessageFilter
```

`Host.MessagesQuery()`/`Host.ApplyMessagesQuery(q)` read and set the
messages view's active query (spec/03).

```go
// Backend interface. The bool (called hasMore in the code) means
// "incomplete": more matching messages exist beyond the returned ones, or
// may exist beyond the part of the queue the broker let the backend
// browse. The proxy backend returns list-messages' hasMore || truncated
// (spec/11); the Jolokia backend always returns false.
BrowseMessages(ctx context.Context, queueName string, filter MessageFilter) ([]Message, bool, error)
```

Detail view header labels, mapped from Jolokia's `browseMessages()` keys:

| Display label    | Jolokia key       |
|------------------|-------------------|
| JMSCorrelationID | `jMSCorrelationID` |
| JMSDeliveryMode  | `jMSDeliveryMode`  |
| JMSDestination   | `jMSDestination`   |
| JMSExpiration    | `jMSExpiration`    |
| JMSRedelivered   | `jMSRedelivered`   |
| JMSReplyTo       | `jMSReplyTo`       |
| JMSXGroupID      | `groupID`          |
| JMSXGroupSeq     | `groupSequence`    |
| JMSXUserID       | `userID`           |
| Priority         | `jMSPriority`      |
| PropertiesText   | `properties`       |

Backend-specific filter behavior:

- **Jolokia backend**: `browseMessages()` has no server-side selector, so it
  always browses everything and then applies the filter client-side via the
  shared `filterMessages` helper — the same function the bulk delete/move
  operations use.
- **Proxy backend**: pushes `jmsType`/`messageId`/`fromDate`/`toDate`/
  `maxCount` down to `mq-proxy`'s `list-messages` endpoint as real query
  params, and always sends `returnBody=true` (the preview column needs the
  body). See spec/11 for the exact wire shape.

## Implementation notes

- `tui/internal/view/messages.go` — `MessagesView`: table, marking state
  (`marked map[string]bool` keyed by message ID), the five/seven
  keybindings above, bulk delete/move. Originally lived at
  `internal/app/messages.go`; moved into `internal/view` as part of the
  later package split (see spec/03-architecture-and-package-layout).
- **Quick search index.** `searchFields(m)` gives the searched fields
  (type, correlation ID, `Message.Body()`). On the first search after a
  load, `refilter` lowercases them once per message into `searchKeys`;
  later keystrokes only run `strings.Contains` per field. `repaint`
  (every load, cancel or clear) drops the index, so it never outlives
  the messages it describes, and a load that is never searched costs
  nothing extra. There is no per-body cap: measured with
  `BenchmarkMessagesViewQuickSearch` (500 messages; Apple M2 Pro), a
  keystroke takes ~1 ms with 100 KB bodies and ~10 ms with 1 MB bodies;
  the one-off build takes ~90 ms / ~0.9 s and holds about one lowercased
  copy of the bodies (cr-quick-search-full-body).
- `tui/internal/view/message_detail.go` — `MessageDetailView`, registered
  as page `"message-detail"` (not in `a.views`). Same package-split move
  as above.
- **Jolokia message IDs.** `browseMessages()` returns each message's
  `messageId` as a JMX `CompositeData` object, not a string.
  `extractMessageID` (`internal/queue/jolokia/messages.go`) rebuilds the
  canonical JMS ID:
  `producerId.connectionId.value + ":" + producerId.sessionId + ":" +
  producerId.value + ":" + producerSequenceId`.
  - `connectionId.value` already contains the `ID:` prefix.
  - `connectionId` may come as a plain string or as a nested
    `{"value": "..."}` map; both are handled.
  - `brokerSequenceId` is an internal broker field and **not** part of
    the JMS ID.
  - `removeMessage`/`moveMessageTo` need exactly this format to find a
    message.
- **The `browse()` fallback** (spec/09) returns one of two shapes:
  - ActiveMQ 5.18+: full message objects with capitalized fields
    (`JMSMessageID`, `Text`, `JMSType`, `JMSTimestamp` as an ISO-8601
    string, typed property maps such as `StringProperties`)
  - older brokers: plain body strings

  The value is decoded as `[]json.RawMessage`, and `parseBrowseItem`
  maps either shape onto `queue.Message`, renaming fields to the
  `RawFields` keys the detail view expects.
- `internal/queue/jolokia/` — `BrowseMessages` implementation and
  `filter.go`'s `filterMessages` helper. `previewMaxLen` (2000) is the
  jolokia-package-local constant capping `Preview`'s length — the full
  body is already in memory by the time it's applied, so this is a
  display/memory bound, not a network one.
- `internal/queue/proxy/` — `BrowseMessages` implementation (see
  spec/11); its own identical `previewMaxLen` constant (same
  reasoning as the Jolokia backend's).
- The `w` wrap toggle's helpers (`wrapText`, `wrapMultilineText`,
  `setContinuationRow`, `dynamicWrapWidth`, `maxWrapLines`) live in
  `tui/internal/view/wraptext.go`, shared with the CloudWatch Logs
  search and Datadog Logs views (spec/17, spec/18) — not specific to
  this view. `wrapMultilineText` is what's actually called when
  wrapping: it splits on the preview's own line breaks first, then
  word-wraps each of those lines independently, capping the total at
  `maxWrapLines`. The wrap width itself comes from `dynamicWrapWidth`,
  computed from the table's actual current rendered width
  (`table.GetInnerRect()`) minus `messagesOtherColumnsWidth` (an
  estimate of every other column's width, from their `MaxWidth` caps) —
  not a fixed constant. Two fixed-width constants were tried first (80,
  then 70) and both eventually proved wrong live: a fixed width can
  still exceed the *real* remaining space once every other column's
  actual width is subtracted (this is why `messageColumns`' `TYPE` also
  got a `MaxWidth` safety cap — otherwise it has no bound at all), and
  when that happens `tview` silently re-clips individual wrapped lines
  with its own `…` on top of the intentional line breaks — a confusing
  double-truncation. This can only be as accurate as `GetInnerRect()` is
  at the moment `renderRows()` calls it (needs the table laid out by its
  parent at least once — true in practice by the time a user can press
  `w` at all), and goes stale relative to a manual terminal resize until
  the next reload/toggle — the same accepted trade-off a fixed width
  already had, just tracking the real column far more often now instead
  of never.
- `tui/internal/dialog/timerangefield.go` — `timeRangeField`, the
  read-only Time range row shared by the filter form and the
  purge/move-all prompt (spec/09). It handles Enter in its input capture,
  not a done func: `tview.Form` moves focus to its next item right after
  a done func, which would take focus from the modal just opened
  (tui/CLAUDE.md). The modal's `onClose` hands focus back to the form.
- `tui/internal/ui/messagequery.go` — `MessageQuery`; `describeMessageQuery`
  in `messages.go` renders the title text.
- `tui/internal/dialog/messagefilter.go` — `MessageFilter`, including the
  JMS Type autocomplete wiring described above. `Host.LoadedJMSTypes`/
  `Host.ScanJMSTypes` (implemented in `internal/app/host.go`, backed by
  `MessagesView.AllMessages()` for the former) supply the two tiers —
  `internal/dialog` can't import `internal/view` directly to read
  `allMsgs` itself (the reverse import already exists, for `MessageFilter`
  and friends). `Host.ScanJMSTypes` takes an explicit `queueName`
  parameter (`ScanJMSTypes(ctx, queueName, maxCount)`), not an implicit
  "whatever the Messages view currently has open" — generalized when
  spec/09's purge/move-all JMS Type filter needed to scan a queue that
  may never have been opened in the Messages view at all;
  `MessageFilter` itself gets the (unchanged) Messages-view queue via
  the newer `Host.MessagesQueueName()` and passes it through explicitly.
- **`SetAutocompleteFunc` eagerly caches the drop-down once, at wiring
  time — found live, same root cause as the `:` prompt's documented
  gotcha (see spec/01).** `NewMessageFilter` wires the JMS Type field's
  autocomplete before `a.messagesV` exists (`App.New()` builds
  `a.messageFilter` first — `NewMessagesView` takes the already-built
  filter as a constructor argument, so this can't simply reorder), so
  the eager call needed a nil guard in `LoadedJMSTypes`. Separately, and
  more visibly: `Show()`'s `SetText` to prefill the field does *not*
  itself refresh that cached drop-down (only a live keystroke does) —
  without an explicit `field.Autocomplete()` call in `Show()`, opening
  the dialog fresh showed only the scan sentinel, never the real loaded
  types, until the user typed something.
- **Reentrant `SetText` on the same field, called from inside its own
  change-notification callback, corrupts tview's text buffer — found
  live as garbled/duplicated rendered text.** An earlier design detected
  the scan entry in `SetChangedFunc` and cleared the field from there,
  i.e. from inside the `SetText` that had put the scan entry in. Today
  the scan entry never goes into the field at all (the shared
  `jmsTypeAutocomplete` starts the scan from tview's autocompleted
  callback, spec/09), and the changed func only resets the arrow-key
  choice — never call `SetText` from a changed func.
- Per-column `Expansion`/`MaxWidth` values are defined once, in
  `messageColumns` (`messages.go`) — used by **both** the header row and
  every data row, rather than each setting its own. Found live: with
  every column (including the header) independently claiming
  `Expansion(1)`, `tview.Table` computes a column's effective expansion
  as the max across every row in it, including the header — so the
  header's blanket value silently overrode data cells' own (lower, or
  unset/0) intent. Most visibly, the mark column — which never wants
  any extra width — grew on resize anyway, since the header row's `""`
  label cell was still claiming `Expansion(1)`. The equivalent tables
  live in `logSearchColumns` (`logsearch.go`) and `datadogLogsColumns`
  (`datadoglogs.go`).

## Out of scope (deliberate)

- Pagination / "load more" — `MaxCount` caps what's fetched; there is no
  follow-up affordance to fetch the next batch.
- No UI for `MessageFilter.MessageID` — no real interactive use case; `/`
  substring-filtering the rendered rows covers the practical need.
- `d`/`m` do not gain an "act on every filter match" mode — they act on the
  marked set or the cursor row only, never on the full filtered result set.
- Multi-select on any other table in the app (queue list, connection
  manager, move picker).
- A "select range" gesture — only per-row toggle (`space`) and mark-all
  (`a`).
- Rendering binary/map/object message bodies, or pretty-printing XML.
