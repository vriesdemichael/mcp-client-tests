# ADR-008: A release is a tested set of client versions

The harness pins each client to a version and its publisher's checksum (`.github/tool-versions.env`), and a release carries those pins. A drift check tries each client's newest release against the harness's own test server and moves the pin when it passes. A consumer gets new clients by updating the harness, and its own client tests then show what the new clients change for its server.

A release says which checks it adds, drops or changes, since consumers accept their expected files again for those.

## Not chosen

- **Pins in each consumer**: every client release tested and moved once per consumer.
- **The newest client at run time**: a failure would be a client's new release, not the change under test.
