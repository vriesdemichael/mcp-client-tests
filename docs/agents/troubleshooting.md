# Troubleshooting

This page lists the messages that a run prints when something goes wrong, in the order a run meets them: setting up, fetching the client, starting the server, driving the client, and judging the run. Each entry says what the message means and what to do.

Always look at the evidence before you change anything. The run's folder, `out/<client>/`, holds the screenshots, the text each view drew, and the logs ([running.md](running.md#the-runs-folder)). The server's own errors are in the server container's log, which `docker compose ... logs server` shows.

## Setting up

These lines start with `client:` and stop the run before the client starts.

| Message | Meaning | What to do |
|---|---|---|
| `<path> has <n> problems:` and a list, or `<path>: <problem>` | `clienttests.json` has mistakes, such as a misspelt field, a missing name, or a `say` that is not a script. Each line names the scenario and the step, and says what to change. | Change what each line says ([scenarios.md](scenarios.md#checking-the-file)). Run `clienttests check` to find them without starting a client. |
| `scenario <name> holds ${NAME}, which no -var fills` | A variable is used and `CLIENTTESTS_VAR_NAME` is not set. | Set it in `clienttests.env` ([consumer-folder.md](consumer-folder.md#clienttestsenv)), or add a `needs` that skips the scenario when its data is missing. |
| `-var NAME: a value may not hold quotes, backslashes or control characters` | A variable's value would break the JSON it lands in. | Use a value without those characters, such as an id. |
| `CLIENTTESTS_RELAY names no relay: ...` | The client's container was started without the harness's `compose.yaml`. | Run with both Compose files, the harness's first ([running.md](running.md#run-one-client)). |
| `what an earlier run left in /tmp cannot be removed, so start a new container, with docker compose up --force-recreate: ...` | The container ran before, and a file of that run in its `/tmp` could not be removed. The line ends with the file and the reason. A client that starts with the earlier run's profile does not measure what a first run does, so the run stops. | Add `--force-recreate` to the `up` command, or run `down` first ([running.md](running.md#run-one-client)). |

## Fetching the client

| Message | Meaning | What to do |
|---|---|---|
| `<url> does not match its checksum: it hashes to <x>, the checksum is <y>` | The vendor's file is not the one that the harness pinned. The harness refuses it. | Nothing in the consumer causes this. Update the harness, or report it to the harness. |
| `<url> answered 404 Not Found` | The vendor no longer offers the pinned version. | Update the harness to a release that pins a version the vendor still offers. |
| `downloading <url>: ...` | The download failed. | Check the machine's internet access and any proxy. |

## Starting the server

These come from the relay. The messages that start with `host:` appear in the server container's log (`docker compose logs server`). The server's container then stops, and the client's container fails with `client: nothing at the relay's address server.<project>:7000 said which transport it serves within 1m0s`, because it asks the relay which transport it serves before it fetches the client.

The relay answers that question once it has tried the server: it starts a stdio server's command once and sends it `initialize`, and it waits for an HTTP server to listen. A server that did not start stops the run there, before any client is fetched, with one line that starts with `client: the server` and ends with `no scenario ran`. The run's exit code is 1, and the same reason is in the server container's log after `host:`. The server's container keeps running, so after a change to `mcp.json` run `down` before the next `up`.

The last message in the table comes from the relay's client end, which a client starts as its MCP server for a stdio server, so it appears in the client's own log in `out/<client>/`, such as `vscode.log` or `app.log`.

| Message | Meaning | What to do |
|---|---|---|
| `host: <path> names <n> servers [<names>] under mcpServers or servers; the harness tests one` | `mcp.json` names more than one server. | Keep the one under test. |
| `host: <name>: the entry's type is "sse", the HTTP+SSE transport, which the harness's proxy does not pass on; serve Streamable HTTP and give type "http"` | The entry's `type` is `sse`. | Serve Streamable HTTP and give `"type": "http"` ([http-servers.md](http-servers.md#the-older-httpsse-transport)). |
| `host: <name>: the entry gives both a command and a URL` | The entry has both a `command` and a `url`. | Keep the one that is meant: a `command` for a stdio server, a `url` for an HTTP server. |
| `host: <name>: the entry's type is "stdio" but it gives a URL`, `the entry's type is "<type>" but it gives no url`, or `the entry's type "<type>" is not stdio or http` | The entry's `type` does not match what it gives. | Give `"type": "http"` with a `url`, or leave `type` out ([http-servers.md](http-servers.md#giving-the-server)). |
| `host: <name>: url <url> is not an http or https URL` | The entry's `url`, once its variables are filled, has another scheme or no host. | Give the server's MCP endpoint, such as `http://notes:3000/mcp`. |
| `host: <name>: the entry has no command` | The entry in `mcp.json` gives neither a `command` nor a `url`. | Give the server's program ([consumer-folder.md](consumer-folder.md#mcpjson)). |
| `host: <name>: env <NAME>: <VAR> is not set`, `args: <VAR> is not set`, `url: <VAR> is not set` or `headers <header>: <VAR> is not set` | `mcp.json` uses `${VAR}`, and the server's container has no such variable. | Set it in the server's `environment` or `env_file` in your `compose.yaml`. |
| `client: the server <name> (<command>) of mcp.json did not start: its command cannot be started: fork/exec <command>: no such file or directory; no scenario ran` | The command of `mcp.json` is not in the image that the `server` service runs in. Either the path is wrong, or the service runs in the harness's image and not in yours. The relay tried the command before the run, so no client was fetched and `out/<client>/` is empty. | Give the path of the server's program inside the server's image. A `server` with `build:` needs an `image:` with a name of your own beside it ([consumer-folder.md](consumer-folder.md#compose-yaml)). Then run `down` and `up` again, because the server's container reads `mcp.json` when it starts. |
| `client: the server <name> (<command>) of mcp.json did not start: its command exited with <code> before it answered initialize; its error output ends with: <line>; it was started <n> times in 1m0s; no scenario ran` | The server's program started and ended before it answered the relay's `initialize`, each time the relay started it: the relay starts such a server again every half second for 60 s, because what it needs when it starts, such as a backend in another container, may not be up yet. So this line comes a minute into the run. It holds the last thing the server wrote to its error output, when it wrote anything; the server container's log holds the whole error output of the first time it was started. | Read the server's whole error output with `docker compose ... logs server`. A server usually ends this way for an argument it does not know, a variable or a file it lacks, or a backend it cannot reach. A server that needs its backend when it starts can wait for it: give the `server` service a `depends_on` with `condition: service_healthy` on a backend that has a health check. |
| `client: the server <name> (<command>) of mcp.json did not start: its command did not answer initialize within 1m0s; no scenario ran` | The server's program runs and gave no JSON-RPC answer to `initialize` on its output in 60 s. | Check that the command serves MCP over stdio, and not over HTTP or behind a flag. A server that needs longer than 60 s to start cannot be run. |
| `client: the server <name> (<url>) of mcp.json did not start: nothing listened at <host>:<port> within 1m0s: ...; no scenario ran` | Nothing listens at the address of an HTTP server's `url`. | Check that the server's service runs and listens on that port: `docker compose ... ps` and `docker compose ... logs <service>`. The `url` names the service as the server's container reaches it, such as `http://notes:3000/mcp` ([http-servers.md](http-servers.md#giving-the-server)). |
| `client: nothing at the relay's address <address> said which transport it serves within <time>` | The client's container could not reach the server's container. | Look at the server container's log for one of the messages above. Check that the server's container started (`docker compose ... ps`); its image must run on `linux/amd64`. |
| `client: the relay at <address> answered <status> "<text>" when asked its transport: is it clienttests host from the same release?` | Something other than this release's relay answers at port 7000 of the server's container. | Do not change the `server` service's `entrypoint` or `command`. Use the harness's `compose.yaml` of the same release as its image. |
| `the proxy could not reach the MCP server: nothing listened at <host>:<port> within 1m0s` | An HTTP server that listened when the run started no longer listens at the address of the `url` in `mcp.json`. The proxy answers the client's request with this text and the status 502, so it shows where the client reports its server's errors, such as the client's own log. | Check that the server's service runs and listens on that port: `docker compose ... ps` and `docker compose ... logs <service>`. The `url` names the service as the server's container reaches it, such as `http://notes:3000/mcp` ([http-servers.md](http-servers.md#giving-the-server)). |
| `nothing listened at the relay's address <address> within <time>` | A stdio client's relay end could not reach the server's container after the run had started. | Check that the server's container is still running: `docker compose ... ps` and its log. |

When the server answers `initialize` and then fails, the run goes on: the client usually shows a connection error, and `connection.initialize` is `untested` with the note `the client never said who it is`. The server container's log holds the server's error output. The same holds for an HTTP server that listens and answers every request with an error, such as one for a wrong path in its `url`.

## Driving the client

A driver that fails ends the run with `clienttests: the <client> driver ended with <code>; its log and screenshots are in the run's folder`. A driver that stops before it writes `driver.json` ends the run with `client: the driver left no account of what it ran (it ended with <code>): ...`. A step that fails does not stop the run. The scenario gets the status `timeout` or `failed` in `driver.json`, with a note, and its check "Conversation finishes" is `fails` with that note.

| Message | Meaning | What to do |
|---|---|---|
| `layout drift at: <step>` | The client's window changed, so the driver could not find something in it. The driver wrote `drift-*` files with a screenshot and the accessibility tree. | This comes from the client, never from your server. Update the harness, or report it with the `drift-*` files ([clients.md](clients.md#layout-files)). |
| `Claude Desktop ended with status <n> at <time>` | The app's main process ended during the run. Every scenario not yet run fails with this note. A status above 128 is 128 and the number of the signal that ended it: 139 is a segmentation fault, a crash of the app. | This comes from the client, never from your server. Run again, and report it with `app.exit`, `app.out`, `app-main.log` and `app-crash-<id>.dmp` from the run's folder ([clients.md](clients.md#claude-desktop)). |
| `no accessibility client stayed with the app within 120 s` | Claude Desktop's driver could not reach the app's accessibility tree: the app did not start, or did not come to the accessibility bus. No scenario ran. | This comes from the client or the machine, never from your server. Look at `app.out` for why the app did not start, such as a machine that refuses the app's sandbox ([running.md](running.md#what-a-run-needs)). |
| `no window manager for Claude Desktop's windows` | The window manager in the client's container did not start in three tries. Without it the app's question in a window of the system's cannot be closed, so no scenario ran. | This comes from the machine, never from your server. Run again, and report it with `openbox.log` from the run's folder. |
| `the view never called <tool> with <argument> within <time>` | An `await_view_call` step waited, and the view did not make that call. | Look at the scenario's screenshot and `.view.txt`. If the view drew, check that it calls `<tool>` with the argument `<argument>`. If it did not draw, see "View draws" below. |
| `the view called <tool>, but the server's traffic did not pause for <time> within <time>` | The view made the call, but kept calling the server without a pause. | The view calls in a loop. Look at the scenario's lines in `tap.jsonl` to see which calls repeat. |
| `the server's traffic did not pause` | After the scenario, the server's traffic did not stop. | A view or the client keeps calling the server, so look at the scenario's lines in `tap.jsonl` to see which calls repeat. |
| `no answer to <message>` (Claude Desktop, and Claude Code with `in <n> s` after it), or `timed out waiting for the answer to <message>` (VS Code, Codex and Goose) | The model never ended its turn: it never answered the tool's result. | Look at `model.jsonl` to see whether the client asked the model at all, and at `tap.jsonl` to see whether the tool call reached the server and was answered. A server that answers with an error has still answered. A tool that never answers holds the conversation. Check too that the message starts with a script ([scenarios.md](scenarios.md#say)). |
| Every scenario's "Model is offered the tool" is `not here` in Goose alone, with an HTTP server | The server has sessions and answers `server/discover` without the version 2026-07-28. Goose then sends no `initialize`, and the server refuses its `tools/list`; `tap.jsonl` shows the error. | Nothing in the harness: Goose does not use such a server. A server that gives no session ids, or a stdio server, works in Goose ([clients.md](clients.md#goose)). Leave `goose` out of the action's `clients` to run the others. |
| `no button "<button>"`, or `no button "<button>" in a view showing "<view_text>"` | A `press` step found no button or link with that accessible name. | Look at the scenario's screenshot and `.view.txt`. Check the button's visible text, `aria-label` or `aria-labelledby` against `button`, and the view's text against `view_text` ([scenarios.md](scenarios.md#press)). |
| `the button "<button>" did not stay in place for 10 s`, with ` in a view showing "<view_text>"` when the step gives one | In Codex, a `press` step found the button, but its place or size kept changing, so no click could land on it ([clients.md](clients.md#codex)). | Look at the scenario's screenshot. A view that never stops resizing or animating where the button is, such as one that grows on a timer, cannot be pressed: make the view come to rest. |

## Judging the run

| Message | Meaning | What to do |
|---|---|---|
| `clienttests: the run recorded no client surface: no scenario ran` | The driver ran no scenario. Either it failed early, or every scenario was skipped for its `needs`. A skipped scenario is recorded only in the client surfaces where the driver ran another scenario. | Look at the client's output and the driver's log. Check that `CLIENTTESTS_HAVE` provides what at least one scenario needs. |
| `expected an expected file ..., got none` | The client surface has no expected file yet. | Look at the run, then accept it ([running.md](running.md#accepting-a-change)). A first run says this whether it went well or the server failed after it started, so read the matrix first: `connection.initialize` is `works`, and each scenario's "Model's call reaches the server" is `works`. Accept a `fails` only when you know its cause and mean to keep it as a known bug. |
| `expected a record of the surface (...), got none: the driver ran no scenario there` | The driver did not reach a client surface that `expected/` holds. | Look at the screenshots of that surface. A driver that stops early, such as for layout drift, leaves later surfaces unrecorded. |
| `[client version]: expected <a>, got <b>` | The client's version differs from the expected file's. | The harness was updated and moved the client's pin. Read the harness's release note, run every client, and accept the new results with the reason. |
| `<id> [<label>]: expected ..., got ...` | A check measured something else than the expected file holds. | Read the check's meaning in [records.md](records.md), then the evidence. |
| `no expected file for <client surface>: accept a run first` | `stability -mark` found no expected file to mark. | Accept a run with `verify -accept` first ([running.md](running.md#a-value-that-varies-between-runs)). |
| `these changed status from run to run and need a fix, not a mark: ...` | `stability -mark` found checks whose status varied, not only their value. | Fix the cause. A status that varies usually comes from a view or a server that depends on timing. |
| `clienttests: the run's folder is not handed to the owner of clienttests.json, so its files may be root's: ...` | When the run ended, the container could not give `out/<client>/` to the user who owns `clienttests.json`. The line ends with the first file that refused. The verdict is not changed by it. | The files may need `sudo` to remove. Check the file system of the consumer folder and how the Docker daemon maps users ([running.md](running.md#the-runs-folder)). |

## Common check failures

### View draws: `fails (no view's text appeared)`

The client read the view's page, but no text appeared in the view.

1. Open the scenario's screenshot. A blank frame usually means the page threw an error before it drew.
2. Check that the page works without network access to anything but its own resources, because the client's content security policy blocks addresses the page does not declare.
3. Check that the page draws from the tool's result as the host hands it over, and not from something only one client gives.

### View draws: `fails (shows no "<text>")`

The view drew, but not the text that `expect_view_text` names. Read the scenario's `.view.txt` file to see what it drew instead.

### Conversation finishes: `fails: failed` or `fails: timeout`

The scenario did not run to its end. The note names the step that failed, in the driver's words, which the table under [Driving the client](#driving-the-client) explains. The scenario's other checks say how far it came.

When the note ends with `the client read no view's page, so there was no view to press`, the press is not what went wrong: no view was drawn in that client surface at all. Read the rows above it. "Model is offered the tool" and "Model's call reaches the server" say whether the tool was called, and `model.jsonl` holds what the model was given back, such as the client's error for a call it could not make.

The note then ends with `the model was given back:` and the last result that the client handed the model in the scenario, on one line. That is where a client says why a call went wrong, such as Codex's `TypeError: tools.mcp__<server>__<tool> is not a function` for a tool it does not have, or `Transport closed` for a server that ended during the call. Codex's window shows neither.

Only Claude Code's CLI, which draws no views, has `not here: failed` for a scenario that presses a button ([clients.md](clients.md#claude-codes-cli)).

### Model's call reaches the server: `fails (the model never called it)`

The model did not call the tool. Check the scenario's script: the tool's name must be the server's name for it, without a prefix, and the client must offer it. "Model is offered the tool" says whether the client offered it.

### What the model gets back: `fails (the server answered with an error: ...)`

The server answered the call with an error result. The note holds the error's text, and the server container's log may hold more.

### A check that differs only sometimes

Run the client twice and compare the runs with `stability` ([running.md](running.md#a-value-that-varies-between-runs)). A value that varies is compared by status. A status that varies is a bug to fix, usually a view or a server that depends on timing.
