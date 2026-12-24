# AGENTS.md

mcp-client-tests runs an MCP server's views in real AI clients, in containers, with a scripted model in place of inference, and judges each run against the results a consumer accepted. The rules for working here are in the decision records under `docs/adr/`; this file holds the mechanics and the rules an agent must not lose.

## Rules that are easy to lose

- **Never sign in, borrow an account, or go around a vendor's login, licence or launch checks**, not even to reach one more client ([ADR-001](docs/adr/001-real-clients-a-scripted-model-no-account.md)).
- **No client inside a published image.** A run downloads its client from the vendor at the pinned version and checks its checksum ([ADR-002](docs/adr/002-one-image-and-the-clients-come-from-their-vendors.md), [ADR-008](docs/adr/008-a-release-is-a-tested-set-of-client-versions.md)).
- **Wait on events, never on a fixed time** ([ADR-006](docs/adr/006-drivers-wait-on-events-never-on-time.md)).
- **Find what you press by role and name**, never by a screen position ([ADR-007](docs/adr/007-drivers-find-what-they-press-by-role-and-name.md)).
- **A difference from an expected file is fixed, or accepted with the reason in the change.** Never accept anew to make a run pass, and compare a varying check by status rather than accepting it each time ([ADR-005](docs/adr/005-a-run-is-judged-against-expected-results.md)).
- **A driver only drives**; the record and the verdict stay in the binary ([ADR-009](docs/adr/009-go-for-the-harness-the-drivers-where-automation-is-strongest.md)).
- **An assumption that a change adds, lifts, discovers or settles is updated in `docs/assumptions.md`** in the same pull request ([ADR-010](docs/adr/010-every-assumption-is-written-down.md)).
- **A change to what a consumer writes, runs or reads updates `docs/agents/`** in the same pull request. A test fails when a config field or a check is missing from those pages. The site on GitHub Pages is built from README.md and `docs/`, and a link to a file that does not exist fails its build ([ADR-011](docs/adr/011-docs-for-people-show-why-docs-for-agents-go-in-depth.md)).
- **Move a client's version in the expected files with `drift move` or `verify -accept`, never by hand**, because those two keep the old version's results and pictures in `probe/history/`, from which the compatibility pages show each row's history, and write the new version's pictures into `probe/images/`. Write pictures anew at the same version only with `clienttests images`. Nothing on those pages is written by hand but their introduction ([ADR-012](docs/adr/012-the-compatibility-pages-are-made-from-the-probes-results.md)).

## Reviewing a pull request against the decision records

No pull request merges, whether an agent or a person wrote it, before it is reviewed against the decision records. The agent that made the change may write the review.

1. Read every record whose subject the change touches. When unsure which, read them all; they are short.
2. Check that the change keeps to each rule. The review judges what the change adds or alters. Code that the change does not touch may not keep to a newer record yet, and that is not a finding for this change. When the change departs from a record, fix the change. Update the record instead only when its rule is wrong. The updated record states the rule that holds now and why it holds, and the pull request says why the old rule no longer holds. A change that does neither does not merge.
3. Check `docs/assumptions.md`: every assumption the change adds, lifts, discovers or settles is there.
4. Write the review as a comment on the pull request: the records checked, what each one found, and what must change before the pull request merges.

A finding is resolved by a change, or by a record that now says otherwise, never by being read past.

## Decision records

A record in `docs/adr/` states a rule as it holds. It is `NNN-slug.md`, opens with `# ADR-NNN: Title`, gives the rule first and then why it holds, in prose, and may end with a `## Not chosen` list of `- **Alternative**: why not`.

- When the rule changes, change the record. How it came to change is in git, not in the record.
- When a rule no longer holds, delete the record and every mention of its number. A number is never used again.
- Say each thing once. A `Not chosen` entry gives a reason the body does not already give.
- Keep it short. Every sentence states a rule, a reason it holds, or what to do; an agent carries what it reads in its context.
- No history, no figures, no values that live in a file: point at the file.

## Commands

```bash
go test -race ./...
go vet ./...
golangci-lint run ./...
gofmt -l .
```

The example server under `example/` and the probe under `probe/` are Go modules of their own, so `./...` does not reach them. Run `go vet`, `go test -race` and `golangci-lint run` inside `example/` and `probe/` as well. `go run . check example` and `go run . check probe` check their consumer folders as a run would read them.

CI runs these on every pull request and on main (`.github/workflows/ci.yml`), and checks the release notes with `go run . release check`. It also runs the example server and the probe in every client through the GitHub Action (`.github/workflows/clients.yml`), and builds the docs site (`.github/workflows/pages.yml`), which it publishes from main. Work on a branch and merge into main by pull request. A release is made by pushing a version tag; [docs/agents/releases.md](docs/agents/releases.md) says how.

Each night the rounds (`.github/workflows/rounds.yml`) run the example server and the probe in every client five times from main, with nothing tried again. The summary of a night's run gives, for each client, the rounds that passed and why the others failed, and names each check that `clienttests stability` found to vary. A round that failed did so without a change to the source: fix its cause, or open an issue for it.

Once a month the drift check (`.github/workflows/drift.yml`) tries each client's newest release in the example server. It opens a pull request that moves the pins of the clients that passed, and a draft pull request for each client that differed. [docs/agents/releases.md](docs/agents/releases.md#how-the-pins-move) says how it judges, and what to do with its pull requests.

To build the docs site as CI does, and look at it at http://localhost:4173/mcp-client-tests/:

```sh
cd site
npm ci
npm run build
npm run preview
```

`npm run dev` serves it while you edit `site/`. It stages README.md and `docs/` once when it starts, so run it again after changing them. Staging runs `go run . compat`, which makes the compatibility pages from `probe/expected/` and `probe/history/`, so the build needs Go as well as Node.

To run a client from this source while you work on the harness, `run` builds the image (`clienttests:<hash>`) and runs one client, with a server built for linux/amd64 inside the client's container:

```bash
go run . run -config C -client CLIENT -server-binary B [-env E] [-have LIST] [-var NAME=value]
```

## Adding a client

A client needs these pieces. Each one names where it goes.

1. **Its pin.** A version and its checksums in `.github/tool-versions.env`. `go run . pins set` writes both.
2. **Its publisher**, in `pins.go`: where the files of a version are, with their checksums, and what the client's package depends on.
3. **How its files unpack**, in `unpackers` in `fetch.go`.
4. **An entry** in `clients` in `run.go`, and **a service** in `compose.yaml`.
5. **A driver**, in a directory under `clients/` with an `entrypoint.sh`. `clienttests client` runs the entrypoint with the unpacked client in `$CLIENTTESTS_CLIENT_DIR` and its version in `$CLIENTTESTS_CLIENT_VERSION`. It empties the container's `/tmp` first and gives the entrypoint a new home there, `$HOME`: the client keeps its profile and everything else it writes there, so that a container that runs again starts as a new one. The driver:
   - starts `clienttests model`, the scripted model, and points the client at it through a setting that the client's vendor documents;
   - configures the client to start `clienttests serve` as its only MCP server;
   - runs each scenario of `/opt/clienttests/clienttests.json` in a conversation of its own;
   - waits on events with `clienttests wait`: the model's answer, a view's call, the server answering a method, or a pause in the server's traffic;
   - finds what it presses by role and name, from a `layout-<version>.json`, and has a calibrate mode;
   - keeps its account of what ran when with `clienttests account`, and says there when the client draws no views (`account init -no-views`), so that a press it cannot make is not here and not a failure.
6. **What the driver needs** beyond what the client's package depends on, in `image/Dockerfile`.
7. **The docs**: the client's row and section in `docs/agents/clients.md`, and its row in the table of clients in README.md.

## Adding a check

[docs/adding-a-check.md](docs/adding-a-check.md) takes a check through every step, with the message of each test that fails until the step is done. In short:

1. The code. A connection or scenario check is made in `record/record.go`, with its id as a literal string in an `add(...)` call or a `Check{ID: ...}` literal, because `record/docs_test.go` reads the ids from that file's source. A host row needs its label in `hostLabels` (`record/host.go`). A row that a view gives under the host-report shape's `checks` needs nothing more, and gets its place in `hostReportOrder` (`record/host_report.go`). A connection check, a scenario check or a host row from `initialize` also appears in the records of bb's runs in `record/testdata/`, so add it to the lists of `TestRecordsOfCodex` and `TestRecordsOfClaudeDesktop` (`record/record_test.go`).
2. The id and the label. The id is the kind's prefix (`connection.`, the scenario's name, or `host.`) and words in lower case joined by underscores; a name from MCP Apps keeps its spelling. The label says what the client or host does, so that `works` means it did. Reuse a host row that measures the same thing.
3. The docs. A row in `docs/agents/records.md`, or `record/docs_test.go` fails. What the probe's view tries goes in `probe/README.md`, and a new assumption in `docs/assumptions.md`.
4. The probe. A host row needs a check in `probe/page.html` that measures it. A tool of the probe's that the check calls goes in `probe/main.go` and in the list in `probe/main_test.go`. A connection or scenario check needs a scenario of `example/` or `probe/` that makes it.
5. The expected files. Run the probe, or the example, in every client from an image of this source, and accept with `go run . verify -accept -expected probe/expected probe/out/<client>...`, or `record/coverage_test.go` fails. A check that no unattended run can make is listed in `notInAnyExpectedFile` in `record/coverage_test.go` instead, with the reason. Once the probe's expected files hold a connection check or a host row, the compatibility pages show it, with a page of its own.
6. Stability. Run the clients again and compare the rounds with `go run . stability`. A value that varies goes in the note; a status that varies is fixed, never marked.

## Layout

| Path | Holds |
|---|---|
| `compose.yaml` | the Compose project a run is, which a consumer's own file completes |
| `image/` | the one image |
| `main.go`, `verify.go`, `check.go`, `pins.go`, `fetch.go` | the command, the verdict, checking a consumer folder, the pins, and fetching a client from its vendor |
| `pictures.go` | the pictures that a consumer folder keeps: writing a run's pictures, and moving a version's pictures to the history |
| `drift.go` | the drift check: moving the pins, the expected versions and the layout files to a client's new release, and judging its run |
| `compat.go`, `compat_pages.go`, `compat_card.go`, `compat_proof.go` | the site's compatibility pages, made from the probe's expected files, images and history when the site is built: reading them, writing the pages, where the probe's card shows each row, and which picture proves each row |
| `client.go`, `container.go`, `relay.go`, `owner.go` | a client's service, the helpers its driver calls, the relay with the server's end, and giving a run's folder to the owner of the consumer's config when the run ends |
| `http.go` | an HTTP server: the host's proxy, the transport question, and the proxy in a client's container |
| `proxy/` | the HTTP proxy, which passes requests on and logs every message in the tap's format |
| `run.go` | a run from this source on the host, for working on the harness |
| `scripted/` | the scripted model, on OpenAI Chat Completions, OpenAI Responses and Anthropic Messages |
| `internal/porttest/` | an address at which nothing listens, for a test that needs one |
| `tap/` | the logger between a client and the server |
| `record/` | records, the matrix, `verify`, `stability`, the HTML report with each scenario's screenshot, the readers of view reports, and `config.go`, which reads and checks `clienttests.json` |
| `docs/clienttests.schema.json` | the JSON Schema of `clienttests.json`, which the site serves for editors; a test fails when it and `record/config.go` describe different fields |
| `clients/<client>/` | each client's driver, entrypoint and layout files |
| `clients/fit/`, `clients/open/`, `clients/ask/` | what several drivers share: the scripts that measure a view's width in a page, what the Node drivers do about a question of the server's, and what takes the place of the system's browser, with what the Node drivers do about a link |
| `example/` | the harness's own test server, a Go module of its own, and its consumer folder: what CI runs in every client, and the worked example for consumers |
| `probe/` | the probe, a Go module of its own, whose view measures every host row a view can measure without a person and reports in the host-report shape, with a second view, the showcase, which measures nothing and shows what a client lets a view draw and offer; and its consumer folder, which CI runs in every client; `probe/images/` holds the pictures of each client surface in a folder of its own, and `probe/history/` the expected files and pictures of the client versions pinned before |
| `action.yml` | the GitHub Action, which runs a consumer folder in the clients, one Compose project each (`docs/agents/github-action.md`) |
| `docs/adr/` | the decision records |
| `docs/assumptions.md` | every assumption, with its status |
| `release.go` | the release commands: checking the notes, writing a release's text and its Compose file with the image's digest |
| `bundle.go` | `release bundle`: the probe's server built for every platform and packed as an MCP bundle each, with their checksums and the entry of the official MCP registry |
| `probe/manifest.json`, `probe/server.json` | the bundle's manifest and the registry's entry, into which a release writes its version and each platform's values; a test fails when the manifest's tools and the server's differ |
| `.github/workflows/release.yml` | the release, made when a version tag `vX.Y.Z` on main is pushed: the image and the probe's image on GHCR, the GitHub release with the probe's bundles, and the probe's entry in the official MCP registry |
| `.github/workflows/released.yml` | the newest release run once a day as a consumer runs it: the action at the release's tag, with `example/` as the tag holds it |
| `.github/workflows/image.yml` | the image built without pushing it, and the probe's bundles built and checked without publishing them, on pull requests that change what they are made from |
| `.github/probe-bundle.sh` | builds and packs the probe's bundles for a tag, and checks them: their checksums, what each holds, and that the server from the bundle for this machine starts |
| `.github/workflows/rounds.yml`, `.github/rounds-summary.sh` | the nightly rounds: both folders run in their clients several times from main, and the summary that counts the rounds that passed and compares them with `stability` |
| `.github/workflows/drift.yml` | the drift check, once a month: each client's newest release run in the example server, and the pull requests that move the pins |
| `.github/release-compose.sh` | writes a release's `compose.yaml` and checks it with Docker Compose |
| `.github/check-out-owner.sh` | checks, in the harness's own run on a Linux runner, that each run's folder is the runner's user's and that no one else may write to it |
| `docs/releases/` | the hand-written release notes, one `vX.Y.Z.md` for each release |
| `docs/agents/releases.md` | how a release is made, what it contains, and what a consumer does when it upgrades |
| `docs/agents/http-servers.md` | how a consumer gives an HTTP server, what the proxy does, and how sessions are recorded |
| `docs/agents/` | the docs for an agent that tests a server with the harness: every file, field, check, message and command |
| `README.md`, `docs/how-it-works.md`, `docs/getting-started.md` | the docs for people: why the harness is worth using, how a run works, and a first run |
| `docs/installing-the-probe.md` | the page for a person who installs the probe's bundle in a client of their own: how, and what an installed probe does and does not measure compared with a run |
| `docs/building-views.md` | the page for a server's author: a rule for each finding that changes how a server with views is built, each with a link to the rows of the compatibility pages it comes from; when an accepted result changes one of those rows, the section changes with it in the same pull request |
| `docs/adding-a-check.md` | the guide to adding a check, for a person who changes the harness |
| `site/` | the docs site on GitHub Pages: `stage.mjs` copies README.md and `docs/` into `site/src/` and runs `clienttests compat`, and VitePress builds it (`.vitepress/config.mts` holds the navigation) |
| `docs/compatibility/` | the hand-written introduction of the compatibility pages, whose line `<!-- compatibility-table -->` the table takes the place of |
| `.github/workflows/pages.yml` | builds the site on every pull request, and publishes it from main when the docs or the probe's results change |
