# What the harness assumes

Every assumption the harness makes, with its status ([ADR-010](adr/010-every-assumption-is-written-down.md)):

- **limit**: accepted, whether the harness chose it or a client or the machine imposes it; the harness does not work around it.
- **to lift**: a limit with a known way out, not taken yet.
- **unknown**: not measured or not checked.

## The server

| Assumption | Status |
|---|---|
| One server per run, given as one `mcp.json` entry: a command for stdio, or a URL for HTTP. | limit |
| A stdio server runs in a Linux container the consumer chooses; its native modules are built there, not on a Windows or macOS host. | limit |
| A stdio server gets one process per connection, and processes share nothing a scenario relies on. | limit |
| An HTTP server is one instance for the whole run. The record pairs requests with answers per server process, so HTTP needs pairing per session. | to lift |
| The server is configured by its environment; a credential is a token there. No interactive sign-in or OAuth flow runs. | limit |
| The backend runs as services in the same Compose project, seeded so that it answers the same way every run. | limit |

## Views and tools

| Assumption | Status |
|---|---|
| Views are MCP Apps: a tool names its page in `_meta.ui.resourceUri`, and the page is a `ui://` resource. MCP-UI resources and ChatGPT's `openai/outputTemplate` are not recognised. A client that reads no `ui://` page counts as drawing no views. | limit |
| The server's name survives each client's tool prefix (`mcp__<server>__`, `<server>-` and the like). Plain lowercase names such as `bb` and `mattermost` do; a name a client rewrites, with dots, spaces or capitals, is not found. | limit |
| The tools a scenario scripts the model to call are visible to the model. Any other call during the scenario counts as the view's, so a view that calls the same tool the model called is not counted as the view's. | limit |
| A scenario's `expect` checks read the result's `structuredContent`, so a server that answers in text alone gets no `expect` checks. The other checks, such as what the model is offered and what a view draws and calls, still run. | limit |
| Host rows, the matrix's rows about what a client offers a view, come from a view that reports on its host and are read by the report's shape. Two shapes are known: bb's `diagnose` and mm-mcp's `check_views`. One documented shape would serve any server. | to lift |
| Claude Desktop's driver finds a button a scenario presses by its accessible name; VS Code's and Codex's drivers find it by its visible text, so a button named only by `aria-label` is not found there. | to lift |

## The clients

| Assumption | Status |
|---|---|
| Clients run in account-free modes, which can differ from the signed-in ones: Claude Desktop's gateway mode declares no MCP Apps extension, where its signed-in Code tab does. | limit |
| Web clients (claude.ai, ChatGPT) are out of reach. | limit |
| Clients are their Linux amd64 builds. | limit |
| Whether the clients run on Apple Silicon, where Docker emulates amd64. | unknown |
| The vendors keep the pinned versions downloadable; a preview build may be withdrawn. | unknown |
| The vendors' terms allow automated use in a consumer's CI. | unknown |
| A view's frame in Claude Desktop and Codex is served from the vendor's domain, so a run needs the internet. | limit |
| Codex and Claude Desktop download parts of themselves at run time, which their pins do not fix: Codex's runtime bundle as "latest", and Claude Desktop's Claude Code engine. The run records what it got in `runtime.json`. | limit |
| Each client keeps the route the harness drives it by: the accessibility tree, a debugging port, a model of your own. The drift check finds out when one does not. | limit |

## The machine

| Assumption | Status |
|---|---|
| Docker with Linux containers and Compose. | limit |
| Claude Desktop needs `seccomp=unconfined` and `apparmor=unconfined`. Whether rootless Docker and Kubernetes-based runners allow them is not known. | unknown |
| Disk and time for the image, and for each client's first download into the cache volume. | unknown |
| A few waits on a client's interface are fixed, before a step: Codex's start, its first-run questions and a new chat. | to lift |
| Claude Desktop's driver records a scenario as drawing no view when none appeared within 5 s of the answer. This fixed wait sits between a view and what is recorded of it, which ADR-006 rules out. | to lift |
