# mcp-client-tests

Your MCP server's views run inside other people's apps. mcp-client-tests runs them in those apps on every change and tells you what changed.

<!-- github-only -->
The docs are also a site: [vriesdemichael.github.io/mcp-client-tests](https://vriesdemichael.github.io/mcp-client-tests/).
<!-- /github-only -->

## In CI

The harness is a GitHub Action. This job runs the folder that holds your server's tests in every client, and fails when a client's run differs from the results you accepted:

```yaml
jobs:
  clients:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - uses: vriesdemichael/mcp-client-tests@v0.7.0
        with:
          folder: tests/clients
```

[Getting started](docs/getting-started.md) makes that folder, and [the Action's page](docs/agents/github-action.md) describes its inputs, its summary and its artifact.

## The problem

With MCP Apps, a tool can answer with a view: an HTML page that the client draws in the conversation. The client hosts the page, and every client hosts it differently. One client gives the view the full width of the conversation, and another gives it a narrow side panel. One client lets the view send a message to the chat, and another refuses. The model may get your tool's text, its structured result (`structuredContent`), or both. A view that works in one client can draw nothing in another.

The only way to know is to try each client. By hand, that means you sign in to each app, ask a model to call your tool, and click through every view, after every change. Few people do this, so views break in clients that their authors never open.

## What mcp-client-tests does

It does that work in containers, and no client needs an account or an API key. Your server needs no change, and it can be written in any language. The harness starts a server on stdio in a container image that you choose, or reaches a server on HTTP at its URL. You add a folder of three small files to your repository and run it with Docker Compose, or with the GitHub Action on every pull request.

1. It downloads the real clients from their vendors, at versions it has tested.
2. It points each client at a scripted model in place of a paid one. The scripted model calls exactly the tool that your test names, so every run makes the same calls.
3. A driver uses the app the way a person would: it types each message, waits for the view, and presses its buttons.
4. It records what passed between the client, the model and your server, and what each view drew.
5. It compares the run with the results you accepted earlier. The exit code says whether anything changed, so it works as a check in CI.

## What a run shows

This is part of one run of [bb](https://github.com/vriesdemichael/bitbucket-server-cli)'s MCP server in all four clients, in the modes that need no account, on 2026-12-07. The tool and the view are the same in every column. The widths are those at the window sizes the harness uses.

| What was measured | Claude Code (CLI) | Claude Desktop (Chat) | Claude Desktop (Code tab) | Codex | VS Code (chat view) |
|---|---|---|---|---|---|
| The client says it draws views | no | no | no | yes | yes |
| What the model gets back from the tool | structuredContent | structuredContent | structuredContent | the whole result, through code mode | text and structuredContent |
| The view draws | no views in a terminal | yes | yes | yes | yes |
| Room for the view in the conversation | | 734 px wide | 472 px wide | up to 734 px wide | 249 px wide |
| The view can go full screen | | yes | no | yes | yes |
| A message the view sends to the chat | | waits unsent in the message box | waits unsent in the message box | is sent | is refused |

These are the screenshots that the same run took of the same view, a pull request's card, in Claude Desktop and in VS Code:

| Claude Desktop (Chat) | VS Code (chat view) |
|---|---|
| ![bb's pull request card in Claude Desktop, drawn across the conversation's width](docs/images/card-claude-desktop.png) | ![bb's pull request card in VS Code, drawn in the narrow chat panel at the side](docs/images/card-vscode.png) |

Codex runs a server's tools from code that its model writes, in what it calls code mode, so its model gets the whole result that the code returns.

Two of the findings in the table change how a server should be built. Claude Desktop, in the mode that needs no account, draws views without declaring that it can, so a server that offers views only to clients that declare them shows nothing there. The model in Claude Code and Claude Desktop sees only the structured result, so whatever the model must read has to be in the structured result too. The probe's runs add that Goose's model sees only the text. [Building a server with views](docs/building-views.md) gives a rule for each such finding, with the measurement it comes from.

When a later run differs from what you accepted, the run fails and names each difference:

```
clienttests verify: 1 difference(s) in vscode (chat)
  vscode (chat) pull_request.view_drew [View draws]: expected works: VIEW/ledger, got fails (no view's text appeared)
```

The run's folder holds the evidence for each difference: a screenshot of every view, the text each view drew, and the full logs.

## The clients

| Client | What runs | How it runs without an account |
|---|---|---|
| VS Code | the chat view and the Agents Window | an extension that offers VS Code a chat model |
| Claude Desktop | Chat and the Code tab | its gateway mode for third-party model providers |
| Codex (the ChatGPT desktop app) | its chat | a custom model provider that needs no OpenAI sign-in |
| Claude Code's CLI | `claude -p`, as a program runs it, and its terminal, as a person has it | a model gateway address and a placeholder key |
| Goose's desktop app | its chat | a custom model provider that needs no key |

Each client reaches the scripted model through a setting that its vendor documents. The harness never signs in, and it never goes around a login or a licence check.

## How to start

- [Getting started](docs/getting-started.md) sets up a first run for your own server.
- [example/](example) is a small server with a view, and the folder that tests it. The harness's own CI runs it in every client on every pull request, so it shows a working setup from end to end.
- [The GitHub Action](docs/agents/github-action.md) runs your folder in every client in CI, and puts the results in the job's summary.
- [How it works](docs/how-it-works.md) explains what a run does and why you can trust what it measures.
- [Building a server with views](docs/building-views.md) says what the measured clients mean for how you build a server, whether or not you run the harness.
- [View compatibility](docs/compatibility/README.md) shows what each client lets a view do, as the harness's own probe measures it in every client, version by version.
- [Check your own client](docs/installing-the-probe.md) installs the probe in a client of your own, as an MCP bundle, and shows what that client lets a view do.
- If an AI agent builds or maintains your views, point it at [docs/agents/](docs/agents/README.md). Those pages describe every file, field, check and message in full, so the agent can set up runs, read their results and fix what fails.

## What it does not test

- What a real model would choose to do. The scripted model calls the tool that the test names.
- The clients' signed-in modes, and the clients on Windows and macOS. Every client runs on Linux.
- How a view looks, pixel by pixel. The harness checks the text that a view draws, and keeps screenshots for people to look at.
- Buttons that open the computer's browser.

## Working on the harness

The rules for changing the harness are in the [decision records](docs/adr). Everything the harness assumes about a server, a client and the machine is in [docs/assumptions.md](docs/assumptions.md). An agent that changes the harness starts at [AGENTS.md](AGENTS.md).

## Licence

See [LICENSE](LICENSE).
