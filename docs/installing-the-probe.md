# Check your own client

The [compatibility pages](compatibility/README.md) show what each client lets a view do in a container, without an account. The probe that measured them also installs in a client of your own, as an MCP bundle. There it shows what your app does, on your machine, in the mode you use it in.

## Install it

Each [release](https://github.com/vriesdemichael/mcp-client-tests/releases/latest) has a bundle for each platform:

| Your machine | The bundle |
|---|---|
| Windows, Intel or AMD | [`mcp-client-tests-probe-windows-amd64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-windows-amd64.mcpb) |
| Windows, ARM | [`mcp-client-tests-probe-windows-arm64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-windows-arm64.mcpb) |
| macOS, Apple silicon | [`mcp-client-tests-probe-macos-arm64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-macos-arm64.mcpb) |
| macOS, Intel | [`mcp-client-tests-probe-macos-amd64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-macos-amd64.mcpb) |
| Linux, Intel or AMD | [`mcp-client-tests-probe-linux-amd64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-linux-amd64.mcpb) |
| Linux, ARM | [`mcp-client-tests-probe-linux-arm64.mcpb`](https://github.com/vriesdemichael/mcp-client-tests/releases/latest/download/mcp-client-tests-probe-linux-arm64.mcpb) |

In Claude Desktop:

1. Go to **Settings > Desktop app** and click **Manage** next to **Extensions**. In an older version, go to **Settings > Extensions**.
2. Click **Advanced settings**, and under **Extension Developer** click **Install Extension…**.
3. Choose the `.mcpb` file.
4. Choose a **Reports folder**, the folder where the client check saves its report. The probe starts once that folder is chosen.

The page **Plugins**, which takes `.zip`, `.plugin`, `.skill` and `.md` files, does not install bundles. On a Team or Enterprise plan an administrator can limit which extensions you install. [Anthropic's article on local MCP servers](https://support.claude.com/en/articles/10949351-getting-started-with-local-mcp-servers-on-claude-desktop) has the same steps.

On Windows, the dialog that asks you to save the folder can show small boxes with `FSI`, `LRI` and `PDI` around the names. Claude Desktop puts those invisible characters there itself, and they change nothing.

The bundles are not signed. To check a download, compare it with `mcp-client-tests-probe.sha256`, which the release holds too:

```bash
sha256sum --check --ignore-missing mcp-client-tests-probe.sha256
```

The probe is also in the [official MCP registry](https://registry.modelcontextprotocol.io) as `io.github.vriesdemichael/mcp-client-tests-probe`, which names the same bundles with the same checksums.

## Use it

Ask the model for one of these:

- **"Open the probe."** A card shows what your app lets a view do: the messages of MCP Apps it answers, what its policy lets a view load, and what the card's buttons do when you press them.
- **"Open the probe's showcase."** A small view shows what your app lets a view draw and offer, as an app would use it.
- **"Run the client check."** A guided view takes you through the same, one step at a time, and asks what you saw after each press. It saves its report in the reports folder, one file for each run.

If nothing shows, your app does not draw MCP Apps views, which is a result too.

The probe has no backend and no sign-in. It writes the client check's reports into the folder you chose, and nothing else. It sends nothing off your machine. Your app's model sees the tools' short answers, as with any MCP server.

## What it measures, and what it does not

An installed probe draws the same views as the probe in the harness's runs. It is not a run of the harness:

| | In a container, by the harness | Installed in your client |
|---|---|---|
| The client | on Linux, at the version the release pins, in a mode without an account | yours: your platform, your version, and your account where the app has one |
| The model | scripted: it calls the tool the test names | your app's model, which decides whether to call the tool you asked for |
| The presses | a driver presses each button | you press them |
| What a person sees | not measured | the client check asks you |
| The verdict | every check is compared with results that a pull request accepted | none: you read the card |
| The server's traffic | recorded, so the record also holds the connection and scenario checks | not recorded: only what the view can measure |
| The listed address | the view fetches and draws from an address it declared, to see that the policy lets it through | none, because the server speaks stdio: "Listed fetch gets through" and "Listed image gets through" are untested, and the picture from the server's own address is not drawn |

So a card from your client and a column of the compatibility pages can differ, and both be right: the pages show a client without an account at a pinned version, and the card shows yours.

## Other clients

The bundle is checked by hand in Claude Desktop. The bundle format is open, and a client that installs `.mcpb` files and asks for a bundle's settings should run it. Which clients do is not known ([What the harness assumes](assumptions.md#the-probes-bundle)).

A client that does not install bundles can still run the server. A bundle is a zip archive: unpack it, and add `server/probe-server` (`server/probe-server.exe` on Windows) to the client as a stdio server, with the arguments `-guided -reports <folder>`.

[The probe's README](../probe/README.md#the-bundle) describes the bundle in full.
