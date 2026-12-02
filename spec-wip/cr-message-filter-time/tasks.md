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
7. [x] **Prompt with Time range.** `JMSTypePrompt` → form with JMS Type
   + Time range + Continue/Cancel; `Show(initial MessageQuery, …)`,
   `onContinue(MessageQuery)`; Enter in JMS Type still continues; overlay
   height in `app.go`. Callers still pass/use only the JMS Type for now.
   Tests: prefill, continue with type/range, Esc.
8. [x] **Purge uses the query.** `purgeFlow`: dispatch on type-or-range,
   resolve once at start, `describeTarget` wording for confirm/progress/
   status, `unlessQueueEmptied`/`filteredRemainderWarning` on
   "filtered"; messages view prefills from its query (minus MaxCount),
   queue list starts empty. Tests: dispatch, wording, prefill.
9. [x] **Extract `moveAllFlow`.** Move queue-list move-all into
   `view/moveall.go` with no behavior change. Tests moved along.
10. [x] **Move-all uses the query.** Same as task 8 for move-all
    (dispatch, wording, warnings). Tests: dispatch, wording.
11. [x] **`M` in the messages view.** Binding + shortcut hint, prefill
    from the active query, reload on done. Tests: key opens the prompt
    prefilled, reload after done.
12. [x] **Live verification** (`verify-live`, both Jolokia and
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

    Checked 2026-12-02 against the local broker, scratch queues
    `cr-mft-a`/`cr-mft-b` (removed afterwards), temp HOME and a separate
    tmux server:
    - Jolokia: `last 15m` showed all 25 (title `last 15m max=500`);
      `from 2026-12-02 19:12` showed only the 5 messages sent at 19:12;
      bare `2026-12-02 → 2026-12-02` showed all 25 and reopened as bare
      dates, re-apply unchanged; both-blank Absolute refused with the
      status hint; typing in the Time range row ignored, focus back on
      the form after the modal.
    - mq-proxy: bare-date day window showed all 13 (millisecond end bound
      accepted); `until 2026-12-02 19:16` showed the 10 earlier ones only.
    - Moving window (mq-proxy): `last 15m` on `cr-mft-a` showed 23 at
      19:20; after 19:26:32, `r` showed 3 (the 19:11 batch dropped out).
    - Purge: queue-list `p` started empty (messages-view filter not
      carried over); time-only `from … 19:12` confirm read
      `Purge "cr-mft-b"? All messages (from 2026-12-02 19:12) will be
      deleted.` and fit the box. Messages-view `p` on mq-proxy prefilled
      `until … 19:16` and deleted 10 of 13, keeping the 3 later ones.
    - Move-all: messages-view `M` (Jolokia and mq-proxy) prefilled type
      and range, moved only the matching 5 / 3, view reloaded; status
      e.g. `Moved 3 TypeB message(s) (from 2026-12-02 19:16) from …`.
      Shortcut panel shows `p/M purge/move queue`.
    - Unfiltered purge (mq-proxy) and queue-list move-all: old wording,
      whole queue emptied/moved (4 and 23 messages).
    - Datadog Logs: no "any time" entry; bare dates applied and reopened
      as bare dates. The title label wasn't visible live (it only
      updates after a successful search, and no Datadog token was set);
      unit tests cover it.
    - `task smoke:test` passed, run with its own temp HOME and a tmux
      `-L` wrapper (it targets `$HOME/.cloudtui` and plain tmux).
