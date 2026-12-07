# ADR-002: One image; each client comes from its vendor when a run starts

The harness ships one image per release. It holds the harness's binary, every client's driver, and the system the clients need (a display, the accessibility stack, the libraries Electron apps load), but no client. A run names its client, and the container downloads that client from its vendor at the version the release pins, checks it against the checksums pinned with that version (ADR-008), and keeps it in a cache volume for the next run. The scripted model runs in the client's container, beside the driver that waits on it. The same image runs the verdict and supplies the relay (ADR-003).

The clients are proprietary, so an image with one inside is not ours to publish, while downloading a client from its vendor is what every user of it does. One image gives every machine and every CI the same environment, so an expected value changes only when the server or a client changed.

## Not chosen

- **An image per client**: more to build and release, for system packages the clients nearly all share.
- **Client images built on the user's machine**: minutes per client before a first run, from files the user has to keep.
- **Clients installed on the host or the CI runner**: quicker on a throwaway runner, but it is a second way to run whose results differ from a local run, and on a person's machine it changes the clients they use.
- **The model in a container of its own**: the driver waits on the model's log after every step, and in one container that log is a local file.
