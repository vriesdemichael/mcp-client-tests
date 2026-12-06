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
`tests/clients/expected/<client>-<surface>.json` and fails on any difference: a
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

- an MCP server on stdio, one linux/amd64 file that runs without a runtime
  installed, configured by environment variables (a credential is a token);
- views as MCP Apps: `_meta.ui.resourceUri` on the tool, the page a `ui://`
  resource;
- a name that clients keep as written in their tool prefixes, such as `bb`;
- `structuredContent` in the results a scenario's `expect` reads;
- for host rows, a page that reports on its host in a shape a reader in
  `record/` knows (bb's `diagnose`, mm-mcp's `check_views`);
- a backend the consumer starts and seeds on the host, giving the same
  answers every run.

## Running

A server's repository starts and seeds its backend, builds its server, and
calls `run` once per client, then `verify`. Its consumers so far:
[bb](https://github.com/vriesdemichael/bitbucket-data-center-cli) (its
`scripts/clienttests.sh` seeds a Bitbucket and runs every client) and
[mm-mcp](https://github.com/vriesdemichael/mm-mcp).

The command, run from this repository's root:

```
go run . run -config C -client vscode|claude-desktop|codex|claude-code -server-binary B [-env E] [-have bitbucket] [-var NAME=value]
go run . matrix -out matrix.md <run folders>
go run . verify [-accept] [-json] [-expected DIR] <run folders>
go run . stability <run folder> <run folder>...
go run . pins check|latest|bump|set
```

`-server-binary` is the server built for linux/amd64, `-env` a file of its
environment inside the container (`KEY=value` lines), `-have` what the run
provides that scenarios may `need` (a scenario needing more is untested), and
`-var` fills `${NAME}` in the scenarios, such as an id the seeding made.

Every client runs in one image (`image/Dockerfile`): the harness, the drivers
and what the clients need of the system, and no client. `run` builds it from
this source when the hash of what it is built from has no image yet
(`clienttests:<hash>`), or runs `-image`. The container downloads its client
from the vendor at the version `.github/tool-versions.env` pins (`-pins`),
checks it against the publisher's checksum, and keeps it in the Docker volume
`clienttests-cache` (`-cache`), so a later run of that version starts without
downloading. Claude Desktop runs with `seccomp=unconfined`; Claude Desktop and
Codex need internet access, their view frames being served from the vendors'
domains. `DRIVE=calibrate` makes the Claude Desktop driver walk its steps
without failing and keep a screenshot and the accessibility tree of each in
`out/calibrate/`, from which an agent repairs its layout file
(`clients/claude-desktop/layout-<version>.json`) when a release moves things.

## The config

A server's repository gives the harness `clienttests.json` (bb's is its
`tests/clients/clienttests.json`): the name clients give the server, the
arguments that start it, the tool that hands on a page report, and the
scenarios. A scenario is one conversation of steps:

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
- `clients/<client>/`: each client's driver and its entry point;
- `image/Dockerfile`: the one image;
- `main.go`, `run.go`, `container.go`, `verify.go`, `pins.go`, `fetch.go`:
  the command, the host side, the container side, the verdict, the pins and
  the download of a client.

## Adding a client

A pin in `.github/tool-versions.env`, and its publisher in `pins.go`: where
the version's files are, with their checksums, and what its package depends
on. How its files unpack, in `unpackers` in `fetch.go`, and an entry in
`clients` in `run.go`. A directory under `clients/` with an `entrypoint.sh`,
which `clienttests fetch -drive` runs with the client unpacked in
`$CLIENTTESTS_CLIENT_DIR` and its version in `$CLIENTTESTS_CLIENT_VERSION`. It
starts a driver that starts `clienttests model`, configures the client to
start `clienttests serve` as the MCP server, runs each scenario of
`/opt/clienttests/clienttests.json` in a conversation of its own, waits on
events with `clienttests wait` (the model's answer, a view's call, the server
answering a method, the server's traffic pausing; never a fixed time), and
keeps its account with `clienttests account`. What the driver needs beyond
what the client's package depends on goes in `image/Dockerfile`.
