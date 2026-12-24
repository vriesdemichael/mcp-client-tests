# Running clients and reading the result

A run tests one client. It is a Docker Compose project made of the harness's `compose.yaml` and the consumer's own `compose.yaml` ([consumer-folder.md](consumer-folder.md)). In GitHub Actions, the harness's action runs these same projects, one per client ([github-action.md](github-action.md)).

## What a run needs

- Docker Engine 28 or later, with Compose, on an amd64 machine. The server's container mounts the harness's binary from the harness's image, and that kind of mount needs Docker Engine 28.
- Internet access, because each client is downloaded from its vendor, and Claude Desktop and Codex load their view frames from their vendors' domains.
- Permission to run a container with `seccomp=unconfined` and `apparmor=unconfined`, for Claude Desktop.
- The harness's image and its `compose.yaml`, from the same release or the same checkout. A release publishes both: the image on GHCR, and a `compose.yaml` that names that image by its digest, so `CLIENTTESTS_IMAGE` need not be set ([releases.md](releases.md#what-a-release-contains)). From a checkout of mcp-client-tests, build the image and name it in `CLIENTTESTS_IMAGE`:

  ```sh
  docker build -f image/Dockerfile -t clienttests:local .
  export CLIENTTESTS_IMAGE=clienttests:local
  ```

## Run one client

```sh
export CLIENTTESTS_IMAGE=<the harness's image>
docker compose --project-directory tests/clients -p clienttests-vscode \
  -f <harness>/compose.yaml -f tests/clients/compose.yaml \
  up --exit-code-from vscode vscode
```

- `CLIENTTESTS_IMAGE` names the harness's image for a checkout's `compose.yaml`. Leave it unset with a release's `compose.yaml`, because a set variable replaces the image that the release names.
- `--project-directory` is the consumer folder.
- `-p` names the project. Give each client a project of its own, such as `<your server>-<client>`. A name that another consumer folder on the same machine also uses shares that folder's containers and cache. The client cache is a volume of the project, so the client is downloaded once for each project name. To keep the clients in a folder on the host instead, set `CLIENTTESTS_CACHE` to that folder, one folder for each project; the GitHub Action does this to save the clients between jobs.
- The two `-f` files are the harness's file first and the consumer's file second.
- `up ... vscode` starts the client's service and, through its dependencies, the server and any backend.
- `--exit-code-from vscode` makes the command's exit code the client's verdict: 0 when every client surface measured what is expected, and not 0 otherwise.

The client is one of `vscode`, `codex`, `claude-desktop`, `claude-code` and `goose`. Replace it in the three places: the project name, `--exit-code-from`, and the service.

After the run, remove the project's containers with the same files and project name:

```sh
docker compose --project-directory tests/clients -p clienttests-vscode \
  -f <harness>/compose.yaml -f tests/clients/compose.yaml down
```

`down` keeps the cache volume. `down -v` removes it, and the next run downloads the client again.

To run the client again, give the same `up` command again, with or without a `down` in between. Without one, Compose starts the container that exists, which still holds the files of the earlier run. The client's container therefore empties its `/tmp` when a run starts, where the client keeps its profile and its temporary files, and gives the client a new home there. So the client starts every run as it does the first time, and a second run measures what the first did.

## Run several clients

Run each client in its own project. Projects share nothing, so they can run at the same time:

```sh
pids=""
for client in vscode codex claude-desktop claude-code goose; do
  docker compose --project-directory tests/clients -p "clienttests-$client" \
    -f <harness>/compose.yaml -f tests/clients/compose.yaml \
    up --exit-code-from "$client" "$client" > "$client.log" 2>&1 &
  pids="$pids $!"
done
failed=0
for pid in $pids; do
  wait "$pid" || failed=1
done
exit "$failed"
```

Wait for each project by its process id, as above. A bare `wait` returns 0 even when a client failed, so a script that ends with it passes every run.

Each project starts its own server container, so a backend that runs as a service starts once for each project too. A backend on the host is shared by all of them.

## The verdict

The last lines of the client's output give the verdict.

When every client surface is as expected:

```
clienttests verify: 2 client surfaces as expected
```

When something differs:

```
clienttests verify: 1 difference(s) in vscode (chat)
  vscode (chat) note_card.view_drew [View draws]: expected works: Buy milk, got fails (no view's text appeared)
A difference is a change of behaviour: fix it, or, when it is meant, accept the run's records.json with clienttests verify -accept and say why in the change.
```

Each difference names the client surface, the check's id and label, what the expected file holds, and what the run measured, with the check's note in parentheses. [records.md](records.md#differences) lists every kind of difference.

Two other lines can come before the verdict:

- `clienttests: the vscode driver ended with 1; its log and screenshots are in the run's folder`. The driver failed, so the run fails even when the records match.
- `clienttests: the run recorded no client surface: no scenario ran`. Nothing was recorded, so nothing could be judged.

A run can also stop before it drives the client, with a line that starts with `client:`. [troubleshooting.md](troubleshooting.md) lists those messages.

## The run's folder

Each run writes to `out/<client>/` in the consumer folder. The client's container empties the folder when it starts, so the folder holds one run. Copy it elsewhere to keep it.

The folder belongs to the owner of `clienttests.json`. The container writes as root, and Claude Desktop's and Claude Code's drivers as a user of their own, and on a Linux host those would own the files. So when the run ends, whatever its verdict, the container gives `out/<client>/` and everything in it to the user and group that own the `clienttests.json` it was given, and takes away the right of others to write there. You set nothing for this. Docker Desktop on Windows and macOS shows a mounted file as the container's own user's, so there the container changes nothing, and the files are yours on the host anyway.

Three things on a Linux host are outside this:

- `out/` itself. The container sees only `out/<client>/`. When `out/` does not exist, Docker makes it, as root. Make it yourself before the first run, with `mkdir -p tests/clients/out`, and it is yours. The GitHub Action makes it.
- During the run, the folder belongs to the container's users. A container that is killed, rather than stopped, leaves it so.
- A Docker daemon that maps the container's users to other users of the host, such as rootless Docker or one with `userns-remap`, has not been tried. The container gives the folder to the owner of `clienttests.json` as it sees that owner, and whether that is you on such a host is not known.

When the container cannot give a file away, the run prints `clienttests: the run's folder is not handed to the owner of clienttests.json, so its files may be root's: ...` with the first refusal, and its verdict stands.

| File | Written for | What it holds |
|---|---|---|
| `records.json` | every client | the records of the run, one for each client surface ([records.md](records.md#recordsjson)) |
| `matrix.md` | every client | the records as tables, one column for each client surface |
| `driver.json` | every client | the driver's account: the client, its version and mode, `no_views` when the client draws no views, as Claude Code's CLI, and each scenario with its client surface, start, end and status (`answered`, `timeout`, `skipped` or `failed`), with a note |
| `model.jsonl` | every client | the scripted model's log: one line for each request, with the tools offered, the tools that VS Code named as held back (`deferred`), what was said, what the client told the model after it (`context`), the script that a message in a person's words stands for (`script`), the call made and the result given back |
| `model.err` | every client | the scripted model's own errors |
| `tap.jsonl` | every client | every message between the client and the server, in both directions, one line each, with the time, the direction and the server process |
| `<scenario>-<surface>.png` | VS Code, Codex, Claude Desktop, Goose | a screenshot of the client's whole window at the end of the scenario, one image pixel to a CSS pixel |
| `<scenario>-<surface>.view.png` | VS Code, Codex, Claude Desktop, Goose | an image of the scenario's last view as the client drew it: the client's line for the tool call and the view below it, cut from the window with a small margin, at two image pixels to a CSS pixel ([clients.md](clients.md#images-of-the-views)). There is no file when no view drew text, or when the driver could not find the view's area. |
| `<scenario>-<surface>.view-fit.json` | VS Code, Codex, Claude Desktop, Goose | what the driver measured of the last view's width, in CSS pixels: `frame`, `shown` and `reach`, or `why` it could not. The check `<scenario>.view_fits` is made from it |
| `<scenario>-<surface>.view-image.txt` | VS Code, Codex, Claude Desktop, Goose | what the driver did for the view's image: `written`, `written;` and what the image leaves out, or `no image:` and why. The driver prints the same in a line with `view image:` |
| `<scenario>-<surface>.picture-<name>.png` | VS Code, Codex, Claude Desktop, Goose | for a press with a `picture` ([scenarios.md](scenarios.md#press)), the client's whole window once the press has had its effect, as the client showed it, at two image pixels to a CSS pixel ([clients.md](clients.md#pictures-after-a-press)) |
| `<scenario>-<surface>.picture-<name>.json` | VS Code, Codex, Claude Desktop, Goose | the press of that picture: its step, its button, the picture's name, and what the driver said, `written`, `written;` and a note, or `no picture:` and why. The driver prints the same in a line with `picture <name>:` |
| `<scenario>-<surface>.question-<step>.json` | all | for a call with a `question` ([scenarios.md](scenarios.md#a-question-during-a-call)): its step, its time, whether the client showed the question (`shown`), what the driver answered (`chose`), why there was no person to ask (`nobody`), and `why` the driver could not answer |
| `<scenario>-<surface>.question-<step>.png` | VS Code, Codex, Claude Desktop, Goose | the client's window as it showed the question, before the driver answered |
| `<scenario>-<surface>.prompt-<step>.json` | every client | for a `prompt` step ([scenarios.md](scenarios.md#prompt)): its step, its time, whether the client has a way to run a prompt (`ran`), what the driver typed for it (`typed`), and what the client wrote when it ended the turn without the model (`said`, Goose only) |
| `<scenario>-<surface>.attach-<step>.json` | every client | for an `attach` step ([scenarios.md](scenarios.md#attach)): its step, its time, whether the client has a way to attach a resource (`ran`), the message that the driver typed (`typed`), what the message box held when it was sent (`held`), the template's variables whose value the client offered (`offered`), and what the client suggested last for each variable (`suggested`) |
| `<scenario>-<surface>.link-<step>.json` | VS Code, Codex, Claude Desktop, Goose | for a press with a `link` ([scenarios.md](scenarios.md#press)): its step, its time, whether the client asked the person first (`asked`), what the driver chose (`chose`), the address of a page that the client opened in itself (`shown`), whether its log says that it handed the link on while no address was seen (`handed`, Codex only), and `why` the driver could not choose |
| `opened.jsonl` | VS Code, Codex, Claude Desktop, Goose | each address that the client handed the system to open, with the time. There is no file when it handed over none |
| `<scenario>-<surface>.view.txt` | VS Code, Codex, Claude Desktop, Goose | the text that the views drew in the scenario |
| `runtime.json` | Codex, Claude Desktop, Claude Code | what the client fetched or ran besides its pinned build, such as Claude Desktop's Claude Code engine |
| `composer.jsonl` | Claude Desktop | text that a view left waiting in the message box |
| `app.exit` | Claude Desktop | written only when the app ended before the run did: its exit status and the time. A status above 128 is 128 and the number of the signal that ended it, so 139 is a segmentation fault |
| `openbox.log` | Claude Desktop | what the window manager said, which is nothing when all is well |
| `app-crash-<id>.dmp` | Claude Desktop | the minidump that the app's own crash handler wrote when the app crashed |
| `<scenario>-<n>.jsonl`, `<scenario>.transcript.jsonl` | Claude Code | each session's output and transcript, of `claude -p` |
| `<scenario>-terminal.screen.txt`, `<scenario>-terminal.transcript.jsonl` | Claude Code | what the terminal held at the end of the scenario, and its session's transcript |
| `<scenario>-terminal.question-<step>.txt` | Claude Code | the terminal as it showed the question, before the driver answered |
| `vscode.log`, `app.log`, `app-main.log`, `app.out` | VS Code, Codex, Claude Desktop, Goose | the client's own log |
| other `.png` files, such as `00-home.png` | VS Code, Codex, Claude Desktop, Goose | screenshots of the client as it started |
| `drift-*` | VS Code, Codex, Claude Desktop, Goose | a screenshot and the accessibility tree at the step where the driver could not find what it looks for ([clients.md](clients.md#layout-files)) |
| `calibrate/` | VS Code, Codex, Claude Desktop, Goose | with `DRIVE=calibrate`, a screenshot and the accessibility tree of every step ([clients.md](clients.md#layout-files)) |

When a check fails, start with the image of the view, the screenshot and the `.view.txt` file of its scenario, then the scenario's lines in `tap.jsonl` and `model.jsonl`. The `report` command puts the images, the view texts and the checks of every client side by side in one page ([The report](#the-report)).

## The report

`clienttests report` writes one HTML file from one or more run folders, so that a person can see what each view looked like in each client without opening the folders one by one. The GitHub Action writes it as `out/report.html` and uploads it ([github-action.md](github-action.md#the-artifact)). To write it after a local run:

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/tests/clients:/consumer" -w /consumer \
  --entrypoint clienttests "$CLIENTTESTS_IMAGE" report -expected expected -out out/report.html out
```

The page holds, for each client surface:

- the client's version and mode, and when the run started;
- the verdict against the expected files, as `verify` gives it, with each difference;
- the checks that belong to no scenario, such as the connection's;
- for each scenario, the status the driver gave it in `driver.json`, the scenario's checks with each differing row marked and its expected value, the text that the views drew (`<scenario>-<surface>.view.txt`), and beside them the image of the last view as the client drew it (`<scenario>-<surface>.view.png`), with the pictures after its presses (`<scenario>-<surface>.picture-<name>.png`) below it, each named by its button and its picture's name, and the screenshot of the whole window (`<scenario>-<surface>.png`) below those;
- when the driver stopped early, the screenshots it took where it stopped: `drift-*.png` and VS Code's `failure.png`.

Each driver takes one screenshot of a scenario in a surface, and at most one image of its view, when the scenario ends, so the report holds one of each for each scenario and surface. It leaves out the screenshots of the client as it started, such as `00-home.png`, because they show no view. The image of the view is shown at its size in CSS pixels, half its size in pixels, so it is as large as in the client and sharp. When a scenario has a screenshot but no image of its view, the report says why, in the driver's words from `<scenario>-<surface>.view-image.txt`. When the image leaves part of the view out, the report says what beside it. Claude Code's driver takes no screenshots and no images, so its scenarios have none.

The images are inside the file as `data:` URIs, so the file opens in a browser from a downloaded artifact, with no server and no network. A screenshot of a client's window is 60 to 150 KB and an image of a view 10 to 30 KB, so a run of four clients with four scenarios each makes a report of about 3 MiB. A file larger than 4 MiB is neither, and the report leaves it out and says so. The page loads no fonts, styles or scripts from anywhere.

Always pass `-expected`, because its default, `tests/clients/expected`, is a path from a repository's root, as with `verify`. The command fails when the folders hold no `records.json`.

## The harness's commands

The harness's image holds the `clienttests` command. Run it with the consumer folder mounted. In the commands on this page, `$CLIENTTESTS_IMAGE` is the harness's image: a local build, or a release's image, such as `ghcr.io/vriesdemichael/mcp-client-tests:v1.2.0`.

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/tests/clients:/consumer" -w /consumer \
  --entrypoint clienttests "$CLIENTTESTS_IMAGE" <command> <arguments>
```

`--user` runs the command as you. Without it the command runs as root, and on a Linux host a file that it writes, such as an expected file or the report, is root's.

| Command | What it does |
|---|---|
| `check` | Reads the consumer folder as a run would, without starting anything: `clienttests.json`, `mcp.json`, `compose.yaml` and the expected files. Prints each problem with where it is, or `The folder is ready to run.` Exits with 1 when it found a problem ([scenarios.md](scenarios.md#checking-the-file)). |
| `verify -expected expected out/vscode out/codex` | Compares every `records.json` under the given folders with its expected file, and prints the verdict and the folder that holds each difference's evidence. Exits with 1 when something differs. |
| `verify -json -expected expected out/vscode` | The same, printed as JSON: `{"pass": ..., "summary": ..., "differences": [...], "stale_notes": [...]}`. `stale_notes` are the checks that measure what is expected and whose note the run words otherwise, or gives where the file has none. |
| `verify -accept -expected expected out/vscode` | Writes the expected files from the run's records ([Accepting a change](#accepting-a-change)). |
| `images -expected expected out/vscode` | In a consumer folder with an `images/` folder, writes each client surface's pictures from a run that measured what its expected file holds, and prints `wrote <path>` for each file. A picture that the run does not give stays as it is. Exits with 1, and names the surfaces, when a surface differs from its expected file; those keep their pictures ([The pictures of each client surface](records.md#the-pictures-of-each-client-surface)). |
| `stability <run folder> <run folder>...` | Compares repeated runs, and names every check that did not measure the same in all of them. A client surface that some runs hold no record of is named once, and compared among the runs that hold it. Exits with 1 when a check differed or a surface was missing. |
| `stability -expected expected <run folder> <run folder>...` | Compares repeated runs in the same way, and leaves out each check that the expected files already compare by status and whose status was the same in every run. |
| `stability -mark expected <run folder> <run folder>...` | Compares repeated runs in the same way, and marks each check whose value varied in its expected file, to be compared by status ([A value that varies between runs](#a-value-that-varies-between-runs)). Exits with 0 when every varying check was marked. Exits with 1 when a check's status varied, or when a client surface has no expected file yet. |
| `matrix -out matrix.md out` | Writes one matrix of every `records.json` under the given folders, so all clients appear side by side. |
| `report -expected expected -out out/report.html out` | Writes one HTML page of every `records.json` under the given folders ([The report](#the-report)). |

Always pass `-expected`. Its default is `tests/clients/expected`, a path from a repository's root, while inside the mounted consumer folder the path is `expected`.

## Accepting a change

When a run differs because the server's behaviour changed on purpose, accept the run:

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/tests/clients:/consumer" -w /consumer \
  --entrypoint clienttests "$CLIENTTESTS_IMAGE" verify -accept -expected expected out/vscode
```

This writes `expected/<client>-<surface>.json` for each client surface in the run. A check that the earlier file compared by status stays compared by status. In a consumer folder with a `history/` folder, an expected file of another client version than the run's is first kept there, unchanged ([The history of earlier client versions](records.md#the-history-of-earlier-client-versions)). In one with an `images/` folder, a client surface whose client version changes also gets its pictures from the run ([The pictures of each client surface](records.md#the-pictures-of-each-client-surface)).

Then:

1. Read the diff of the expected files. Every changed line must be a change that you meant.
2. Commit the expected files in the same pull request as the change that caused them.
3. Say in the pull request which checks changed and why.

Never accept a run to make a failure go away. A difference that you did not mean is a bug, in the server or in the scenario.

A new client version changes the `version` of every expected file of that client. That happens when the harness is updated, and the harness's release note says which checks change ([ADR-008](../adr/008-a-release-is-a-tested-set-of-client-versions.md)).

## A value that varies between runs

Some values differ from one run to the next even when nothing changed, such as a size that depends on when the view measured itself. Such a check fails runs at random. Find these checks by running the same client twice and comparing:

```sh
# after the first run
cp -r tests/clients/out/vscode .tmp/round1
# after the second run
cp -r tests/clients/out/vscode .tmp/round2
```

`-mark` changes expected files that exist, so accept one of the runs first if `expected/` holds no file for the client yet. Then compare the two rounds, from a folder that holds both, and mark the varying checks:

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD:/work" -w /work \
  --entrypoint clienttests "$CLIENTTESTS_IMAGE" stability -mark tests/clients/expected .tmp/round1 .tmp/round2
```

`-mark` gives each varying check `"match": "status"` in its expected file, so later runs compare only its status. A check whose status varied, not only its value, is not marked, and the command names it. Such a check needs a fix, because its status is the measurement. A check that appears in one run and not in the other varies too.
