# ADR-003: The server under test runs in a container of its own, behind the relay

A consumer gives its server as one entry in the common `mcp.json` shape: a command with its arguments and environment for a stdio server, or a URL for an HTTP one. The harness writes each client's own configuration from that entry.

A stdio server runs in a container the consumer chooses, a runtime image with its source mounted or an image of its own, with the harness's relay as its entrypoint. The relay starts one server process per connection, as a client starts one per conversation, and the client is given the relay's other end as its command. An HTTP server is reached through the harness's proxy. Both log every message both ways; the record reads that log, never the server.

Any language and runtime runs this way, at the versions the consumer picks and built for Linux in its own container, and every client sees an ordinary stdio or HTTP server.

## Not chosen

- **The server inside the client's container**: closest to a client starting a local process, but the runtimes and their versions become the harness's, and a server's native modules have to be built for its image.
- **The server on the host**: the containers have to reach the host, which means firewall prompts and a host gateway, and the server runs on whatever system the host runs.
- **A built Linux binary copied into the client's container**: it serves only servers that compile to one file.
