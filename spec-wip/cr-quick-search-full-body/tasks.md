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
2. [ ] Measure and decide the cap: add
   `BenchmarkMessagesViewQuickSearch` (500 messages × 100 KB bodies:
   index build, and one keystroke's refilter on a built index). Record
   the numbers here and apply the plan's decision rule: no cap, or a
   fixed per-body cap with a test for it.
3. [ ] Live check on both backends (verify-live skill, temp HOME,
   disposable queue): a message whose distinctive text sits past
   character 2000 of the body is found by `/`; a message is found by its
   correlation ID; a search can't match across type and body; `(binary)`
   no longer matches binary rows; typing stays responsive on a full
   page. Record what was checked here.
