# The GitHub Action

`action.yml` at the repository's root is a composite action. It runs a
consumer folder in the clients, one Docker Compose project per client, with
the `compose.yaml` of the action's own checkout, and fails the job when any
client's verdict fails. It decides nothing that a local run would decide
differently (ADR-004): each client's verdict is the exit code of
`clienttests client` in that client's container, as in a local run.

## Inputs

| Input | Required | Default | What it is |
|---|---|---|---|
| `folder` | yes | | The consumer folder, relative to the workspace. It holds `clienttests.json`, `mcp.json`, `compose.yaml`, `expected/` and, optionally, `clienttests.env`, as described in the README. |
| `clients` | no | `vscode codex claude-desktop claude-code` | The clients to run, separated by spaces or commas. Each name is a service in the harness's `compose.yaml`. Any other name fails the job before anything runs. |
| `image` | at any ref but a release tag | the release's image | The harness image. When the action is used at a release tag, such as `vriesdemichael/mcp-client-tests@v0.1.0`, the default is `ghcr.io/vriesdemichael/mcp-client-tests:v0.1.0`, which the release published. At a branch, a commit or a local path (`uses: ./`) there is no default, and the job fails when `image` is empty. A version tag here is `v` and three numbers, with an optional suffix such as `-rc.1`. |

## Outputs

| Output | What it is |
|---|---|
| `failed` | The clients whose verdict failed, separated by spaces. It is empty when every client passed. |

## What each step does

1. **Resolve the image, the folder and the clients.** The step picks the
   image as the `image` input describes, and pulls it when Docker does not
   have it yet. It makes the folder's path absolute and checks every client's
   name. It reads `/harness/tool-versions.env` from the image, which holds
   the version each client is pinned to, and builds the cache key from the
   chosen clients and their pinned versions. It creates `expected/` in the
   folder when the folder has none, because Compose mounts it into each
   client's container.
2. **Restore the clients from the cache** (`actions/cache/restore`), and
   **unpack the clients from the cache** when the restore found an entry.
   See [The client cache](#the-client-cache).
3. **Run the clients.** For each client, the step runs one Compose project,
   named `clienttests-<client>`:

   ```
   CLIENTTESTS_CACHE=$RUNNER_TEMP/clienttests-cache/<client> \
   docker compose --project-directory <folder> -p clienttests-<client> \
     -f $GITHUB_ACTION_PATH/compose.yaml -f <folder>/compose.yaml \
     up --no-color --exit-code-from <client> <client>
   ```

   and then `docker compose ... down`. `CLIENTTESTS_IMAGE` is the image from
   step 1. The clients run at the same time, each in a background process.
   The projects share nothing, not the network, not the cache folder and not
   the out folder, so a run takes about as long as its slowest client rather
   than the sum of all of them. Each project's output goes to
   `<folder>/out/logs/<client>.log`, and its exit code and duration in
   seconds go to `<folder>/out/logs/<client>.exit`. When every project has
   ended, the step prints each log in a group of its own. The step itself
   does not fail; the verdict comes from the exit files.
4. **Write the matrix to the job summary.** See
   [The job summary](#the-job-summary). This step sets the `failed` output.
5. **Pack the clients for the cache** and **save the clients to the cache**
   (`actions/cache/save`), when the restore found no entry for the key and
   every client was fetched.
6. **Upload the logs and screenshots of the clients that failed**
   (`actions/upload-artifact`), when any client failed. See
   [The artifact](#the-artifact).
7. **Fail when a client's verdict failed.** The step names the clients and
   exits with 1, so the job fails.

Steps 4 to 7 run even when an earlier step failed, as long as the clients
ran.

## The client cache

A client is downloaded from its vendor when its container starts (ADR-002),
which takes 15 to 45 seconds and 190 to 470 MiB for each client. The cache
keeps the downloaded clients between workflow runs.

The harness's `compose.yaml` mounts `${CLIENTTESTS_CACHE:-cache}` at `/cache`
in a client's container. When `CLIENTTESTS_CACHE` is not set, as in a local
run, that is the project's named volume `cache`. The action sets it to a
folder of its own for each client, `$RUNNER_TEMP/clienttests-cache/<client>`,
so the projects still share nothing.

The containers write the client folders as root, and some files in them
only root may read, such as the compile cache that VS Code writes into its
own folder, while Claude Desktop's `chrome-sandbox` is setuid root.
`actions/cache` reads and writes as the runner's user, so it would fail on
the first and lose the second. The action therefore caches one tar file,
`$RUNNER_TEMP/clienttests-cache.tar`, which a container from the harness
image packs and unpacks as root:

- After a restore that found an entry, a container unpacks the tar file
  into `$RUNNER_TEMP/clienttests-cache` with every owner and mode as it was,
  and the action deletes the tar file.
- After a run whose restore found no entry, the action checks that every
  client named was fetched. A container then packs the folder into the tar
  file, and `actions/cache/save` saves it. When a client was not fetched,
  for example because its vendor's download failed, nothing is saved,
  because an entry is saved once under its key and never replaced.

The cache key is `clienttests-<client>-<version>-...`, one pair for each
client the run names, with the versions that the image pins. A release that
moves a pin gives a new key, so the client is downloaded anew. The key
covers exactly the clients named, so a job that runs one client and a job
that runs all four keep separate entries.

Inside the cache folder, `clienttests fetch` keeps each client at
`<client>/<version>` and marks the folder once it has checked the download
against the pinned checksums. A later run trusts a marked folder and does not
check it again.

## The job summary

The summary has three parts:

- a table with one row for each client: its verdict (`passed`, or `failed`
  with the exit code) and how long its project ran;
- for each client that failed, a collapsed section with the verdict's lines
  from its log: the differences from the expected files, a driver that ended
  with an error, or an error from `clienttests client`;
- the matrix of every client that recorded anything, side by side, made by
  `clienttests matrix` in the image from `<folder>/out`.

## The artifact

When any client fails, the action uploads `<folder>/out/<client>` for each
client that failed, and `<folder>/out/logs`, as one artifact named
`clienttests-<job id>-<clients joined by ->`. A client's folder holds what
its run left behind: the model's log (`model.jsonl`), the server's traffic
(`tap.jsonl`), the driver's account (`driver.json`), the text each view drew
(`<scenario>-<surface>.view.txt`), screenshots (`*.png`), the client's own
logs, `runtime.json`, `records.json` and `matrix.md`. After a layout drift it
also holds `drift-*`, a screenshot and the accessibility tree at the step
that failed.

To accept a run's results as the new expected files, download the artifact,
put a client's folder at `<folder>/out/<client>`, and run `verify -accept`
with the same image, as the README describes. Accept only a change of
behaviour that is meant, and say why in the pull request (ADR-005).

## What the runner needs

- Docker Engine 28 or later, because the server's container mounts the
  relay from the harness image (`type: image`), and Docker Compose.
- `seccomp=unconfined` and `apparmor=unconfined` for Claude Desktop, which
  `compose.yaml` sets.
- Internet access, because the clients are downloaded from their vendors
  and the views of Claude Desktop and Codex are served from the vendors'
  domains.
- Room on disk for the image (about 1.9 GB) and the clients (about 1.3 GB
  for all four).

`docs/assumptions.md` lists what is known about GitHub-hosted runners.

## A consumer's workflow

A consumer keeps its folder at, for example, `tests/clients/`, with a
`compose.yaml` that builds or names its server's image. This workflow runs
all four clients on every pull request:

```yaml
name: Client tests

on:
  pull_request:
  push:
    branches: [main]

permissions:
  contents: read

jobs:
  clients:
    runs-on: ubuntu-latest
    timeout-minutes: 60
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1

      # Whatever the server's image needs before Compose builds it, such
      # as a binary built for linux/amd64.

      - uses: vriesdemichael/mcp-client-tests@v0.1.0
        with:
          folder: tests/clients
```

To run each client in a job of its own, for example to see each verdict as
its own check, give the clients as a matrix:

```yaml
jobs:
  clients:
    runs-on: ubuntu-latest
    timeout-minutes: 60
    strategy:
      fail-fast: false
      matrix:
        client: [vscode, codex, claude-desktop, claude-code]
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: vriesdemichael/mcp-client-tests@v0.1.0
        with:
          folder: tests/clients
          clients: ${{ matrix.client }}
```

The harness's own workflow, `.github/workflows/clients.yml`, builds the image
from the repository's source and runs the action from the checkout:

```yaml
      - name: Build the harness image from this source
        run: docker build -f image/Dockerfile -t clienttests:ci .

      - name: Run the clients
        uses: ./
        with:
          folder: example
          image: clienttests:ci
```

## Changing the action

- Pin every third-party action by its full commit SHA, with the version in
  a comment, as `.github/workflows/ci.yml` does.
- Pass inputs and step outputs to a `run` step through `env`, never by
  writing `${{ ... }}` inside the script, so a value cannot become shell
  code.
- A change to `action.yml` runs in `.github/workflows/clients.yml` on its
  pull request, because that workflow uses the action from the checkout.
  A release tag's default image cannot be tried before a release exists.
