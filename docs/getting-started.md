# Getting started

This page sets up a first run of one client against your own MCP server. You write a folder with three small files and an empty folder, run one client, look at what it measured, and accept the result.

If you would rather start from files that already work, the folder [`example/`](../example) in this repository is the same setup for a small server written in Go. The harness's own CI runs it in every client.

## What you need

- An MCP server whose tools answer with views, as MCP Apps describes: a tool names its page in `_meta.ui.resourceUri`, and the page is a `ui://` resource. This page uses a server on stdio, which the harness starts inside a Linux container. A server on HTTP works too: its `mcp.json` gives its URL instead of a command ([An HTTP server](agents/http-servers.md)).
- Docker Engine 28 or later, with Compose, on an amd64 machine.
- The harness's image. Each release publishes one ([releases](agents/releases.md)). This page builds one from a checkout of this repository:

  ```sh
  docker build -f image/Dockerfile -t clienttests:local .
  ```

## 1. Write the folder

Make a folder in your server's repository, such as `tests/clients/`. It holds these files.

`clienttests.json` names your server and lists the scenarios. A scenario is one conversation in a client. This one asks the model to call your tool `show_note` with the note's id, and expects the view to show the note's text:

```json
{
  "$schema": "https://vriesdemichael.github.io/mcp-client-tests/clienttests.schema.json",
  "server": "notes",
  "scenarios": [
    {
      "name": "show_note",
      "title": "show a note",
      "steps": [
        { "call": { "tool": "show_note", "arguments": { "id": 1 } } }
      ],
      "expect_view_text": ["Buy milk"],
      "expect": [
        { "label": "the result names the note", "path": "id", "equals": 1 }
      ]
    }
  ]
}
```

Read it from the top:

- `$schema` lets your editor check the file as you type, and explain each field when you point at it. The harness ignores it.
- `server` is the name that the clients give your server. Clients put it before your tools' names, as in `mcp__notes__show_note`, and the scripted model finds your tools by it.
- `name` is the scenario's id. It names the scenario's results, such as the screenshot `show_note-chat.png`. `title` is the heading that a person reads above the scenario's results.
- `steps` is what happens in the conversation, in order. The `call` step makes the model call `show_note` with `{"id": 1}`. The model is a scripted one, so it makes exactly this call in every client and every run. Other steps press a button in a view or wait for the view to call your server ([steps](agents/scenarios.md#steps)).
- `expect_view_text` is text that the view must show once the conversation is over. Here the view must show the note, "Buy milk".
- `expect` checks the tool's result: the value at `id` in the result's `structuredContent` must be `1`. The `label` is what the results call this check.

`mcp.json` says how to start your server, in the shape that most clients use:

```json
{ "mcpServers": { "notes": { "command": "/app/notes-server", "args": ["--stdio"] } } }
```

`compose.yaml` gives the image that your server runs in. The harness adds the relay to it. This one runs a Linux build of the server in a plain Debian image:

```yaml
services:
  server:
    image: debian:bookworm-slim
    volumes: [./bin/notes-server:/app/notes-server:ro]
```

`expected/` is an empty folder for now. It will hold the results that you accept.

Add `out/` to your `.gitignore`, because each run writes its results there. On Linux, make the folder as well, with `mkdir -p tests/clients/out`, because Docker would make it as root.

Check the folder before the first run. This reads the files as a run would and names each mistake, such as a misspelt field, in a second instead of minutes into a run:

```sh
docker run --rm -v "$PWD/tests/clients:/consumer" -w /consumer --entrypoint clienttests \
  clienttests:local check
```

It ends with `The folder is ready to run.` when it found nothing wrong.

## 2. Run one client

The harness's own `compose.yaml` is in this repository. Your `compose.yaml` completes it. Run VS Code, from your repository's root:

```sh
export CLIENTTESTS_IMAGE=clienttests:local
docker compose --project-directory tests/clients -p clienttests-vscode \
  -f <path to this repository>/compose.yaml -f tests/clients/compose.yaml \
  up --exit-code-from vscode vscode
```

With a release, use the `compose.yaml` from the release's assets in place of this repository's, and leave `CLIENTTESTS_IMAGE` unset, because that file names the release's image itself.

The first run downloads VS Code into the project's volume. The run then fails, because `expected/` holds no file yet. Its last lines name a difference for each of VS Code's two client surfaces, the chat view and the Agents Window, such as `vscode (chat): expected an expected file /consumer/expected/vscode-chat.json, got none`. The path is the folder as the client container sees it.

## 3. Look at what it measured

The run wrote its results to `tests/clients/out/vscode/`:

- `matrix.md` is a table of every check, with its status and value, for each client surface.
- `show_note-chat.png` and `show_note-agents.png` are screenshots of VS Code's chat view and its Agents Window at the end of the scenario. Each scenario gets one in each client surface.
- `show_note-chat.view.png` and `show_note-agents.view.png` are images of the view as VS Code drew it, with the line of the tool call above it, cut from the window.
- `show_note-chat.view.txt` and `show_note-agents.view.txt` hold the text that the views drew.

Check that the matrix shows what you expect. For example, "View draws" should be `works` and name the note's text.

## 4. Accept the result

When the run measured what you expect, accept it. This writes the expected files from the run:

```sh
docker run --rm --user "$(id -u):$(id -g)" -v "$PWD/tests/clients:/consumer" -w /consumer \
  --entrypoint clienttests "$CLIENTTESTS_IMAGE" verify -accept -expected expected out/vscode
```

Commit `tests/clients/expected/`. Run the client again, and the run now passes with `clienttests verify: 2 client surfaces as expected`.

## 5. Add the other clients

Run the same command with `codex`, `claude-desktop`, `claude-code` or `goose` in place of `vscode`, in all three places: the project name's last part, `--exit-code-from`, and the service. Give each client a project of its own, so that runs in parallel share nothing. Accept each client's results the same way.

In CI on GitHub, the harness's GitHub Action runs every client, each in a project of its own, and puts each client's table in the job's summary. The images of each scenario are in `report.html`, in the artifact that the summary links to, because a job summary cannot show images:

```yaml
      - uses: actions/checkout@v7
      - uses: vriesdemichael/mcp-client-tests@<release tag>
        with:
          folder: tests/clients
```

[The GitHub Action](agents/github-action.md) describes its inputs and what the runner needs. On any other CI, run the same commands as above on a runner that has Docker Compose. The exit code of each project is that client's verdict.

## Next

- Write a scenario for each thing a person does with your views: [scenarios](agents/scenarios.md).
- Understand a failed run: [troubleshooting](agents/troubleshooting.md).
- See [how a run works](how-it-works.md).
