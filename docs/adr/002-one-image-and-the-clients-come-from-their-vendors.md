# ADR-002: One image; each client comes from its vendor when a run starts

The harness ships one image per release: its binary, every client's driver, and the system the clients need (a display, the accessibility stack, the libraries Electron apps load), with no client inside. A run names its client; the container downloads that client from its vendor at the version the release pins, checks it against the publisher's checksum, and keeps it in a cache volume for the next run. The scripted model runs in the client's container, beside the driver that waits on it. The same image runs the verdict and supplies the relay (ADR-003).

The clients are proprietary, so an image with one inside is not ours to publish, while downloading a client from its vendor is what every user of it does. One image gives every machine and CI the same environment, so an expected value changes only when the server or a client did.

## Not chosen

- **An image per client**: more to build and release for system packages the clients nearly share.
- **Client images built on the user's machine**: minutes per client before a first run, from files the user has to keep.
- **Clients installed on the CI runner itself**: quicker on a throwaway runner, but a second path whose results differ from a local run, and on a person's machine it changes the clients they use.
- **The model in a container of its own**: the driver waits on the model's log after every step; in one container that log is a local file.
