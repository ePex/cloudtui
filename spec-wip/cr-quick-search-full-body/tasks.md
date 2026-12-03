# Tasks: quick search over the full message body

1. [x] Search the full body and correlation ID: add `searchKey` (JMS
   Type, correlation ID, `Body()`, NUL-separated; no `(binary)`
   placeholder) and the lazily built, per-load `searchKeys` index; split
   `repaint` into setting the loaded messages (dropping the index) and
   `refilter`; point `applyQuickSearch` at `refilter`; update the package
   comment's quick-search sentence and the stale `queue.Message.Preview`
   comment. Tests: match past character 2000, correlation ID match,
   case-insensitive body match, no match across fields, `(binary)` no
   longer matching while the type still does, a new load searched against
   its new bodies; adjust existing quick-search tests that relied on the
   preview. Mutation-check each new test.
2. [x] Measure and decide the cap: add
   `BenchmarkMessagesViewQuickSearch` (500 messages × 100 KB bodies:
   index build, and one keystroke's refilter on a built index). Record
   the numbers here and apply the plan's decision rule: no cap, or a
   fixed per-body cap with a test for it.

   Measured 2026-12-03 (Apple M2 Pro, go1.26.4, 500 messages, a search
   text that never matches so every body is scanned; also run at 1 MB):

   | Bodies | Index build, joined key (task 1) | Index build, per field | Keystroke |
   |---|---|---|---|
   | 100 KB | 93 ms, 107 MB | 87 ms, 54 MB | ~1 ms |
   | 1 MB | 878 ms, 1.06 GB | 867 ms, 525 MB | ~9.5 ms |

   Decision (approved): **no cap** — keystrokes stay far below the 50 ms
   rule even at 1 MB bodies; the build runs once per load. The index now
   lowercases each field on its own (`searchFields`) instead of one
   NUL-joined key, which halves the build's allocation and keeps a match
   inside one field by construction; plan.md updated. Mutation checks
   rerun against the per-field version (joined fields, preview instead of
   body, no correlation ID, no lowercasing, stale index, rebuild per
   keystroke): each fails a test.
3. [x] Live check on both backends (verify-live skill, temp HOME,
   disposable queue): a message whose distinctive text sits past
   character 2000 of the body is found by `/`; a message is found by its
   correlation ID; a search can't match across type and body; `(binary)`
   no longer matches binary rows; typing stays responsive on a full
   page. Record what was checked here.

   Checked 2026-12-03 against the local broker, temp HOME, disposable
   queue `cr-qsfb-a` (154 messages: four probes plus 150 bodies of
   100 KB; removed afterwards), on Jolokia and on mq-proxy:

   - `needle-past-2000` (text after 2500 characters of body) finds that
     message on both backends.
   - `ord-000077` finds the one 100 KB body containing it, on both.
   - `typepartbody` (type `typepart`, body `bodypart …`) finds nothing;
     `typepart` finds it — no match across fields, on both.
   - `binary` finds nothing; `emptybody` (an empty text body, preview
     `(binary)` on Jolokia) still finds its row by type, on both.
   - `corr-live-77` finds the message with correlation ID `CORR-LIVE-77`
     on **Jolokia**. On **mq-proxy** it finds nothing: mq-proxy's browse
     response has no correlation ID at all (`MessageSummary` in
     `BrokerService.kt`), so the Corr.ID column and the detail view were
     already empty there. Not caused by this change; fixed separately as
     `bugfix-proxy-correlation-id` (approved 2026-12-03).
   - Typing, timed by polling the search input line from one script:
     first keystroke after a load ~57 ms (Jolokia) / ~71 ms (mq-proxy),
     each later one ~21–26 ms, including ~10 ms of polling.
