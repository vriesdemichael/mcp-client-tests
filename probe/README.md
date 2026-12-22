# The probe

This folder holds the probe, a small MCP server whose view measures what its
host lets a view do, and the consumer folder that runs it in every client. A
second view, the showcase, measures nothing: it shows what its host lets a view
draw and offer, as an app would, so that its picture shows each client at a
glance ([The showcase](#the-showcase)). A third view, the client check, is for a
person: on a hosted probe, or one installed from a bundle, it walks them
through what their app lets a view do, and saves what it finds
([The client check](#the-client-check), [The bundle](#the-bundle)).
The harness's own CI runs it on every pull request
(`.github/workflows/clients.yml`), so every host row that a view can measure
without a person has a value in every client surface, and a change to how the
record reads a host is tested in real clients.

The view reports in the host-report shape, which
[docs/agents/records.md](../docs/agents/records.md#the-host-report-shape)
documents. Any server's view can report in that shape, and the record then
makes the same host rows for it. The probe is the shape's reference: its page
is plain HTML and JavaScript, without a library or a build step, so a server
in another language can read it and copy what it needs.

## The server

`main.go` is an MCP server in Go, built on the official Go SDK. It is a Go
module of its own, so the SDK does not become a dependency of the harness. It
has no backend, and it answers the same in every run.

| Tool | What it does | Seen by |
|---|---|---|
| `probe` | opens the view; gives back its arguments and the server's build | the model |
| `probe_wide` | opens a view that is 3000 px wide on purpose, `ui://probe/wide.html`, from `wide.html` | the model |
| `probe_showcase` | opens the showcase; gives back its `label` and a `summary`, which the showcase shows | the model |
| `probe_report` | takes the view's report, under the argument `report` | the view alone (`"visibility": ["app"]`) |
| `probe_echo` | gives back the token it is given, so the view sees its call arrive; the showcase asks it for its line from the server | the view alone |
| `probe_meta` | answers with a `_meta` of the size it is asked for, at most 4 MiB | the view alone |
| `probe_model_only` | answers that it was reached | the model alone (`"visibility": ["model"]`): the press scenarios end with the model calling it, and the view calls it to see whether the host refuses it |

The view's page is `ui://probe/page.html`, from `page.html`. The view reads it
again, and reads two more resources, `ui://probe/fixture.png` (a picture of one
pixel) and `ui://probe/fixture.txt` (a line of text), and compares each with
what the server serves.

The showcase's page is `ui://probe/showcase.html`, from `showcase.html`, and it
reads one more resource, `ui://probe/picture.png`, a small landscape that
`picture.go` draws, the same bytes every time.

The server also has a prompt, `probe_prompt`, which takes a `label` and a
`focus`, both optional, and asks for the probe's view. With it the record can
say whether a client asks a server for its prompts (`connection.lists_prompts`)
and whether a person can run one there (`connection.runs_prompts`).

It also has a note for a person to attach to a message, `probe://welcome`, and a
template of notes, `probe://topics/{topic}/notes/{note}`. The server completes
both variables, and the notes it offers depend on the topic already picked.

The server serves stdio by default. With `-http :8080` it serves streamable
HTTP at `/mcp`, answers the view's fetch and picture at `/probe/ping` and
`/probe/pixel.png`, and serves the landscape at `/probe/picture.png`.
`-listed <origin>` is the address at which the client reaches that HTTP
handler. The page declares it in its `_meta.ui.csp`, under `connectDomains`
and `resourceDomains`, and tries a fetch and a picture there. The showcase
declares it under `resourceDomains` alone, and draws the landscape from it.
Over HTTP the server logs every request to stderr, which `-quiet` turns off
([The request log](#the-request-log)).

## The view

The view runs its checks once it has the tool's result, or after 8 s without
one. Each check that does not answer gives up after 8 s, and the largest
`_meta` after 20 s. Then the view hands its report to `probe_report` and shows
"Probe finished". It reports again after each press.

The view is a card, because a picture of it shows each client on the
compatibility pages. Its first line is the constant title "mcp-client-tests
probe", then the host's name and version, then the rows in four groups: what
the host declares, what a view can do, the policy, and the presses. Each row is
a short label, its value, and a mark that carries a word as well as a colour:
"✓ works", "~ partly", "✗ not here", "✗ fails" or "? untested", so the card
reads in greyscale and to a screen reader. A row's note is its title. The card
takes the host's theme and style variables where the host gives them, with a
plain light and dark fallback, and loads no font of its own. What the card shows
is drawn from the report, so its look changes nothing that is measured.

The checks that need no press:

| Row | What the view does |
|---|---|
| `result` | waits for `ui/notifications/tool-result`, and looks for its `content`, `structuredContent` and the probe's `_meta` |
| `page_age` | compares the page's build with the build that the result carries |
| `tool_input` | waits for `ui/notifications/tool-input`, and compares its arguments with the arguments the server was called with |
| `tools_call` | calls `probe_echo` with a token, and looks for the token in the answer |
| `model_only_call` | calls `probe_model_only`, which the host should refuse |
| `tools_list`, `resources_list` | asks the host for the server's tools and resources, and keeps their names |
| `resources_read` | reads its own page, the picture and the text, and compares each with what the server serves |
| `meta_kib` | calls `probe_meta` for 64, 256, 1024 and 4096 KiB, and stops at the first size whose `_meta` does not arrive |
| `model_context` | sends `ui/update-model-context` |
| `data_image` | draws a `data:` picture |
| `csp_blocks`, `csp_image` | tries a fetch and a picture at `https://probe-unlisted.invalid`, which the page declares nowhere, and looks for the policy violation |
| `csp_listed`, `csp_listed_img` | tries a fetch and a picture at the listed address |
| `policy` | holds what the host says it approved (`hostCapabilities.sandbox.csp`) against what the frame let through |
| `size` | grows the view by 400 px and shrinks it again, and sees whether the frame follows |

The presses, one button each, with the names the scenarios press:

| Button | Press | What it asks the host |
|---|---|---|
| Full screen | `fullscreen` | `ui/request-display-mode` with `fullscreen` |
| Back inline | `inline` | `ui/request-display-mode` with `inline` |
| Write the clipboard | `clipboard` | nothing: the view writes the clipboard itself |
| Open a link, the server's scheme | `link_own_scheme` | `ui/open-link` with `http://example.com/?mcp-client-tests-probe`, the scheme of the listed address |
| Open a link, the other scheme | `link_other_scheme` | `ui/open-link` with the same address in `https` |
| Send a message | `message` | `ui/message` with the sentence "This is a test message from the mcp-client-tests probe. Please ignore it." |

The rows that only a person can decide, whether a page opened from a plain link
or from `window.open`, and what a person sees, are not measured.

## The showcase

The showcase is a small view built as an app is built: it takes the host's
theme and style variables, with plain fallbacks, and shows what does not work
as a real app would, in words and in its look, never in colour alone. It
measures nothing and sends no report, so the host rows keep coming from the
probe's view. A picture of it, the image of its view in the scenario
`probe_showcase`, shows at a glance what a client lets a view draw and offer.

| Part | What it shows |
|---|---|
| Pictures | the landscape four times, each from another source: a `data:` image; the declared address (`/probe/picture.png` at the listed address); an undeclared address at `https://probe-unlisted.invalid`; and `ui://probe/picture.png`, read through the host with `resources/read` and drawn. Each is drawn, or shown as "✗ Not drawn" when it fails or has not loaded in 4 s. The picture from the undeclared address should not draw, so its failure shows as "✓ Blocked, as it should be", and a picture that draws there anyway is marked "✗ Should be blocked" |
| Buttons | Full screen and Picture-in-picture, enabled where the host's `availableDisplayModes` hold the mode; Send a message, Open a link and Download a file, enabled where the host declares `message`, `openLinks` and `downloadFile`. A button the host does not offer is greyed out, with "This client doesn't offer it" under it. The scenario presses none of them |
| What the host hands over | "Showing: <label>", from the model's arguments (`ui/notifications/tool-input`), and "From the tool's result: <summary>", from the tool's result, or a line that says the client did not hand it over within 4 s |
| A line from the server | once the pictures have drawn or failed, the showcase calls `probe_echo` and shows "From the server: Hello from the probe's server.", or a line that says the client did not pass the call on |

The scenario `probe_showcase` calls `probe_showcase` and then waits for the
showcase's call of `probe_echo` (`await_view_call`), which the showcase makes
last, once its pictures and what the host handed over are shown. So every
driver ends the scenario on the view as it settled, and cuts its image then.

## The client check

The client check is a third view, for a person rather than for the harness. A
person adds a hosted probe to their app, asks the model to run the client
check, and the check walks them through what an app may ask of the app it runs
in, one step at a time. Each step has one action and one question about what
the person saw:

| Step | What the person does, and is asked |
|---|---|
| Pictures | nothing: the check draws the same picture from four sources, as the showcase does, and shows each drawn or blocked |
| Full screen | presses Open full screen; did the app fill the window (`filled`), open in a side pane or tab (`side_pane`), open in a new window (`new_window`), do something else (`other`), or nothing (`nothing`)? The summary shows a side pane, a tab and a new window as partly working, because the app opened but did not fill the window |
| Writing in the chat | presses Send a hello; was it sent, did the app ask first, was it left in the message box, or not to be seen? |
| Telling the model something | the check tells the model a word with `ui/update-model-context`, then asks the model for it in the best way the app allows: Ask the model for me sends the question as a message (`ui/message`), where the app sends one for a view and the hello was not lost; else Copy the question puts it on the clipboard to paste; else the person types it. The person then types the word the model answered into the check, which compares it with the word it told the model: a match is the answer `knew`, and a button says the model did not know or had no word (`not_known`). The check never shows the word, because an app may give the model the view's text along with a message, and the model would then know the word without `ui/update-model-context`. The way it was asked is `answers.context_via`, and the press is `presses.ask_model` or `presses.copy_question` |
| Copy and paste | presses Copy a word and pastes it into the check, which compares it |
| Opening a page | presses Open example.com; did a page open, was the person asked first, or did nothing happen? |

A step the app does not offer says so, and the person moves on. A step that the app may ask the person about first, sending a message or opening a page, waits up to two minutes for the app's answer, says that it waits, and notes in the report how long the app took, since a slow answer is most likely the app asking. Meanwhile the
check finds out by itself whether its tool calls reach the server, whether
the app keeps a tool that is the model's alone from views, and whether the
view is shown the model's arguments. A summary shows all of it, each result as
a word and a colour. Each step has an Add a note link, and the summary a
field, for what the fixed answers do not cover, such as a question the app
asked the person; notes go into the report as `notes`, at most 1000
characters each.

The check saves its report as the person goes: once its own checks are done,
after each press and answer, and when the page is hidden. So an unfinished run
still counts. The page tells the person so, and Send the result marks the run
as complete. A report is the host-report shape with the person's answers
(`answers`), the furthest step they reached (`reached`), a `run_id`, the
revision of the check that made it (`probe.check_revision`), and what the view
saw of where it runs (`client`, [What tells a client apart](#what-tells-a-client-apart)).
It holds no conversation and nothing about an account: of the host's context
it keeps the display modes, the room, the theme, the platform, the host's
identifier and the device's capabilities, and not the locale, the time zone or
the tool call. It is saved in two ways, and the way that worked is part of the
report (`delivery`):

- as a call of `client_check_report`, which the host passes on to the server;
- where the host does not pass that on, posted to `/probe/report` at the
  server's own address, which the page declares in its policy.

The server keeps one file a run, `<run_id>.json`, in the folder `-reports`
names, and each save of the run replaces it. The file holds, beside the report,
the client's name, title and version from the connection (`client`) and the
`User-Agent` of the client's HTTP request (`client_user_agent`), cut to 300
characters. A report that comes by post has no connection, so `client_check`
hands the page a key, which the page puts in its report and the server matches
with the connection that opened it.

The check has a revision, `CHECK_REVISION` in `guided.html`, which every report
carries. Raise it when a change alters what an answer means, and give the step
that it alters the new number as its `since` in `STEPS`: the results then leave
that step's answers from an earlier check out of the count. Revision 2 is the
first, and the step that tells the model something has `since: 2`, because the
check before it showed the word, so the model could know the word from the
view's text alone. A report without a revision is from before that.

### What tells a client apart

No one field says which app a report came from. An app's web page and its
desktop app may give the same name and version in the MCP connection and in
`ui/initialize`, and a version such as 1.0.0 may stay the same for months. So a
report keeps every field that helps, and the results read a client from them in
this order:

| What | Where it comes from | What it tells, and what it cannot |
|---|---|---|
| The app's name | `hostInfo.name` of `ui/initialize`, else the `title` or `name` of the connection's `clientInfo` | The name the app gives itself. The same on every surface of an app. |
| The shell the view runs in | the view's own `navigator.userAgent` | A desktop app's shell names the app and its version beside the browser, such as `Code/1.106.2`, and an Electron shell names Electron too; an Android or iOS web view is a mobile app. A desktop app built on the system's web view reports as a plain browser. A browser that names itself beside Chrome, and that `engineProducts` in `check_identity.go` does not list, would be read as a desktop app. |
| The host's platform | `hostContext.platform` of `ui/initialize`: `web`, `desktop` or `mobile` | The host's own word, where it gives one. |
| The page around the view | `location.ancestorOrigins` in the view, kept as the last two parts of each host, or the scheme alone when it is not a web address | A web address around a view in a browser is the app's web page. Firefox does not give it. |
| The host's identifier | `hostContext.userAgent` | Shown, not read: the specification calls it the host application's identifier and gives it no form. |
| The MCP client's `User-Agent` | the HTTP request of the call that saved the report, or that opened the check | Shown, not read. It may be the app on the person's machine or its vendor's service, which connects for every surface alike. |

The surface is `desktop app` for a shell that names its app, `mobile app` for a mobile
web view, else what the host's platform says, else `web` or `mobile web` for a
view in a browser whose page around it has a web address, or that runs in
Firefox. Where none of these holds, the surface is not known, and the results
say so. A desktop app's version is its own from the shell, to its second
number; no other surface has a version in its name.

The report also keeps `client.brands`, `client.mobile`, `client.platform`,
`client.touch_points`, `client.coarse_pointer`, `client.hover` and
`client.standalone`, the browser's own hints about the device, and
`client.frame_site`, the site of the view's frame. The results show
`frame_site` and read none of the others yet.

The client check is there only when the server runs with `-guided`, as a
hosted probe and an installed bundle do, so the harness's runs list the tools
they always did:

| Tool | What it does | Seen by |
|---|---|---|
| `client_check` | opens the check, `ui://probe/guided.html`; gives the page its key | the model |
| `client_check_report` | saves the check's report, under the argument `report` | the view alone |

### Hosting it

Each release publishes the probe's image as
`ghcr.io/vriesdemichael/mcp-client-tests-probe:<tag>`, for linux/amd64 and
linux/arm64, with no `latest` tag. A hosted check needs that image and an
HTTPS address that the apps can reach. `-listed` is that address, without a
path: the page declares it, draws a picture from it, and posts reports to it.

```yaml
services:
  client-check:
    image: ghcr.io/vriesdemichael/mcp-client-tests-probe:v1.0.0
    command: ["-http", ":8080", "-listed", "https://check.example.org", "-guided", "-reports", "/reports"]
    volumes: ["./reports:/reports"]
```

Put a reverse proxy with TLS in front of port 8080, so that
`https://check.example.org/mcp` reaches it, and add that address to an app as a
remote MCP server. With Caddy, for example:

```
check.example.org {
	reverse_proxy client-check:8080
}
```

The server has no sign-in: anyone with the address can run the check, and every
run adds a file of at most 256 KiB to the reports folder.

### The request log

Over HTTP the server logs every request to stderr, one JSON object a line, so
`docker logs` shows what each client did. It logs the requests that `/mcp`
refuses and the ones for an address it does not serve too, because those say
what a client expected. Over stdio it logs no request.

The first line on stderr, over stdio and over HTTP, says which release the
server is and what it serves. An image of a release names the release, and a
build from the source says that it has no version:

```text
probe-server v1.2.0: streamable HTTP on :8080/mcp
probe-server v1.2.0: stdio
probe-server built from source, without a version: stdio
```

A log read later then says which release wrote it, and whether an update
took. To build an image of your own with a version, give it as
`--build-arg VERSION=...`.

| Flag | Default | What it does |
|---|---|---|
| `-no-sessions` | off | gives no session ids, so that each request stands alone, as in MCP's stateless protocol. A client that sends no `initialize`, as Goose does, gets the server's tools only this way. The log then has no `session` to follow a client by |
| `-quiet` | off | writes no request log, only the line that says the server started |
| `-log-bodies` | off | also logs every JSON-RPC body in full, the requests (`request_body`) and the answers of `/mcp` (`answer_body`, its first MiB). This exposes tool arguments and results, resource contents and whatever else a client sends, so use it only on a server of your own that no one else reaches |

The lines, by their `msg`:

| `msg` | When | What it holds |
|---|---|---|
| `start` | the server starts | `addr`, the path it serves MCP at (`mcp`), `listed`, `guided`, `log_bodies`, the page's build (`page_build`), the server's `version` (the release its image was published as, or its module's version) and `revision`, the SDK's version (`sdk`) and Go's (`go`) where the binary knows them |
| `request` | a request ends | everything below |
| `stream opened` | the server starts to answer with an event stream, for `GET /mcp` and for a POST | the request's number `n`, `method`, `path`, `client`, `user_agent`, `session`, and the methods of a POST's messages (`rpc_methods`) |
| `handled` | the server handled a message whose request had ended: a notification, or a call whose client went away | `method`, `id`, `session`, and the answer's fields below |
| `server sent` | the server sent the client a request or a notification | `method`, `session`, `duration_ms`, and `error` when it failed |
| any other, with `"from":"sdk"` | the SDK reports an event of its own, such as `server session connected` and `server session disconnected` | what the SDK gives, with `session` in place of the session's id |

A `request` line holds:

- `n`, a number that the request shares with its `stream opened` line; `method`, `path`, `proto`, `status`, `duration_ms` and `bytes`, the length of the answer;
- `query_names`, the names of the query's parameters. A value is never logged, because it may be a session id or a credential;
- `client`, the first address in `X-Forwarded-For`, else the connection's own; and the headers `user_agent`, `origin`, `accept`, `content_type` and `mcp_protocol_version`;
- `session`, the first 8 characters of the SHA-256 of `Mcp-Session-Id`, which follows a client through its requests; `session_new` on the answer that gave the id; `session_unknown` when the client named a session that the server does not have;
- `body_bytes`, and `body_error` when a POST's body is not JSON or not JSON-RPC, which says why;
- `rpc`, the body's JSON-RPC messages. Each has its `kind` (`request`, `notification` or `response`), `method` and `id`. `initialize` has the client's `client_name` and `client_version`, the `asked_version`, the names of its `capabilities`, and its `extensions` whole, where `io.modelcontextprotocol/ui` is what turns MCP Apps on. `tools/call` has the `tool`, and `resources/read` the `uri`;
- in each message, the server's answer: `handled`, whether the message reached a method of the server; `negotiated_version` for `initialize`; `is_error` for a tool's result; and `error_code` and `error_message` for a JSON-RPC error;
- `answer`, `json` or `event-stream` or another content type; and for an event stream `stream`, with the number of `events` and of `comments` written, and `ended_by`: `client` when the client went away, `server` when the server finished;
- `reason`, the text the server answered with a status of 400 or more.

The check's page tells a person that it saves no conversation and nothing about
their account, and the log keeps to that. It never holds:

- `Mcp-Session-Id`, `Authorization`, `Cookie`, or any header but the ones named above;
- a tool's arguments or its result, a resource's contents, or the text of any message;
- the text of an error of `tools/call`, which may repeat an argument. Its code is logged;
- a body that is not JSON-RPC. The line holds its length and why it could not be read.

It does hold the address a request came from, the client's `User-Agent`, and
what a client says of itself in `initialize`.

When a client does not connect, read its lines by `client` or `session`:

| What the log shows | What it means |
|---|---|
| no line at all | the client never reached the server: look at the address, DNS, TLS and the reverse proxy's own log |
| `GET /sse` or `POST /messages` with 404 | the client wants the HTTP+SSE transport, which the server does not serve. Choose streamable HTTP in the client, with the address ending in `/mcp` |
| `GET /.well-known/oauth-protected-resource` or `/.well-known/oauth-authorization-server` with 404 | the client looks for a sign-in, and the server has none. A client that stops here must be told the server needs no authentication |
| `OPTIONS /mcp` with 405 and an `origin` | a web page calls the server from a browser and asks first whether it may. The server gives no such permission, so that page cannot connect |
| `POST /mcp` with 400 and the reason `Accept must contain both 'application/json' and 'text/event-stream'` | the client does not take an event stream as an answer |
| 403 and the reason `Forbidden: invalid Host header` | the request came over the machine's loopback address with another host's name, which the SDK refuses. Let the reverse proxy reach the server over a network address, as a Compose network gives |
| 400 and the reason `Bad Request: Unsupported protocol version` | the client's `MCP-Protocol-Version` header names a version that the server does not speak |
| `initialize` with 200, and no later line with its `session` | the client dropped the connection after the handshake. Compare `asked_version` with `negotiated_version`, and look at what it asked in `capabilities` |
| `initialize` whose `extensions` lack `io.modelcontextprotocol/ui` | the client did not say that it shows MCP Apps views, so it opens none |
| `initialize` and `tools/list`, and no `tools/call` | the client connected, and its model did not call a tool |
| `session_unknown` with 404 | the client kept a session from before the server restarted. The server keeps sessions in memory. A client that does not start a new session after a 404 stays broken until it is connected again |
| `GET /mcp` streams with `"ended_by":"client"` after the same `duration_ms` each time | the client's read timeout, or that of a proxy between. The server writes one comment when the stream opens and nothing while it has nothing to send |
| a `stream opened` line and no `request` line with its `n` | the stream is still open: a client that listens, or a call that has no answer yet |
| a message with `"handled":false` and a status of 400 or more | the server refused the message before any method saw it, and `reason` says why |
| `error_code` -32602 on `tools/call` | the client called a tool that the server does not have; `tool` is the name it asked for |
| `is_error` true | the tool ran and answered with an error, which the model is given |

### The results

The server adds up its reports at `/results.json`, and shows the same as a page
at `/results`. The page opens with a comparison: a row for each step of the
check and for each row the check measures by itself, and a column for each
client the reports tell apart. Under it, each client has a section with, for
each step, what people saw beside what the app answered to the press and what
the check measured, the runs, the dates, the check's revisions, and the strings
the client was told apart by. The page runs no script and loads nothing.

A status is a mark and a word, as on the site's compatibility pages: ✓ works,
~ partly, ✗ not here or fails, ? untested. An answer has the status the check
rates it with, the third part of its option in `STEPS`: `good` is works,
`partly` is partly, `bad` is fails. A step that the app does not offer to apps
is not here. Every count is out of a number: for a step the runs that reached
it in an app that offers it, for a measured row the runs that measured it.

The results flag a step where the app's own answer and the person disagree:
the app answered works to the press and the person's answer is rated less, or
the app answered not here and the person saw it happen all the same. The row
that holds the app's answer is `press.fullscreen`, `press.message`,
`model_context`, `press.clipboard` or `press.link_own_scheme`.

The words come from one place each. A step's title, its answers and their
ratings are read from `STEPS` in `guided.html` when the server starts, and the
ways the question reached the model from `VIA`. A measured row has the label
that the harness's records give the same row
([docs/agents/records.md](../docs/agents/records.md#host-rows)). A test fails
when the page gives an answer or writes a row that has no label, and when a
label differs from the record's.

The results hold no run id, no person's whole user agent and no answer of a
single person, which stay in the reports folder. Of the view's user agent they
show the browser and its first number, the system's family and the shell, such
as `Chrome 142 on Windows`. They count the runs that left a note, but never
show a note: free text may hold what a person did not mean to publish.

`/results.json` has the shape `mcp-client-tests/client-check-results`,
`shape_version` 1:

| Field | What it holds |
|---|---|
| `shape`, `shape_version`, `made_at` | the shape's name and version, and when the summary was made |
| `check_revision` | the revision of the check that this server serves |
| `steps` | the check's steps in order: `id`, `title`, `since` (the first revision whose answers count, when not every revision's do) and `answers`, each an `id`, the `label` the check shows and its `status` |
| `rows` | the comparison's rows in order: `id`, `kind` (`step` or `measured`) and `label` |
| `clients` | the results for each client, below |
| `groups` | the same runs by client, host and month, in ids alone, below |

A client in `clients`:

| Field | What it holds |
|---|---|
| `id`, `label` | the client's name within these results, and its heading |
| `name`, `surface`, `version`, `surface_from` | what the client was read as ([What tells a client apart](#what-tells-a-client-apart)), and which field the surface was read from; `surface` and `version` may be empty |
| `runs`, `finished`, `notes` | the runs, the runs sent as complete, and the runs that left a note |
| `first`, `last` | when the first and the last run were saved |
| `check_revisions` | the `runs` for each `revision` of the check; revision 0 is a check from before reports carried one |
| `seen` | the strings that tell the client apart: for each `field`, its `label` and its `values`, each a `value` and the `runs` that carried it; an empty `value` counts the runs that gave none |
| `rows` | a row for each entry of the top-level `rows`, in the same order |

A row of a client:

| Field | What it holds |
|---|---|
| `id`, `kind`, `label` | as in the top-level `rows` |
| `asked` | true where the outcomes are people's answers; false for a measured row, and for the pictures step, whose outcome the results make from the four pictures the check drew |
| `of` | the number that the outcomes are out of |
| `outcomes` | each answer or status that a run gave: `id`, `label`, `status` and `runs` |
| `no_answer` | the runs that reached the step and gave no answer |
| `not_offered` | the runs in which the app did not offer the step to apps |
| `earlier_check` | the runs of a check before the step's `since`, which `of` leaves out |
| `measured` | for a step, the rows the check measured for it, each a row of this shape |
| `differs` | for a step, the disagreements: the `row` that holds the app's answer, its `row_label` and `row_status`, the person's `answer` and its `answer_label`, the `runs` that disagree, and `of`, the runs that hold both |

A group in `groups`, which is what the results held before they had `clients`:
`client` and `host` are the names and versions from the connection and from
`ui/initialize`, and `month` is the month the runs were saved in, such as
`2026-12`. `runs`, `finished`, `notes`, `first` and `last` are as for a client.
`via` counts how the reports reached the server, `tool call` or `post`.
`checks` and `presses` count each row's statuses, and `answers` each step's
answers, by id.

A change that adds a field keeps `shape_version`. A change after which a reader
of version 1 would misread a field raises it.

`testdata/reports/` holds seven made-up reports, which the tests count: one
client on the web, the same from an earlier check, its desktop app, an editor
and a phone app, with an unfinished run and several disagreements. To look at the
page while you change it, serve a copy of them:

```sh
cp -r testdata/reports /tmp/reports
go run . -http 127.0.0.1:8080 -listed http://127.0.0.1:8080 -guided -reports /tmp/reports
```

People's reports are not checked by anyone, so they stay apart from what the
harness measures. To take them into this repository, fetch the results and
commit them in a pull request, which a person reviews:

```sh
curl -fsS https://check.example.org/results.json -o probe/reported/results.json
```

## The bundle

Each release packs the server as an MCP bundle, an `.mcpb`, which a person
installs in a client of their own without a terminal
([Check your own client](../docs/installing-the-probe.md)). A bundle is a zip
archive with two files: `manifest.json` at its root, and the server,
`server/probe-server`, or `server/probe-server.exe` on Windows. The format
is that of [modelcontextprotocol/mcpb](https://github.com/modelcontextprotocol/mcpb),
at manifest version 0.3.

A release has one bundle for each operating system and architecture:
`mcp-client-tests-probe-<os>-<arch>.mcpb`, where `<os>` is `windows`,
`macos` or `linux` and `<arch>` is `amd64` or `arm64`. A manifest
tells platforms apart by operating system alone
(`mcp_config.platform_overrides`), and not by architecture, so one bundle
cannot hold the right server for both an Intel and an ARM machine. Each
bundle therefore holds one server, and its manifest names the one operating
system it runs on (`compatibility.platforms`). The files' names carry no
version, so
`https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/<file>`
always leads to the newest. The bundles are not signed; the release holds
their checksums in `mcp-client-tests-probe.sha256`.

`manifest.json` in this folder is the manifest. The release writes three
things into it for each bundle: the version, which is the release's tag
without its `v`; the server's file on that platform, in `entry_point` and
`command`; and the platform. What it says otherwise:

| Field | What it holds |
|---|---|
| `server` | `"type": "binary"`, and the command `${__dirname}/server/probe-server -guided -reports ${user_config.reports}`: the server over stdio, with the client check |
| `user_config.reports` | the one setting, **Reports folder**: a folder, which the person must choose before the client starts the server |
| `tools` | the name and the description of every tool the server lists when it is started this way. A test fails when the two differ |

The bundle serves the client check, because the check is how a person finds
out what their app does, and the probe's card alone leaves out what only a
person sees. `-guided` needs `-reports`, so the bundle needs a folder. It
asks the person for it rather than choosing one, so that the server writes
only where the person said, and the person knows where a report is. The
client asks for the folder when the bundle is installed, and does not start
the server without it.

An installed probe speaks stdio, so it has no HTTP handler and no listed
address:

- the view's rows `csp_listed` and `csp_listed_img` are `untested`, with
  the note that the server declares no listed address;
- the showcase and the client check do not draw the picture from the server's
  own address;
- the client check saves its report as a call of `client_check_report`
  alone. Where the host does not pass that call on, the report is not saved,
  and the page says so.

Nothing records the server's traffic and nothing compares what the view
found with expected results, so an installed probe gives no connection
checks, no scenario checks and no verdict. It shows what one person's client
does, at that client's version, with that person's account.

`server.json` in this folder is the probe's entry in the
[official MCP registry](https://registry.modelcontextprotocol.io),
`io.github.vriesdemichael/mcp-client-tests-probe`. The release writes the
version and a package for each bundle into it, with the bundle's address on
the release and its checksum, and publishes it
([releases.md](../docs/agents/releases.md#the-probe-in-the-mcp-registry)).

To build the bundles from this source, from the repository's root:

```
.github/probe-bundle.sh v0.0.0 /tmp/bundle
```

It builds the server for every platform, packs each bundle, checks the
checksums, and starts the server from the bundle for the machine it runs on.

## Where the listed address leads

The view runs in the client's container. The harness gives the client an HTTP
server through the proxy in that container, at `http://127.0.0.1:18090`, and the
proxy passes every path on to the server, not only `/mcp`
([docs/agents/http-servers.md](../docs/agents/http-servers.md#what-the-proxies-do-with-a-request)).
So `compose.yaml` starts the server with `-listed http://127.0.0.1:18090`, and the
view's fetch and picture at that address reach this server's own handler
through both proxies. Nothing the view tries leaves the machine: the unlisted
address ends in `.invalid`, which never resolves.

When the listed fetch or picture fails and no policy violation explains it, the
row is `untested`, because something other than the page's policy stopped it.
A browser's rules for addresses on the local network do this: a page served
from the internet, as the frames of Claude Desktop and Codex are, may not reach
a loopback address without a person's permission.

## The consumer folder

| File | What it holds |
|---|---|
| `clienttests.json` | the server's name, `probe`, the tool whose view reports (`page_report`), and the scenarios |
| `mcp.json` | the server's URL on the Compose network, `http://probe:8080/mcp` |
| `compose.yaml` | the server as a service of its own, `probe`, built from `Dockerfile` |
| `Dockerfile` | the server's image: the server built for linux/amd64, and nothing else |
| `expected/` | the expected results, one file for each client surface |
| `images/` | the pictures of each client surface, a folder each, at one pixel to a CSS pixel: `card`, the view whose report the host rows come from; `fullscreen`, `message`, `link_own_scheme` and `link_other_scheme`, the client's window after those presses; `showcase`, the showcase as the client drew it; and `inline`, the client's window when the scenario `probe` ended ([docs/agents/records.md](../docs/agents/records.md#the-pictures-of-each-client-surface)) |
| `history/` | the expected files and images of the client versions that the harness pinned before, kept when a pin moves ([history/README.md](history/README.md)); the site's compatibility pages are made from it, `expected/` and `images/` |

| Scenario | What it measures |
|---|---|
| `probe` | every check that needs no press, in a view nobody touched. Its `window_picture`, `inline`, keeps the client's window when it ends, with the card in the conversation at the size the client gives it |
| `app_only` | whether the client offers the model `probe_report`, a tool for the view alone: `app_only.offered` is `not here` where the client hides it |
| `probe_presses` | the checks again, and then each press that a host answers without a person: full screen, back inline, the clipboard and a message, with the view's report after each. It ends with the model calling `probe_model_only`, a tool without a view, so that a message Claude Desktop left in the message box is found when the driver types |
| `probe_link_cancel` | what a client does with a link that the person turns down, where it asks: `probe_link_cancel.link.1`. It runs before `probe_links`, whose report the host rows come from |
| `probe_links` | the same presses as `probe_presses` and the two links, which the driver opens where the client asks |
| `probe_wide` | that the record sees a view that does not fit: `probe_wide.view_fits` is `fails` in every client that shows less of the view than it draws |
| `probe_showcase` | nothing about the host: it opens the showcase, whose picture, its `view_picture` `showcase`, shows what the client lets a view draw and offer. It runs after every scenario whose report the host rows can come from |
| `probe_prompt` | whether a person can run the server's prompt in the client, with two arguments, and the model gets its text. It opens no view |
| `probe_resource` | whether a person can attach the server's note, `probe://welcome`, to a message, and the model gets its text. It opens no view |
| `probe_template` | the same for a note of the template `probe://topics/{topic}/notes/{note}`, and whether the client offers the person the server's values for its two variables. It opens no view |

The record of a client surface takes its host rows from the last scenario whose
report it read, and a scenario that presses anything makes an `untested` row
for each press a host answers alone that it did not make. So `probe_links`
presses everything that `probe_presses` presses, and runs after it.

VS Code and Claude Desktop ask the person before they open a link that a view
asks for (`ui/open-link`), and answer the view only once the person has chosen,
so the page waits a minute for that answer, where it waits 8 seconds for the
others. The message is pressed before the links, because Claude Desktop's Code
tab refuses a view's message after the view has asked for links, and takes the
same message before them. The driver chooses, as the press's `link` says
([docs/agents/scenarios.md](../docs/agents/scenarios.md#press)).

## Running it

From the repository's root, with an image of the harness built from this
source:

```
docker build -f image/Dockerfile -t clienttests:local .
export CLIENTTESTS_IMAGE=clienttests:local
docker compose --project-directory probe -p clienttests-vscode \
  -f compose.yaml -f probe/compose.yaml up --build --exit-code-from vscode vscode
```

The client's exit code is the verdict, and its logs, screenshots,
`records.json` and `matrix.md` are in `probe/out/vscode`. Replace `vscode` with
`codex`, `claude-desktop`, `claude-code` or `goose` for the other clients. The
folder serves the probe with `-no-sessions`, because Goose is given none of
the tools of a server with sessions
([clients.md](../docs/agents/clients.md#goose)).

When a change to the probe or the harness changes what a client measures on
purpose, accept the new results and say why in the pull request:

```
docker run --rm -v "$PWD/probe:/consumer" -w /consumer --entrypoint clienttests \
  "$CLIENTTESTS_IMAGE" verify -accept -expected expected out/vscode
```
