# ADR-003: The server under test runs in a container of its own, behind the relay

A consumer gives its server as one entry in the common `mcp.json` shape: a command with its arguments and environment for a stdio server, or a URL for an HTTP server. The harness writes each client's own configuration from that entry.

A stdio server runs in a container the consumer chooses, either a runtime image with the server's source mounted or an image of its own, with the harness's relay as its entrypoint. The relay starts one server process for each connection, as a client starts one for each conversation. Before a run it tries the server once, and a server that does not start stops the run with the reason, so that no scenario waits on a server that is not there. The client's command is the relay's client end, which connects to the server's container over the Compose network. An HTTP server is reached through the harness's proxy. The relay and the proxy log every message in both directions, and the record is made from that log, without changing the server.

Any language and runtime runs this way, at the versions the consumer picks and built for Linux in the consumer's own container, and every client sees an ordinary stdio or HTTP server.

## Not chosen

- **The server inside the client's container**: closest to a client starting a local process, but the runtimes and their versions become the harness's, and a server's native modules have to be built for the harness's image.
- **The server on the host**: the containers have to reach the host, which means firewall prompts and a host gateway, and the server runs on whatever system the host runs.
- **A built Linux binary copied into the client's container**: it serves only servers that compile to one file.
