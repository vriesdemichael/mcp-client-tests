# The GitHub Action

`action.yml` at the repository's root is a composite action. It runs a
consumer folder in the clients, one Docker Compose project per client, and
fails the job when any client's verdict fails. It decides nothing that a
local run would decide differently (ADR-004): each client's verdict is the
exit code of `clienttests client` in that client's container, as in a local
run.

## Which Compose file and which image

- **At a release tag**, such as `vriesdemichael/mcp-client-tests@v0.1.0`,
  the action downloads that release's `compose.yaml` asset from
  `https://github.com/<action repository>/releases/download/<tag>/compose.yaml`.
  In that file every `${CLIENTTESTS_IMAGE:?...}` reads
  `${CLIENTTESTS_IMAGE:-ghcr.io/vriesdemichael/mcp-client-tests:<tag>@sha256:<digest>}`,
  so the file names the released image by its digest. The action leaves
  `CLIENTTESTS_IMAGE` unset, because a set variable would replace the pinned
  image, unless the `image` input is given.
- **At any other ref**, a branch, a commit or a local path (`uses: ./`), the
  action uses the `compose.yaml` of its own checkout
  (`$GITHUB_ACTION_PATH/compose.yaml`), and the `image` input is required.
  It sets `CLIENTTESTS_IMAGE` to that input.

A release tag here is `v` and three numbers without leading zeros, the same
tags a release is made from ([releases.md](releases.md#what-a-release-contains)).
The action reads it from `github.action_ref`.

## Inputs

| Input | Required | Default | What it is |
|---|---|---|---|
| `folder` | yes | | The consumer folder, relative to the workspace. It holds `clienttests.json`, `mcp.json`, `compose.yaml`, `expected/` and, optionally, `clienttests.env` ([consumer-folder.md](consumer-folder.md)). |
| `clients` | no | `vscode codex claude-desktop claude-code goose` | The clients to run, separated by spaces or commas. Each name is a service in the harness's `compose.yaml`. Any other name fails the job before anything runs. |
| `image` | at any ref but a release tag | the image the release's `compose.yaml` names | The harness image. See [Which Compose file and which image](#which-compose-file-and-which-image). |
| `artifact` | no | `clienttests-<job id>-<clients joined by ->` | The name of the artifact that the run uploads. Give one when a job runs the action more than once, or in a matrix: GitHub refuses a second artifact of the same name in a workflow run, and every leg of a matrix has the same job id. |

## Outputs

| Output | What it is |
|---|---|
| `failed` | The clients whose verdict failed, separated by spaces. It is empty when every client passed. |

## What each step does

1. **Resolve the image, the folder and the clients.** The step picks the
   Compose file and the image as described above, and pulls the image when
   Docker does not have it yet. It makes the folder's path absolute and
   checks every client's name. It reads `/harness/tool-versions.env` from
   the image, which holds the version each client is pinned to, and builds
   the cache key from the chosen clients and their pinned versions. It
   creates `expected/` in the folder when the folder has none, because
   Compose mounts it into each client's container. Last, it checks the
   folder with `clienttests check`, and stops the job when the check names
   a problem, such as a misspelt field in `clienttests.json`, so a mistake
   costs seconds instead of a run ([scenarios.md](scenarios.md#checking-the-file)).
2. **Let Claude Desktop's sandbox create user namespaces**, on a
   GitHub-hosted Linux runner when Claude Desktop is among the clients.
   Claude Desktop's sandbox creates user namespaces. Ubuntu 24.04, which
   `ubuntu-latest` runs, lets a process do that only when an AppArmor profile
   allows it (`kernel.apparmor_restrict_unprivileged_userns=1`), and no
   profile a container runs under does, so the app stops at its start with
   "Failed to move to new namespace". The step sets the setting to 0 with
   `sudo sysctl`. A GitHub-hosted runner is a machine for one job, so the
   change ends with the job. On a self-hosted runner the step does nothing,
   and the setting is the owner's to change.
3. **Restore the clients from the cache** (`actions/cache/restore`), and
   **unpack the clients from the cache** when the restore found an entry.
   See [The client cache](#the-client-cache).
4. **Run the clients.** For each client, the step runs one Compose project,
   named `clienttests-<client>`:

   ```
   CLIENTTESTS_CACHE=$RUNNER_TEMP/clienttests-cache/<client> \
   docker compose --project-directory <folder> -p clienttests-<client> \
     -f <the Compose file> -f <folder>/compose.yaml \
     up --no-color --exit-code-from <client> <client>
   ```

   and then `docker compose ... down`. The clients run at the same time,
   each in a background process. The projects share nothing, not the
   network, not the cache folder and not the out folder, so a run takes
   about as long as its slowest client rather than the sum of all of them.
   Each project's output goes to `<folder>/out/logs/<client>.log`, and its
   exit code and duration in seconds go to `<folder>/out/logs/<client>.exit`.
   When every project has ended, the step prints each log in a group of its
   own. The step itself does not fail; the verdict comes from the exit files.
5. **Judge the clients and make the report.** The step reads each
   client's verdict from its exit file, makes the matrix with
   `clienttests matrix`, and makes `<folder>/out/report.html` with
   `clienttests report` ([running.md](running.md#the-report)), both in the
   image and as the runner's user. Each client's container has given its
   run's folder to that user ([running.md](running.md#the-runs-folder)), so
   a later step of the job can read, change and remove everything under
   `<folder>/out` without `sudo`. It sets the `failed` output.
6. **Pack the clients for the cache** and **save the clients to the cache**
   (`actions/cache/save`), when the restore found no entry for the key and
   every client was fetched.
7. **Upload the report, the records and the folders of the clients that failed**
   (`actions/upload-artifact`), after every run. See
   [The artifact](#the-artifact).
8. **Write the job summary.** See [The job summary](#the-job-summary). The
   summary is written after the upload, because it links to the artifact.
9. **Fail when a client's verdict failed.** The step names the clients and
   exits with 1, so the job fails.

Steps 5 to 9 run even when an earlier step failed, as long as the clients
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
that runs them all keep separate entries.

Inside the cache folder, `clienttests fetch` keeps each client at
`<client>/<version>` and marks the folder once it has checked the download
against the pinned checksums. A later run trusts a marked folder and does not
check it again.

## The job summary

The summary has five parts:

- a table with one row for each client: its verdict (`passed`, or `failed`
  with the exit code) and how long its project ran;
- a sentence that says that the screenshot of each scenario is in
  `report.html` in the artifact, with a link to the artifact and to the
  run's page, which lists the run's artifacts. A job summary cannot show an
  image from an artifact, so the screenshots are only in the report;
- for each client that failed, a collapsed section with the verdict's lines
  from its log: the differences from the expected files, a driver that ended
  with an error, or an error from `clienttests client`;
- for each client whose run gives notes that its expected files lack or word
  otherwise, passed or failed, a collapsed section that names them, at most
  100. They are no difference
  ([records.md](records.md#the-expected-file) says when `verify` names a note);
- the matrix of every client that recorded anything, side by side, made by
  `clienttests matrix` in the image from `<folder>/out`.

## The artifact

After every run, passed or failed, the action uploads one artifact named
`clienttests-<job id>-<clients joined by ->`, or as the `artifact` input
names it. It holds:

- `report.html`, the report of every client that recorded anything: each
  client surface's verdict and differences, and each scenario's image of
  its last view, its screenshot, the text its views drew, and its checks.
  The images are inside the file, so it opens in a browser once the artifact's zip file is unpacked.
  [running.md](running.md#the-report) describes it.
- `logs/`, the output of each client's Compose project, and its exit file.
- `<client>/`, the run's folder of each client that failed. Of a client that
  passed it holds `records.json` alone, which is what `verify -accept` reads.

A failed client's folder holds what
its run left behind: the model's log (`model.jsonl`), the server's traffic
(`tap.jsonl`), the driver's account (`driver.json`), the text each view drew
(`<scenario>-<surface>.view.txt`), screenshots (`*.png`), the client's own
logs, `runtime.json`, `records.json` and `matrix.md`. After a layout drift it
also holds `drift-*`, a screenshot and the accessibility tree at the step
that failed.

To accept a run's results as the new expected files, download the artifact,
put a client's folder at `<folder>/out/<client>`, and run `verify -accept`
with the same image, as the README describes. A client that passed can be
accepted too, which writes what the verdict does not compare, such as the
notes, into an expected file that lacks them. Accept only a change of
behaviour that is meant, and say why in the pull request (ADR-005).

## What the runner needs

- Docker Engine 28 or later, because the server's container mounts the
  relay from the harness image (`type: image`), and Docker Compose.
- `seccomp=unconfined` and `apparmor=unconfined` for Claude Desktop, which
  `compose.yaml` sets, and user namespaces that a container may create:
  on Ubuntu 23.10 and later, `kernel.apparmor_restrict_unprivileged_userns=0`.
  The action sets it on a GitHub-hosted runner, and leaves it to the owner
  of any other runner.
- Internet access, because the clients are downloaded from their vendors
  and the views of Claude Desktop and Codex are served from the vendors'
  domains.
- Room on disk for the image (about 1.9 GB), the clients (about 4.2 GB for
  all five once unpacked), and the cache's tar file, which is as large again
  while it is packed or unpacked.

`docs/assumptions.md` lists what is known about GitHub-hosted runners.

## A consumer's workflow

A consumer keeps its folder at, for example, `tests/clients/`, with a
`compose.yaml` that builds or names its server's image. This workflow runs
every client on every pull request:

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
        client: [vscode, codex, claude-desktop, claude-code, goose]
    steps:
      - uses: actions/checkout@3d3c42e5aac5ba805825da76410c181273ba90b1 # v7.0.1
      - uses: vriesdemichael/mcp-client-tests@v0.1.0
        with:
          folder: tests/clients
          clients: ${{ matrix.client }}
```

The harness's own workflow, `.github/workflows/clients.yml`, builds the image
from the repository's source and runs the action from the checkout, once for
the example server and once for the probe, each in a job of its own:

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
  The release tag's path, which downloads the release's `compose.yaml`,
  runs only once a release exists.

## How often a run fails without a change

Each night the harness's workflow `.github/workflows/rounds.yml` runs the
example server and the probe in every client five times from main, and tries
nothing again. A round that fails there failed without a change to the
source, for a reason of the harness's or a client's own. The summary of the
workflow's newest run, on the repository's
[Actions page](https://github.com/vriesdemichael/mcp-client-tests/actions/workflows/rounds.yml),
gives for each client the rounds that ran and passed, why each failed round
failed, and what `clienttests stability` says of the rounds together. Read it
before you decide that a red run of yours is the harness's doing.
