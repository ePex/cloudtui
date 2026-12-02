# Tasks: time ranges for the message filter and purge/move-all

Each task needs its own approval before it's implemented (CLAUDE.md).
Every task leaves `task build:tui` and `task test:tui` green, with
`gofmt` and `go vet` clean.

1. [x] **Date-only bounds + shared formatter.** Bound-aware
   `ui.ParseFilterDate` (bare date = local start/end of day,
   23:59:59.999), `ui.FormatFilterBound` (bare date for whole-day
   bounds, else `YYYY-MM-DD HH:MM` local). Switch the time range modal's
   Absolute tab and `TimeRange.Label` to them; the message filter form
   uses them for From/To for now. Tests: parse/format round-trips with
   `time.Local` set to a non-UTC zone.
2. [x] **Millisecond precision to mq-proxy.** `toFilterDTO` formats
   `fromDate`/`toDate` as `2006-01-02T15:04:05.000Z07:00`. Test: an
   end-of-day bound keeps `.999`.
3. [x] **`TimeRangeAny` + `ui.MessageQuery`.** New first mode (zero
   value), `Bounds`/`Label` for it and for open-ended absolute ranges;
   `MessageQuery` with `Resolve(now)`. Tests per mode.
4. [x] **Time range modal for message contexts.** `Show` gains
   `allowAny` and `onClose`; "any time" entry; Absolute rejects two
   blank fields when `allowAny`. Logs views updated to the new
   signature, behavior unchanged. Tests: entry present/absent,
   validation, focus callback.
5. [x] **Messages view on `MessageQuery`.** View state, `Host`
   `MessagesFilter`/`ApplyMessagesFilter`, `load` resolving on every
   load/refresh, title summary (`last 1h`, ranges). Update `ui.Host`
   test doubles. Tests: resolve on reload, title text.
6. [x] **Message filter form: Time range row.** Replace From/To with the
   read-only row opening the modal (Enter handled in the input capture);
   pending range committed by Apply; Clear → any time; prefill on Show.
   Tests: prefill, apply, clear, typing ignored.
7. [ ] **Prompt with Time range.** `JMSTypePrompt` → form with JMS Type
   + Time range + Continue/Cancel; `Show(initial MessageQuery, …)`,
   `onContinue(MessageQuery)`; Enter in JMS Type still continues; overlay
   height in `app.go`. Callers still pass/use only the JMS Type for now.
   Tests: prefill, continue with type/range, Esc.
8. [ ] **Purge uses the query.** `purgeFlow`: dispatch on type-or-range,
   resolve once at start, `describeTarget` wording for confirm/progress/
   status, `unlessQueueEmptied`/`filteredRemainderWarning` on
   "filtered"; messages view prefills from its query (minus MaxCount),
   queue list starts empty. Tests: dispatch, wording, prefill.
9. [ ] **Extract `moveAllFlow`.** Move queue-list move-all into
   `view/moveall.go` with no behavior change. Tests moved along.
10. [ ] **Move-all uses the query.** Same as task 8 for move-all
    (dispatch, wording, warnings). Tests: dispatch, wording.
11. [ ] **`M` in the messages view.** Binding + shortcut hint, prefill
    from the active query, reload on done. Tests: key opens the prompt
    prefilled, reload after done.
12. [ ] **Live verification** (`verify-live`, both Jolokia and
    mq-proxy):
    - Filter `last 15m` on a freshly seeded queue shows the new
      messages; wait past the window, `r` → they drop out.
    - Absolute `2026-12-02` → `2026-12-02` (bare dates) shows all of
      today's messages; reopen `f` → fields show the bare dates; Apply
      unchanged → same result.
    - `YYYY-MM-DD HH:MM` window: only messages inside it; title shows it.
    - Logs (CloudWatch or Datadog) Absolute tab with bare dates covers
      the whole Until day; no "any time" entry in Logs.
    - Purge in the messages view with an active type + range filter:
      prompt prefilled, confirm names the window, only matching
      messages deleted. Time-only purge from the queue list.
    - `M` in the messages view: prefilled prompt → picker → only
      matching messages moved, view reloads. Queue-list `M` still works.
    - Purge/move-all with neither type nor range still take the native
      path (whole queue emptied/moved).
    - Run `task smoke:test`.
