# ADR-009: Go for the harness, the drivers where their automation is strongest

The harness is one Go program: the scripted model, the relay and proxy, the waits, the record, `verify` and the pins. It builds to one static binary with nothing for a consumer to install, whatever language their server is in. A driver runs inside the image and is written where its client's automation is strongest: Playwright, in Node or Python, for a client reached over a debugging port, and Python for the accessibility tree. A driver only drives: it calls the binary for the model, the waits and its account of what ran, so judging a run stays in one place.

## Not chosen

- **TypeScript for everything**: closest to most MCP Apps servers, but the binary would need Node on every machine, and the accessibility tree has no usable Node binding.
- **Go for the drivers**: no maintained Playwright, and no accessibility bindings.
