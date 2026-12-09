# What the harness assumes

Every assumption the harness makes, with its status ([ADR-010](adr/010-every-assumption-is-written-down.md)):

- **limit**: accepted, whether the harness chose it or a client or the machine imposes it; the harness does not work around it.
- **to lift**: a limit with a known way out, not taken yet.
- **unknown**: not measured or not checked.

## The server

| Assumption | Status |
|---|---|
| One server per run, given as one `mcp.json` entry: a command for stdio, or a URL for HTTP. | limit |
| The `mcp.json` names exactly one server, under `mcpServers` or `servers`. `${NAME}` and `${env:NAME}` in its arguments and environment, or in its URL and headers, are filled from the server container's environment, and a variable that is not set is an error. | limit |
| An HTTP server serves Streamable HTTP. An entry of type `sse`, the HTTP+SSE transport that the specification replaced in its 2025-03-26 revision, is refused, because a server with views is written against a later specification. | limit |
| A stdio server runs in a Linux container that the consumer chooses, on linux/amd64, because the relay mounted into that container is built for linux/amd64. The server's native modules are built there, not on a Windows or macOS host. | limit |
| A stdio server gets one process per connection, and processes share nothing a scenario relies on. | limit |
| The relay listens on port 7000 of the server's container without authentication, so anything on the project's network can start a stdio server, or reach an HTTP server with the headers that the entry gives. | limit |
| The server's container sees the whole consumer folder. A client's container sees only `clienttests.json` and `expected/`. | limit |
| An HTTP server is one instance for the whole run, and its MCP sessions share whatever the server keeps between them. The record pairs requests with answers per session (the `Mcp-Session-Id` header). | limit |
| An HTTP server that gives no session ids tells its clients apart by nothing, so the record counts all its traffic as one connection: an answer is paired within the HTTP request that carried it, and a surface reads everything the client sent that server up to the surface's end. | limit |
| An HTTP server is reached by the proxy in the server's container, not by the client: the client is given a loopback `http` URL, the proxy in its own container, and never the server's own URL or headers. A client that treats a remote `https` server differently from a loopback one is measured with the loopback one. | limit |
| The proxies reach the server directly, without an HTTP proxy from the environment (`HTTP_PROXY`). An `https` URL needs CA certificates in the server service's image, which the harness image has. | limit |
| The proxy waits up to 60 s for an HTTP server to listen, and then answers 502. A server that takes longer to start fails the run. | limit |
| The client's container asks the relay which transport it serves (`GET /.clienttests/transport`), so the relay in the server's container comes from the same release as the client's image. | limit |
| The server is configured by its environment; a credential is a token there. No interactive sign-in or OAuth flow runs. | limit |
| The backend runs as services in the same Compose project or on the host, and is seeded so that it answers the same way in every run. | limit |

## Views and tools

| Assumption | Status |
|---|---|
| Views are MCP Apps: a tool names its page in `_meta.ui.resourceUri`, and the page is a `ui://` resource. MCP-UI resources and ChatGPT's `openai/outputTemplate` are not recognised. A client that reads no `ui://` page counts as drawing no views. | limit |
| The server's name survives each client's tool prefix (`mcp__<server>__`, `<server>-` and the like). Plain lowercase names such as `bb` and `mattermost` do; a name a client rewrites, with dots, spaces or capitals, would not be found, so the harness refuses it when it reads `clienttests.json`. | limit |
| The tools a scenario scripts the model to call are visible to the model. Any other call during the scenario counts as the view's, so a view that calls the same tool the model called is not counted as the view's. | limit |
| A scenario's `expect` checks read the result's `structuredContent`, so a server that answers in text alone gets no `expect` checks. The other checks, such as what the model is offered and what a view draws and calls, still run. | limit |
| Host rows, the matrix's rows about what a client offers a view, come from a view that reports on its host and are read by the report's shape. The host-report shape is documented, any server's view can make it, and the harness's probe makes it. The shapes of bb's `diagnose` and mm-mcp's `check_views` are read too, until those servers make the documented one. | limit |
| The probe's listed address is the proxy in the client's container, `http://127.0.0.1:18090`, which passes every path on to the server. A fetch or picture there that fails without a policy violation is `untested`, because something other than the page's policy stopped it, such as a browser's rules for a public page that reaches a loopback address. | limit |
| The probe presses its two links only where `probe/compose.yaml` gives the client the need `unattended-links`: Codex and Claude Code. VS Code and Claude Desktop ask the person before they open a view's link, in a dialog that no press in a view can answer and that stays over the app. | limit |
| A client surface's host rows come from the last scenario whose report the record read, and a scenario that presses anything has an `untested` row for each press a host answers alone that it did not make. | limit |
| The probe tries a `_meta` of at most 4 MiB, because Codex ends the server's connection for the whole conversation on a call that carries 16 MiB. A host that carries more shows as 4096 KiB. | limit |
| The probe's showcase shows a picture as not drawn when it has not loaded in 4 s, and says the client handed over no arguments or result when they have not come in 4 s. A host that is slower than that shows as one that does not do it. Its picture is taken after its last call, which it makes once those are settled. | limit |
| Host rows that only a person can decide, what a person sees and whether a plain link or `window.open` opened a page, are not measured by the probe, whose runs have no person. | limit |
| A client may give the model a view's visible text along with a message that the view sends. A view that checks what the model was told another way keeps that out of its text, so the client check never shows the word it tells the model with `ui/update-model-context`, and compares the word the person types with it. Which clients do this, and whether one gives the model more of a view than its visible text, is not measured. | limit |
| A hosted probe's request log holds the address a request came from, the client's `User-Agent`, and what a client says of itself in `initialize`. It holds a tag of a session and never its id, no header but the few it names, the names of a query's parameters and not their values, and no argument, result or resource. `-log-bodies` lifts that for a maintainer's own server. | limit |
| The request log keeps two texts of the SDK's out because the SDK repeats in them what a client sent: the text of a JSON-RPC error of `tools/call`, of which it holds the code, and what follows `malformed payload` in the refusal of a body that is not JSON-RPC. Another text of the SDK's that repeats a client's words would reach the log as a `reason` or an `error_message`. | limit |
| The request log says the client ended an event stream when the request's context was cancelled as the request ended, which a server that shuts down does too. | limit |
| The SDK writes one comment when a `GET /mcp` stream opens and nothing while the server has nothing to send, so a client or a proxy with a read timeout ends an idle stream, and a client that reopens it does so at that interval. The SDK keeps only a POST's stream alive. | limit |
| A button or link that a scenario presses in a view has an accessible name. Codex's driver takes the name from `aria-labelledby`, `aria-label` or the text, and does not run the browser's full name computation. | limit |
| Codex's driver takes a button to have stopped moving when it finds it at the same place and size three times in a row, two tenths of a second apart. A frame that Codex resizes only after a longer rest than that can still move under the click. | limit |
| After a view's awaited call, the next step waits until the server's traffic has paused for a second. A view that keeps calling until the step's deadline fails the step. | limit |
| Claude Desktop's driver presses a button only once the button can be pressed: it has a press action, or it is on screen and has a size. The driver presses it in the latest view where it can be pressed. | limit |
| Claude Desktop's driver waits for a scenario's views to draw only when the app read a page from the server (`resources/read`) during that scenario. The scripted model reads no resource, so any read is a view's. The driver waits until each view shows some text, not for the scenario's `expect_view_text`, so a view that first draws a placeholder can be read before its final text. | limit |
| When a client does not offer the tool a script names, such as Claude's `read_widget_context` in VS Code, the scripted model answers that no tool offered is the script's, and that answer ends its turn as `Done` does. The scenario goes on, and the record says the tool was not offered. | limit |
| A client's own tool, such as Claude's `read_widget_context`, counts as offered only when a request to the model names it. Codex offers every tool through code mode, which names none, so a client's own tool is not here in Codex. | limit |

## The clients

| Assumption | Status |
|---|---|
| Clients run in account-free modes, which can differ from the signed-in ones: Claude Desktop's gateway mode declares no MCP Apps extension, where its signed-in Code tab does. | limit |
| Web clients (claude.ai, ChatGPT) are out of reach. | limit |
| Clients are their Linux amd64 builds. | limit |
| Whether the clients run on Apple Silicon, where Docker emulates amd64. | unknown |
| The vendors keep the pinned versions downloadable; a preview build may be withdrawn. A release checks this when it is made, because its image downloads every pinned client before the release is published. Nothing checks it again for a release that is already published. | unknown |
| A run checks a pinned client against the checksums pinned with that version. A version that is not the pin, as `fetch -version` fetches, is checked against the checksum its publisher gives. The drift check pins the release it tries, with the checksums its publisher gave when `pins bump` read them, so its run checks against those. | limit |
| When a publisher's index no longer lists a `.deb`'s version, the run fetches the `.deb` from the path that Debian's pool layout gives. Whether OpenAI keeps past releases there is not known, because its index lists only the newest release. | unknown |
| Once a cached client folder has been checked, later runs trust it and do not hash it again. | limit |
| The image installs each pinned client's Debian `Depends`, but not its `Recommends`, except git. VS Code's dependencies come from Microsoft's `.deb` of the same release, which is a separate build from the archive that runs. When an index no longer lists the pinned version, the image takes the dependencies of the newest version. | limit |
| A client's package scripts do not run, because the `.deb` is unpacked with `dpkg-deb -x`. So there is no AppArmor profile, apt source or desktop integration, and `chrome-sandbox` keeps the setuid bit that the `.deb` ships with. | limit |
| The harness lays out Claude Code's two npm packages as `npm install -g` would, without running their install scripts. Like the install script, it puts the binary from the Linux package in place of the package's `bin/claude.exe`. | limit |
| Each client runs with the desktop services and fonts it is tested with: Codex without a keyring; VS Code with Playwright's fonts and no session bus; Claude Desktop with a keyring, a portal and the DejaVu fonts. | limit |
| VS Code runs with screen reader optimized mode turned on (`editor.accessibilitySupport`), because without it the chat input has no accessible name. Everything measured in VS Code is measured in that mode. | limit |
| VS Code, Codex and Claude Desktop run with two device pixels to a CSS pixel (`--force-device-scale-factor=2`), on a virtual screen twice the size, so that the images of the views are sharp. The window keeps its size in CSS pixels, so every size that a view measures stays the same. A view does see `window.devicePixelRatio` 2 and a screen of high density, so a view that draws differently on such a screen is measured as it draws there. | limit |
| Codex hands an `http` link to the system's own browser, which the container does not have, so no picture shows what such a link opens. An `https` link opens in Codex's own browser beside the conversation and is in the picture. | limit |
| A press's picture (`<scenario>-<surface>.picture-<name>.png`) is taken once the window has not changed for more than a second, and at most 15 s after the press. An effect that comes later, or that changes the window slowly, can be missing from it. An effect outside the client's windows, such as a page in another program, is not in it. | limit |
| The image of a view (`<scenario>-<surface>.view.png`) shows a scenario's last view only. For the image, the window is made taller, as far as 8000 CSS pixels in VS Code and Codex and the 2400 CSS pixels of Claude Desktop's screen, and put back before the next scenario. A view that still does not fit is cut, and the driver says so. | limit |
| VS Code's maximum height for a view's frame follows the window's height, so the frame in an image taken in a grown window can be taller than during the scenario. | limit |
| Whether a view scrolls inside its frame is seen only in VS Code. In Codex and Claude Desktop an image can show the top of a view that scrolls inside its frame, and the driver does not say so. | to lift |
| Claude Desktop's screen is 1400x2400 CSS pixels, so its window can grow for the image of a view. The app opens its window at 1200x800 on it, as on a screen of 1400x900. | limit |
| Claude Desktop's accessibility tree gives the elements of the app's page in screen pixels, and the window around the page in CSS pixels. Its driver works out how many screen pixels a pixel of the page is by comparing the page's width with the window's width on the X screen, and cuts the image of a view in screen pixels. | limit |
| Claude Desktop's main process crashes when the Code tab starts a session after the driver scrolled an element into view through the accessibility tree (`scroll_to`). To bring a view into sight for its image, the driver turns the mouse wheel over the conversation instead, after the scenario has ended. | limit |
| Whether the driver's other reads of Claude Desktop's accessibility tree for a view's image can crash the app. With the wheel in place of `scroll_to`, the app's main process still left once in five local runs, at the same step: the Code tab starting the last scenario's session. The other four runs, and CI, passed. | unknown |
| VS Code's Agents Window is measured with its side panel closed. Whether the panel is open at start depends on timing, and an open panel takes room from a view. | limit |
| VS Code can lose an Enter that is pressed while it lays out its window. When the message does not show in the conversation within 5 s, the driver presses Enter again, at most three times. | limit |
| VS Code's chat view unloads a view that has scrolled out of sight, and its text can then not be read. A scenario's later messages and answers are kept short, so the view stays in sight: the scripted model's answers are one line. | limit |
| Codex starts some server processes for its own work without the MCP Apps extension. Views count as declared when any server process of the surface was told about them. | limit |
| The vendors' terms allow automated use in a consumer's CI. | unknown |
| A view's frame in Claude Desktop and Codex is served from the vendor's domain, so a run needs the internet. | limit |
| Codex and Claude Desktop download parts of themselves at run time, which their pins do not fix: Codex's runtime bundle as "latest", and Claude Desktop's Claude Code engine. The run records what it got in `runtime.json`. | limit |
| Each client keeps the route the harness drives it by: the accessibility tree, a debugging port, a model of your own. The drift check, which tries each client's newest release once a week, finds out when one does not. | limit |
| The drift check judges a client's new release by the harness's own consumer folders, `example/` and `probe/`. A change in the client that their scenarios do not reach does not stop the pin from moving, and shows only in a consumer's own run after it upgrades. | limit |
| The drift check takes a client's newest release as its publisher names it: VS Code's newest stable release, the newest version in Anthropic's and OpenAI's apt indexes, and the `latest` tag of Claude Code on npm. | limit |
| Between two releases of a client, the expected files differ only in the client's version, where it stands as a version of its own: the file's `version`, and a check's value that names it, such as the client's name and version at `initialize`. The drift check moves the version in those places alone, so any other change is reported. A value that names the same version for another reason would be moved too. | limit |
| The drift workflow pushes its branches and opens its pull requests with a GitHub App's token, so CI runs on them. Without the App, it uses its own token (`GITHUB_TOKEN`), with which a pull request starts no workflow, so its checks run only when a person closes and reopens it or pushes to its branch. That token opens a pull request only when the repository allows GitHub Actions to create pull requests; otherwise the workflow pushes the branch and warns with the link to open it. | limit |
| Every client takes an HTTP server in its account-free mode, through a setting of its own: VS Code's `mcp.json`, Claude Desktop's `managedMcpServers` with `transport: "http"` in gateway mode, Codex's `url` under `mcp_servers`, and Claude Code's `--mcp-config`. So no client is bridged to an HTTP server through stdio. | limit |

## The machine

| Assumption | Status |
|---|---|
| Docker Engine 28 or later with Linux containers, and Compose. Engine 28 is needed because the server's container mounts the relay from the harness image. | limit |
| Claude Desktop needs `seccomp=unconfined` and `apparmor=unconfined`. Whether rootless Docker and Kubernetes-based runners allow them is not known. | unknown |
| Claude Desktop's sandbox creates user namespaces, which Ubuntu 23.10 and later refuse to a process without an AppArmor profile that allows them (`kernel.apparmor_restrict_unprivileged_userns=1`), and no profile a container runs under allows them. A run there needs the setting at 0. GitHub-hosted `ubuntu-latest` runners allow the other sandbox settings, and the action sets this one there with `sudo sysctl`. On any other machine the setting is the owner's. | limit |
| With this release's pins the image is about 1.9 GB, and each client's first download is 190 to 470 MiB and takes 15 to 45 s. Unpacked, the four clients take about 3.7 GB. | limit |
| The client cache is a volume of the Compose project, so each project name downloads its client once, and parallel projects share no cache. When `CLIENTTESTS_CACHE` names a folder on the host, that folder takes the volume's place. | limit |
| The GitHub Action keeps the clients in the consumer repository's Actions cache, as one tar file that a container packs and unpacks as root, under a key of the clients and their pinned versions. For all four clients the entry is about 1.4 GB, of the 10 GB that GitHub gives a repository's cache. Only that repository's workflows read it, so no client is published. The cache keeps what the clients wrote into their own folders, such as VS Code's compile cache, so a cached client folder is not byte for byte the one the vendor ships. | limit |
| The GitHub Action runs its clients at the same time, a Compose project each. A GitHub-hosted `ubuntu-latest` runner runs all four at once without a timeout. | limit |
| A GitHub job summary cannot show an image from an artifact, and the harness puts no image on a branch or another host. The GitHub Action therefore puts the screenshots in `report.html` in the run's artifact, and the summary links to it. A reader downloads and unpacks the artifact to see them, and GitHub keeps it for the repository's artifact retention, 90 days unless the repository sets otherwise. | limit |
| At a release tag, the GitHub Action downloads that release's `compose.yaml` from the release's assets. That path has not run, because no release exists yet. | unknown |
| Base images and Ubuntu packages are not pinned by digest, and a local image tag hashes only the repository's files, so a later local build can differ. | to lift |
| A release's image is built once, from scratch, and the released `compose.yaml` names it by its digest, so every run of one release uses the same image. A `CLIENTTESTS_IMAGE` that is set in the run's environment replaces that image. | limit |
| A run pulls the released image from GHCR without signing in, so the package on GHCR is public. | limit |
| A run's folder is emptied when the client's container starts. The container writes it as root, and Claude Desktop's and Claude Code's drivers as a user of their own, who owns the folder for the run. When the run ends, the container gives the folder and what it holds to the user and group that own the `clienttests.json` it was given, and takes away the right of others to write there. On a Linux host that owner is the person who started the run. A container that is killed leaves the folder to the container's users. | limit |
| A client's container sees `out/<client>/` and not `out/`. On a Linux host, Docker makes an `out/` that does not exist as root, and the harness cannot give it away. The GitHub Action and `clienttests run` make the folder first; a person who runs Compose makes it first too. | limit |
| Docker Desktop on Windows shows a mounted folder's files as root's in the container, so the run's folder needs no new owner there. On macOS this is assumed and not tried. | unknown |
| Whether the run's folder ends as the person's own under a Docker daemon that maps the container's users to other users of the host, such as rootless Docker or `userns-remap`, is not known. | unknown |
| A few waits on a client's interface are fixed, before a step: Codex's start, its first-run questions and a new chat. | to lift |

## The compatibility pages

| Assumption | Status |
|---|---|
| The pages show the probe's expected files: the results that a pull request accepted at the pinned versions, not the latest run. | limit |
| A version's results in the history are what the probe of that time measured. A row that the probe added later has no value at the older versions, and a row whose measurement changed later is not measured again at them. | limit |
| The history keeps a version's results when its expected files move to another version through `drift move` or `verify -accept`. A version written into an expected file by hand moves without keeping the old file. | limit |
| The table holds the connection checks, the host rows, and the checks of the probe's first scenario apart from its expectations. The other scenarios' checks are in the expected files only. | limit |
| An expected file names its client's mode as the client's driver gives it. `verify` compares the mode only where the file names one, so an expected file without a mode is not judged by it. | limit |
| A proof page's pictures come from a run that measured what the expected file holds, at one image pixel to a CSS pixel: the probe's card, which is the image of the view in the scenario whose report the host rows come from, the client's window after that scenario's presses that ask for a picture, the window at the end of the scenario `probe`, and the view of `probe_showcase`. They change with the client version, and otherwise only when `images` writes them again, so after a change to the probe's pages at the same client versions, the pictures show the earlier pages until they are written again. A picture that a run did not take keeps the one stored before. | limit |
| Which picture proves a row is a table in the harness (`proofPictures` in `compat_proof.go`) that a person chose. A test checks that it names every row of the probe, and only pictures that the probe keeps, but not that a picture shows what its row measured. A press's picture that was taken before an effect arrived proves less than its caption says. | limit |
| A proof picture's caption is made from what the folder knows of the picture: the button that was pressed with the driver's note, or the scenario that took it. It does not describe what the picture shows. | limit |
| A phone shows a picture of a client's whole window at the width of the page, where its text is too small to read until the reader zooms in. The card and a view keep their own size there, and scroll sideways. | limit |
| The card is the view's own account of its host. A row that the record decides from more than the view's report, such as `host.press.message` from the model's log, can read otherwise on the card than on the pages, which show the record's status and value. | limit |
| The pages write out a value that an expected file holds as JSON names and items, such as what a host declares: `{"image":{},"text":{}}` reads `image, text`, an empty object reads `no options` and an empty list `none` (`compat_value.go`). JSON that goes deeper is shown as it is, and so is every value of a row in which two values that differ would read the same written out. The names stay the protocol's own, such as `connectDomains`. | limit |
| A value has no unit unless the probe or the record reported one. The numbers of `host.container` are CSS pixels, which the pages do not say. The way out is for the probe's view to report them with their unit, which changes the expected files of every client surface. | to lift |
| An expected file keeps no notes, so a proof page shows a check's status and value, but not the note that says why. | limit |
| Each pin move adds the new version's pictures of each of the client's surfaces to the repository and keeps the old ones in the history: five to seven PNG files of 45 to 265 KB, about 0.5 to 1 MB for each client surface, and 1 to 1.3 MB for a client with two surfaces. JPEG at quality 90 would make the press pictures about a fifth smaller and the window pictures about a third, which is not enough to give up sharp text, so the pictures are PNG. | limit |

## The client check's results

| Assumption | Status |
|---|---|
| No field of a report says which app and which surface of it a person ran the client check in. The results read the app's name from `hostInfo` of `ui/initialize`, and the surface from the view's own user agent, the host's `hostContext.platform` and the site of the page around the view, in that order ([the probe's README](../probe/README.md#what-tells-a-client-apart)). | limit |
| The name and version in the MCP connection's `clientInfo`, and the `User-Agent` of the client's HTTP request, may be those of a vendor's service that connects for every surface of its app alike. The results show both and read neither. | limit |
| A view whose user agent names a product beside the browser and its engine is counted as a desktop app, and that product's version as the app's, with or without Electron's name beside it. A browser that names itself there and that the results do not list is counted as a desktop app too. A desktop app built on the system's web view reports the user agent of a plain browser, so its runs are counted with the surface not known unless its host gives a platform. | limit |
| The browser pane of Claude's desktop app gives a user agent that names `Claude` and its version beside Chrome, without Electron. Whether the frame that Claude's desktop app gives an MCP Apps view reports the same, and what each other client's frame reports, is not measured: the first reports with these fields will say. | unknown |
| A view in a browser is counted as the web only where a page with a web address is around its frame (`location.ancestorOrigins`), or the browser is Firefox, which does not give that and which no desktop app is known to embed. | limit |
| Which hosts give `hostContext.platform`, `hostContext.userAgent` and `hostContext.deviceCapabilities`, and what each client puts in them, is not measured: no report that carries them has come in yet. | unknown |
| Whether an app's own version, as its Electron shell gives it, changes what the app lets a view do within one second number is not known. The results count a desktop app's runs by its version to the second number. | unknown |
| A report keeps of an origin the last two parts of its host, because the rest may be made for one person or one conversation. For a host under a public suffix of two parts, such as `co.uk`, that is the suffix alone. | limit |
| A report from before the check carried a revision is counted as an earlier check's, under whatever its user agent and names still tell. Its answer to a step whose meaning changed since is counted apart, not with today's. | limit |
| The results flag a step where the app answered `works` and the person's answer is rated less, or the app answered `not here` and the person saw it happen. A person who pressed the wrong answer shows as a disagreement too: nobody checks the reports. | limit |
