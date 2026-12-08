# How it works

A run tests one client against your MCP server. This page follows a run from its start to its verdict, and says what its results depend on.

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

The client container runs the harness's image. The client app, a driver that uses the app, and the scripted model all run there.

The server container runs an image that you choose, with your server in it. Its entrypoint is the harness's relay.

The relay connects the two containers. The client starts the relay's client end as if it were your server. The client end reaches the relay's server end over the Compose network, and the server end starts your server's command once for each connection, the way a client starts a local server for each conversation.

The diagram shows a server on stdio. A server on HTTP runs as a service of its own instead, and a proxy takes the relay's place at each end: the client talks HTTP to a proxy in its own container, which passes each request to a proxy in the server container, which passes it to your server's URL. The proxies log every message as the relay does ([An HTTP server](agents/http-servers.md)).

## What happens in a run

1. The client container downloads the client from its vendor, at the version that the harness pins, and checks the download against the checksums pinned with that version. It keeps the client in a volume, or in a folder that CI caches, so a later run starts without downloading.
2. The driver points the client at the scripted model, through a setting that the client's vendor documents, so the client needs no account. It also gives the client one MCP server: the relay's client end, or for a server on HTTP, the proxy's address.
3. Each scenario runs in a new conversation. A scenario is a short test that you write: the messages to send, the buttons to press in a view, and the calls to wait for. A step such as `{ "call": { "tool": "show", "arguments": { "id": 1 } } }` makes the scripted model call your `show` tool with those arguments. The driver sends each message, waits for the model's answer and for the view, and presses buttons by their names.
4. The relay, or the proxy for a server on HTTP, logs every message between the client and your server in both directions, including the calls that a view makes. The scripted model logs which tools the client offered it and what the client gave back after each call. The driver logs when each scenario ran, takes a screenshot of the window and an image of the last view as the client drew it, and saves the text that each view drew.
5. For each client surface, the harness turns the logs into a record. A client surface is a place in a client where a conversation happens, such as VS Code's chat view or its Agents Window. A record is a list of checks, each with a status, such as `works` or `fails`, and a value.
6. The harness compares each record with the expected file that you accepted for that client surface, and any difference fails the run. The client container's exit code is the verdict, so the Compose project's exit code is too.

## What a record checks

For the connection, a record checks whether the client started your server, which protocol version it chose, and whether it said that it draws views.

For each scenario, it checks whether the model was offered your tool and its call reached your server, what the model got back, whether the client read the view's page, whether the view drew the text that the scenario expects, whether the view's own calls reached your server, and whether the result held the values that the scenario expects.

When your view reports what its host offers it, such as display modes, the room it gets, or whether it may send a message to the chat, the record also holds a row for each of those. Such a report has a documented shape that any server's view can make, the [host-report shape](agents/records.md#the-host-report-shape). The harness's own probe, a server whose view only measures its host, makes it, and the harness runs the probe in every client on every change, so each of those rows is measured in every client.

The [checks reference](agents/records.md) describes every check and how its status is decided.

## What a result depends on

The harness runs each vendor's own build of a client, downloaded as anyone would download it, and measures it from the outside, without changing the client or your server. A simulated host could only do what its authors believe hosts do, so it would agree with them even where a real client does not.

The model is scripted, because a real model can choose another tool or other arguments from one run to the next, and it costs money. The scripted model makes the same calls in every run, so a difference comes from the client or from your server.

A driver waits for something to happen, such as the model's answer, a view's call, or a pause in your server's traffic, instead of waiting a fixed time. So a slow machine produces the same record as a fast one, only later. A few short fixed waits remain where a client offers nothing to wait on, such as Codex's start. They come before a step, never between a view and what is recorded of it, and [assumptions.md](assumptions.md) lists them.

Each client is pinned to a version and its checksums. A new client release reaches you when you update the harness, so a failure in your pull request comes from your change and not from a client release on the same day.

Some values still differ from run to run, such as how often a view calls your server while it resizes. The `stability` command compares repeated runs and names every check that did not come out the same. Such a check is either fixed or compared by its status alone.

## What a run needs

- Docker Engine 28 or later, with Compose.
- An amd64 machine. Other machines need Docker's emulation, and whether the clients run under emulation on Apple Silicon is not known yet.
- Internet access, because the clients come from their vendors, and Claude Desktop and Codex load their view frames from their vendors' domains.
- Permission to run a container with `seccomp=unconfined` and `apparmor=unconfined`, because Claude Desktop starts only inside its own sandbox.

Every assumption the harness makes about a server, a client and the machine, with what is known about it, is listed in [assumptions.md](assumptions.md).
