# The consumer folder

The consumer folder holds everything that a run needs to know about one server. It is the Compose project's directory, so every relative path in the Compose files starts there. The usual place is `tests/clients/` in the server's repository.

| File | Read by | What it holds |
|---|---|---|
| `clienttests.json` | the client container | the name that clients give the server, and the scenarios ([scenarios.md](scenarios.md)) |
| `mcp.json` | the server container | how to start the server, or where to reach it |
| `compose.yaml` | Docker Compose | the server's service, and any backend or HTTP server |
| `expected/` | the client container | one expected file for each client surface |
| `history/` | written by `verify -accept` | optional: the expected files of the client versions the folder ran before ([records.md](records.md#the-history-of-earlier-client-versions)) |
| `images/` | written by `verify -accept` and `images` | optional: pictures of each client surface, a folder each ([records.md](records.md#the-pictures-of-each-client-surface)) |
| `clienttests.env` | the client container | optional: what the run provides, and the values of variables |
| `out/<client>/` | written by the run | the run's results and evidence ([running.md](running.md#the-runs-folder)) |

Put `out/` in `.gitignore`, and also any file that holds a secret, such as a `server.env` with a backend's credentials, and a `clienttests.env` that a seeding step writes before each run. Commit `clienttests.json`, `mcp.json`, `compose.yaml`, `expected/`, `history/` and `images/` when you keep them, and any fixed test data.

## What each container sees

| Container | Sees | Where |
|---|---|---|
| a client's container | `clienttests.json` and `expected/`, read-only | `/consumer/clienttests.json`, `/consumer/expected/` |
| a client's container | its own run's folder, writable, which it gives to the owner of `clienttests.json` when the run ends ([running.md](running.md#the-runs-folder)) | `/out`, which is `out/<client>/` in the consumer folder |
| a client's container | the cache of downloaded clients | `/cache`: the project's volume `cache`, or the host folder that `CLIENTTESTS_CACHE` names |
| the server's container | the whole consumer folder, read-only | `/consumer` |
| the server's container | the harness's binary, from the harness's image | `/clienttests/clienttests` |

So anything that only the server needs, such as a backend's credentials, belongs in the server's environment or in a file of the consumer folder. Never put a secret in `clienttests.json`, because the client's container reads it, and the scenarios' messages reach the client and the scripted model's log.

## mcp.json

`mcp.json` names one server, in the shape that most clients use. The server goes under `mcpServers`, as Claude's clients and most others write it, or under `servers`, as VS Code writes it. The harness tests one server, so a file that names none or more than one is refused.

The harness serves two kinds of server. It starts a stdio server from its `command`, once for each connection a client makes. It reaches an HTTP server at its `url`, through a proxy of its own. This page shows a stdio server. [http-servers.md](http-servers.md) covers an HTTP server: its fields, the proxy, and how its traffic is recorded. An entry of type `sse` is refused, because the harness passes on Streamable HTTP only.

```json
{
  "mcpServers": {
    "notes": {
      "command": "/app/notes-server",
      "args": ["--stdio", "--data", "${NOTES_DATA}"],
      "env": { "NOTES_TOKEN": "${NOTES_TOKEN}" }
    }
  }
}
```

- `command` is the server's program, as a path inside the server's container, or a name on that container's `PATH`.
- `args` are its arguments.
- `env` sets variables for the server, on top of the container's own environment.
- `${NAME}` and `${env:NAME}` in `args` and `env` are filled from the server container's environment when the server starts. A name that is not set is an error, not an empty value. This is how `mcp.json` names a secret without holding it.

The name of the entry (`notes` above) is not what clients call the server. The `server` field of `clienttests.json` gives that name.

For a stdio server, the relay starts this command once for each connection that a client makes, the way a client starts a local server for each conversation. The server's standard error goes to the server container's log, which `docker compose logs server` shows.

## compose.yaml

The consumer's `compose.yaml` completes the harness's `compose.yaml`. For a stdio server, it gives the service `server` at least the image that the server runs in, as below. For an HTTP server, `server` runs the harness's proxy, so it needs no image of the consumer's, and the server is a service of its own ([http-servers.md](http-servers.md#giving-the-server)).

```yaml
services:
  server:
    image: debian:bookworm-slim
    volumes: [./bin/notes-server:/app/notes-server:ro]
    environment:
      NOTES_DATA: /consumer/fixtures/notes.json
    env_file: server.env
```

The harness's file already sets these for `server`, so do not set them again:

- `image`: the harness's image. A stdio server's file replaces it with the image that the server runs in.
- `entrypoint`: the relay's server end, `/clienttests/clienttests host -mcp /consumer/mcp.json -listen :7000`. For an HTTP server, the same command runs the proxy.
- `command`: empty.
- `platform`: `linux/amd64`. The relay is built for that platform, so the server's image must offer it.
- `init`: true.
- The volumes for `/clienttests` and `/consumer`. Your own volumes are added to them.

Any image works when it holds the server's program and the runtime that the program needs, for that platform. Two ways are common:

- A runtime image, such as `node:24-slim` or `python:3.13-slim`, with the server's source or build mounted into it.
- An image of the server's own, built by the consumer. Give `build:` and an `image:` with a name of your own. With `build:` alone, Compose keeps the harness's `image:`, finds that image pulled already, builds nothing, and runs your command in the harness's image, where the server's program is not.

  ```yaml
  services:
    server:
      image: notes-server:local
      build: ./server
  ```

  Compose builds the image at the first `up` and not again. After a change to the server, run `up --build`.

In `mcp.json`, give the command and the files it names by their full path in the server's image, such as `/app/node_modules/.bin/tsx` and `/app/main.ts`.

The service names `vscode`, `codex`, `claude-desktop`, `claude-code`, `goose` and `server`, and the volume `cache`, belong to the harness's file. Add other services under other names.

### A backend

A backend that runs in a container is another service in the same file. The server reaches it by its service name, because every service is on the project's network.

```yaml
services:
  server:
    image: node:24-slim
    volumes: [../../dist:/app:ro]
    environment:
      NOTES_URL: http://notes-api:8080
    depends_on: [notes-api]
  notes-api:
    image: ghcr.io/example/notes-api:1.4
```

A backend that runs on the host is reached through Docker's host gateway:

```yaml
services:
  server:
    extra_hosts: ["host.docker.internal:host-gateway"]
    environment:
      NOTES_URL: http://host.docker.internal:8080
```

A backend must give the same answers in every run, because a record compares values. Seed it with fixed data before the run.

#### A backend that a view reaches

A view runs in the client, so what it fetches, the images it shows and the links it opens come from the client's container and not from the server's. A backend in the same file is on the project's network, which the client is on too, so the view reaches it by its service name.

A backend that another Compose project runs is on that project's network. Give that network the name `clienttests` in your `compose.yaml`. The harness puts the server and every client on the network of that name, beside the project's default network. When your file does not name one, it is an empty network of the project's own:

```yaml
networks:
  clienttests:
    name: notes_default
    external: true
```

`docker network ls` lists the names. The network must exist before the run. Services of your own join it only when their `networks` say so. Several projects can share it, one for each client: each client reaches its own project's server at `server.<project>`. On a shared network the plain name `server` can be another project's, so do not use it there.

When a view cannot reach the backend, no check names the network as the cause: the view's own report says that nothing came back. In the probe's report shape that is `host.csp_listed` as `untested`.

## expected/

`expected/` holds one file for each client surface, named `<client>-<surface>.json`: `vscode-chat.json`, `vscode-agents.json`, `claude-desktop-chat.json`, `claude-desktop-code.json`, `codex-chat.json`, `claude-code-cli.json` and `goose-chat.json`. A run writes none of them. `verify -accept` writes them from a run ([running.md](running.md#accepting-a-change)), and [records.md](records.md#the-expected-file) describes their contents.

A client surface that has an expected file must be recorded by every run of that client. A run that does not reach the surface fails.

## clienttests.env

`clienttests.env` is optional. The client's container reads it as its environment. It holds two kinds of lines:

```sh
CLIENTTESTS_HAVE=notes-api,seeded
CLIENTTESTS_VAR_NOTE_ID=17
```

- `CLIENTTESTS_HAVE` lists, separated by commas, what the run provides that scenarios may need. A scenario whose `needs` names something that is not listed is skipped, and its record says so ([scenarios.md](scenarios.md#needs)). `clienttests.env` gives every client the same list. To give one client a need that another lacks, set `CLIENTTESTS_HAVE` in the `environment` of that client's service in your `compose.yaml`, as the probe's folder does for a scenario that only some clients can run ([`probe/compose.yaml`](../../probe/compose.yaml)).
- `CLIENTTESTS_VAR_<NAME>=value` fills `${NAME}` in the scenarios, for example with an id that the seeding made ([scenarios.md](scenarios.md#variables)).

A step that seeds the backend can write this file before the run, so the scenarios use the ids that the seeding made.
