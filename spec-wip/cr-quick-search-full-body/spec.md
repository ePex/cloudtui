# Change request: quick search over the full message body

Date: 2026-12-03

## What and why

The messages view's quick search (`/`, spec/08) matches the JMS Type and
the row's **preview**, which is the body cut to its first 2000
characters. A value further into a large body (an order ID deep inside an
XML document, a field near the end of a long JSON) is not found, even
though the message is loaded and its full body is already in memory:
both backends keep it in `Message.RawFields["text"]`, which the detail
view and the export (spec/23) read. Searching that instead of the preview
makes `/` find what the user can see in the detail view, at no extra
network cost and without holding more messages.

## Desired behavior

- Quick search matches a message when the search text occurs, ignoring
  case, in its JMS Type, its **correlation ID** (the Corr.ID column) **or
  anywhere in its full body text**. A match never spans two of these
  fields.
- Everything else about quick search is unchanged: it is live,
  client-side, applies only to the currently loaded rows (Max Count and
  the broker's page limits still decide what is loaded, see the README's
  "Broker limits on filtering"), and its title segment and key handling
  stay as they are.
- Messages without a text body (bytes/other, shown as `(binary)`) match
  on their JMS Type and correlation ID only; the literal `(binary)`
  placeholder is no longer searchable text.
- Typing stays responsive with a full page of large bodies: the
  lowercased body is not rebuilt for every message on every keystroke.

## Known limitation

On the mq-proxy backend a search by correlation ID finds nothing yet:
mq-proxy's browse response doesn't carry the correlation ID (its Corr.ID
column is empty too). That gap is fixed separately
(`bugfix-proxy-correlation-id`); once it is, the search finds it with no
change here.

## Memory

No new messages are kept: the loaded set is still replaced on every
load. The only addition is per-load search data derived from bodies
already in memory (e.g. a lowercased copy), released with the load it
belongs to. If that copy proves too large in practice, the plan may cap
the searched part of each body at a generous size; any such cap will be
stated in spec/08.

## Out of scope

- Field-scoped search (`body:`, `type:` prefixes).
- Server-side body filtering for the filter form or purge/move-all (JMS
  selectors cannot match the body).
- Acting on the matching rows (mark all matches, purge/move matches).
- Searching binary bodies.
- Changing the preview column, its 2000-character cap or word wrap.

## Also fixed

- The stale comment on `queue.Message.Preview` ("first 80 chars of body
  text") is corrected to the actual 2000-character cap.
