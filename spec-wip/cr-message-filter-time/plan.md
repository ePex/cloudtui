# Plan: time ranges for the message filter and purge/move-all

## Approach

Keep `queue.MessageFilter` (backend layer) absolute: `FromDate`/`ToDate`
stay `time.Time`, and both backends already honor them for browse,
delete and move. The *UI* layer gets a small query type that can hold a
relative range, and resolves it to a `queue.MessageFilter` right before
each backend call. No backend interface change.

## Key decisions

1. **`ui.TimeRangeAny` mode.** `TimeRangeMode` gets a third value meaning
   "no time filter", placed first so the zero `TimeRange` is "any time".
   Safe: both Logs views and `viewwiring.go` always set `Mode`
   explicitly. `Bounds` returns zero times for it, `Label` returns
   `any time`. Absolute with one blank bound labels as `from …` /
   `until …`.

2. **`ui.MessageQuery`** — `{JMSType string; Range TimeRange; MaxCount int}`
   with `Resolve(now time.Time) queue.MessageFilter`. Replaces
   `queue.MessageFilter` in the messages view's state, in
   `Host.MessagesFilter`/`ApplyMessagesFilter`, and in what the
   purge/move-all prompt hands back. `MessageID` stays on
   `queue.MessageFilter` only (it has no UI).
   - Messages view: `load` calls `Resolve(time.Now())` each time, so a
     relative range moves on refresh. `withDefaultMaxCount`,
     `narrowsMessages` and the title work on the query.
   - Purge/move-all: resolved once when the confirmed action starts.

3. **Date-only bounds.** `ParseFilterDate` gets a bound parameter
   (`ui.BoundStart`/`ui.BoundEnd`). Bare `YYYY-MM-DD` is parsed in
   **local** time: start → 00:00:00, end → 23:59:59.999. Used by the
   modal's Absolute tab (From = start, Until = end), so Logs get the
   same fix. To make that round-trip, the shared formatter
   (`ui.FormatFilterBound`, replacing `formatTimeRangeDateTime` and
   `formatFilterDate`) renders a local-midnight From or a 23:59:59.999
   Until as bare `YYYY-MM-DD`, everything else as `YYYY-MM-DD HH:MM`.
   `TimeRange.Label` uses it too.

4. **Millisecond precision on the wire.** The proxy's `toFilterDTO`
   currently formats with `time.RFC3339` (seconds), which would cut the
   end-of-day bound to 23:59:59. Switch to
   `2006-01-02T15:04:05.000Z07:00` — mq-proxy parses it with
   `Instant.parse` and compares `JMSTimestamp <= …` (BrokerService.kt),
   so the bound stays inclusive. Jolokia compares `time.Time` directly;
   no change.

5. **Modal options for message contexts.** `TimeRangeModal.Show` takes
   an `allowAny bool`. When true, the Relative list starts with an
   `any time` entry; Logs pass false and see no change. The Absolute
   tab rejects two blank fields with a status error when `allowAny` is
   true (blank = open-ended); Logs keep accepting what they accept
   today.
   - The modal returns focus to `app.pages` on close. Opened from a
     form it must instead return to that form, so `Show` takes an
     `onClose` callback (Logs pass their existing behavior).

6. **Message filter form.** From/To input fields are replaced by a
   read-only **Time range** row: a `tview.InputField` whose text is the
   label, with an input capture that swallows typing and opens the
   modal on Enter (per tui/CLAUDE.md: handle Enter in the input
   capture, not the done func, or the Form steals focus from the
   modal). The form keeps a pending `TimeRange` that Apply commits.

7. **Purge/move-all prompt.** `JMSTypePrompt` becomes a small
   `tview.Form` (JMS Type field + the same Time range row + Continue/
   Cancel buttons). Enter in the JMS Type field still continues
   directly, as today. `Show` takes an initial `ui.MessageQuery`
   (empty from the queue list, `mv.Query()` minus MaxCount from the
   messages view) and `onContinue(ui.MessageQuery)`. The overlay height
   grows by the new row; it still needs the spare rows below the JMS
   Type field for the autocomplete drop-down (spec/09).
   - `purge`/`doMoveAll` dispatch on "query has a type or a range", not
     on `jmsType != ""`; same for `unlessQueueEmptied` and
     `filteredRemainderWarning`.
   - Confirm text, progress title and status line describe the type
     and the resolved window via one helper
     (`describeTarget(jmsType, from, to)` → `order-created messages from
     2026-12-01 14:30 to 15:30`).

8. **Shared move-all flow.** Move-all moves out of `QueuesView`
   (`pickMoveAllTarget`/`runMoveAll`/`doMoveAll`/`moveAllTitle`) into a
   `moveAllFlow` in a new `view/moveall.go`, mirroring `purgeFlow`:
   prompt → move picker → stoppable operation → status line, with
   per-view `onClose`/`onDone`/`onError` callbacks. `QueuesView` and
   `MessagesView` both call it; `M` in the messages view prefills the
   prompt from the active query, like `p`, and reloads on done. Moving
   the code first (no behavior change) and adding the messages-view
   binding after keeps each step reviewable.

## Files

- `tui/internal/ui/timerange.go` (+ test) — `TimeRangeAny`, Label for
  open-ended/any, `FormatFilterBound`.
- `tui/internal/ui/filter.go` (+ test) — bound-aware `ParseFilterDate`;
  `ParseMessageFilterForm` reduced to JMS Type + Max Count.
- `tui/internal/ui/messagequery.go` (new, + test) — `MessageQuery`,
  `Resolve`.
- `tui/internal/ui/host.go`, `tui/internal/app/host.go` — host methods
  take/return `MessageQuery`.
- `tui/internal/dialog/timerangemodal.go` (+ test) — `allowAny`,
  `onClose`, bound-aware parse, shared formatter.
- `tui/internal/dialog/messagefilter.go` (+ test) — Time range row.
- `tui/internal/dialog/jmstypeprompt.go` (+ test) — form with Time range
  row, query in/out.
- `tui/internal/view/moveall.go` (new, + test) — shared move-all flow.
- `tui/internal/view/messages.go`, `purge.go`, `queues.go`,
  `logsearch.go`, `datadoglogs.go` (+ tests) — query state, dispatch,
  wording, updated modal call.
- `tui/internal/queue/proxy/proxy.go` (+ test) — millisecond layout.
- `tui/internal/app/app.go` — prompt overlay height.
- Merge-back: `spec/08`, `spec/09`, `spec/11`, `spec/17`, `spec/18`.

## Trade-offs

- **Host signature change** touches every `ui.Host` test double. Worth
  it: keeping `queue.MessageFilter` in the UI would force a relative
  range to be stored as two absolute times, freezing "last 1h" at the
  moment it was applied.
- **End of day as 23:59:59.999** rather than an exclusive next-midnight:
  both backends compare the upper bound inclusively, and changing that
  to exclusive would alter `HH:MM` and RFC3339 semantics too.
- **Filtered path for time-only purge/move** is slower than the native
  call and subject to the broker paging limits (spec/09). That's
  inherent to filtering; the existing warning covers it.

## Testing

Unit tests per file above (parse/format round-trips, with `time.Local`
set to a fixed non-UTC zone so local-vs-UTC mistakes show; `Resolve`
for each mode,
modal `allowAny` list/validation, form/prompt prefill and apply,
purge/move dispatch, proxy DTO layout). Live check with the
`verify-live` skill on both backends: relative filter + refresh,
date-only To includes that day, time-only purge and move-all.
