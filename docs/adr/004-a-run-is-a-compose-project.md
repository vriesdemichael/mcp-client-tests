# ADR-004: A run is a Compose project, and the GitHub Action wraps it

A run is a Docker Compose project on one network. It holds the client, the consumer's server and backend, and the verdict, which is the comparison of the run with the consumer's expected results (ADR-005). Each project runs one client, so parallel runs share nothing, not even the client cache. Everything a run asks of the machine is in the Compose file the release ships: the sandbox setting a client needs, the mounts, the cache volume and the environment. The consumer adds its server and backend in a Compose file of its own beside it.

Any machine or CI with Docker Compose runs it the same way. The GitHub Action fetches the release's Compose file, restores the client cache, and runs one project per client. It publishes the matrix, the table of what each client did, to the job summary, and on a failure it publishes the logs and screenshots. It decides nothing that a local run would decide differently.

## Not chosen

- **A binary on the host that drives Docker**: what it asks of the host is in code a consumer never reads, and it is one more thing to install.
- **A container that starts the others through the Docker socket**: it hands the harness control of the host's Docker.
