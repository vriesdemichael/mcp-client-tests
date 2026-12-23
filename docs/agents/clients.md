# The clients

This page is about the drivers: how the harness runs each client. What each client lets a view do is on [View compatibility](../compatibility/README.md).

Each client runs in the harness's image, on Linux, in a mode that needs no account. What each vendor's terms say about such a run is in [terms.md](terms.md). A driver starts the client, points it at the scripted model, gives it the relay as its only MCP server, and runs each scenario in a new conversation. The client starts without a profile in every run: the harness gives the driver a new home, `$HOME`, in a `/tmp` that it empties when the run starts, and the driver keeps everything that the client writes there ([running.md](running.md#run-one-client)). The driver decides nothing. It writes its account of what ran when, and the harness makes the records from the logs ([records.md](records.md)).

| Client | Client surfaces | How it reaches the scripted model | How the driver uses it | Reads the views' text |
|---|---|---|---|---|
| VS Code | `chat` (the chat view), `agents` (the Agents Window) | an extension of the harness that offers VS Code a chat model (`vscode.lm`) | Playwright over the Chrome DevTools Protocol | yes, from the views' frames |
| Codex (the ChatGPT desktop app) | `chat` | a custom model provider with `requires_openai_auth = false` | Playwright, and raw DevTools Protocol for the views | yes, from the view's own webview |
| Claude Desktop | `chat` (Chat), `code` (the Code tab) | its gateway mode for third-party providers, set in `/etc/claude-desktop/managed-settings.json` | its accessibility tree (AT-SPI), because the app refuses a debugging port | yes, through the accessibility tree |
| Claude Code's CLI | `cli` (`claude -p`, without a person), `terminal` (its terminal, as a person has it) | `ANTHROPIC_BASE_URL` and a placeholder key | `cli`: `claude -p`, then `claude -p --resume` for each later message. `terminal`: a terminal of tmux's, in the CLI's screen reader mode | no, because a terminal draws no views |
| Goose's desktop app | `chat` | a custom provider with `requires_auth: false`, made the active one in Goose's `config.yaml` | Playwright over the Chrome DevTools Protocol | yes, from the views' frames |

The versions that a run uses are pinned in the harness's `.github/tool-versions.env`. Each record names its client's version, and so does each expected file. Once a month the harness's drift check tries each client's newest release, and a pin moves by pull request only when that release measured what the harness's own expected files hold ([releases.md](releases.md#how-the-pins-move)).

## VS Code

- **How tools reach the model.** VS Code offers a server's tools as `<server>-<tool>`. It may hold them back behind its `tool_search_tool`, and then it names them in a reminder among the messages, as tools whose definitions are not loaded. The scripted model searches for the tool by its name first, as the reminder tells a model to, and calls the tool once VS Code offers it. The check "Model is offered the tool" then has the value `<server>-<tool> (after tool_search_tool)`. For a server with many tools, VS Code may group them behind `activate_*` tools instead. The scripted model then opens the group first, and calls the tool after.
- **Approvals.** VS Code asks before each tool call, and the driver approves each one.
- **Views draw only when the page was read in time.** VS Code draws a view only if it read the view's page while it listed the conversation's tools. So the driver sends an unscripted message first in each conversation, before the scenario's first message. It is the scenario's `conversation_title`, or `Hello` when the scenario gives none, and the model answers it with `OK.`. VS Code names the conversation after it.
- **The window's title.** The harness's extension is copied into VS Code's extensions folder, so the title does not say `[Extension Development Host]`. It ends with `[Superuser]`, because the driver runs VS Code as the container's root user, and no setting takes that away.
- **The Agents Window.** It opens a side panel on its own at times, which changes the room a view gets. The driver closes the panel before it measures.
- **Screen reader mode.** VS Code names its chat input only for a screen reader, so the driver runs VS Code with its screen reader support turned on.

## Codex

- **Code mode.** Codex offers the model its tools through code. The model calls one tool, `exec`, with JavaScript that calls `tools["mcp__<server>__<tool>"]`. Codex names a tool whose name holds a hyphen with an underscore in its place, and the scripted model tries both. So the check "Model is offered the tool" has the value `exec (code mode)`, and "What the model gets back" is often `whole result`, because the code returns the tool's whole result. A client's own tool, such as Claude's `read_widget_context`, is never offered here, because code mode names no tool, so its check "Model is offered the client's tool" is `not here`.
- **Several server processes.** Codex starts more than one server process in a conversation, for example after a view's call. Some of those processes are not told that Codex draws views. The check "Declares MCP Apps views" therefore counts the views as declared when any of the surface's processes was told, and its note says how many were.
- **The view runs in a webview of its own.** The driver reads and presses inside it over the DevTools Protocol.
- **A button that holds still.** Codex resizes a view's frame after the view changes or grows, and a click sent while the frame moves lands where the button no longer is. So the driver finds the button by its role and name three times in a row, two tenths of a second apart, and clicks only once all three found it at the same place and size, at the last place it read. A button that keeps moving for 10 seconds is looked for again until the press's 30 seconds are over, and the step then fails with `the button "<button>" did not stay in place for 10 s` ([troubleshooting.md](troubleshooting.md)).
- **Internet access.** Codex serves the view's frame from OpenAI's domain, so a run needs internet access.

## Claude Desktop

- **Gateway mode.** The app runs in its mode for third-party model providers, which needs no Anthropic account. The driver writes the managed settings that point the app at the scripted model.
- **The accessibility tree.** The app refuses a debugging port, but it hands every element, including the views' content, to the accessibility tree when it starts with `--force-renderer-accessibility`. The driver finds, presses and reads everything there, by role and name. It reads a view's text from the tree's `static` nodes, a line for each block: a heading, a paragraph, a list item, a table cell, a `div`. The app gives the text inside `<strong>`, `<code>`, `<em>`, `<mark>`, `<time>` and `<abbr>` as a `static` node without a name around the `static` node that holds the text, and the driver reads through it, so such text stands in its line like any other. Two things read otherwise than in the other clients: the text of a `<dfn>` is on a line of its own, and what a text field holds is not read, only the field's label. When "View draws" fails in Claude Desktop alone and the scenario's `.view.png` shows the text, look for the text in `.view.txt`, and run with `DRIVE=calibrate` to see the tree that the driver read (`calibrate/*.atspi.txt`).
- **One client that stays.** The driver keeps one accessibility client connected to the app for the whole run (`ui.py hold`), as a screen reader stays connected, and presses no key before that client is there. Each of the driver's other commands connects, reads or presses, and leaves. When the last client leaves, the app's accessibility bridge takes away the listener that the app calls for every key, and the app's main process crashes with a segmentation fault when it is calling that listener at that moment. The Return that sends a message is pressed just as a command ends, so without the client that stays a run can crash there. When the app ends during a run for any reason, the driver ends the run with `Claude Desktop ended with status <n> at <time>`, and the run's folder holds `app.exit` and, after a crash, the app's minidump `app-crash-<id>.dmp` ([running.md](running.md#the-runs-folder)).
- **Waiting for views.** When the app read a view's page in a scenario, the driver waits until every view of the scenario shows some text, and then reads them. It does not wait for the texts of `expect_view_text`, so a view that first draws a placeholder, such as "Loading", can be read before its final text appears. When the app drew a page that it had read in an earlier scenario, the driver reads the views at once. It presses a button only once the button can be pressed.
- **No view of an error.** The app draws no view when the server answers the call with an error. In a scenario where that holds for every call that has a view, the driver does not wait for a view's call: it goes on to the next step, and the account says why. A `press` step stops the rest of the scenario, and "Conversation finishes" is `not here`.
- **A view's message to the chat.** The app puts a message that a view sends into the person's message box, unsent. When the scenario then sends its next message, the driver finds the box holding that text, clears it, and records the text in `composer.jsonl`. The host row `host.press.message` then has the value `draft`.
- **Declaring views.** In gateway mode, the app draws views without declaring the MCP Apps extension when it connects, while its signed-in Code tab does declare it. "Declares MCP Apps views" is therefore `not here` while the views still draw.
- **Sandbox and downloads.** The app starts only inside its own sandbox, so its container runs with `seccomp=unconfined` and `apparmor=unconfined`. It downloads its Claude Code engine at run time, and `runtime.json` names the version it got. Its view frames come from Anthropic's domain, so a run needs internet access.

## Claude Code's CLI

- **Two surfaces.** Every scenario runs twice: in `cli`, where a program runs Claude Code and no person is there, and then in `terminal`, where a person types. They differ where a person matters: `claude -p` answers each question of the server's with `cancel` and shows none, and the terminal shows the question and waits.
- **One session per scenario.** In `cli`, the driver sends the first message with `claude -p`, and each later message with `claude -p --resume <session id>` in the same session. In `terminal`, it starts the CLI anew for each scenario.
- **The terminal.** The driver runs the CLI with `--ax-screen-reader`, which [writes flat text](https://code.claude.com/docs/en/accessibility), in a terminal of tmux's, and finds what it answers by its words. The CLI starts as it does for a person who has just installed it, so the driver first answers its questions: the theme, whether to use the API key in the environment, the security notes, and whether the folder is trusted. It runs in the permission mode `default`, because the CLI's own, auto mode, has a model judge each call.
- **A form of the server's.** In `terminal`, the driver fills in texts, numbers and yes-or-no fields. A question at an address is accepted with `Open in browser` and then `I'm done, continue`.
- **Tools.** Claude Code may hold MCP tools back behind its ToolSearch tool. The scripted model then searches first, and calls the tool after. Every tool that the scenarios script is allowed in advance, so nothing asks for approval.
- **No views.** A terminal draws no views. The view checks are `not here`. A step that waits for a view's call is skipped, and the account says why. A `press` step stops the rest of the scenario, and "Conversation finishes" is `not here`. Give expectations that differ without views a `without_views` value ([scenarios.md](scenarios.md#expectations)).
- **Structured results.** The model gets the tool's `structuredContent`, so "What the model gets back" is `structuredContent` when the server returns it.

## Goose

- **The provider.** The driver writes a custom provider to `~/.config/goose/custom_providers/scripted.json`, with `engine: "openai"`, the scripted model's address as its `base_url` and `requires_auth: false`, and makes it the active provider in `~/.config/goose/config.yaml`. Goose's documentation gives both files. With a provider in its config, the app opens at the chat and asks nothing first.
- **The server.** The server is the one extension that the driver's `config.yaml` names: `type: stdio` with `clienttests serve` as its command, or `type: streamable_http` with the proxy's address. Goose adds its own bundled extensions to the file when it starts, as on any machine, so the model is offered their tools beside the server's.
- **How tools reach the model.** Goose offers a server's tools as `<server>__<tool>`, and the model gets the text of a result. `GOOSE_MODE: auto` in the config lets the model's calls run without a question.
- **The stateless protocol.** Goose asks a server which versions it speaks with `server/discover`, and then speaks the stateless protocol (2026-07-28): it sends no `initialize`, and names itself and declares the views in each request's `_meta`.
- **An HTTP server with sessions gets no tools.** When a server's answer to `server/discover` lists no version from 2026-07-28 on, Goose still sends no `initialize`: it asks for the tools with the older version in the request's `_meta`. The MCP Go SDK's HTTP server with sessions refuses that request (`-32022`, `protocol version "2025-11-25" is not supported by this server`), so the model is offered none of the server's tools, and every scenario's "Model is offered the tool" is `not here`. The same server without sessions works in Goose, and so does a stdio server. The harness's probe is served without sessions for that reason (`-no-sessions` in `probe/compose.yaml`).
- **The views' frames.** Goose's own backend serves a view's frame from a loopback address, with the view in a frame inside it, so the views need no internet access. The driver reads and presses in those frames.
- **A chat's views stay.** Goose keeps the frames of an earlier chat's views alive, out of sight. The driver tells a scenario's views from them by their frames: the ones that were not there when the scenario started.
- **Messages.** Goose names a message's button `Edit message: ` and the start of the message, cut short. So the driver takes a message as sent when the conversation shows one more such button, and does not look for the message's text.
- **No keyring.** The driver starts the app with `GOOSE_DISABLE_KEYRING` set, which Goose's documentation gives, and Chromium's `--password-store=basic`, because the container has no keyring to unlock.
- **What Goose fetches when it starts.** It downloads a catalog of models from models.dev, and asks GitHub for its newest release. It starts and draws views without either, as a run without a network showed.

## Layout files

A driver finds the buttons and fields of its client's own window by role and accessible name, from a layout file for the client's release: `clients/<client>/layout-<version>.json` in the harness. Claude Code's names words on the terminal's screen in place of roles, and its first-run questions with what a person types to answer each. A layout drift there keeps the screen's text, `drift-terminal.txt`, and calibrate mode keeps it for each step.

When a client release moves or renames something that the driver looks for, the run stops with `layout drift at: <step>`. The driver writes a screenshot and the accessibility tree of that moment to `out/<client>/drift-*`. Layout drift comes from the client, never from the server under test. The fix is a new layout file in the harness, which comes with the harness release that moves the client's pin.

When a driver has no layout file for its client's version, it uses the layout file with the highest version that it has, and logs `no layout for <version>: trying <file>; run with DRIVE=calibrate to make one`. The drift check renames the layout file to the new version when it moves a pin, so the file a driver uses carries the version it was tried with ([releases.md](releases.md#how-the-pins-move)).

`DRIVE=calibrate` makes a driver walk all its steps without stopping, and keep a screenshot and the accessibility tree of each step in `out/<client>/calibrate/`. The layout file is repaired from those. Set it in the environment of the `docker compose` command.

The layout files also name what a driver needs to find the area of a view's image ([Images of the views](#images-of-the-views)). When a release moves those, the run goes on and the scenario has no image, because the image is for people and is not part of the verdict.

## Images of the views

When a scenario ends, the drivers for VS Code, Codex, Claude Desktop and Goose write `<scenario>-<surface>.view.png` beside the screenshot of the whole window. It shows the scenario's last view as the client drew it, inside the client's own conversation: the client's line for the tool call that drew the view, such as "greet – example (MCP Server)" in VS Code, and the view below it. The image is cut from the window with a margin of 12 CSS pixels, and nothing else of the window is in it. When a scenario drew several views, only the last one has an image. A scenario in which no view drew text has no image. Claude Code's CLI draws no views, so its driver writes none.

The clients run with two device pixels to a CSS pixel (Chromium's `--force-device-scale-factor=2`) on a virtual screen twice the usual size. So the window keeps its size in CSS pixels, and everything a view measures in CSS pixels stays the same, while the image has two pixels to each CSS pixel and its text is sharp. The screenshots of the whole window are scaled back to one pixel to a CSS pixel, so they keep their size. Claude Desktop's accessibility tree gives the page's elements in screen pixels, so its driver presses and cuts at the right places at this scale too ([assumptions.md](../assumptions.md)).

A view can be taller than the part of the conversation in sight, and the client draws things of its own over the conversation: Codex and Claude Desktop draw the composer over its bottom, and a round button to scroll down when there is more below; VS Code keeps a sticky copy of the request over its top once the request has scrolled away. So, after the scenario's account is written, the driver gives the conversation room for the whole view, takes the image, and puts the window back before the next scenario:

- It makes the window taller for the image when the line and the view do not fit in the part of the conversation in sight. VS Code's, Codex's and Goose's drivers lay the page out taller with the DevTools Protocol's device metrics, without moving the window. Claude Desktop's driver makes the app's window taller on the X screen, which is 2400 CSS pixels high for this, while the window keeps its usual size, 1200x800, for the scenarios. In Codex, Claude Desktop and Goose the window grows until the whole conversation fits, so nothing below the view is out of sight and no button to scroll down is drawn.
- When the line is still out of sight, it scrolls with the mouse wheel over the conversation, as a person would, and then moves the pointer away, so that nothing shows only because it is pointed at. In VS Code, the wheel brings the turn's request into sight too, so that VS Code draws no sticky copy of it over the line. VS Code keeps the list's scroll position itself, so scrolling an element into view in the page does not move it.
- It cuts the image off above the composer's card, the composer found by role and name (the layout's `composer`), and below the top of the part of the conversation in sight.
- It puts the window back and waits until the page is back at its size.

VS Code gives a view's frame a maximum height that follows the window's height, so in a window grown for the image the frame can be taller than during the scenario. VS Code also lets a tall view scroll inside its frame; the image then shows the frame as VS Code draws it, and the driver says that the view scrolls inside it.

The driver writes what it did to `<scenario>-<surface>.view-image.txt` and prints it in a line with `view image:`. It is `written`; or `written;` followed by what the image leaves out, such as `cut: the conversation shows 692 of the view's 900 px`, `cut: the call's line is above the conversation's top` or, in VS Code, `the client shows the view in a frame 874 px high that scrolls; the view is 1032 px high`; or `no image:` and why there is none. The report shows that text beside the image. Codex's and Claude Desktop's drivers cannot see whether a view scrolls inside its frame; Goose's says it as VS Code's does.

Each driver finds the area in its client's own structure, as it finds everything else: by role and accessible name, through the frames that hold the views, and through the ancestors of what it found. It never uses a CSS path or a screen position.

| Client | The view | The tool call's line | The area | Cut by |
|---|---|---|---|---|
| VS Code | the frame of the last view that drew text, up to the webview's frame in the window | the button named `<tool> – <server> (MCP Server)` closest above the view (layout target `view-call`), with the button's nearest ancestor that reaches further left, because the call's icon has no role | from the line's top left to the view's bottom right | the conversation turn that holds the line (`turn`, a list item of level 2), and the conversation, the list named `Chat` (`conversation`) |
| Codex | the lowest `webview` element of the app's window that has a size | the button whose name starts with `Hide` closest above the view (`view-call`), which also collapses the view | from the line's top to the view's bottom, from the left of the line or the view to the right of either | the region named `Conversation` (`conversation`), above the composer's card (`composer`) |
| Claude Desktop | the innermost document of the last view that drew text, as the accessibility tree gives it | the element drawn just before the view: walking up from the view to its turn, the nearest ancestor of role `article` (`view-image.turn`), the first earlier sibling of the view's branch that has a size, ends above the view and has text, such as the line's own buttons | from the line's top to the view's bottom, as wide as the line, the view and the branch of the turn that holds the view. A turn can hold more before the line, such as the app's notice that Claude Code started without its sandbox, which the image leaves out | the `Chat messages` feed and its ancestors up to the `Primary pane` region (`view-image.within`), whose lowest top and highest bottom on the screen are the edges of the part of the conversation in sight, and above the composer's card (`composer`) |
| Goose | the frame in the window that holds the last view that drew text | the button whose name starts with `Tool status: ` closest above the view (`view-call`) | from the line's top to the view's bottom, from the left of the line or the view to the right of either | the nearest ancestor of the line that scrolls, which is the conversation, above the composer's card (`composer`) |

VS Code and Codex lay a view's webview over the conversation rather than inside the turn that holds it, so their drivers find the line and the view each on its own and join them. A screenshot that Playwright clips to an area leaves out Codex's webviews, so Codex's driver takes the whole window and cuts the area out with ImageMagick. Claude Desktop's driver takes the screen with ImageMagick's `import` and cuts the area out the same way.

When a driver cannot find the area, it writes no image and goes on. Its line with `view image:` gives the reason, such as `no image: no line of a tool call above the view (layout target view-call)`. Such a line after a client release means that the layout file needs its view targets repaired.

## Pictures after a press

A press step with a `picture` ([scenarios.md](scenarios.md#press)) asks for a picture of the client's whole window once the press has had its effect, such as the view in full screen, the conversation after a view's message, or what a link opened. Unlike a view's image, the picture is of the window as it is: the driver neither grows the window nor cuts the picture. It is at two image pixels to a CSS pixel, as the view's images are.

The driver takes it inside the scenario, right after the press and before the next step. It decides that the press has had its effect when the window stops changing:

| Client | The window | Stops changing when |
|---|---|---|
| VS Code | the page that the surface runs in, through Playwright; a window that the press opened, when it opened one | five screenshots in a row, three tenths of a second apart, are the same |
| Codex | the app's page, through Playwright; a page that the press opened, when it opened one | first, for up to 5 s, a new target on the app's debugging port, because Codex opens a link, and a view in full screen, in a page of its own beside the conversation, which can take seconds to load; then five screenshots in a row, three tenths of a second apart, are the same |
| Claude Desktop | the app's X window, cut from the screen with ImageMagick's `import` | five screenshots in a row, three tenths of a second apart, differ by no more than 1000 screen pixels, which is what a blinking caret in the message box changes |
| Goose | the app's page, through Playwright; a window that the press opened, when it opened one | five screenshots in a row, three tenths of a second apart, are the same |

Codex shows what a press adds to the conversation, such as a view's message, below the view, and draws a button to scroll down instead of scrolling to it. So when the conversation holds more below what is in sight, Codex's driver scrolls it to its end, as a person who presses that button, waits again until the window stops changing, and says `the conversation scrolled to its end`.

A link that a client hands the system's browser shows outside the client's window, so the picture shows the window without it. The picture of a press with a `link` is taken once the client has asked the person, and shows the question, or once it has opened the link.

When the window is still changing after 15 seconds, the driver keeps the last screenshot and says so. The next step, such as an `await_view_call` for what the press made the view call, then waits as it always does, so the record does not depend on the picture. A picture that cannot be taken costs only the picture.

## Links

A press step with a `link` ([scenarios.md](scenarios.md#press)) opens a link through the host. The driver waits up to 15 seconds for the client to ask the person, or to open the link, and answers the question as the step says. The container has no browser: a stand-in takes the browser's place, as `xdg-open` and as the desktop's default application, and keeps each address a client hands it in `opened.jsonl`.

| Client | Asks first | Opens the link in |
|---|---|---|
| VS Code | yes, in a dialog: `Do you want Code to open the external website?`, with `Open`, `Copy`, `Configure Trusted Domains` and `Cancel` | the system's browser |
| Codex | no | a browser of its own beside the conversation for `https`; for `http`, nothing the container sees: it answers the view that the link opened, and its log says `openExternal`, but no address reaches the system |
| Claude Desktop | yes, in a dialog: `Open external link`, with `Open link` and `Cancel` | the system's browser. The Code tab asks only about an `https` link; it refuses an `http` one, and tells the view so |
| Goose | no | the system's browser |

VS Code runs with `window.dialogStyle` set to `custom`, so that it draws its questions in its own window, where the driver can answer them. On a desktop its questions are windows of the system's, unless a person changes that setting.

The driver writes `<scenario>-<surface>.picture-<name>.json` beside it, and prints a line `picture <name>: written`, `picture <name>: written; <note>` or `picture <name>: no picture: <why>`. The report shows the pictures under the view's image, each named by its button and its picture's name.

## Questions from the server

A call with a `question` ([scenarios.md](scenarios.md#a-question-during-a-call)) waits until the server asks the person something, and up to 30 seconds more for the client to show it. The buttons are the layout targets `question-accept`, `question-decline` and `question-cancel`.

| Client | A form | A question without fields | An address |
|---|---|---|---|
| VS Code | above the message box, one value at a time, with `Next` and `Submit`; a choice made on the last page submits the form, and so on the only page of a form with one field. `Skip all questions` cancels. No button declines | in the conversation, with `Accept` and `Decline` | in the conversation, with `Open <host>` and `Cancel`; then VS Code asks what it asks for any link |
| Codex | in place of the message box, with `Accept`, `Deny` and `Cancel` | the same | in the conversation, with `Open link` and `Not now`; once the page is open beside the conversation, `Continue` answers the server |
| Claude Desktop | not declared | not declared | in a window of the system's, with `Open` and `Cancel` |
| Goose | in the conversation, with `Submit` alone | in the conversation, with `Accept` alone | not declared; it cancels without asking |
| Claude Code, `cli` | `claude -p` cancels without asking, because it runs without a person | the same | the same |
| Claude Code, `terminal` | in the terminal, one field on a line, then `Accept` and `Decline`; Escape cancels | the same, without the fields | `Open in browser`, `I'm done, continue` and `Decline`; Escape cancels |

When a client shows a question with no way to give the scenario's answer, the call never ends, and the driver goes on to the next scenario at once.

Codex runs with an `approval_policy` that lets it ask for a server's question and for nothing else. With `never`, it declines each question without showing it.

The window in which Claude Desktop asks about an address is not in the accessibility tree, so the driver cannot press its buttons. It closes the window, which the app answers with `decline`, and the check of another answer is `untested`. Without an answer, the app declines after two minutes, and while the window is open it declines every other question without showing it.

## Prompts

A `prompt` step ([scenarios.md](scenarios.md#prompt)) runs one of the server's prompts the way a person does.

| Client | How a person runs a prompt | What the driver types |
|---|---|---|
| Claude Code | a slash command, with the arguments by their place | `/mcp__<server>__<prompt> <value> <value>` |
| Goose | the slash command `/prompt`, with the arguments by name | `/prompt <prompt> <name>=<value> <name>=<value>` |
| VS Code, Codex, Claude Desktop | no way: neither the menu that `/` opens nor the one for adding something to a message holds the server's prompts, and the client never asks the server for them | nothing |

Both commands divide what is typed at each space, also inside quotes. In Claude Code, `"Ada Lovelace" Danish` gives the first argument `"Ada` and the second `Lovelace"`. In Goose, `name="Ada Lovelace"` gives `Ada`. So an argument whose value holds a space does not reach the server as it was typed, and its check `fails` with `changes the arguments`.

Goose takes only a prompt whose messages alternate between the user and the assistant. It refuses two messages of the user in a row, which MCP allows, writes `Expected Assistant message at position 1, but found User` in the conversation, and asks the model nothing. Claude Code takes such a prompt. The note of the prompt's check quotes what Goose wrote.

## Resources

An `attach` step ([scenarios.md](scenarios.md#attach)) attaches a resource of the server's to a message the way a person does.

| Client | How a person attaches a resource | What the model gets |
|---|---|---|
| Claude Code, `terminal` | `@<server>:<address>` in the message, with suggestions while they type | the resource's text beside the message |
| Claude Code, `terminal`, from a template | the same, with the server's values suggested for each variable | the address alone: the terminal does not read the resource |
| Claude Code, `cli` | no way: `claude -p` leaves the mention as the text it is | nothing |
| VS Code, Codex, Claude Desktop, Goose | no way was found in the mode that the harness drives | nothing |

The terminal asks the server for the values of a template's variable as the person types it, and gives the values already picked in `context.arguments`. It suggests none for a prompt's arguments.

Where your server lists a template that extends another, such as `note://{id}` and `note://{id}/links`, the terminal completes `id` by the shorter one. Picking the value then ends the mention there, and attaches the shorter address. So the driver picks a value only when the suggestion goes on as the step's address does, and types it whole otherwise, as a person has to.

## What the clients download at run time

A pinned client still fetches some things while it runs, such as vendor flags, and Claude Desktop's Claude Code engine. `runtime.json` names what the client got, where the driver can see it. These downloads are why a run needs internet access, and why a client can change a little between two runs of the same pinned version ([assumptions.md](../assumptions.md)).
