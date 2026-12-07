# clienttests

Runs an MCP server's views in real AI clients, each in a Linux container, with
a scripted model in place of inference; writes what it measured as records
and a compatibility matrix, and compares them with what is expected. No
account, no subscription, no secret: every client reaches the scripted model
through a setting its vendor documents.

| Client | How it reaches the scripted model | Driven by | Reads the view |
|---|---|---|---|
| VS Code, the chat view and the Agents Window | a development extension offering a chat model (`vscode.lm`) | Playwright over CDP | yes, its frames |
| Claude Desktop, Chat and the Code tab | "Claude Desktop on 3P" gateway mode, `/etc/claude-desktop/managed-settings.json` | its accessibility tree (AT-SPI, `--force-renderer-accessibility`): the app refuses a debugging port | yes, through the tree |
| Codex (ChatGPT desktop app) | a custom model provider with `requires_openai_auth = false` | Playwright and raw CDP | yes, its webview target |
| Claude Code's CLI | `ANTHROPIC_BASE_URL` and a placeholder key | `claude -p`, `--resume` | draws no view |

The design, and the rules any change keeps to, are in the decision records
under [docs/adr](docs/adr); what the harness assumes of a server, a client and
the machine is in [docs/assumptions.md](docs/assumptions.md). Where this README
and a record differ, the code is moving to the record.

## What a run checks

Logs, read the same way for every client:

- the **scripted model's** (`model.jsonl`): which tools the model was offered,
  what it called, and what it got back;
- the **tap's** (`tap.jsonl`): the server's stdio, so what the client declared,
  each call, each read of a view's page, and the view's own calls, seen from
  the server's side without changing the server;
- the **driver's** account (`driver.json`): which scenario ran when, in which
  surface; the text each view drew (`<scenario>-<surface>.view.txt`); what the
  client downloaded at run time (`runtime.json`).

From those, `record` writes per scenario: the model is offered the tool and its
call reaches the server, what the model gets back (text, structuredContent,
both, or the whole result in Codex's code mode), the client reads the view's
page, the view draws and shows what the scenario expects, the view's own calls
reach the server, and what the scenario expects of the result. A tool named as
`page_report` (bb's `diagnose`, mm-mcp's `check_views`) hands on the view's own
report of its host, read from the view's report call: the capabilities it
declares, display modes, calls, reads, `_meta` size, policy, and what each
press did. A client that never reads a view's page has its view rows as not
here.

`verify` compares each client surface's record with
`expected/<client>-<surface>.json` and fails on any difference: a
status, a value, a client version, a missing or a new check. `verify -accept`
writes those files, for a change of behaviour that is meant. `stability`
compares repeated runs and names the checks that differ; `stability -mark
DIR` has those compared by status alone (`"match": "status"`), and refuses
a check whose status varied, which needs a fix.

What it does not check: what a real model chooses, the signed-in modes of
Claude Desktop and Codex, Windows and macOS, how a view looks to the pixel,
and presses that open the machine's browser. A pinned client still downloads
parts of itself and reads vendor flags at run time; `runtime.json` names what
it got.

## What it asks of a server

- An MCP server on stdio, in any language, started by a command in an image
  that the consumer picks. The harness's relay starts it in that image once
  for each conversation a client starts. Or an MCP server on Streamable HTTP,
  given by its URL and reached through the harness's proxy
  ([docs/agents/http-servers.md](docs/agents/http-servers.md)).
- Views as MCP Apps: the tool names its page in `_meta.ui.resourceUri`, and
  the page is a `ui://` resource.
- A server name that clients keep as written in their tool prefixes, such as
  `bb`.
- `structuredContent` in the results that a scenario's `expect` reads.
- For host rows, a page that reports on its host in a shape that a reader in
  `record/` knows, such as bb's `diagnose` or mm-mcp's `check_views`.
- A backend that gives the same answers in every run. It runs as a service
  in the consumer's `compose.yaml`, or on the host, which the server's
  service reaches with `extra_hosts: ["host.docker.internal:host-gateway"]`.

## Running

A run is a Docker Compose project with one client in it (`compose.yaml`).
The project holds the client's container and the server's container, on one
network. The consumer keeps a folder, which is the project's directory:

| File | What it holds |
|---|---|
| `clienttests.json` | the server's name and the scenarios |
| `mcp.json` | the server, as one entry under `mcpServers` or `servers` |
| `expected/` | the expected results, one file for each client surface |
| `compose.yaml` | the consumer's services: the server's image, mounts and environment, and any backend |
| `clienttests.env` | optional: `CLIENTTESTS_HAVE` and `CLIENTTESTS_VAR_NAME=value` |

```
export CLIENTTESTS_IMAGE=<the harness image>
docker compose --project-directory <folder> -p clienttests-vscode \
  -f compose.yaml -f <folder>/compose.yaml up --exit-code-from vscode vscode
```

The client's exit code is the verdict. It fails when the run differs from
`expected/`, when a surface in `expected/` was not recorded, when no
scenario ran, or when the driver failed. The logs, screenshots,
`records.json` and `matrix.md` are in `<folder>/out/<client>`. A client's
container sees only `clienttests.json` and `expected/`, while the server's
container sees the whole folder. So anything that only the server needs, such
as a backend's credentials, belongs in the folder or in the server's
environment.

When a difference is meant, accept it with the image, which writes the run's
results over the expected files:

```
docker run --rm -v "<folder>:/consumer" -w /consumer --entrypoint clienttests \
  "$CLIENTTESTS_IMAGE" verify -accept -expected expected out/vscode
```

`CLIENTTESTS_HAVE` lists what the run provides that scenarios may `need`. A
scenario that needs more is recorded as untested. `CLIENTTESTS_VAR_NAME=value`
fills `${NAME}` in the scenarios, for example with an id that the seeding
made.

Every client runs in one image (`image/Dockerfile`). The image holds the
harness, the drivers and what the clients need of the system, but no client.
The container downloads its client from the vendor at the version that
`.github/tool-versions.env` pins, checks it against the checksums pinned with
that version, and keeps it in the project's volume, so a later run starts
without downloading. The server's container runs `clienttests host`, mounted
from the image (this needs Docker Engine 28 or later), which starts the
`mcp.json` entry's command for each connection. Claude Desktop runs with
`seccomp=unconfined` and `apparmor=unconfined`. Claude Desktop and Codex
need internet access, because their view frames are served from the vendors'
domains.

Each driver finds the buttons and fields in its client's own window by role
and accessible name, from the client's layout file for that release
(`clients/<client>/layout-<version>.json`). When a release moves a target,
the run stops with `layout drift at: <step>` and writes a screenshot and the
accessibility tree to `out/<client>/drift-*`. With `DRIVE=calibrate`, a
driver walks all its steps without stopping and keeps a screenshot and the
tree of each in `out/<client>/calibrate/`, from which the layout file can be
repaired. Claude Code's CLI has no window, so it has no layout file.

The harness's commands, run from this repository's root:

```
go run . verify [-accept] [-json] [-expected DIR] <run folders>
go run . stability <run folder> <run folder>...
go run . matrix -out matrix.md <run folders>
go run . pins check|latest|bump|set
go run . run -config C -client CLIENT -server-binary B [-env E] [-have LIST] [-var NAME=value]
```

`run` builds the image from this source (`clienttests:<hash>`) and runs a
client with a server built for linux/amd64 inside the client's container,
for working on the harness itself.

## The config

A server's repository gives the harness `clienttests.json` (bb's is its
`tests/clients/clienttests.json`): the name clients give the server, the
tool that hands on a page report, and the scenarios. Its `args`, the
server's arguments, are read by `run` alone: a Compose run starts the server
from `mcp.json`. A scenario is one conversation of steps:

```json
{ "name": "pull_request_diff_press", "title": "show, then Diff pressed on the card", "needs": ["bitbucket"],
  "steps": [
    { "say": "SCRIPT_show{\"kind\":\"pull_request\",\"project\":\"VIEW\",\"repo\":\"ledger\",\"id\":1}" },
    { "press": { "button": "Diff", "view_text": "Round amounts to cents" } },
    { "await_view_call": { "tool": "refresh_view", "argument": "kind" } } ],
  "expect_view_text": ["money.py"],
  "expect": [{ "label": "show says it was shown", "path": "shown", "equals": true, "without_views": false }] }
```

A `say` of `SCRIPT <tool> <json>` (or `SCRIPT_<tool>{json}`, for typing that
drops spaces) makes the model call that tool; `SCRIPT_a|b` names alternatives,
the first offered called. A tool's result is answered with `Done.`; a message
that is not a script with text, so a client's side requests (titles,
suggestions) never call a tool. `press` presses a button in a view by its
text; `await_view_call` waits for a call the view makes. `messages` is the
short form of a scenario that only says. `client_tool` marks a scenario whose
last tool is the client's own (Claude's `read_widget_context`).

## Layout

- `scripted/`: the model, on OpenAI Chat Completions, Anthropic Messages and
  OpenAI Responses, following each client's way of offering tools
  (ToolSearch, VS Code's `activate_` groups, Codex's code mode);
- `tap/`: the stdio logger;
- `record/`: records, the matrix, `verify` and `stability`, and the readers of
  bb's and mm-mcp's view reports;
- `clients/<client>/`: each client's driver, its entry point and its layout files;
- `image/Dockerfile`: the one image;
- `compose.yaml`: a run;
- `main.go`, `client.go`, `relay.go`, `container.go`, `verify.go`, `pins.go`,
  `fetch.go`, `run.go`: the command, a client's container, the relay, the
  drivers' helpers, the verdict, the pins, the download of a client, and
  `run`.

## Adding a client

A pin in `.github/tool-versions.env`, a version and its checksums (`pins
set` writes both), and its publisher in `pins.go`: where the version's files
are, with their checksums, and what its package depends on. How its files
unpack, in `unpackers` in `fetch.go`, an entry in `clients` in `run.go`, and
a service in `compose.yaml`. A directory under `clients/`
with an `entrypoint.sh`, which `clienttests client` runs with the client
unpacked in
`$CLIENTTESTS_CLIENT_DIR` and its version in `$CLIENTTESTS_CLIENT_VERSION`. It
starts a driver that starts `clienttests model`, configures the client to
start `clienttests serve` as the MCP server, runs each scenario of
`/opt/clienttests/clienttests.json` in a conversation of its own, waits on
events with `clienttests wait` (the model's answer, a view's call, the server
answering a method, the server's traffic pausing; never a fixed time), finds
what it presses by role and name from a `layout-<version>.json`, with a
calibrate mode, and keeps its account with `clienttests account`. What the
driver needs beyond what the client's package depends on goes in
`image/Dockerfile`.
