# Plan: quick search over the full message body

## Approach

All changes are in `tui/internal/view/messages.go`; the backends already
deliver the full body (`queue.Message.Body()`, reading
`RawFields["text"]`, the accessor the export uses).

### A lazily built, per-load search index

`MessagesView` gets one new field next to `allMsgs`:

```go
searchKeys [][]string // lowercased searchFields per allMsgs entry; nil until the first search on this load
```

- `repaint(msgs)` keeps its signature (tests inject messages through it)
  but is split: it sets `allMsgs = msgs`, drops `searchKeys` (`nil`), and
  calls a new `refilter()` holding the rest of today's body (quick-search
  filter, sort, mark reset, render, select row 1).
- `applyQuickSearch` calls `refilter()` instead of `repaint(mv.allMsgs)`,
  so typing reuses the index rather than discarding it. Behavior is
  otherwise identical to today (marks still reset on a search change).
- `refilter()` builds `searchKeys` on first use, only when the search
  text is non-empty: one `strings.ToLower` per field of
  `searchFields(m)`. Each keystroke afterwards is a `strings.Contains` per
  field against the lowercased search text — no allocation per
  message.

Lazy means a load that is never searched costs nothing extra. The index
belongs to one load: the next `repaint` (load, cancel, clear) drops it,
so it can't outlive the messages it describes.

### What a message is searched by

```go
// searchFields returns the fields quick search matches, each on its own
// so a search can't match across two of them.
func searchFields(m queue.Message) []string
```

JMS Type, `CorrelationID`, and `m.Body()` when present. The `(binary)`
preview placeholder is no longer used: a message without a text body has
an empty body field. Matching each field on its own (rather than one
joined string) keeps a match inside a field by construction, and avoids
a second copy of every body when the index is built (task 2 measured
both: the joined string allocated twice as much).

### Memory and the cap decision

The index is one lowercased copy of each loaded body, i.e. roughly the
size of the loaded bodies again, only while a search has run on that
load. A benchmark (`BenchmarkMessagesViewQuickSearch`, 500 messages ×
100 KB bodies) measures the index build and a keystroke's refilter.
Decision rule: if a keystroke after the build stays well under ~50 ms on
the dev machine, no cap. Otherwise each body is indexed only up to a
fixed cap (e.g. 64 KB), stated in spec/08. The result is recorded in
`tasks.md`.

### Stale comment

`queue.Message.Preview`'s comment in `internal/queue/backend.go` says
"first 80 chars"; corrected to the 2000-character cap (`previewMaxLen`).

## Files touched

- `tui/internal/view/messages.go` — `searchKeys`, `refilter`, `searchFields`,
  `applyQuickSearch`, the package comment's quick-search sentence.
- `tui/internal/view/messages_test.go` — tests and the benchmark.
- `tui/internal/queue/backend.go` — the `Preview` comment.
- `spec/08-message-browser-and-detail/spec.md` — at merge-back.

## Tests

- Match only past character 2000 of a body (the preview doesn't contain
  it) — fails against today's code.
- Match on correlation ID; case-insensitive match on body.
- No match across fields: search text made of the end of the type plus
  the start of the body finds nothing.
- `(binary)` no longer matches a message without a text body; its JMS
  Type still does.
- Index reuse and reset: a new `repaint` with different messages is
  searched against the new bodies, not stale keys (guards the
  invalidation).
- Existing quick-search tests keep passing (`Preview`-only test messages
  get matching bodies where they relied on the preview).
- Mutation checks: matching the preview again, dropping the
  invalidation, matching one joined string — each must fail a test.

## Trade-offs

- Lazy index vs. building it at load: lazy avoids the cost for the
  common no-search case; the first keystroke pays the build once.
- Lowercased copy vs. case-insensitive search without a copy: the copy
  costs memory but keeps keystrokes cheap; scanning large bodies with a
  folding matcher on every keystroke is what the spec rules out.

## Live check

Both backends: seed a message whose distinctive text sits past character
2000 of the body, plus one with a correlation ID; confirm `/` finds each,
a `(binary)` search no longer matches binary rows, and typing stays
responsive on a full page.
