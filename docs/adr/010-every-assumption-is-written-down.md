# ADR-010: Every assumption is written down

What the harness assumes of a server, its views and tools, a client and the machine is listed in [docs/assumptions.md](../assumptions.md), each with its status: a limit, a limit to lift, or not yet known. A change that adds an assumption, lifts one, discovers one that was not written down, or settles an unknown one updates that list in the same pull request.

An assumption that no one wrote down turns into a wrong result in a setup that no one tried, and a consumer can only judge what the harness says.

## Not chosen

- **Assumptions in code comments**: a consumer deciding whether the harness fits never reads them.
