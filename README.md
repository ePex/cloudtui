# cloudtui

A terminal UI for managing cloud resources.

## Features

**ActiveMQ**

- **Queues:** pending, consumer and enqueue/dequeue counts, with a live
  filter and sorting by any column. A setting hides queues with no
  pending messages.
- **Messages:** browse a queue's messages, search them, filter by JMS
  Type and time range, and open a message to see its headers,
  properties and (pretty-printed) body. `c` copies it to the clipboard.
- **Actions:**
  - purge a queue, or move all its messages, optionally only one JMS
    Type and/or a time range (e.g. the last hour)
  - delete or move messages one at a time, marked, or all at once
  - send new messages with JMS Type, correlation and group IDs, and
    custom headers
  - export a queue's messages, or just the marked ones, to an NDJSON
    file (`e`), without removing them

  When moving out of a `dlq.*` queue, the matching queue is offered
  first, so requeuing a dead-letter queue takes a couple of keys.
- **Message snippets:** a library of reusable messages, stored as plain
  files you can share. Save a received message as a snippet, load one
  into the send dialog, manage folders and snippets in the app, or import
  a JSON/XML file from anywhere (see [Message snippets](#message-snippets)).
- **Connections:** switch between named broker connections, using Jolokia
  or, for Amazon MQ (which has no Jolokia), the bundled `mq-proxy`
  service. A connection's password can come from AWS Secrets Manager.
- **A web console** (`mq-console.html` on each release) offers the same
  queue operations in a browser, for colleagues who don't use a terminal.

**AWS** (using your AWS CLI profiles, with SSO re-login when a session
expires)

- **Parameter Store** and **Secrets Manager:** browse, reveal values, and
  star favorites.
- **CloudWatch Logs:** search a log group over a relative or absolute
  time range.
- **CodePipeline:** watch pipelines and get desktop notifications as
  their stages change.

**Datadog**

- **Logs:** search with service/env filters. Jump from a Datadog log line
  to the matching CloudWatch log by its correlation ID.

**Everywhere**

- Keyboard-driven, with a `:` command prompt (with autocomplete) to
  switch views.
- Themes you can switch live, plus your own color overrides.

### A quick look

These recordings run against an example broker holding only made-up
data; [`docs/demo/`](docs/demo/) has the scripts that build it and
record them.

Browse queues, a queue's messages, and a message's details:

![Browsing queues and messages](docs/demo/queues.gif)

Requeue a dead-letter queue: mark all, move, and the matching queue is
offered first:

![Requeuing a DLQ](docs/demo/dlq-requeue.gif)

Send a message from a snippet:

![Sending a message from a snippet](docs/demo/send-snippet.gif)

The snippet library: preview, then import a plain JSON file and give it
a JMS Type:

![The snippet library and importing a file](docs/demo/snippets.gif)

Switch themes live:

![Switching themes](docs/demo/themes.gif)

## Installing a release

**macOS/Linux:**

```
curl -fsSL https://raw.githubusercontent.com/ePex/cloudtui/main/scripts/install.sh | sh
```

**Windows (PowerShell):**

```
irm https://raw.githubusercontent.com/ePex/cloudtui/main/scripts/install.ps1 | iex
```

Both scripts install to a per-user directory (no `sudo`/admin rights
needed) and verify the download's checksum before installing. Pin a
specific version with the `CLOUDTUI_VERSION` environment variable
(default: latest).

**Homebrew (macOS/Linux):**

```
brew install --cask ePex/tap/cloudtui
```

Upgrade later with `brew upgrade --cask cloudtui`.

**Scoop (Windows):**

```
scoop bucket add ePex https://github.com/ePex/scoop-bucket
scoop install cloudtui
```

Upgrade later with `scoop update cloudtui`.

**Go toolchain installed?**

```
go install github.com/ePex/cloudtui/tui/cmd/cloudtui@latest
```

Prefer to pick the archive yourself? Download it for your OS/architecture from the
[Releases](https://github.com/ePex/cloudtui/releases) page
(`cloudtui_<version>_<os>_<arch>.tar.gz`, or `.zip` on Windows), extract
it, and run the `cloudtui` binary inside. `checksums.txt` on the same
release lets you verify the download. Prebuilt for linux/darwin/windows
on amd64/arm64.

Prefer to build from source instead? See "Usage" below.

## Usage

```
task run:tui
```

Press `:q` to quit.

On a message detail page, press `c` to copy the queue name, message
summary, displayed headers and properties, and full body to the clipboard.

## Connecting to ActiveMQ

cloudtui starts with a local Jolokia example connection. To connect to a
broker, create a connection in the app from **Settings → Connections**, or
copy and edit the example files below. The files live under
`~/.cloudtui/` (on Windows, `%USERPROFILE%\.cloudtui\`):

```sh
# macOS / Linux
mkdir -p ~/.cloudtui/connections
cp tui/connections/jolokia.example.yaml ~/.cloudtui/connections/jolokia.yaml
cp tui/connections/proxy.example.yaml ~/.cloudtui/connections/proxy.yaml
```

For an installed release, the example files are in the source repository;
you can instead create the files by hand or use the in-app connection
manager. Jolokia and proxy connections are stored separately so you can
configure either or both. Keep these local files private: they can contain
broker credentials.

### Jolokia connection

Use the Jolokia backend when the broker exposes its Jolokia HTTP endpoint.
In `connections/jolokia.yaml`, set the broker name and endpoint URL, then
enter the broker's Jolokia username and password:

```yaml
- name: staging
  backend: jolokia
  queue:
    brokerName: my-broker
    url: https://broker.example.com/api/jolokia
    username: cloudtui
    # password: set in the app, or use MQPROXY_CLIENT_PASSWORD
```

The URL must be reachable from the machine running cloudtui, and the
Jolokia user needs permission to inspect and manage queues. For a local
ActiveMQ development broker, the common default is
`http://localhost:8161/api/jolokia`.

### Amazon MQ / brokers without Jolokia

Amazon MQ does not expose Jolokia. Use the `proxy` backend, which connects
to the broker over OpenWire and presents an HTTP API to cloudtui. The proxy
must run somewhere that can reach the broker's OpenWire endpoint (normally
port `61617` for Amazon MQ over TLS); cloudtui only needs to reach the proxy.
Your team may already provide a shared proxy URL. Otherwise, run the
[`mq-proxy`](mq-proxy/README.md) service yourself; it requires Java 21+.

Configure the proxy's broker connection and its own HTTP Basic credentials
on the machine running mq-proxy (for example with `BROKER_URL`,
`BROKER_USERNAME`, `BROKER_PASSWORD`, `PROXY_AUTH_USERNAME`, and
`PROXY_AUTH_PASSWORD`). Then add the client-side connection in
`connections/proxy.yaml`:

```yaml
- name: aws-staging
  backend: proxy
  proxy:
    url: https://mq-proxy.example.com
    username: cloudtui
    # password: the proxy's HTTP Basic password
```

These are two credential pairs: `BROKER_USERNAME`/`BROKER_PASSWORD` are
for the ActiveMQ broker; `username` and `password` in cloudtui's proxy
connection authenticate to mq-proxy. If running both locally, the proxy
defaults to `http://localhost:8080`, with HTTP Basic credentials
`cloudtui` / `changeme`; change those defaults before exposing the service
outside your machine.

For either backend, a password can be entered in the connection manager,
stored in the matching YAML file, or read from AWS Secrets Manager. To use
a secret, set `passwordSecret` and `passwordSecretAWSProfile` on that
connection (under `queue` for Jolokia, `proxy` for mq-proxy); the secret's
raw string value becomes the password. The AWS profile must be able to read
that secret. Keep the profile name with the connection so it resolves
consistently, regardless of the profile selected for AWS browsing.

### Broker limits on filtering

ActiveMQ never hands a client the whole queue at once. It keeps messages
on disk and pages a slice of them into memory, starting at the front of
the queue, and filters only ever see that slice. This applies to both
backends:

| Action | How far it reaches |
|---|---|
| Browsing messages, the message filter (`f`) | the first 400 messages (`maxBrowsePageSize`) |
| Purge / move-all with a JMS Type or time range | about the first 200 (`maxPageSize`, mq-proxy) or 400 (Jolokia) |
| Purge / move-all without a filter | every message |

On a queue smaller than that, filtering is complete. On a larger
backlog, cloudtui tells you when it couldn't see everything: the
messages title shows `(showing 400 of 1600)` or `(first 400 browsed,
more on queue)`, and a filtered purge or move-all that leaves more than
200 messages behind adds `matching messages further back may not have
been reached`. Time ranges are affected most: the newest messages are at
the back of the queue, so "last 1h" on a large backlog may find nothing.

To filter further, raise the limits on the broker, ideally only for the
queues you inspect rather than your production queues. For example, for
dead-letter queues in the broker's `destinationPolicy`:

```xml
<policyEntry queue="dlq.>" maxBrowsePageSize="5000" maxPageSize="5000" memoryLimit="64mb"/>
```

Messages stay on disk; a browse or filtered purge then pages in up to
5,000 of them, which is slower and uses more broker memory for those
queues only. `memoryLimit` caps that memory per queue, and also how many
messages a browse can page in, so size it to match. On Amazon MQ, set
these in the broker's configuration, which permits all three attributes.
cloudtui itself also stops at the filter's **Max Count** (500 by default),
so set a higher Max Count to browse past 500.

See ActiveMQ's [per-destination policies](https://activemq.apache.org/per-destination-policies)
and Amazon MQ's [permitted configuration attributes](https://docs.aws.amazon.com/amazon-mq/latest/developer-guide/permitted-attributes.html).

### AWS profiles (optional)

AWS setup is usually already done if the AWS CLI works on your machine.
cloudtui reads profiles from `~/.aws/config` and `~/.aws/credentials`
(or `AWS_CONFIG_FILE` and `AWS_SHARED_CREDENTIALS_FILE` if set); it does
not need a separate cloudtui AWS config. Select a profile under **Settings
→ AWS Profiles** to browse Parameter Store, Secrets Manager, CloudWatch
Logs, or CodePipeline. For example, authenticate an SSO profile first with
`aws sso login --profile my-profile`. If its SSO session expires while
cloudtui is using AWS, cloudtui can prompt for sign-in again.

AWS is optional for broker connections with a directly supplied password.
It is only needed for AWS-backed views or when a connection reads its
password from Secrets Manager.

## Message snippets

Snippets are reusable ActiveMQ messages: a body plus an optional JMS
Type, kept as plain files so you can edit them anywhere and share them
with others.

**Where they live:** `~/.cloudtui/snippets/` (on Windows,
`%USERPROFILE%\.cloudtui\snippets\`). Subfolders are fine, and every
file in the tree is a snippet, whatever its extension. Names starting
with `.` are ignored, so a `.git` folder doesn't get in the way.

**File format:** an optional YAML header between `---` lines, then the
message body exactly as it will be sent:

```
---
jmsType: OrderCreated
---
{
  "orderId": "ORD-1001",
  "customerId": "CUST-42"
}
```

- `jmsType` is the only key cloudtui uses. Any other keys and comments
  you add (e.g. `author:`) are kept when you edit the snippet in the app.
- Without a header, the whole file is the body and there's no JMS Type.
  Any text file works as is.
- The body can be anything textual: JSON, XML, plain text, ...
- Valid JSON is saved with two-space indentation. Valid XML is indented
  when formatting can preserve its text; mixed-content XML, XML using
  `xml:space="preserve"`, malformed JSON/XML, and other text are left as
  written.

**Using snippets in the app:**

- **Save a message as a snippet:** open a message and press `S`. Only
  the body and the JMS Type are saved; other headers aren't.
- **Send a snippet:** on a queue, press `c` to create a message, then
  **Load snippet…**. It fills in JMS Type and Body, asking first if you
  already typed something there; everything else in the dialog stays as
  it is.
- **Manage the library:** open **snippets** from Home (under ActiveMQ)
  or type `:snippets`. A preview of the selected snippet is shown on the
  right. Valid JSON/XML is formatted in the preview without changing the
  file. Opening a snippet for editing also formats and saves its body.

  | Key | Action |
  |---|---|
  | Enter | open a folder, or edit a snippet |
  | `n` / `N` | new snippet / new folder |
  | `i` | import a file from anywhere on disk |
  | `e` | edit |
  | `R` | rename or move (edit the path) |
  | `d` | delete (asks first) |
  | `r` | re-read the folder from disk |
  | Backspace | up a folder |

**Importing a file:** in the Snippets view, press `i` and enter the
file's absolute path. You can paste it, or drag the file into the
terminal; quotes, `\ ` escapes and `~` are handled. Then confirm or
change the name it gets in the current folder. The file must be text
and at most 1 MiB. It's saved like any snippet, so JSON/XML is
formatted, and the original file is left untouched. Import never
overwrites an existing snippet. A plain file (e.g. a JSON message) has
no JMS Type yet, so the editor opens on that field right away. Type it
and press Enter.

**Examples:** [`examples/snippets/`](examples/snippets/) has a few
generic ones (JSON, XML, plain text, one with extra header keys) to
start from. Copy them into your library:

```sh
# macOS / Linux
mkdir -p ~/.cloudtui/snippets && cp -R examples/snippets/. ~/.cloudtui/snippets/
```

```powershell
# Windows (PowerShell)
New-Item -ItemType Directory -Force "$HOME\.cloudtui\snippets" | Out-Null
Copy-Item -Recurse -Force examples\snippets\* "$HOME\.cloudtui\snippets\"
```

**Sharing:** copy the folder, or keep it in a git repository. You can
also link a shared checkout into the library (e.g.
`ln -s ~/team-snippets ~/.cloudtui/snippets/team`). Deleting a linked
folder in the app removes only the link, never the shared files.

## Status

Early development. See `CLAUDE.md` for repository conventions.

## License

[MIT](LICENSE)
