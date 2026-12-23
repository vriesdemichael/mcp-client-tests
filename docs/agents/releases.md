# Releases

This page says what a release of the harness contains, how a release is made, how its note is written and checked, and what a consumer does when it upgrades. A consumer is a server's repository that runs the harness against its own server. The rules behind a release are in [ADR-002](../adr/002-one-image-and-the-clients-come-from-their-vendors.md) (one image), [ADR-004](../adr/004-a-run-is-a-compose-project.md) (a run is a Compose project) and [ADR-008](../adr/008-a-release-is-a-tested-set-of-client-versions.md) (a release is a tested set of client versions).

## What a release contains

A release is made from a version tag `vX.Y.Z` on a commit on `main`. Each of X, Y and Z is a number without leading zeros. A tag with anything after the patch number, such as `v1.2.0-rc.1`, is refused.

A release publishes four things:

- **The image**, `ghcr.io/vriesdemichael/mcp-client-tests:<tag>`, where `<tag>` is the git tag exactly, for example `ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0`. It is built for linux/amd64 only, from `image/Dockerfile`. It holds the harness's binary, every client's driver and the pins, but no client. No `latest` tag is published, so a consumer always names the release it runs.
- **The probe's image**, `ghcr.io/vriesdemichael/mcp-client-tests-probe:<tag>`, built for linux/amd64 and linux/arm64 from `probe/Dockerfile`. It is the probe's server alone, for hosting the client check ([the probe's README](../../probe/README.md#the-client-check)). It has no `latest` tag either, so a host that follows version tags takes each release. Over HTTP the server logs every request to stderr, one JSON object a line, and never a session id, a credential or what a tool was given or answered; `-quiet` turns the log off ([the request log](../../probe/README.md#the-request-log)).
- **The GitHub release** for the tag. Its title is the tag. Its text is the tag's hand-written note, followed by two sections that the release writes itself: `## Client versions`, a table of the client versions the release pins, and `## The image`, the image's name with its digest. Its assets are these files:
  - `compose.yaml`: the repository's `compose.yaml`, with the image named by its digest as the default of `CLIENTTESTS_IMAGE`. A consumer runs this file with `docker compose`, and the GitHub Action fetches it (ADR-004).
  - `tool-versions.env`: the pins, each client's version with the checksums of its files (ADR-008).
  - `mcp-client-tests-probe-<os>-<arch>.mcpb`, six files: the probe as an MCP bundle, which a person installs in a client of their own, for Windows, macOS and Linux on amd64 and arm64 ([The probe's bundles](#the-probes-bundles)).
  - `mcp-client-tests-probe.sha256`: the SHA-256 checksum of each bundle, in the form `sha256sum --check` reads.
- **The probe's entry in the official MCP registry**, `io.github.vriesdemichael/mcp-client-tests-probe`, at the release's version. It names each bundle by its address among the release's assets and its checksum ([The probe in the MCP registry](#the-probe-in-the-mcp-registry)).

In the released `compose.yaml`, every place that names the image reads like this:

```yaml
image: ${CLIENTTESTS_IMAGE:-ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0@sha256:<64 hex digits>}
```

Docker pulls the image by its digest and ignores the tag in front of it, which is there for people to read. So every run of one release uses the same image, even if someone pushed another image under the same tag later. When `CLIENTTESTS_IMAGE` is set, it replaces the default. That lets a person run a local build of the harness with the released file, but it also means that a `CLIENTTESTS_IMAGE` left over in a shell or a CI's environment silently replaces the released image.

The repository's own `compose.yaml` has `${CLIENTTESTS_IMAGE:?name the harness image}` in those places, so a run from the repository must name its image. Only the released file has a default.

## How the pins move

A client's pin moves to its vendor's newest release only after that release has run the harness's own consumer folders and measured what their expected files hold, apart from the client's version. This is the drift check of ADR-008. The workflow `.github/workflows/drift.yml` runs it on the first day of each month at 05:17 UTC, and when a person starts it from the repository's Actions tab (`workflow_dispatch`).

The workflow has three jobs:

| Job | What it does |
|---|---|
| `bump` | Copies the pins file and runs `go run . pins bump -pins <copy>`. That asks each publisher for its newest release, writes it into the copy with the checksums the publisher gives for it, and prints a line `client NAME old new` for each pin it moved. When no pin moved, the workflow ends here, and the job summary says so. |
| `run` | Runs once for each consumer folder that `FOLDERS` names at the top of the workflow: `example` and `probe`. It moves the checkout with `go run . drift move -to <copy> <folders>`, builds the image, and runs the moved clients in the folder through the action in this repository (`uses: ./`), as `clients.yml` does. It uploads the folder's `out/` as the artifact `drift-out-<folder>`. A client that differs does not fail this job. An image that does not build does, and then the workflow fails and opens nothing. |
| `report` | Judges every moved client with `go run . drift report`, writes the text of the pull requests to the job summary, and opens them, as described below. |

`drift move` does these things in the checkout for each client whose pin moves:

- **The pin**, its version and its checksums, taken from the copy, so it needs no network.
- **The client's version in each folder's expected files.** It writes the new version in place of the old one in the file's `version`, and in every check's value where the old version stands as a version of its own, such as `claude-code 2.1.337` in "Client starts the server". Where the old version is part of a longer number, the value stays as it is.
- **The version of a part of the client**, where the client gives one at `initialize`. Codex gives the name and version of its MCP client there, such as `codex-mcp-client 0.176.0-alpha.10`, which is not the pin's version, so the step above does not move it. Once the new version has run in `<folder>/out/<client>`, `drift move` writes the value that the run gave in "Client starts the server" (`connection.initialize`) in place of the expected one. It does so only when both values are a name and a version, the name is the same, the check's status is the same, and the check is not compared by status. A version here is the value's last word, and starts with a digit. Before the client has run, as in the job `run`, the value stays as it is; the job `report` has the runs' folders, so the pull requests hold the new value. The old value stays in the history with the old version's file.
- **The client's layout file**, `clients/<client>/layout-<old>.json`. It renames the file to `layout-<new>.json` and sets its `release` to the new version. A client that has a layout file for the new version keeps it.
- **The old version's results**, in a folder that keeps a history, as `probe/` does. Before it writes the new version into an expected file, it copies the file, unchanged, to `<folder>/history/<client>/<old>/` ([The history of earlier client versions](records.md#the-history-of-earlier-client-versions)). The site's compatibility pages show those results beside the pinned ones ([View compatibility](../compatibility/README.md)).
- **The pictures**, in a folder that keeps them, as `probe/` does. The old pictures go to the history beside the old expected file, and the pictures of the new version's run in `<folder>/out/<client>` take their place, at one pixel to a CSS pixel ([The pictures of each client surface](records.md#the-pictures-of-each-client-surface)). Before the client has run, as in the job `run`, there are no such pictures, and the surface is left without them; the job `report` has the runs' folders from their artifacts, so the pull requests hold the new pictures.

The version in an expected file is a fact about the client, not about the server. Moving it this way accepts the one difference that a pin move is known to make, with the pin move as the reason in the pull request, as ADR-005 asks of every accepted difference. The version of a part is the same kind of fact: a new release of the app carries a new release of its part. The value is not compared by status instead, because the expected files and the compatibility pages would then hold a version that no run checks. Everything else in the expected files is compared as it is, so any other difference is reported: another name at `initialize`, another status, or any other check. The verdict itself does not change: `verify` and `clienttests client` still fail on a different client version.

`drift report` judges each moved client in each folder against `<folder>/expected`, with the version moved in the same way, and the version of a part too. A client passes when it recorded at least one client surface in every folder, nothing differs, and the action's verdict for it was 0.

The action's verdict is the exit code of the client's container, which judged the run against the expected files as `drift move` left them before the run. A part's new version is a difference there, so the container ends with 1. `drift report` takes that 1 as a pass only when all of these hold: a part's version moved, nothing else differs, the client's log holds the line `clienttests verify: N difference(s) in ...` with one difference for each surface whose part's version moved, in those surfaces alone, and the log holds none of the lines that say why a run failed. Any other exit code but 0 is a failure. The pull request for the clients that passed names each part's version that moved, old and new. The workflow then opens these pull requests into `main`:

- **For the clients that passed**: one pull request from the branch `drift/pins`, with the moves of those clients alone. The workflow writes the branch anew from `main` on every run. When the pull request is open already, the workflow updates its title and text.
- **For each client that differed**: a draft pull request of its own, from the branch `drift/<client>-<version>`, with that client's move. Its text says what differed in each folder: the differences, the lines of the log that say why the run failed, the names of the `drift-*` files of a layout drift, and the new version's matrix. The artifact `drift-out-<folder>` of the run holds the files themselves. The workflow makes this branch once for each version and never writes to it again, because a person fixes the difference there. The fix is a layout file repaired from a calibrate run ([clients.md](clients.md#layout-files)), a change that is meant and accepted with `verify -accept` and its reason, or a fix to the harness.

A client that differs gets a draft pull request rather than an issue, because the fix has to land together with the pin move, the moved versions and the renamed layout file, and the branch already holds them.

A client may have had several releases since the check last ran, and a draft then does not say which of them changed what differs. Try the releases in between, each with `pins set` as [The drift check on your machine](#the-drift-check-on-your-machine) describes, to find the first that differs. The newest release that is run as a consumer runs it every day ([The newest release, every day](#the-newest-release-every-day)) finds a published release that stops working in between.

The workflow pushes the branches and opens the pull requests with the token of a GitHub App, the drift App, because GitHub starts no workflow for a push or a pull request made with the workflow's own token, `GITHUB_TOKEN`. With the App's token, CI runs on the drift pull requests like on any other. The App needs Contents and Pull requests, read and write, on this repository. Its client ID is the repository variable `DRIFT_APP_CLIENT_ID`, and its private key the secret `DRIFT_APP_PRIVATE_KEY`.

Without them, the workflow uses `GITHUB_TOKEN` and warns that CI will not start: a person closes each pull request and reopens it, or pushes to its branch, to run CI. That token opens a pull request only when the repository's setting "Allow GitHub Actions to create and approve pull requests" is on. When it is off, the workflow still pushes the branch, and writes a warning with the link that opens the pull request by hand.

On a pull request that changes `drift.go`, `pins.go`, `action.yml` or the workflow, the workflow runs the same jobs, but it pushes no branch and opens no pull request. The text it would have used is in the job summary of `report`.

### The drift check on your machine

Every step runs locally from a checkout of mcp-client-tests. `drift move` changes `.github/tool-versions.env`, so give `drift report` a copy of the pins that the moves start from:

```bash
cp .github/tool-versions.env /tmp/pinned.env
cp .github/tool-versions.env /tmp/newest.env
go run . pins bump -pins /tmp/newest.env
go run . drift move -to /tmp/newest.env example
docker build -f image/Dockerfile -t clienttests:drift .
# Run each moved client in example/ as running.md says, with CLIENTTESTS_IMAGE=clienttests:drift.
go run . drift report -pins /tmp/pinned.env -to /tmp/newest.env -out /tmp/report example
```

To try a version that is not the newest, move the copy with `go run . pins set -pins /tmp/newest.env NAME=version` in place of `pins bump`. A local run has no `out/logs/<client>.exit`, which the action writes, so `drift report` judges it by its records alone.

## How a release is made

A person makes a release in three steps: a pull request with the note, the tag, and a pull request that has the daily run and the README use the new release. The GitHub Marketplace lists the release without a step of its own ([The listing on the GitHub Marketplace](#the-listing-on-the-github-marketplace)).

1. **Write the note.** Add `docs/releases/vX.Y.Z.md` to `main` by pull request. CI's step "Release notes" runs `go run . release check`, which checks the form of every note in `docs/releases/`, so a note in the wrong form fails its pull request and not the release.
2. **Push the tag** on the commit on `main` that the release is made from, usually the merge of the note's pull request:

   ```bash
   git fetch origin main
   git tag -a v1.2.0 -m v1.2.0 origin/main
   git push origin v1.2.0
   ```
3. **Move the daily run and the README to the release.** Once the release is published, write its tag in `.github/workflows/released.yml`, in `env.RELEASE` and in the action's ref, and in the workflow that README.md shows, by pull request. A test fails when the three differ. That pull request runs the release as a consumer does ([The newest release, every day](#the-newest-release-every-day)).

Pushing the tag starts the workflow `.github/workflows/release.yml`. Its jobs are below. `image`, `probe` and `bundle` each wait for `check`, `release` waits for those three, and `registry` for `release`. A job that fails stops the jobs that wait for it.

| Job | Permissions | What it does |
|---|---|---|
| `check` | `contents: read` | Fails when the tag's commit is not on `main`, or when a release for the tag exists. Runs `go vet` and `go test -race`. Runs `go run . release notes -tag <tag>`, which fails when the tag is not `vX.Y.Z`, when `docs/releases/<tag>.md` is missing, or when the note is not in the form below. Runs `go run . pins check`, which fails when a publisher no longer lists a pinned version's files with the pinned checksums. |
| `image` | `contents: read`, `packages: write` | Builds the image from scratch (`docker build --pull --no-cache`), with the labels below. Then, for every client service in `compose.yaml`, it runs `clienttests fetch <client>` in the new image, which downloads the pinned client from its vendor and checks every file against the pinned checksums. Only then does it log in to GHCR with the workflow's token, push the image under the tag, and read the image's digest back from the registry. |
| `probe` | `contents: read`, `packages: write` | Builds the probe's image for linux/amd64 and linux/arm64 with the tag as its version, and pushes it to GHCR. |
| `bundle` | `contents: read` | Runs `.github/probe-bundle.sh <tag> dist/bundle`, which builds the probe's server for every platform with the tag as its version, packs each bundle, writes their checksums and the registry's entry, and starts the server from the bundle for linux/amd64. It keeps the folder as the run's artifact `probe-bundles`, and publishes nothing. |
| `release` | `contents: write` | Writes `compose.yaml` with `.github/release-compose.sh`, writes the release's text with `go run . release notes -tag <tag> -image <image>`, takes the bundles from the artifact and checks them against their checksums, and creates the GitHub release with `gh release create`, with `compose.yaml`, `tool-versions.env`, the bundles and their checksums as assets. |
| `registry` | `id-token: write` | Downloads the registry's publisher, `mcp-publisher`, at the version the workflow pins, and checks it against the checksum pinned beside it. Runs `mcp-publisher login github-oidc` and `mcp-publisher publish` with the `server.json` from the artifact. It runs in this repository alone, not in a fork. |

Nothing is published before the `image` job's push. So when `check` fails, or the build fails, or a client cannot be downloaded, nothing exists yet. Delete the tag, fix the cause on `main` by pull request, and push the tag again on the new commit:

```bash
git push origin :refs/tags/v1.2.0
git tag -d v1.2.0
```

When the `release` job fails after the image was pushed, run the failed job again from the workflow's page. The image keeps its digest, and the job writes the release from it. A job that runs again uses the workflow as the tag holds it, so when the cause is in the workflow or the source, that does not help. Then fix the cause on `main` by pull request, and delete the tag and push it again as above. No release names the first image by its digest yet, and the new run pushes the tag's images anew.

When the `registry` job fails, the release exists and is complete but for the registry's entry. Run the failed job again from the workflow's page; it publishes the same `server.json` from the run's artifact, which GitHub keeps for seven days. The registry refuses a version it already holds, so a job that failed after the registry accepted the entry fails again with that message, and nothing is left to do.

A published release is never made again. When it is wrong, make a new release with a new version. The `check` job refuses a tag whose release exists, for this reason.

### The image's labels

The `image` job sets these labels, so that GHCR links the package to the repository and shows its description:

| Label | Value |
|---|---|
| `org.opencontainers.image.source` | `https://github.com/vriesdemichael/mcp-client-tests` |
| `org.opencontainers.image.url` | the same |
| `org.opencontainers.image.revision` | the tagged commit |
| `org.opencontainers.image.version` | the tag |
| `org.opencontainers.image.created` | the tagged commit's time, so it does not change when the job runs again |
| `org.opencontainers.image.title` | `mcp-client-tests` |
| `org.opencontainers.image.description` | one sentence about the harness |
| `org.opencontainers.image.licenses` | `Apache-2.0` |

### The probe's bundles

A bundle is the probe's server and a manifest in a zip archive, an `.mcpb`, in the format of [modelcontextprotocol/mcpb](https://github.com/modelcontextprotocol/mcpb) ([the probe's README](../../probe/README.md#the-bundle)). `go run . release bundle` makes them from `probe/`:

- It builds the server for each platform with `CGO_ENABLED=0`, `-trimpath` and `-ldflags "-s -w -X main.version=<tag>"`, so the server names the release in the first line it writes, as the probe's image does.
- It writes `probe/manifest.json` into each bundle with the version (the tag without its `v`), the server's file on that platform and the platform's operating system.
- It gives every file in a bundle the same time, so the same commit and the same Go release pack to the same bytes.
- It writes `probe/server.json` beside the bundles with the version and, for each bundle, its address `https://github.com/<repository>/releases/download/<tag>/<file>` and its checksum.

The bundles are not signed. A bundle's manifest is checked in three ways: a test compares its tools with the tools the server lists (`probe/guided_test.go`), a test checks every platform's manifest against a copy of the format's schema (`bundle_test.go`, `testdata/release/mcpb-manifest-v0.3.schema.json`), and on pull requests the format's own tool reads each manifest (`mcpb validate`).

No run installs a bundle in a client. After a change to `probe/manifest.json`, or to how a bundle is packed, install one bundle by hand in Claude Desktop and see that the probe's card is drawn, and put the picture in the pull request.

### The probe in the MCP registry

The [official MCP registry](https://registry.modelcontextprotocol.io) lists a server by a `server.json`. The probe's is `probe/server.json`, and its name, `io.github.vriesdemichael/mcp-client-tests-probe`, is in the namespace of the repository's owner on GitHub.

The registry gives that namespace to a workflow run of a repository of that owner: `mcp-publisher login github-oidc` asks GitHub for the run's OIDC token, and the registry exchanges it for a token of its own that may publish `io.github.<owner>/*` for a few minutes. So the job needs `id-token: write` and nothing else: no secret, no account and no person. Any workflow in a repository of the owner can do the same, which is what the namespace means.

For a bundle the registry asks that its address is a release asset on github.com over https, that the address holds `mcp`, and that the package carries the file's SHA-256 (`fileSha256`). It asks for the address when the entry is published, so the job runs after the release exists. It does not download the bundle or check the checksum; a client that installs from the registry does.

The registry takes each version once, and what it holds for a version cannot be changed. That matches a release, which is never made again.

To move the publisher to a newer release, write its tag in `MCP_PUBLISHER_VERSION` in the workflow and the SHA-256 of `mcp-publisher_linux_amd64.tar.gz` in `MCP_PUBLISHER_SHA256`. The registry's release gives that checksum:

```bash
gh api repos/modelcontextprotocol/registry/releases/tags/v1.8.38 \
  --jq '.assets[] | select(.name == "mcp-publisher_linux_amd64.tar.gz") | .digest'
```

A publisher that is too old for the registry fails with `invalid audience`. When the registry asks for a newer `server.json` schema, change `$schema` in `probe/server.json` and replace `testdata/release/server-2025-12-11.schema.json` with the schema it names; a test fails when the two differ.

Other directories list servers too. Submitting the probe to one of them is a step by hand for the maintainer, and no workflow does it.

### The image on pull requests

The workflow `.github/workflows/image.yml` builds the image on every pull request into `main` that changes the Dockerfile or anything it copies: `image/`, `clients/`, `record/`, `scripted/`, `tap/`, the Go files at the root, `go.mod`, `go.sum`, `.dockerignore` and the pins. It also runs when `compose.yaml` or a release file changes. It pushes nothing and has `contents: read` only. After the build, it lists the clients a release would fetch, and writes a release's `compose.yaml` with `.github/release-compose.sh`, with the build's image id in place of the registry's digest. It does not download the clients, because the release does that.

The same workflow has a second job, `bundle`, which also runs when the probe's Go, HTML or JSON files change. It runs `.github/probe-bundle.sh v0.0.0`, as the release's `bundle` job does with the tag, then has the bundle format's own tool read each bundle's manifest (`npx @anthropic-ai/mcpb@<version> validate`, at the version the workflow pins), and prints the registry's entry. It publishes nothing.

### The listing on the GitHub Marketplace

The Action is listed on the GitHub Marketplace, and its page shows the newest release by itself, within minutes of the release workflow making it. GitHub does not document this, so look at the [page](https://github.com/marketplace/actions/mcp-client-tests) after a release. When the release is not there, the maintainer can list it by hand: open the release on GitHub, choose to edit it, tick the box "Publish this Action to the GitHub Marketplace", and update the release. The box is there once the account has accepted the GitHub Marketplace Developer Agreement and uses two-factor authentication.

On other actions' pages, a release that nobody listed by hand is gone from the page's list of versions once a newer one is out. A workflow that names it still works, because `uses:` reads the git tag, and so do Dependabot and Renovate.

The listing shows `action.yml`'s `name`, `description` and `branding`, and README.md. The name must stay one that no other listed action has. The description must have fewer than 125 characters, or the release's page refuses to list it, and it must hold no apostrophe, because the listing shows a space in its place. A test fails on either.

## The newest release, every day

Once a day the workflow `.github/workflows/released.yml` runs the newest release as a consumer runs it: the action at the release's tag, which downloads the release's `compose.yaml` and pulls its image by the digest, with `example/` as the tag holds it. It uses nothing of `main` but the workflow's own file. A release can stop working on a day when nothing in it changed, and this run finds that before a consumer does.

When the run fails, its summary names the client and its artifact holds the client's folder. What failed says what to do:

| What failed | What it means | What to do |
|---|---|---|
| The first step: `The newest release is vX.Y.Z, and this workflow runs ...` | A release was made and the workflow was not moved to it. | Write the new tag in the workflow, in both places. |
| A client's download or checksum | The vendor withdrew the pinned version, or changed its files. | Move the pin to a version the vendor still gives ([How the pins move](#how-the-pins-move)), and make a new release. Consumers of the old release fail in the same way until they upgrade. |
| A client's run, with differences | Something the pins do not fix changed: Codex's runtime bundle or Claude Desktop's Claude Code engine, which the run names in `runtime.json`, or a service the client reaches. | Compare `runtime.json` with an earlier day's. Fix the driver or accept the change on `main`, and make a new release. |
| A client's run, once | A run that fails without a change ([github-action.md](github-action.md#how-often-a-run-fails-without-a-change)). | Run the workflow again from its page. Twice in a row is not chance. |

## The release note

A release note is a Markdown file, `docs/releases/<tag>.md`, written by hand before the tag is pushed. It is written for the person who upgrades a consumer to this release. It says in plain sentences what changes for them and what they have to do.

A note has this form, which `go run . release check` and `go run . release notes` check:

- Its file name is the tag with `.md`, such as `v1.2.0.md`. The folder holds notes only.
- It has exactly one `## Checks` section, with text in it. The section says which checks the release adds, drops or changes, because a consumer accepts its expected files again for those checks (ADR-008). Take the list from `git diff <last tag> -- example/expected probe/expected` and from each fix under the note's other headings: for a fix, name every row that can change through it, also a `connection.` row that follows a scenario's row, a value that changes while the status stays, and a note that is worded otherwise. When no check changes, the section says so in a sentence.
- It has no `## Client versions` section and no `## The image` section, because the release writes those itself from the pins and the registry.

A heading inside a fenced code block does not count. Any other section is free, such as what a release fixes or what a consumer changes in its own files.

An example, `docs/releases/v1.2.0.md`:

```markdown
This release moves VS Code to 1.150.0 and Claude Code's CLI to 2.1.340. Claude Desktop's driver now reads the views in the Code tab, so the Code tab gets the same view checks as Chat.

## Checks

- **Added**: "View draws" now runs in Claude Desktop's Code tab as well. Accept `expected/claude-desktop-code.json` again.
- **Changed**: the client version in `expected/vscode-chat.json`, `expected/vscode-agents.json` and `expected/claude-code-cli.json`, because the pins moved. Accept those files again and say in your pull request that the harness moved its pins.

## What you change

Nothing in your folder. Update the release your workflow names to v1.2.0.
```

The release's text is the note, then this, made from the pins and the digest:

```markdown
## Client versions

A run downloads its client from the vendor at the version below and checks it against the checksums pinned with that version, in the `tool-versions.env` attached to this release.

| Client | Version |
|---|---|
| VS Code | 1.150.0 |
| Claude Desktop | 18.35363.2 |
| Codex (the ChatGPT desktop app) | 26.1201.41126 |
| Claude Code's CLI | 2.1.340 |

## The image

`ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0@sha256:<64 hex digits>`

The `compose.yaml` attached to this release names the image by this digest.
```

### Which checks a release changes

`verify` compares a client surface's record with its expected file and fails on any difference, including the client version (ADR-005). So a release changes checks for its consumers in these cases, and its note names each one:

- a pin moved, which changes the client version in every expected file of that client, and may change what the client does;
- a check was added, dropped or renamed in `record/`;
- a check's value or status is computed differently, for example because a driver now reads a view's text in another way.

To find them, compare the previous release's tag with the new commit: `git diff v1.1.0 -- .github/tool-versions.env record/ clients/`.

### Version numbers

The version says what an upgrade asks of a consumer:

- **major** (`v2.0.0`): the consumer has to change its own files, such as `clienttests.json`, `mcp.json` or its `compose.yaml`, because their form changed.
- **minor** (`v1.3.0`): the consumer's files stay as they are, but checks change, so it accepts some expected files again. A release that moves a pin is at least minor.
- **patch** (`v1.2.1`): no check changes, so the consumer's expected files stay as they are.

## What a consumer does when it upgrades

1. Read the note of every release between the one it runs and the new one. Their `## Checks` sections list the checks that change.
2. Take the new release's `compose.yaml`, or update the release that the GitHub Action names. A run outside GitHub downloads the file from the release:

   ```bash
   curl -fsSL -o clienttests-compose.yaml \
     https://github.com/vriesdemichael/mcp-client-tests/releases/download/v1.2.0/compose.yaml
   docker compose --project-directory <folder> -p clienttests-vscode \
     -f clienttests-compose.yaml -f <folder>/compose.yaml up --exit-code-from vscode vscode
   ```

3. Run every client. A difference in a check that a note lists is expected. Accept it with `verify -accept`, run in the new image, and say in the pull request which release changed it:

   ```bash
   docker run --rm -v "<folder>:/consumer" -w /consumer --entrypoint clienttests \
     ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0 verify -accept -expected expected out/vscode
   ```

4. A difference in a check that no note lists is a change of behaviour that the harness did not announce. Fix it or report it; do not accept it to make the run pass (ADR-005).

## The commands

All of them run from the repository's root.

```text
go run . release check [-notes DIR]
go run . release notes -tag vX.Y.Z [-notes DIR] [-pins FILE] [-image NAME:TAG@sha256:HEX]
go run . release compose -image NAME:TAG@sha256:HEX [-in FILE]
go run . release bundle -tag vX.Y.Z -out DIR [-probe DIR] [-repository OWNER/NAME] [-only OS/ARCH,...]
.github/release-compose.sh NAME:TAG@sha256:HEX OUT
.github/probe-bundle.sh vX.Y.Z OUT [OWNER/NAME]
```

- `release check` checks the form of every file in `DIR` (default `docs/releases`). A folder that does not exist holds no notes and passes.
- `release notes` prints the release's text to standard output: the note, the client versions from `FILE` (default `.github/tool-versions.env`), and the image when `-image` is given. It fails, and prints nothing, when the tag is not `vX.Y.Z`, when the note is missing or not in the form above, when `-image` names no digest, or when a client's pin has no checksums.
- `release compose` prints `FILE` (default `compose.yaml`) with every `${CLIENTTESTS_IMAGE:?...}` replaced by `${CLIENTTESTS_IMAGE:-<image>}`, under a comment that names the image. It fails when the image names no digest, or when the file never asks for `CLIENTTESTS_IMAGE`.
- `release bundle` builds the probe in `-probe` (default `probe`) for each platform and writes into `DIR` the six bundles, `mcp-client-tests-probe.sha256` and `server.json`, and prints each bundle's path. `-repository` (default `vriesdemichael/mcp-client-tests`) is the repository whose release holds the bundles, for the addresses in `server.json`. `-only` packs the named platforms alone, in Go's words, such as `linux/amd64,windows/arm64`. It fails when the tag is not `vX.Y.Z`, when the manifest does not hold the server at `server/probe-server`, or when the probe does not build. It needs Go, and the network the first time, for the probe's dependencies.
- `.github/probe-bundle.sh` runs `release bundle` into `OUT`, then checks the bundles against their checksums, checks that each holds its manifest and its server and nothing else, and starts the server from the bundle for the machine it runs on, as the manifest starts it. It fails unless that server's first line is `probe-server <tag>: stdio`. It needs Go and `unzip`.
- `.github/release-compose.sh` runs `release compose` into `OUT`, then has Docker Compose read the result with a stand-in for the consumer's file, which gives the server's image. It fails unless every client service and the server's mount of the harness name exactly the given image. It needs Docker Compose and Go.

A dry run of the release's Compose file, with an image that is already on the machine:

```bash
ref="alpine:3@$(docker image inspect alpine:3 --format '{{index .RepoDigests 0}}' | cut -d@ -f2)"
.github/release-compose.sh "$ref" /tmp/compose.yaml
```

The code is in `release.go` and `bundle.go`, with its tests in `release_test.go`, `bundle_test.go` and `testdata/release/`.

The commands of the drift check also run from the repository's root:

```text
go run . pins bump [-pins FILE]
go run . pins set [-pins FILE] NAME=version...
go run . drift move -to NEWEST [-pins FILE] [-layouts DIR] [-only CLIENT,...] FOLDER...
go run . drift report -to NEWEST [-pins FILE] -out DIR [-run URL] FOLDER...
```

- `pins bump` moves each pin in `FILE` (default `.github/tool-versions.env`) that its publisher has a newer release of, with the checksums the publisher gives, and prints `client NAME old new` for each pin it moved. `pins set` moves the named pins to the given versions in the same way.
- `drift move` moves `FILE` (default `.github/tool-versions.env`) to every client pin that `NEWEST` holds at another version, and changes the expected files in `FOLDER/expected` and the layout files in `DIR` (default `clients`) as [How the pins move](#how-the-pins-move) says. `-only` limits it to the named clients, such as `vscode,claude-code`. It works out every change first, and writes nothing when a checksum in `NEWEST` cannot be checked. It prints the same lines as `pins bump`, and nothing when no pin moves.
- `drift report` judges each client that `NEWEST` moves away from `FILE`, in `FOLDER/out`, and writes to `DIR`: `passed` and `differed`, with a line `client old new branch` for each client, `pass.title` and `pass.md` when a client passed, and `<client>.title` and `<client>.md` for each client that differed. `-run` is the address of the workflow run, which the texts link to. It fails when `NEWEST` moves no pin.

The code is in `drift.go` and `pins.go`, with their tests in `drift_test.go` and `pins_test.go`.
