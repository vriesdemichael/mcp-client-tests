# What the harness assumes

Every assumption the harness makes, with its status ([ADR-010](adr/010-every-assumption-is-written-down.md)):

- **limit**: accepted, whether the harness chose it or a client or the machine imposes it; the harness does not work around it.
- **to lift**: a limit with a known way out, not taken yet.
- **unknown**: not measured or not checked.

## The server

| Assumption | Status |
|---|---|
| One server per run, given as one `mcp.json` entry: a command for stdio, or a URL for HTTP. | limit |
| The `mcp.json` names exactly one server, under `mcpServers` or `servers`. `${NAME}` and `${env:NAME}` in its arguments and environment come from the server container's environment, and one that is not set is an error. | limit |
| A server is reached on stdio only: an entry with a URL is refused until the harness's HTTP proxy exists. | to lift |
| A stdio server runs in a Linux container the consumer chooses, on linux/amd64, the platform of the relay mounted into it; its native modules are built there, not on a Windows or macOS host. | limit |
| A stdio server gets one process per connection, and processes share nothing a scenario relies on. | limit |
| The relay listens on port 7000 of the server's container without authentication: anything on the project's network can start the server. | limit |
| The server's container sees the whole consumer folder; a client's container sees `clienttests.json` and `expected/` alone. | limit |
| An HTTP server is one instance for the whole run. The record pairs requests with answers per server process, so HTTP needs pairing per session. | to lift |
| The server is configured by its environment; a credential is a token there. No interactive sign-in or OAuth flow runs. | limit |
| The backend runs as services in the same Compose project, or on the host, seeded so that it answers the same way every run. | limit |

## Views and tools

| Assumption | Status |
|---|---|
| Views are MCP Apps: a tool names its page in `_meta.ui.resourceUri`, and the page is a `ui://` resource. MCP-UI resources and ChatGPT's `openai/outputTemplate` are not recognised. A client that reads no `ui://` page counts as drawing no views. | limit |
| The server's name survives each client's tool prefix (`mcp__<server>__`, `<server>-` and the like). Plain lowercase names such as `bb` and `mattermost` do; a name a client rewrites, with dots, spaces or capitals, is not found. | limit |
| The tools a scenario scripts the model to call are visible to the model. Any other call during the scenario counts as the view's, so a view that calls the same tool the model called is not counted as the view's. | limit |
| A scenario's `expect` checks read the result's `structuredContent`, so a server that answers in text alone gets no `expect` checks. The other checks, such as what the model is offered and what a view draws and calls, still run. | limit |
| Host rows, the matrix's rows about what a client offers a view, come from a view that reports on its host and are read by the report's shape. Two shapes are known: bb's `diagnose` and mm-mcp's `check_views`. One documented shape would serve any server. | to lift |
| A button or link that a scenario presses in a view has an accessible name. Codex's driver takes the name from `aria-labelledby`, `aria-label` or the text, and does not run the browser's full name computation. | limit |
| After a view's awaited call, the next step waits until the server's traffic has paused for a second. A view that keeps calling until the step's deadline fails the step. | limit |
| Claude Desktop's driver presses a button only once it has a press action, or is on screen with a size, in the latest view that has it so. | limit |
| Claude Desktop's driver waits for a scenario's views to draw only when the app read a page from the server (`resources/read`) during that scenario. The scripted model reads no resource, so any read is a view's. | limit |

## The clients

| Assumption | Status |
|---|---|
| Clients run in account-free modes, which can differ from the signed-in ones: Claude Desktop's gateway mode declares no MCP Apps extension, where its signed-in Code tab does. | limit |
| Web clients (claude.ai, ChatGPT) are out of reach. | limit |
| Clients are their Linux amd64 builds. | limit |
| Whether the clients run on Apple Silicon, where Docker emulates amd64. | unknown |
| The vendors keep the pinned versions downloadable; a preview build may be withdrawn. | unknown |
| A run checks a pinned client against the checksums pinned with it; a version that is not the pin, as the drift check tries, against the checksum its publisher gives. | limit |
| A `.deb` whose index no longer lists its version is fetched from where Debian's pool layout puts it. Whether OpenAI keeps past releases there is not known: its index lists only the newest. | unknown |
| A cached client folder, once checked, is trusted by later runs and not hashed again. | limit |
| The image installs each pinned client's Debian `Depends`, not its `Recommends`, apart from git. VS Code's come from Microsoft's `.deb` of the same release, a separate build from the archive that runs. An index that no longer lists the pin gives the newest version's. | limit |
| A client's package scripts do not run (`dpkg-deb -x`): no AppArmor profile, apt source or desktop integration; `chrome-sandbox` keeps the setuid bit the `.deb` ships. | limit |
| Claude Code's two npm packages are laid out as `npm install -g` lays them, by the harness and without their install scripts: the binary from the Linux package takes the place of the package's `bin/claude.exe`, as its install script does. | limit |
| Each client keeps the desktop services and fonts its own image had: Codex no keyring; VS Code Playwright's fonts and no session bus; Claude Desktop a keyring and portal, with DejaVu. | limit |
| VS Code runs with screen reader optimized mode on (`editor.accessibilitySupport`), without which its chat input has no name; what that mode changes in VS Code is measured with it. | limit |
| VS Code's Agents Window is measured with its side panel closed: whether it opens at start depends on timing, and open it takes a view's room. | limit |
| VS Code loses an Enter pressed while it lays out its window: when the message does not show in the conversation within 5 s, the driver presses Enter again, three times at most. | limit |
| Codex starts server processes without the MCP Apps extension for work of its own; views count as declared when any process of the surface was told of them. | limit |
| The vendors' terms allow automated use in a consumer's CI. | unknown |
| A view's frame in Claude Desktop and Codex is served from the vendor's domain, so a run needs the internet. | limit |
| Codex and Claude Desktop download parts of themselves at run time, which their pins do not fix: Codex's runtime bundle as "latest", and Claude Desktop's Claude Code engine. The run records what it got in `runtime.json`. | limit |
| Each client keeps the route the harness drives it by: the accessibility tree, a debugging port, a model of your own. The drift check finds out when one does not. | limit |

## The machine

| Assumption | Status |
|---|---|
| Docker Engine 28 or later with Linux containers, and Compose: the server's container mounts the relay from the harness image. | limit |
| Claude Desktop needs `seccomp=unconfined` and `apparmor=unconfined`. Whether rootless Docker and Kubernetes-based runners allow them is not known. | unknown |
| At this release's pins the image is about 1.9 GB, and each client's first download 190 to 470 MiB and 15 to 45 s. | limit |
| The client cache is a volume of the Compose project: each project name downloads its client once, and parallel projects share no cache. | limit |
| Base images and Ubuntu packages are not pinned by digest, and a local tag hashes only the repository's files, so a later local build can differ. | to lift |
| A run's folder is emptied when the client's container starts, and its files are written as root. Claude Desktop's and Claude Code's drivers run as a user of their own and make the folder writable by everyone. On Linux the host's folder is owned by root, and for those two clients anyone can write to it. | to lift |
| A few waits on a client's interface are fixed, before a step: Codex's start, its first-run questions and a new chat. | to lift |
