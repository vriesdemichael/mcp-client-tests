# ADR-008: A release is a tested set of client versions

The harness pins each client to a version, with the checksums its publisher gives for that version's files (`.github/tool-versions.env`), and a release carries those pins. A drift check tries each client's newest release against the harness's own test server and moves the pin when it passes. A consumer gets new clients by updating the harness, and its own client tests then show what the new clients change for its server.

A release says which checks it adds, drops or changes, because consumers accept their expected files again for those checks.

## Not chosen

- **Pins in each consumer**: every client release would be tested and moved once per consumer.
- **The newest client at run time**: a failure could come from a client's new release instead of the change under test.
