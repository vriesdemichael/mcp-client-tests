# Building a server with views

What the clients measured, and what each finding means for how you build an MCP server whose tools answer with views. You can use this page without running the harness.

Every rule here comes from a row of the [compatibility pages](compatibility/README.md), which the harness's probe measured in real clients. Each section links to its rows. A row's page shows its status and value in every client surface at the versions the harness pins now, with a proof for each, so follow the link for the current value: a client's next release can measure otherwise.

The results hold for each client in a mode that needs no account, on Linux. A signed-in mode of the same client can differ. [What the table cannot tell](compatibility/README.md#what-the-table-cannot-tell) lists the other limits.

A client surface is one place in a client where a conversation runs. The surfaces measured are Claude Code's CLI, run by a program (`claude -p`) and in its terminal, Claude Desktop's Chat and its Code tab, Codex in the ChatGPT desktop app, Goose's desktop app, and VS Code's chat view and its Agents Window.

## Offer your views to a client that does not declare them

Name a tool's view in its listing for every client. Do not leave it out when the client's `initialize` does not declare the MCP Apps extension.

Claude Desktop declares no MCP Apps extension, and it reads the view's page and draws the view all the same. A server that offers views only to a client that declares them shows nothing there.

- Rows: [Declares MCP Apps views](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-declares-views/), [Client reads the view's page](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-view-read/), [View draws](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-view-drew/).
- Holds for: Claude Desktop, in Chat and in the Code tab. Codex, Goose and VS Code declare the extension and draw the view.

## Make every tool's result complete without its view

Give a tool's result everything a reader needs, as if no view existed. The view shows the result better; it is not the only place where the result is.

Claude Code's CLI runs in a terminal. It does not declare the extension, never reads the view's page, and draws nothing. The model still calls the tool and gets its result, so the result is all that a person there is told about.

- Rows: [Client reads the view's page](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-view-read/), [View draws](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-view-drew/), [Model's call reaches the server](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-called/).
- Holds for: Claude Code's CLI.

## Put what the model must read in the text and in the structured result

When a tool's result has `structuredContent`, put everything the model must read in it, and in the text content as well. Do not put a fact in one of the two alone.

Claude Code and Claude Desktop give the model the structured result and not the text. Goose gives it the text and not the structured result. VS Code gives it both. Codex's model gets the whole result, because Codex runs tools from code that its model writes. So no one part of a result reaches the model in every client.

- Row: [What the model gets back](https://vriesdemichael.github.io/mcp-client-tests/compatibility/probe-result-form/).
- Holds for: Claude Code's CLI and Claude Desktop, in Chat and in the Code tab, for the structured result, and Goose for the text.

## Lay out a view for a narrow column

Make a view that works at about 250 px wide, and let it use more room where it gets more. Read the room from the host's `containerDimensions` and do not assume a width. Keep the content within it: a client cuts off what is wider, and the check "View fits the width in sight" (`<scenario>.view_fits`) of a run then fails ([records.md](agents/records.md)).

The room differs most between two surfaces of one client: VS Code's chat view gave the probe's view a width of 249 px, and its Agents Window 902 px. Claude Desktop gave 736 px in Chat and 472 px in its Code tab. Codex gave no width, only a maximum of 736 px, and Goose gave 581 px. These are the widths at the window sizes the harness uses, so read them as how much the surfaces differ, not as fixed sizes.

- Row: [Room for an inline view](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-container/).
- Holds for: every surface that draws views. The narrowest is VS Code's chat view.

## Do not count on height

Keep what matters most at the top of a view, and make a long view usable when its frame is shorter than its content.

VS Code gives a view a maximum height, 675 px at the harness's window size, and its frame follows the view's height only in part. Claude Desktop names a far larger maximum, Codex and Goose name none, and in all three the frame follows the view's height.

- Rows: [Room for an inline view](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-container/), [The frame follows the view's height](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-size/).
- Holds for: VS Code, in the chat view and in the Agents Window.

## Ask the host what it offers before you show a button

Show a button for full screen or for a download only where the host offers it. Read `availableDisplayModes` from the host's context and `downloadFile` from what the host declares, in each conversation.

Claude Desktop's Code tab offers no full screen and declares no file download, where the same app's Chat does both. A request for full screen in the Code tab leaves the view inline. Goose offers full screen and declares no file download. Its answer to a request for full screen names the mode the view had before, so read the mode from the host's context afterwards and not from that answer. Only Goose offers picture-in-picture, so build nothing that needs it.

- Rows: [Offers full screen](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-fullscreen/), [Full screen on request](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-press-fullscreen/), [Declares: download a file](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-declares-downloadfile/), [Offers picture-in-picture](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-pip/).
- Holds for: Claude Desktop's Code tab for full screen, the Code tab and Goose for the download, and every surface but Goose for picture-in-picture.

## Do not build a view's flow on a message to the chat

Treat a message that a view sends with `ui/message` as a suggestion to the person. Never make a step of the view depend on the model answering it.

Every host that draws views declares that a view may send a message, and the message ends up in three different places. Codex and Goose send it, and the model is given it. Claude Desktop puts it in the person's message box and leaves it unsent. In VS Code it does not reach the chat. So what a host declares does not say what happens to the message.

- Rows: [A view's message reaches the chat](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-press-message/), [Declares: send a message](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-declares-message/).
- Holds for: Claude Desktop and VS Code, in each of their surfaces. Codex and Goose send the message.

## Show what you copy

When a view has a button that copies text, also show that text where a person can select it, and handle a write that is refused.

A view cannot write the clipboard in Claude Desktop or in Goose. It can in Codex and in VS Code.

- Row: [A view writes the clipboard](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-press-clipboard/).
- Holds for: Claude Desktop, in Chat and in the Code tab, and Goose.

## Give links in https

Have a view open a link through the host, give its address in `https`, and show the address too, where a person can select it. Do not take the host's answer as proof that a page opened.

Every host opens an `https` link. VS Code and Claude Desktop first ask the person, in a dialog that shows the address, and answer the view once the person has chosen. Codex opens it in a browser of its own beside the conversation. An `http` link is another matter: Claude Desktop's Code tab refuses it, and Codex answers that it opened, though nothing opens. So show an `http` address as text as well, which a person can copy.

- Rows: [A view's link opens, the other scheme](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-press-link-other-scheme/), which is `https` for the probe, and [A view's link opens, the server's scheme](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-press-link-own-scheme/), which is `http`. Those rows say what the host answered. What Codex then did with the `http` link is in the probe's expected file for Codex, under `probe_links.link.1`.
- Holds for: Codex and Claude Desktop's Code tab, for `http` links.

## Fetch through your server, not from the view

Have a view get its data by calling a tool of its server or by reading a resource of its server. Carry a picture in the result, as a `data:` image, or as a resource. Do not have a view fetch from another address, even one that the view's page declares.

Every host blocks a fetch and an image at an address that the page does not declare. An address that the page does declare gets through in VS Code and in Goose. Claude Desktop's frame blocks it too, although the host says that it approved the address. The probe could not tell in Codex. What works in every host is a view's tool call and a `data:` image. A view's resource reads are answered in every host as well, though Goose answered two of the probe's three.

- Rows: [A declared address's fetch gets through](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-csp-listed/), [A declared address's image gets through](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-csp-listed-img/), [The policy matches what the host approved](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-policy/), [An unlisted address is blocked by policy](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-csp-blocks/), [A view's tool call reaches the server](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-tools-call/), [A view's resource reads are answered](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-resources-read/), [A data: image draws](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-data-image/).
- Holds for: Claude Desktop, in Chat and in the Code tab, where a declared address is blocked. Not measured in Codex.

## Do not let a view ask the host for your tools

Write the names of the tools and resources that a view uses into the view. Do not have it ask the host for the server's list.

A view's `tools/list` names the server's tools in Codex only: Goose answers it and names none, and Claude Desktop and VS Code do not answer it. Its `resources/list` is answered in Codex and Claude Desktop, answered with nothing in Goose, and not answered in VS Code. A call of a tool by its name, and a read of a resource by its address, work in every host.

- Rows: [A view's tools/list is answered](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-tools-list/), [A view's resources/list is answered](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-resources-list/), [A view's tool call reaches the server](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-tools-call/), [A view's resource reads are answered](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-resources-read/).
- Holds for: Claude Desktop, Goose and VS Code for `tools/list`, and Goose and VS Code for `resources/list`.

## Do not treat a tool's visibility as a permission

When a tool must not be called from a view, check that in the server. A tool that its listing marks for the model alone (`"visibility": ["model"]`) is not kept from a view by every host.

Claude Desktop and Codex pass a view's call of such a tool on to the server. Goose and VS Code refuse it.

- Row: [A view's call of a model-only tool is refused](https://vriesdemichael.github.io/mcp-client-tests/compatibility/host-model-only-call/).
- Holds for: Claude Desktop, in Chat and in the Code tab, and Codex.

## Offer a tool for what a prompt does

A server can offer prompts, which a person picks and fills in. Few clients have a way to run one: Claude Code and Goose run a server's prompt and give the model its text, and VS Code, Codex and Claude Desktop have no place where a person finds it.

So let a prompt be a shortcut to something the model can also do with your tools, and never the only way to it.

- Rows: [Runs a prompt of the server's for a person](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-runs-prompts/), [Asks for the server's prompts](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-lists-prompts/).
- Holds for: VS Code, Codex and Claude Desktop, in Chat and in the Code tab.

## Offer a tool for what a resource holds

A person can attach a server's resource to a message in few clients. Of the surfaces measured, only Claude Code's terminal has a way, and it gives the model the text of a resource that the server lists.

It treats a resource template differently. The terminal suggests the server's values for each variable as the person types, and the address looks complete, but it never reads the resource. The model gets the address and nothing of what it stands for.

So give the model a tool that reads what a resource holds, and let that tool take the resource's address as it stands. A model that is handed an address alone can then still open it.

- Rows: [Attaches a resource of the server's for a person](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-attaches-resources/), [Attaches a resource of a template's for a person](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-attaches-template-resources/), [Offers a person the server's values for an argument](https://vriesdemichael.github.io/mcp-client-tests/compatibility/connection-completes-arguments/).
- Holds for: every client surface, for a template, and every one but Claude Code's terminal, for a resource that the server lists.

## Measure your own server

These rows are what the probe's view met. A view that is built another way can meet the same host differently, and your server has views and tools that the probe does not. [Getting started](getting-started.md) sets up a run of your own server in the same clients, and a view of yours that reports in the [host-report shape](agents/records.md#the-host-report-shape) gets these rows for itself.
