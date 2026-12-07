# Releases

This page says what a release of the harness contains, how a release is made, how its note is written and checked, and what a consumer does when it upgrades. A consumer is a server's repository that runs the harness against its own server. The rules behind a release are in [ADR-002](../adr/002-one-image-and-the-clients-come-from-their-vendors.md) (one image), [ADR-004](../adr/004-a-run-is-a-compose-project.md) (a run is a Compose project) and [ADR-008](../adr/008-a-release-is-a-tested-set-of-client-versions.md) (a release is a tested set of client versions).

## What a release contains

A release is made from a version tag `vX.Y.Z` on a commit on `main`. Each of X, Y and Z is a number without leading zeros. A tag with anything after the patch number, such as `v1.2.0-rc.1`, is refused.

A release publishes two things:

- **The image**, `ghcr.io/vriesdemichael/mcp-client-tests:<tag>`, where `<tag>` is the git tag exactly, for example `ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0`. It is built for linux/amd64 only, from `image/Dockerfile`. It holds the harness's binary, every client's driver and the pins, but no client. No `latest` tag is published, so a consumer always names the release it runs.
- **The GitHub release** for the tag. Its title is the tag. Its text is the tag's hand-written note, followed by two sections that the release writes itself: `## Client versions`, a table of the client versions the release pins, and `## The image`, the image's name with its digest. Its assets are two files:
  - `compose.yaml`: the repository's `compose.yaml`, with the image named by its digest as the default of `CLIENTTESTS_IMAGE`. A consumer runs this file with `docker compose`, and the GitHub Action fetches it (ADR-004).
  - `tool-versions.env`: the pins, each client's version with the checksums of its files (ADR-008).

In the released `compose.yaml`, every place that names the image reads like this:

```yaml
image: ${CLIENTTESTS_IMAGE:-ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0@sha256:<64 hex digits>}
```

Docker pulls the image by its digest and ignores the tag in front of it, which is there for people to read. So every run of one release uses the same image, even if someone pushed another image under the same tag later. When `CLIENTTESTS_IMAGE` is set, it replaces the default. That lets a person run a local build of the harness with the released file, but it also means that a `CLIENTTESTS_IMAGE` left over in a shell or a CI's environment silently replaces the released image.

The repository's own `compose.yaml` has `${CLIENTTESTS_IMAGE:?name the harness image}` in those places, so a run from the repository must name its image. Only the released file has a default.

## How a release is made

A person makes a release in two steps: a pull request with the note, then the tag.

1. **Write the note.** Add `docs/releases/vX.Y.Z.md` to `main` by pull request. CI's step "Release notes" runs `go run . release check`, which checks the form of every note in `docs/releases/`, so a note in the wrong form fails its pull request and not the release.
2. **Push the tag** on the commit on `main` that the release is made from, usually the merge of the note's pull request:

   ```bash
   git fetch origin main
   git tag -a v1.2.0 -m v1.2.0 origin/main
   git push origin v1.2.0
   ```

Pushing the tag starts the workflow `.github/workflows/release.yml`. It has three jobs, which run one after the other. A job that fails stops the jobs after it.

| Job | Permissions | What it does |
|---|---|---|
| `check` | `contents: read` | Fails when the tag's commit is not on `main`, or when a release for the tag exists. Runs `go vet` and `go test -race`. Runs `go run . release notes -tag <tag>`, which fails when the tag is not `vX.Y.Z`, when `docs/releases/<tag>.md` is missing, or when the note is not in the form below. Runs `go run . pins check`, which fails when a publisher no longer lists a pinned version's files with the pinned checksums. |
| `image` | `contents: read`, `packages: write` | Builds the image from scratch (`docker build --pull --no-cache`), with the labels below. Then, for every client service in `compose.yaml`, it runs `clienttests fetch <client>` in the new image, which downloads the pinned client from its vendor and checks every file against the pinned checksums. Only then does it log in to GHCR with the workflow's token, push the image under the tag, and read the image's digest back from the registry. |
| `release` | `contents: write` | Writes `compose.yaml` with `.github/release-compose.sh`, writes the release's text with `go run . release notes -tag <tag> -image <image>`, and creates the GitHub release with `gh release create`, with `compose.yaml` and `tool-versions.env` as assets. |

Nothing is published before the `image` job's push. So when `check` fails, or the build fails, or a client cannot be downloaded, nothing exists yet. Delete the tag, fix the cause on `main` by pull request, and push the tag again on the new commit:

```bash
git push origin :refs/tags/v1.2.0
git tag -d v1.2.0
```

When the `release` job fails after the image was pushed, run the failed job again from the workflow's page. The image keeps its digest, and the job writes the release from it.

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

### The image on pull requests

The workflow `.github/workflows/image.yml` builds the image on every pull request into `main` that changes the Dockerfile or anything it copies: `image/`, `clients/`, `record/`, `scripted/`, `tap/`, the Go files at the root, `go.mod`, `go.sum`, `.dockerignore` and the pins. It also runs when `compose.yaml` or a release file changes. It pushes nothing and has `contents: read` only. After the build, it lists the clients a release would fetch, and writes a release's `compose.yaml` with `.github/release-compose.sh`, with the build's image id in place of the registry's digest. It does not download the clients, because the release does that.

## The release note

A release note is a Markdown file, `docs/releases/<tag>.md`, written by hand before the tag is pushed. It is written for the person who upgrades a consumer to this release. It says in plain sentences what changes for them and what they have to do.

A note has this form, which `go run . release check` and `go run . release notes` check:

- Its file name is the tag with `.md`, such as `v1.2.0.md`. The folder holds notes only.
- It has exactly one `## Checks` section, with text in it. The section says which checks the release adds, drops or changes, because a consumer accepts its expected files again for those checks (ADR-008). When no check changes, the section says so in a sentence.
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
.github/release-compose.sh NAME:TAG@sha256:HEX OUT
```

- `release check` checks the form of every file in `DIR` (default `docs/releases`). A folder that does not exist holds no notes and passes.
- `release notes` prints the release's text to standard output: the note, the client versions from `FILE` (default `.github/tool-versions.env`), and the image when `-image` is given. It fails, and prints nothing, when the tag is not `vX.Y.Z`, when the note is missing or not in the form above, when `-image` names no digest, or when a client's pin has no checksums.
- `release compose` prints `FILE` (default `compose.yaml`) with every `${CLIENTTESTS_IMAGE:?...}` replaced by `${CLIENTTESTS_IMAGE:-<image>}`, under a comment that names the image. It fails when the image names no digest, or when the file never asks for `CLIENTTESTS_IMAGE`.
- `.github/release-compose.sh` runs `release compose` into `OUT`, then has Docker Compose read the result with a stand-in for the consumer's file, which gives the server's image. It fails unless every client service and the server's mount of the harness name exactly the given image. It needs Docker Compose and Go.

A dry run of the release's Compose file, with an image that is already on the machine:

```bash
ref="alpine:3@$(docker image inspect alpine:3 --format '{{index .RepoDigests 0}}' | cut -d@ -f2)"
.github/release-compose.sh "$ref" /tmp/compose.yaml
```

The code is in `release.go`, with its tests in `release_test.go` and `testdata/release/`.
