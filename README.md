# clienttests

Runs an MCP server's views in real AI clients, each in a Linux container, with
a scripted model in place of inference, and writes what it measured as
records and a compatibility matrix. No account, no subscription, no secret:
every client reaches the scripted model through a setting its vendor
documents.

| Client | How it reaches the scripted model | Driven by | Reads the view |
|---|---|---|---|
| VS Code, the chat view and the Agents Window | a development extension offering a chat model (`vscode.lm`) | Playwright over CDP | yes, its frames |
| Claude Desktop, Chat and Code tab | "Claude Desktop on 3P" gateway mode, `/etc/claude-desktop/managed-settings.json` | xdotool: the app refuses a debugging port | no |
| Codex (ChatGPT desktop app) | a custom model provider with `requires_openai_auth = false` | Playwright and raw CDP | yes, its webview target |

## What a run checks

Three logs, none from the page's DOM, so every client is checked the same way:

- the **scripted model's** (`model.jsonl`): which tools the model was offered,
  what it called, and what it got back;
- the **tap's** (`tap.jsonl`): the server's stdio, so what the client declared,
  each call, each read of a view's page, and the view's own calls, seen from
  the server's side without changing the server;
- the **driver's** account (`driver.json`): which scenario ran when, in which
  surface. Where the driver can read a view, it adds the text it drew
  (`<scenario>-<surface>.view.txt`).

From those, `record` writes per scenario: the model is offered the tool and its
call reaches the server, what the model gets back (text, structuredContent,
both, or the whole result in Codex's code mode), the client reads the view's
page, the view draws (where readable), the view's own calls reach the server,
and what the scenario expects of the result. A tool named as `page_report` (bb's
`diagnose`, mm-mcp's `check_views`) hands on the view's own report of its host:
the capabilities it declares, display modes, calls, reads, `_meta` size and
policy, which become rows too.

What it does not check: what a real model chooses, the signed-in modes of
Claude Desktop and Codex, Windows and macOS, how a view looks, or presses only
a person makes. A pinned client still downloads parts of itself and reads
vendor flags at run time, so the record names the version it ran.

## Running

bb: `task test:clients` (all three and the matrix) or
`task test:client CLIENT=vscode`, with `task stack:up` first;
`scripts/clienttests.sh` seeds the pull request the `show` scenarios open.
Results go to `.tmp/clienttests/<client>/out`, the matrix to
`.tmp/clienttests/matrix.md`.

The command itself:

```
go run ./tools/clienttests run -config C -client vscode|claude-desktop|codex -server-binary B [-env E] [-have bitbucket]
go run ./tools/clienttests matrix -out matrix.md .tmp/clienttests
```

`-server-binary` is the server built for linux/amd64, `-env` a file of its
environment inside the container (`KEY=value` lines), `-have` what the run
provides that scenarios may `need`; scenarios needing more are recorded as
untested. Claude Desktop runs with `seccomp=unconfined`, and Claude Desktop and
Codex need internet access: their view frames are served from the vendors'
domains.

## The config

A server's repository gives the harness `clienttests.json` (bb's is
`tests/clients/clienttests.json`): the name clients give the server, the
arguments that start it, the tool that hands on a page report, and the
scenarios. Each scenario is one conversation of scripted messages:

```json
{ "name": "pull_request", "title": "show: a pull request's card", "needs": ["bitbucket"],
  "messages": ["SCRIPT_show{\"kind\":\"pull_request\",\"project\":\"VIEW\",\"repo\":\"ledger\",\"id\":1}"],
  "expect": [{ "label": "show says it was shown", "path": "shown", "equals": true }] }
```

A message `SCRIPT <tool> <json>` (or `SCRIPT_<tool>{json}`, for typing that
drops spaces) makes the model call that tool; a tool's result is answered with
`Done.`; anything else with text, so a client's side requests (titles,
suggestions) never call a tool. `await_view_call` makes the driver wait for a
view's own call before the next message.

## Layout

- `scripted/`: the model, on OpenAI Chat Completions, Anthropic Messages and
  OpenAI Responses, following each client's way of offering tools
  (ToolSearch, VS Code's `activate_` groups, Codex's code mode);
- `tap/`: the stdio logger;
- `record/`: records and the matrix;
- `clients/<client>/`: each client's image and driver;
- `main.go`, `run.go`, `container.go`: the command, the host side and the
  container side.

It imports nothing of bb, so it can move to a repository of its own and serve
mm-mcp as well; mm-mcp's `check_views` hands on its report in its own shape,
for which `record/host.go` would need a reader.

## Adding a client

A directory under `clients/` with a Dockerfile and a driver that starts
`clienttests model`, configures the client to start `clienttests serve` as the
MCP server, runs each scenario of `/opt/clienttests/clienttests.json` in a
conversation of its own, waits with `clienttests wait`, and keeps its account
with `clienttests account`; and an entry in `clients` in `run.go`.
