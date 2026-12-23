# The example server and its consumer folder

This folder is a complete consumer of the harness. It holds a small MCP server
and everything the harness needs to run that server in every client. The
harness's own CI runs it on every pull request (`.github/workflows/clients.yml`),
so it is also the place to start when you set up your own server: copy the
folder's shape, and replace the server and the scenarios with yours.

## The server

`main.go` is an MCP server in Go, built on the official Go SDK. It has no
backend, so it answers the same in every run. It is a Go module of its own,
so the SDK does not become a dependency of the harness.

| Tool | What it does | Seen by |
|---|---|---|
| `add` | adds two numbers, `{"a":2,"b":3}` gives `{"sum":5}` | the model |
| `greet` | greets a person, `{"name":"Ada"}` gives `{"name":"Ada","greeting":"Hello, Ada!"}`, and names the greeting card in `_meta.ui.resourceUri` | the model |
| `greet_again` | greets the person once more, `"Hello again, Ada!"` | the card alone (`"visibility": ["app"]`) |
| `sign` | asks the person before it signs the guest book (an elicitation, in `sign.go`), and gives their answer, `{"action":"accept","name":"Ada","agree":true}`. With `{"ask":"confirm"}` it asks without a field to fill in, and with `{"ask":"url"}` it asks the person to open an address | the model |

The greeting card, `ui://example/greeting`, is the page in `card.html`. It is
an MCP Apps view: the client draws it in a frame and talks to it over
`postMessage`. The card draws the heading "Example greeting card" and the
greeting from greet's result. Its button has "Greet again" on one line and
"by the same name" below it. It calls `greet_again` through the client, the way
a real view refreshes itself, and draws the answer below the first greeting. After each greeting, the card tells the model what
it shows (`ui/update-model-context`).

For a person, `guests.go` adds the pages of a guest book, as three resource
templates of which `example://books/{book}/guests/{guest}/letter` extends
`example://books/{book}/guests/{guest}`, with the values that complete their
variables, and a prompt, `welcome`, that gives two messages.

The server serves stdio by default. With `-http :8080` it serves streamable
HTTP at `http://<host>:8080/mcp` instead.

## The consumer folder

| File | What it holds |
|---|---|
| `clienttests.json` | the server's name, `example`, and the scenarios, with the schema that an editor checks them against |
| `mcp.json` | the server's command in its image, `/usr/local/bin/example-server` |
| `compose.yaml` | the server's service, built from `Dockerfile` in this folder |
| `Dockerfile` | the server's image: the server built for linux/amd64, and nothing else |
| `expected/` | the expected results, one file for each client surface |

The scenarios make each check that a record makes take a value, except the
host rows, which need a view that reports on its host:

| Scenario | What it measures |
|---|---|
| `add` | a tool without a view: the model is offered it and calls it, what the model gets back, and the sum |
| `greet` | a tool with a view: the client reads the card's page, and the card draws the greeting |
| `greet_press` | a press in the card: the button is pressed by its accessible name, "Greet again by the same name", though its text spans two lines, and the card's own call of `greet_again` reaches the server |
| `sign`, `sign_decline`, `sign_cancel` | a question to the person during a call: whether the client shows the form, and whether the server gets the values, the refusal and the cancel |
| `sign_one_field` | the same for a form with one field, whose title holds colons, as a server asks before it acts: VS Code names such a form another way than one with more |
| `sign_confirm`, `sign_url`, `sign_url_decline` | the same for a question without fields, and for one that asks the person to open an address, which they do and do not |
| `letter` | a resource that the person attaches, of a template that extends another one: whether the client completes its variables, and whether it attaches this address and not the shorter one |
| `welcome` | a prompt of two messages in a row by the user, which MCP allows and Goose refuses |
| `widget_context` | a tool of the client's own: Claude's `read_widget_context` reads back what the card told the model |

A client that does not declare questions to the person as a form, as Claude
Desktop in its gateway mode, cannot show the forms of `sign`, and the SDK then
answers the call with a JSON-RPC error. The scenarios with a form say so with
`expect_error`, so the error counts as the right answer there and nowhere else.

## Running it

From the repository's root, with an image of the harness built from this
source, check the folder, then run a client:

```
docker build -f image/Dockerfile -t clienttests:local .
export CLIENTTESTS_IMAGE=clienttests:local
docker run --rm -v "$PWD/example:/consumer" -w /consumer --entrypoint clienttests \
  "$CLIENTTESTS_IMAGE" check
docker compose --project-directory example -p clienttests-vscode \
  -f compose.yaml -f example/compose.yaml up --exit-code-from vscode vscode
```

The client's exit code is the verdict, and its logs, screenshots,
`records.json` and `matrix.md` are in `example/out/vscode`. Replace `vscode`
with `codex`, `claude-desktop`, `claude-code` or `goose` for the other clients.

When a change to the server or the harness changes what a client measures on
purpose, accept the new results and say why in the pull request:

```
docker run --rm -v "$PWD/example:/consumer" -w /consumer --entrypoint clienttests \
  "$CLIENTTESTS_IMAGE" verify -accept -expected expected out/vscode
```
