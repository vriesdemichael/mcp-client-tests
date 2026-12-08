# Adding a check

A check is one row of a record: an id, a label, a status, and often a value and a note ([Records and checks](agents/records.md)). This page takes you through adding one, for example a row for something that a new client release lets a view do. A check touches several places: the code that makes it, its row in the reference, the probe or the example server that measures it in every client, and the expected files. Tests keep those places in agreement, but a test names a missing piece only after you have left it out. So this page lists every step, in the order in which you take them.

The steps assume a checkout of this repository with Go installed, and Docker for the runs in steps 5 and 6. [AGENTS.md](../AGENTS.md) holds the same steps in short, for an agent.

## 1. Choose where the record makes it

The record makes three kinds of check, and each kind is made in its own place.

A connection check describes what the client told the server about itself, such as its name and the protocol version it chose. `connectionChecks` in [`record/record.go`](../record/record.go) makes these checks from the client's `initialize` request, or from the `_meta` of its requests. Each one is a `Check{ID: "connection.<name>", ...}` literal.

A scenario check describes what happened in one scenario. `scenarioChecks` in `record/record.go` makes these checks from the scenario's part of the model's log, the server's traffic, the driver's account and the text that the views drew. Each one is made with `add("<name>", "<label>", status, value, note)`, and the record puts the scenario's name in front of the name, so `add("view_drew", ...)` makes the check `note_card.view_drew` in the scenario `note_card`. The checks of a client's own tool are made the same way, in `clientToolChecks`.

`record/docs_test.go` finds the ids of these two kinds by reading the source of `record/record.go`: the first argument of each `add(...)` and `id(...)`, and the `ID` of each `Check{...}` literal. So write the id as a literal string in `record/record.go`. Apart from `expect.<path>`, which the test knows, the tests do not see an id that is put together while the record runs, or a check that another file makes, so they cannot hold the docs and the expected files to it.

A host row describes what the client, as the host of a view, lets that view do. The view measures it and reports it to its server, and the record reads the report ([Host rows](agents/records.md#host-rows)). The id and the label of every host row are in `hostLabels` in [`record/host.go`](../record/host.go), and the docs test reads the ids from there. Which code makes the row depends on the shape of the report. For the documented host-report shape, the code is `hostReportChecks` in [`record/host_report.go`](../record/host_report.go):

- A row that the view decides itself, under the report's `checks`, needs only its label in `hostLabels`. The reader makes a row for each key of `checks` that `hostLabels` names, with the status, value and note that the view gave. Add the id to `hostReportOrder` in `record/host_report.go` as well, to give the row its place among the others. A row that the list leaves out comes after the listed rows, in the order of their ids.
- A row that the record decides from the host's answer to `ui/initialize`, under the report's `initialize`, is made by code in `hostReportChecks`. A capability that a host may declare gets its `declares.<capability>` row once it is in `declaredCapabilities` in `record/host.go`, and its label in `hostLabels`. Without the label the row has none, and `TestTheDocumentedHostReportIsReadWhole` fails with `row {ID:host.declares.<capability> Label: ...} has no label or the wrong group`. The code that makes these rows, such as `declares` in `record/host.go`, serves the readers of bb's and mm-mcp's shapes too, so the new row appears in their records as well.
- A press, under the report's `presses`, is read once its name is in `pressOrder` in `record/host_report.go`. When a host answers the press without a person, its name goes in `hostAnswers` in `record/host.go` too, so that a run which presses anything has an `untested` row for this press when it was not pressed.

A key of `checks` or `presses` that the reader does not know makes no row. The note of the `host.report` row names it instead, as `not read: checks.<key>` or `not read: presses.<key>`, so a view can report a check before the record reads it. The readers of bb's and mm-mcp's shapes, in `record/host.go` and `record/host_mmmcp.go`, make a row of `checks` or `presses` only from what those servers' own reports hold, so for such a row they change only when those servers measure the same thing.

`TestRecordsOfCodex` and `TestRecordsOfClaudeDesktop` in `record/record_test.go` make records from runs of bb in Codex and Claude Desktop, kept in `record/testdata/`, and compare the ids of every check with lists of their own, in order. A new connection check, scenario check or row from `initialize` is in those records too. So the two tests fail, and print `checks:` with the ids they got and `want:` with the ids they list, until you add the check to their lists: `showScenario.checks` and the lists of the scenario `diagnose` for a scenario check, the lists of the connection checks for a connection check, and `diagnoseHost.checks` for a row from `initialize`. When you change how the record decides a check, test that code as well, in `record/record_test.go` or `record/host_report_test.go`, as the tests there do for the existing checks.

Once the record makes the check, `go test ./record/` fails until steps 3 and 5 are done, because the reference and the expected files do not name the check yet. Those steps quote the messages.

## 2. Choose its id and its label

The id is what an expected file stores and what `verify` compares, so choose it once. Every consumer's expected files hold the ids of the checks that its runs make. When an id changes, `verify` reports the old id as `got no such check` and the new one as `expected no such check` in each of those files.

The ids follow one pattern:

- The first part says the kind: `connection`, the scenario's name, or `host`.
- The rest is words in lower case joined by underscores, such as `connection.declares_views`, `<scenario>.view_calls` and `host.csp_listed_img`.
- A part that is a name from MCP Apps keeps that name's spelling, such as `host.declares.updateModelContext` for the capability `updateModelContext`.
- A press is `host.press.<name>`, and a row that only a person can decide is `host.sees.<what>`.

In the host-report shape, the key under `checks` is the row's id without `host.`, so the id is also the key that every server's view writes. Before you add a host row, look in `hostLabels` for a row that already measures the same thing. Every reader takes its labels from there, so when the views of two servers measure the same thing, the matrix shows one row for it.

The label is what a person reads in the matrix. It says in a few words what the client or the host does, so that `works` means that it did it: "Client reads the view's page", "A view's tool call reaches the server", "Offers full screen". It starts with a capital letter and has no full stop. A row about a capability that the host declares starts with "Declares: ", and a row that only a person decides starts with "A person sees: ".

Give the check one of the five statuses in [Statuses](agents/records.md#statuses), each with the meaning that the table gives it, so that a status means the same in every row. The value is compared from run to run, so it holds only a fact that stays the same in every run, such as which tools a view called. Anything that varies between runs, such as a count, a size in pixels or a time, goes in the note, which is not compared ([ADR-005](adr/005-a-run-is-judged-against-expected-results.md)).

## 3. Describe it in the reference

Add a row for the check to [`docs/agents/records.md`](agents/records.md), in the table of its kind: "Connection checks", "Scenario checks", "The client's own tools" or "Host rows". Write the id in backticks, as the other rows do, because the tests look for it in that form. The row of a connection or scenario check says what decides each status. The third column of a host row says where the host-report shape gives the row: `initialize`, `checks` or `presses`.

Two tests in `record/docs_test.go` compare the tables with the code. Until the row is there, `go test ./record/` fails with:

```
docs/agents/records.md does not describe the check host.<id>
```

A row whose id no record makes, such as an id with a typing error, fails with:

```
docs/agents/records.md describes host.<id>, which no record makes
```

No test reads the rest of what this step asks for, so check it yourself:

- A press that goes in `hostAnswers` goes as well in the sentence of records.md that names the presses a host answers without a person, in the list "The record reads the report this way".
- For a host row that the probe measures, describe what the probe's view tries in [`probe/README.md`](../probe/README.md), in the table of the checks that need no press or in the table of the presses. The reference sends its readers there.
- When the check depends on something about a server, a client or the machine that is not written down yet, add it to [`docs/assumptions.md`](assumptions.md) in the same pull request ([ADR-010](adr/010-every-assumption-is-written-down.md)).

## 4. Measure it in the probe

[`probe/`](../probe) is a server whose one view measures its host and reports in the host-report shape. The harness's CI runs it in every client on every pull request, so a host row that the probe measures has a value in every client surface. The view is [`probe/page.html`](../probe/page.html), plain HTML and JavaScript without a build step, and the server is [`probe/main.go`](../probe/main.go).

To measure a new row in the view:

1. Write a function that tries the thing and sets `report.checks.<id>` with `row(status, value, note, sameAs)`, as `checkToolCall` and `checkModelContext` do. Send a request to the host with `tried(method, params)`, which gives up after `CHECK_TIMEOUT_MS` and keeps the request's outcome in the report's `methods`. Write the note of a failure with `why(error, method)`. When a test in alpic's MCP Apps conformance suite means the same, give its id in `sameAs`.
2. Call the function from `start()`. A check that needs nothing else goes in the `Promise.all` with the other checks. A check that needs the result of another check runs after it, as `checkMetaSize` runs after the check of `tools_call`. The view hands in its report only when every check is done, and the drivers wait 90 seconds for that report, so give each try a time limit, as the other checks do.
3. Show the row on the view's card: add `[id, label]` to `VIEW_ROWS`, or to `POLICY_ROWS` for a row about the page's policy. The card's labels are shorter than the record's, so that the card stays small.

A row from `initialize` needs no new code in the view, because `snapshot` in `probe/page.html` puts the host's answer to `ui/initialize` in the report as the host sent it, with only the style variables counted rather than copied. The card shows the declared capabilities that `DECLARED` in `probe/page.html` lists, so add a new capability there.

A check that needs a tool of the probe's own gets it in `newServer` in `probe/main.go`, with `Meta: appOnly()` when only the view calls it. `probe/main_test.go` lists every tool with its `_meta.ui`, and fails with `the tools' _meta.ui are ..., want ...` until the new tool is in that list. Add the tool to the table of tools in `probe/README.md` as well.

A check that needs a press gets a button: an entry in `PRESSES` in `probe/page.html`, with the press's name, the button's text and what the press does, and a line in `PRESS_LABELS`. Add a `press` step for the button, followed by an `await_view_call` step for the report, to both `probe_presses` and `probe_links` in `probe/clienttests.json`. Both scenarios need it, because a client surface takes its host rows from the last scenario whose report the record read, and `probe_links` runs after `probe_presses` in the clients that run it. `probe/main_test.go` fails with `clienttests.json presses "<button>", which the page has no button for` when a step names a button that the page does not have.

The probe is a Go module of its own, so `./...` from the repository's root does not reach it. Run its checks inside `probe/`:

```sh
cd probe
go vet ./...
go test -race ./...
golangci-lint run ./...
```

Then check the probe's folder from the repository's root, as a run reads it:

```sh
go run . check probe
```

A connection or scenario check is measured by a scenario whose run makes it, in the example server's folder, [`example/`](../example), or in the probe's. When no scenario makes the check yet, add one.

## 5. Accept the expected files in every client

`record/coverage_test.go` requires that every check the record can make has a value in at least one expected file of `probe/` or `example/`, so that every check is measured in a real client. Until an expected file holds the new check, `go test ./record/` fails with:

```
no expected file in probe/expected or example/expected holds host.<id>: add a scenario that measures it, or list it in notInAnyExpectedFile with the reason
```

The value comes from a run of the real clients. Build the harness's image from your checkout, and run the probe in each client, from the repository's root. For a check that the example server's scenarios make, write `example` in place of `probe` in these commands and in those that follow.

```sh
docker build -f image/Dockerfile -t clienttests:local .
export CLIENTTESTS_IMAGE=clienttests:local
for client in vscode codex claude-desktop claude-code; do
  docker compose --project-directory probe -p "clienttests-$client" \
    -f compose.yaml -f probe/compose.yaml up --build --exit-code-from "$client" "$client"
  docker compose --project-directory probe -p "clienttests-$client" \
    -f compose.yaml -f probe/compose.yaml down
done
```

Each client that measures the new check fails its run, because its expected files do not hold the check yet. The verdict at the end of the client's output has a line like this one for each client surface:

```
  vscode (chat) host.<id> [<label>]: expected no such check, got works
```

Each run leaves its records in `probe/out/<client>/records.json`. Accept them all at once:

```sh
go run . verify -accept -expected probe/expected \
  probe/out/vscode probe/out/codex probe/out/claude-desktop probe/out/claude-code
```

This writes `probe/expected/<client>-<surface>.json` for each client surface, and prints a `wrote` line for each file. Read the diff of `probe/expected/` before you commit it. Each surface that measured the check has its new row. Other rows can change with it, and each change must be one that you meant. For example, a new tool of the probe's that the view calls appears in the value of `<scenario>.view_calls` wherever the view's call reaches the server, and in the value of `host.tools_list` wherever the host answers `tools/list`. Claude Code's CLI draws no views, so its expected file holds no host rows, and a new host row does not change it. Say in the pull request which rows changed and why ([Accepting a change](agents/running.md#accepting-a-change)). Once `probe/expected/` holds a new host row, the site's table of what each client lets a view do shows it, with a page of its own ([View compatibility](compatibility/README.md)).

When you cannot run the clients on your machine, the workflow Clients runs the probe in every client on your pull request, with an image built from the pull request. Every client that measures the new check fails there, and the job's artifact holds the run's folder of each client that failed. Download the artifact, put each client's folder at `probe/out/<client>`, and accept as above ([The artifact](agents/github-action.md#the-artifact)).

A check that no unattended run can make goes in `notInAnyExpectedFile` in `record/coverage_test.go` instead, with the reason. Such a check is one that only a person can decide, or one that the record makes only when the scripted model does something it never does. The test then fails with `an expected file holds <id>, which notInAnyExpectedFile still lists` when a run does measure the check, and with `notInAnyExpectedFile lists <id>, which no record makes` when the check is gone.

## 6. See whether its value varies between runs

A check whose value differs from one run to the next, while nothing changed, fails runs at random. `stability` compares repeated runs and names every check that did not measure the same in all of them. Run the four clients a second time, as in step 5, and keep the folder of each round, because each run empties its client's folder when it starts:

```sh
mkdir -p .tmp
cp -r probe/out .tmp/round1    # after the runs of step 5
# run the four clients again, then:
cp -r probe/out .tmp/round2
go run . stability .tmp/round1 .tmp/round2
```

Two rounds are the least that can show a difference, and more rounds find a value that varies less often. When every check measured the same, `stability` prints:

```
clienttests stability: every check measured the same in all 2 runs
```

Otherwise it prints a line for each check that differed, with the client surface, the id and the values it measured, and exits with 1:

```
vscode 1.149.0 (chat) host.<id>: works: 12 | works: 9
clienttests: 1 client surface(s) measured differently from run to run
```

When the value varies and the status stays the same, the part that varies belongs in the note. Move it there, in the probe's view or in the record, and run the rounds again. Only a value that cannot be made to hold is compared by its status alone. `stability -mark` gives such a check `"match": "status"` in each expected file where it varied:

```sh
go run . stability -mark probe/expected .tmp/round1 .tmp/round2
```

When the status varies, the check needs a fix, because its status is the measurement. `-mark` does not mark such a check, and fails with `these changed status from run to run and need a fix, not a mark:` followed by the client surface and the id.

## 7. Before the pull request

Run the checks that CI runs, from the repository's root:

```sh
gofmt -l .
go vet ./...
go test -race ./...
golangci-lint run ./...
```

Run the same Go commands inside `probe/`, and inside `example/` when you changed it. When you changed the docs, build the site as the Pages workflow does, in `site/`, with `npm ci` and then `npm run build`.

The pull request holds the code, the docs, the probe and the accepted expected files together, and says which rows changed and why. It is reviewed against the decision records before it merges ([AGENTS.md](../AGENTS.md#reviewing-a-pull-request-against-the-decision-records)). A consumer whose runs make the new check sees it as `expected no such check` until it accepts its expected files again, so the next release's note names the check in its `## Checks` section ([Which checks a release changes](agents/releases.md#which-checks-a-release-changes)).
