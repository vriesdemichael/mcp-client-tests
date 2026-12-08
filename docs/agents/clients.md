# The clients

Each client runs in the harness's image, on Linux, in a mode that needs no account. A driver starts the client, points it at the scripted model, gives it the relay as its only MCP server, and runs each scenario in a new conversation. The driver decides nothing. It writes its account of what ran when, and the harness makes the records from the logs ([records.md](records.md)).

| Client | Client surfaces | How it reaches the scripted model | How the driver uses it | Reads the views' text |
|---|---|---|---|---|
| VS Code | `chat` (the chat view), `agents` (the Agents Window) | a development extension that offers VS Code a chat model (`vscode.lm`) | Playwright over the Chrome DevTools Protocol | yes, from the views' frames |
| Codex (the ChatGPT desktop app) | `chat` | a custom model provider with `requires_openai_auth = false` | Playwright, and raw DevTools Protocol for the views | yes, from the view's own webview |
| Claude Desktop | `chat` (Chat), `code` (the Code tab) | its gateway mode for third-party providers, set in `/etc/claude-desktop/managed-settings.json` | its accessibility tree (AT-SPI), because the app refuses a debugging port | yes, through the accessibility tree |
| Claude Code's CLI | `cli` | `ANTHROPIC_BASE_URL` and a placeholder key | `claude -p`, then `claude -p --resume` for each later message | no, because a terminal draws no views |

The versions that a run uses are pinned in the harness's `.github/tool-versions.env`. Each record names its client's version, and so does each expected file. Once a week the harness's drift check tries each client's newest release, and a pin moves by pull request only when that release measured what the harness's own expected files hold ([releases.md](releases.md#how-the-pins-move)).

## VS Code

- **How tools reach the model.** VS Code offers a server's tools as `<server>-<tool>`. For a server with many tools, it groups them behind `activate_*` tools. The scripted model then opens the group first, and calls the tool after.
- **Approvals.** VS Code asks before each tool call, and the driver approves each one.
- **Views draw only when the page was read in time.** VS Code draws a view only if it read the view's page while it listed the conversation's tools. So the driver sends an unscripted message first in each conversation, before the scenario's first script.
- **The Agents Window.** It opens a side panel on its own at times, which changes the room a view gets. The driver closes the panel before it measures.
- **Screen reader mode.** VS Code names its chat input only for a screen reader, so the driver runs VS Code with its screen reader support turned on.

## Codex

- **Code mode.** Codex offers the model its tools through code. The model calls one tool, `exec`, with JavaScript that calls `tools.mcp__<server>__<tool>`. So the check "Model is offered the tool" has the value `exec (code mode)`, and "What the model gets back" is often `whole result`, because the code returns the tool's whole result. A client's own tool, such as Claude's `read_widget_context`, is never offered here, because code mode names no tool, so its check "Model is offered the client's tool" is `not here`.
- **Several server processes.** Codex starts more than one server process in a conversation, for example after a view's call. Some of those processes are not told that Codex draws views. The check "Declares MCP Apps views" therefore counts the views as declared when any of the surface's processes was told, and its note says how many were.
- **The view runs in a webview of its own.** The driver reads and presses inside it over the DevTools Protocol.
- **Internet access.** Codex serves the view's frame from OpenAI's domain, so a run needs internet access.

## Claude Desktop

- **Gateway mode.** The app runs in its mode for third-party model providers, which needs no Anthropic account. The driver writes the managed settings that point the app at the scripted model.
- **The accessibility tree.** The app refuses a debugging port, but it hands every element, including the views' content, to the accessibility tree when it starts with `--force-renderer-accessibility`. The driver finds, presses and reads everything there, by role and name.
- **Waiting for views.** When the app read a view's page in a scenario, the driver waits until every view of the scenario shows some text, and then reads them. It does not wait for the texts of `expect_view_text`, so a view that first draws a placeholder, such as "Loading", can be read before its final text appears. When the app drew a page that it had read in an earlier scenario, the driver reads the views at once. It presses a button only once the button can be pressed.
- **A view's message to the chat.** The app puts a message that a view sends into the person's message box, unsent. When the scenario then sends its next message, the driver finds the box holding that text, clears it, and records the text in `composer.jsonl`. The host row `host.press.message` then has the value `draft`.
- **Declaring views.** In gateway mode, the app draws views without declaring the MCP Apps extension when it connects, while its signed-in Code tab does declare it. "Declares MCP Apps views" is therefore `not here` while the views still draw.
- **Sandbox and downloads.** The app starts only inside its own sandbox, so its container runs with `seccomp=unconfined` and `apparmor=unconfined`. It downloads its Claude Code engine at run time, and `runtime.json` names the version it got. Its view frames come from Anthropic's domain, so a run needs internet access.

## Claude Code's CLI

- **One session per scenario.** The driver sends the first message with `claude -p`, and each later message with `claude -p --resume <session id>` in the same session.
- **Tools.** Claude Code may hold MCP tools back behind its ToolSearch tool. The scripted model then searches first, and calls the tool after. Every tool that the scenarios script is allowed in advance, so nothing asks for approval.
- **No views.** A terminal draws no views. The view checks are `not here`. A step that waits for a view's call is skipped, and the account says why. A `press` step stops the rest of the scenario, and "Conversation finishes" is `not here`. Give expectations that differ without views a `without_views` value ([scenarios.md](scenarios.md#expectations)).
- **Structured results.** The model gets the tool's `structuredContent`, so "What the model gets back" is `structuredContent` when the server returns it.

## Layout files

A driver finds the buttons and fields of its client's own window by role and accessible name, from a layout file for the client's release: `clients/<client>/layout-<version>.json` in the harness. Claude Code's CLI has no window, so it has no layout file.

When a client release moves or renames something that the driver looks for, the run stops with `layout drift at: <step>`. The driver writes a screenshot and the accessibility tree of that moment to `out/<client>/drift-*`. Layout drift comes from the client, never from the server under test. The fix is a new layout file in the harness, which comes with the harness release that moves the client's pin.

When a driver has no layout file for its client's version, it uses the layout file with the highest version that it has, and logs `no layout for <version>: trying <file>; run with DRIVE=calibrate to make one`. The drift check renames the layout file to the new version when it moves a pin, so the file a driver uses carries the version it was tried with ([releases.md](releases.md#how-the-pins-move)).

`DRIVE=calibrate` makes a driver walk all its steps without stopping, and keep a screenshot and the accessibility tree of each step in `out/<client>/calibrate/`. The layout file is repaired from those. Set it in the environment of the `docker compose` command.

## What the clients download at run time

A pinned client still fetches some things while it runs, such as vendor flags, and Claude Desktop's Claude Code engine. `runtime.json` names what the client got, where the driver can see it. These downloads are why a run needs internet access, and why a client can change a little between two runs of the same pinned version ([assumptions.md](../assumptions.md)).
