# Change request: time ranges for the message filter and purge/move-all

Date: 2026-12-02

## What and why

The message filter form (`f` in the messages view, spec/08) presents its
From/To fields as date-only ("RFC3339 or YYYY-MM-DD"), and purge/move-all
(spec/09) can only be narrowed by JMS Type. Both backends can filter by a
full timestamp (mq-proxy's `filter.fromDate`/`toDate` on list, delete and
move; the Jolokia backend compares message timestamps directly), so
narrowing to "the last hour" or "2026-12-01 15:30 → 16:00" should be easy,
the same way the Logs views already allow (spec/17, spec/18).

Today the time of day is also lost after typing it: reopening the filter
prefills date-only (so Apply silently widens the window), and the table
title shows only `from=YYYY-MM-DD`. And a date-only To is UTC midnight at
the *start* of that day, so `To = 2026-12-01` excludes December 1st.

## Desired behavior

### Shared time range modal

The message filter and the purge/move-all prompt use the same
Relative/Absolute time range modal as the Logs views (presets
15m/1h/4h/1d/2d/3d/7d/15d/1mo; Absolute From/Until). In these message
contexts a time range is optional, so:

- the Relative tab has an extra first entry, **any time**, meaning no
  time filter (the default);
- on the Absolute tab either field may be left blank for an open-ended
  window (only From, only Until), but not both.

The Logs views don't get the "any time" entry; their modal is otherwise
unchanged apart from the date-only rule below.

### Message filter form

- The From/To fields are replaced by one **Time range** row showing the
  current choice (`any time`, `last 1h`, `2026-12-01 15:30 → 16:00`,
  `from 2026-12-01 15:30`). Enter on it opens the modal, prefilled with
  the current choice; applying the modal updates the row only — the
  filter itself is applied with the form's Apply, as today.
- A **relative** range is resolved against "now" on every load and
  refresh (`r`), so "last 1h" keeps moving, like the Logs views.
- Clear resets it to "any time".
- The table title shows the range the same way, e.g.
  `(filter: type=order-created last 1h max=100)`.

### Purge / move-all

- **Move-all in the messages view:** `M` (capital) now also works inside
  an open queue, as it does in the queue list: prompt → move picker →
  move. Afterwards the messages view reloads. Purge (`p`) is already in
  both.
- The prompt shown before purge and move-all (queue list and messages
  view) gets the same **Time range** row below JMS Type.
- In the messages view the prompt is prefilled from the active message
  filter (JMS Type and time range); from the queue list it starts empty
  ("any time").
- A relative range is resolved when the action starts, and the confirm
  dialog names the resolved window (local time), e.g.
  `Purge order-created messages from 2026-12-01 14:30 to 15:30 from "orders"?`.
- Any filter (type, time range, or both) uses the filtered path
  (`DeleteMessages`/`MoveMessages`); with neither, the native unfiltered
  path is used as today. The "Broker limits on filtered purge/move-all"
  warning (spec/09) applies to every filtered run, time-only included.

### Typed dates (Absolute tab, everywhere it's used)

- `YYYY-MM-DD HH:MM` — local time (unchanged).
- `YYYY-MM-DD` — now **local** time and the **whole day**: as From, the
  start of that day; as To/Until, the end of that day (inclusive). So
  `2026-12-01 → 2026-12-01` means all of December 1st. This also
  applies in the Logs views' Absolute tab, which shares the parser.
- RFC3339 — the instant as written (unchanged).
- Reopening the modal shows a set bound as `YYYY-MM-DD HH:MM` local
  time, so re-applying without edits keeps the window unchanged.

## Out of scope

- Seconds precision in typed values.
- Max Count for purge/move-all.
- Working around the broker's browse/paging limits for filtered
  purge/move-all (spec/09 explains why they're reported, not worked
  around).
- A native JMX selector for filtered Jolokia purge/move (spec/09's
  "considered, not implemented" note stays as is).
- Persisting the filter across app restarts.
