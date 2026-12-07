# ADR-009: Go for the harness, the drivers where their automation is strongest

The harness is one Go program: the scripted model, the relay and the proxy, the waits, the record, `verify` and the pins. It builds to one static Linux binary, which runs as the relay in any consumer's server container (ADR-003) without needing a runtime there, whatever language the server is in. Each driver runs inside the image and is written where its client's automation is strongest: Playwright, in Node or Python, for a client reached over a debugging port, and Python for the accessibility tree. A driver only drives. It calls the binary for the model, the waits and its account of what ran, so judging a run stays in one place.

## Not chosen

- **TypeScript for everything**: closest to most MCP Apps servers, but the relay would need Node in every consumer's server container, and the accessibility tree has no usable Node binding.
- **Python for everything**: it has bindings for both Playwright and the accessibility tree, but the relay would need Python in every consumer's server container.
- **Go for the drivers**: no maintained Playwright, and no accessibility bindings.
