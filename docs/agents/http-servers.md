# An HTTP server

This page is for an agent that tests an MCP server that serves over HTTP, or that changes how the harness reaches one. It says how a consumer gives such a server, what the harness's proxy does with each request, how the record reads an HTTP server's traffic, and what each client is configured with. For a server on stdio, nothing on this page applies: the relay starts the server's command once for each connection a client makes.

The harness supports the Streamable HTTP transport, the one the MCP specification defines from its 2025-03-26 revision on. It does not support the older HTTP+SSE transport (see [The older HTTP+SSE transport](#the-older-httpsse-transport)).

## Giving the server

The consumer folder's `mcp.json` gives the server's URL instead of a command, under `mcpServers` or `servers`, as for a stdio server:

```json
{
  "mcpServers": {
    "acme": {
      "type": "http",
      "url": "http://acme:3000/mcp",
      "headers": { "Authorization": "Bearer ${ACME_TOKEN}" }
    }
  }
}
```

| Field | Required | What it holds |
|---|---|---|
| `url` | yes | the server's MCP endpoint, an `http` or `https` URL, as the server's container reaches it |
| `type` | no | `http`, `streamable-http` or `streamableHttp`; left out, an entry with a `url` is an HTTP server |
| `headers` | no | headers that the proxy sets on every request it passes on, such as a token |

`${NAME}` and `${env:NAME}` in the URL and in each header's value are filled from the environment of the server's container, as they are in a stdio server's arguments. A variable that is not set stops the run, so a missing token never becomes an empty header.

An entry is refused when it gives both a `command` and a `url`, when its `type` is `sse`, or when its `type` is anything but `stdio`, `http`, `streamable-http` or `streamableHttp`. The server's container then exits with the reason, and the client's container fails because nothing answers at the relay's address.

The consumer's `compose.yaml` runs the server as a service of its own. The URL names that service and its port, because the proxy reaches it over the project's network:

```yaml
services:
  server:
    environment:
      ACME_TOKEN: a-token-for-the-test-backend
    depends_on: [acme]
  acme:
    image: ghcr.io/example/acme-mcp:1.4.0
    command: ["acme-mcp", "--http", "--port", "3000"]
```

The `server` service is the harness's own: for an HTTP server it runs the proxy, not the server. It needs no image of the consumer's, because the harness's `compose.yaml` gives it the harness image; a consumer may still give one, as long as it runs on linux/amd64. It needs the environment that fills `${NAME}` in `mcp.json`. The server may also run on the host (`http://host.docker.internal:3000/mcp`, with `extra_hosts: ["host.docker.internal:host-gateway"]` on the `server` service) or anywhere else that the server's container reaches. An `https` URL needs CA certificates in the `server` service's image; the harness image has them.

## What runs where

```
client's container                                     server's container        the consumer's service
+-----------------------------------------------+      +-------------------+     +------------------+
| client --HTTP--> proxy on 127.0.0.1:18090/mcp | ---> | host proxy :7000  | --> | the MCP server   |
|                  logs to /out/tap.jsonl       |      | adds the headers  |     | at mcp.json url  |
+-----------------------------------------------+      +-------------------+     +------------------+
```

1. The `server` service runs `clienttests host`, as it does for a stdio server. For an entry with a URL, host listens on port 7000 as an HTTP proxy. It passes every request on to the entry's URL with the entry's headers, so a token never reaches the client's container.
2. Before the client's container fetches its client, `clienttests client` asks the relay's address (`CLIENTTESTS_RELAY`, `server.<project>:7000`) which transport it serves, with `GET /.clienttests/transport`. Host answers `http` for an HTTP server and `stdio` for a stdio one, once it knows that the server started: it waits up to 60 s for something to listen at the address of the entry's URL, and sends the server nothing. When nothing listens, host answers with the reason, and the run stops there with `client: the server <name> (<url>) of mcp.json did not start: ...` ([troubleshooting.md](troubleshooting.md#starting-the-server)). The client's container waits up to 60 s for the relay to listen, because the server's container may start later.
3. For HTTP, `clienttests client` starts a second proxy on `127.0.0.1:18090` in the client's container, which passes every request on to `http://server:7000/mcp` and logs every message to `/out/tap.jsonl`. It runs until the run ends.
4. `clienttests client` writes `/opt/clienttests/server.json`, which tells the driver what to configure the client with: `{"type":"stdio"}`, or `{"type":"http","url":"http://127.0.0.1:18090/mcp"}`. A driver that finds no such file configures `clienttests serve`, as `clienttests run` needs.
5. The driver configures the client with that URL as an ordinary HTTP MCP server, with no headers, so the client's own HTTP transport is what talks to the server.

## What the proxies do with a request

Both proxies pass each request on unchanged except for these things:

- A request for `/mcp` goes to the entry's URL. The query of the entry's URL comes first, then the request's own query.
- A request for any other path goes to that path on the entry's scheme and host. This covers a client's discovery requests, such as `/.well-known/oauth-protected-resource`.
- The host's proxy sets each of the entry's headers, over the client's own header of the same name.
- The `Host` header is the target's own, so a server that checks it against DNS rebinding sees its own name.
- Hop-by-hop headers are dropped, as for any proxy. `Mcp-Session-Id`, `MCP-Protocol-Version`, `Accept`, `Last-Event-ID` and every other header pass through.
- An answer is passed back as the server sends it. An event stream is passed on event by event as it arrives, not when it ends.
- When nothing listens at the target yet, a request is sent again every 200 ms for up to 60 s. A refused connection reached no server, so sending again repeats no message. After 60 s, the proxy answers `502 Bad Gateway`.
- The proxies use no HTTP proxy from the environment (`HTTP_PROXY` and the like), because one that Docker passes into the containers would stand between the client and the server.

## What the proxy logs

The proxy in the client's container logs every MCP message in both directions to `/out/tap.jsonl`, one JSON object a line, in the same format as the relay's log for a stdio server. So `record`, `wait` and the drivers read an HTTP run as they read a stdio run.

| Field | For HTTP |
|---|---|
| `time` | when the proxy saw the message |
| `process` | always `0` |
| `session` | the MCP session: the request's `Mcp-Session-Id` header, or, for a request that carried none, the one in the server's answer. Left out when the server gave none. |
| `request` | the proxy's number for the HTTP request that the message travelled in, counted from 1 |
| `from` | `client` or `server` |
| `size` | the message's size in bytes |
| `message` | the JSON-RPC message; a `_meta` over 256 KiB is replaced by its size, and a body that is not JSON is kept as `{"unparsed": "<its first 200 bytes>"}` |

The messages of a request are its JSON body: one message, or each element of a JSON array. The messages of an answer are its JSON body, or the data of each event of its event stream. An event without data, such as the one a server sends only to give an id to resume from, is not logged. A request without a body, such as `GET` for the server's own event stream or `DELETE` at the end of a session, logs nothing itself, but each event the server sends on that stream is logged.

A request is logged before it is passed on, so it comes before its answer in the log. The one exception is a request without an `Mcp-Session-Id` header, such as `initialize`: its session is only known from the server's answer, so the proxy logs it when the answer's headers arrive, still before the answer's messages. A request that the server never answered is logged when the proxy gives up.

Claude Code's `initialize` and the server's answer, as the proxy logged them, with the client's capabilities and description cut. The request carried no session; both lines name the session that the answer gave:

```json
{"time":"2026-12-07T22:44:50.02225642Z","process":0,"session":"XFMMN2BWO76PRTHIOGR4LT3QGA","request":2,"from":"client","size":341,"message":{"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"claude-code","version":"2.1.337"}},"jsonrpc":"2.0","id":0}}
{"time":"2026-12-07T22:44:50.022459551Z","process":0,"session":"XFMMN2BWO76PRTHIOGR4LT3QGA","request":2,"from":"server","size":209,"message":{"jsonrpc":"2.0","id":0,"result":{"capabilities":{"logging":{},"resources":{"listChanged":true},"tools":{"listChanged":true}},"protocolVersion":"2025-11-25","serverInfo":{"name":"httpdemo","version":"0.0.1"}}}}
```

The `server/discover` that Claude Code sends before it initializes travels outside any session, so its lines have no `session` (cut the same way):

```json
{"time":"2026-12-07T22:44:50.014591212Z","process":0,"request":1,"from":"client","size":458,"message":{"jsonrpc":"2.0","id":"server-discover-probe-1","method":"server/discover","params":{"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientInfo":{"name":"claude-code","version":"2.1.337"}}}}}
```

The host's proxy logs the same way to the file that `clienttests host -log` names, and logs nothing without it.

## How the record reads sessions

A server counts its request ids anew for each connection, so the record pairs a request with the answer that has the same id in the same scope. Each log line names its scope and its connection, through `tap.Entry.Scope` and `tap.Entry.Connection`:

| Server | Connection | Scope, where an id is unique |
|---|---|---|
| stdio | the server process (`process 4711`) | the connection |
| HTTP that gives session ids | the MCP session (`session XFMM...`) | the connection |
| HTTP that gives no session ids | the whole server (`http`) | the HTTP request (`request 12`) |

The connection is the unit that stands for a stdio server's process everywhere in the record:

- **Pairing** (`exchanges` in `record/record.go`, and `wait -method`): a request and its answer have the same id in the same scope.
- **A surface's connection checks** (`surfaceExchanges`): a client surface reads the connections that had traffic during the surface, up to the surface's end, including what those connections said before the surface began. A connection that only an earlier surface used is left out. So the one session in which Claude Desktop serves both its Chat and its Code tab counts for both, while a session that a client opened and closed during an earlier surface says nothing about a later one.
- **What the client declared** (`connectionChecks`): the last `initialize`, or the last request whose `_meta` names the client, of each connection. A `server/discover` does not count, because the client asks with it which versions the server speaks before it chooses one. Views count as declared when any connection in the surface was told of them, and the check's note then says how many of how many MCP sessions were. For a server that gives no session ids, each `initialize` counts as a connection of its own here, so that a client that connects again and declares less, as Codex does, does not have the last word for all its connections.

A server that gives no session ids tells its clients apart by nothing, so all its traffic is one connection. A surface then reads everything the client sent that server up to the surface's end, and an answer is paired within the HTTP request that carried both. The same holds for requests that a client sends outside any session, such as the `server/discover` that Claude Code, Claude Desktop, VS Code and the MCP Go SDK send before they initialize, and that Goose sends in place of `initialize`.

A server without session ids may also speak the stateless protocol (2026-07-28), in which a client sends no `initialize` and names itself in each request's `_meta`. The MCP Go SDK's server does so when it gives no session ids, and Claude Code, Claude Desktop, VS Code and Goose then speak it, so the `connection.protocol` check says `2026-07-28` where the same server with sessions gives `2025-11-25`.

## What each client is configured with

Each driver writes its client's own configuration from `/opt/clienttests/server.json`:

| Client | Where | What it says for HTTP |
|---|---|---|
| VS Code | `mcp.json` in the user data folder | `{"servers": {"<server>": {"type": "http", "url": "http://127.0.0.1:18090/mcp"}}}` |
| Claude Desktop | `/etc/claude-desktop/managed-settings.json`, gateway mode | `"managedMcpServers": [{"name": "<server>", "transport": "http", "url": "http://127.0.0.1:18090/mcp", "toolPolicy": {...}}]` |
| Codex | `~/.codex/config.toml` | `[mcp_servers.<server>]` with `url = "http://127.0.0.1:18090/mcp"` |
| Claude Code's CLI | the file given to `--mcp-config` | `{"mcpServers": {"<server>": {"type": "http", "url": "http://127.0.0.1:18090/mcp"}}}` |
| Goose | `~/.config/goose/config.yaml` | under `extensions`, `<server>` with `type: streamable_http` and `uri: http://127.0.0.1:18090/mcp` |

Every client accepts an HTTP server in its account-free mode, so no client is bridged through stdio. Each is given a loopback `http` URL. Goose is given none of the tools of a server that has sessions and answers `server/discover` without the stateless protocol's version, as the MCP Go SDK's does ([clients.md](clients.md#goose)). A client that treats a remote `https` server differently from a loopback one is measured with the loopback one.

## The older HTTP+SSE transport

An entry with `"type": "sse"` is refused. The HTTP+SSE transport is the MCP specification's 2024-11-05 transport, which its 2025-03-26 revision replaced with Streamable HTTP. A server that has MCP Apps views was written against a specification that came later, and the MCP SDKs that serve views serve Streamable HTTP. Passing HTTP+SSE on would mean rewriting the endpoint that the server announces on its event stream, and pairing answers on one stream with requests posted to another URL.

## Trying an HTTP server

The test of the two proxies, `TestAnHTTPServerIsReachedThroughBothProxies` in `http_test.go`, runs the MCP Go SDK's own client and server through both proxies, as a Compose run has them. The proxy's own tests are in `proxy/proxy_test.go`. Both run with `go test -race ./...`, with no Docker.

To run a client against an HTTP server, give the consumer folder an `mcp.json` with a URL and a `compose.yaml` that runs the server, and run the project as for any server:

```
export CLIENTTESTS_IMAGE=<the harness image>
docker compose --project-directory <folder> -p clienttests-vscode \
  -f compose.yaml -f <folder>/compose.yaml up --exit-code-from vscode vscode
```

`clienttests run` starts a stdio server's binary inside the client's container, and does not run an HTTP server.
