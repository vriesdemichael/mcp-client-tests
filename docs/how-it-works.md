# How it works

A run tests one client against your MCP server. This page explains what happens in a run, what the run measures, and why you can trust what it measures.

## The parts of a run

A run is a Docker Compose project. It holds two containers, and a third when your server needs a backend such as a database.

```mermaid
flowchart TB
  subgraph clientbox ["Client container (the harness's image)"]
    direction LR
    driver["Driver"] -->|"types, waits,<br>presses"| app["The client app"]
    app -->|"asks for the<br>model's answer"| model["Scripted model"]
    app -->|MCP over stdio| near["Relay, client end"]
  end
  subgraph serverbox ["Server container (your image)"]
    direction LR
    far["Relay, server end"] -->|"starts one per<br>connection"| server["Your MCP server"]
  end
  clientbox -->|"relay, over the<br>Compose network"| serverbox
  serverbox --> backend[("Your backend, if any")]
```

- **The client container** runs the harness's image. The client app, a driver that uses the app, and the scripted model all run here.
- **The server container** runs an image that you choose, with your server in it. The harness's relay is its entrypoint.
- **The relay** connects the two. The client starts the relay's client end as if it were your server. The client end reaches the relay's server end over the Compose network, and the server end starts your server's command once for each connection, the way a client starts a local server for each conversation.

The diagram shows a server on stdio. A server on HTTP runs as a service of its own instead, and a proxy takes the relay's place at each end: the client talks HTTP to a proxy in its own container, which passes each request to a proxy in the server container, which passes it to your server's URL. The proxies log every message as the relay does ([An HTTP server](agents/http-servers.md)).

## What happens in a run

1. **The client is fetched.** The client container downloads the client from its vendor, at the version that the harness pins. It checks the download against the checksums pinned with that version, and keeps the client in a volume, or in a folder that CI caches, so a later run starts without downloading.
2. **The client is set up without an account.** The driver points the client at the scripted model, through a setting that the client's vendor documents. It also gives the client one MCP server: the relay's client end, or for a server on HTTP, the proxy's address.
3. **Each scenario runs in a new conversation.** A scenario is a short test that you write: the messages to send, the buttons to press in a view, and the calls to wait for. A message such as `SCRIPT show {"id": 1}` makes the scripted model call your `show` tool with those arguments. The driver sends each message, waits for the model's answer and for the view, and presses buttons by their names.
4. **Everything is logged.** The relay, or the proxy for a server on HTTP, logs every message between the client and your server in both directions, including the calls that a view makes. The scripted model logs which tools the client offered it and what the client gave back after each call. The driver logs when each scenario ran, takes a screenshot, and saves the text that each view drew.
5. **The logs become records.** A client surface is a place in a client where a conversation happens, such as VS Code's chat view or its Agents Window. For each client surface, the harness turns the logs into a record: a list of checks, each with a status such as `works` or `fails`, and a value.
6. **The records are judged.** The harness compares each record with the expected file that you accepted for that client surface. Any difference fails the run. The client container's exit code is the verdict, so the Compose project's exit code is too.

## What a record checks

- **The connection.** Whether the client started your server, which protocol version it chose, and whether it said that it draws views.
- **Each scenario.** Whether the model was offered your tool and its call reached your server, what the model got back from the tool, whether the client read the view's page, whether the view drew the text the scenario expects, whether the view's own calls reached your server, and whether the result held the values the scenario expects.
- **The host.** When your view reports what its host offers it, such as display modes, the room it gets, or whether it may send a message to the chat, the record holds a row for each of those. The harness reads such reports in two shapes so far, the ones that the views of bb and mm-mcp make. A shape that any server can use is not defined yet.

The [checks reference](agents/records.md) describes every check and how its status is decided.

## Why you can trust what it measures

- **The clients are real.** A simulated host can only do what its authors believe hosts do. The harness runs each vendor's own build, downloaded as anyone would download it, and measures it from the outside, without changing the client or your server.
- **The model is scripted.** A real model can choose another tool or other arguments from one run to the next, and it costs money. The scripted model makes the same calls in every run, so a difference comes from the client or from your server, and not from the model.
- **The drivers wait on events.** A driver waits for something to happen, such as the model's answer, a view's call, or a pause in your server's traffic. So a slow machine produces the same record as a fast one, only later. A few short waits of a fixed time remain where a client offers nothing to wait on, such as Codex's start, and they come before a step, never between a view and what is recorded of it. [assumptions.md](assumptions.md) lists them.
- **The client versions are tested.** The harness pins each client to a version and its checksums. A new client release reaches you when you update the harness, so a failure in your pull request comes from your change and not from a client release on the same day.
- **Stability is measured.** The `stability` command compares repeated runs and names every check that did not come out the same. Such a check is either fixed or compared by its status alone.

## What a run needs

- Docker Engine 28 or later, with Compose.
- An amd64 machine. Other machines need Docker's emulation, and whether the clients run under emulation on Apple Silicon is not known yet.
- Internet access, because the clients come from their vendors, and Claude Desktop and Codex load their view frames from their vendors' domains.
- Permission to run a container with `seccomp=unconfined` and `apparmor=unconfined`, because Claude Desktop starts only inside its own sandbox.

Every assumption the harness makes about a server, a client and the machine, with what is known about it, is listed in [assumptions.md](assumptions.md).
