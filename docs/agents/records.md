# Records, checks and the verdict

A record is what one run measured in one client surface. It is a list of checks. Each check has an id, a label, a status, and often a value and a note. The verdict compares each record with the expected file of its client surface.

The harness makes records from three logs of the run ([running.md](running.md#the-runs-folder)): the scripted model's log (`model.jsonl`), the log of every message between the client and the server (`tap.jsonl`), and the driver's account (`driver.json`), with the text each view drew.

## Statuses

| Status | Meaning |
|---|---|
| `works` | The client did what the check measures. |
| `partly` | The client did it in part. The note says which part failed. |
| `not here` | The client does not offer this, such as views in a terminal client. This is not a failure of the server. |
| `fails` | The client or the server did not do what the check measures. The note says what happened instead. |
| `untested` | The run could not measure it. The note says why, such as a scenario that was skipped for its needs. |

Every status can be expected. A run fails when a status or a value differs from the expected file, not because a status is `fails`. Still, a `fails` that you accept is a known bug, and the pull request that accepts it says so.

## records.json

`records.json` is a list of records:

```json
[
  {
    "client": "vscode",
    "version": "1.149.0",
    "surface": "chat",
    "mode": "scripted model through a language-model provider extension",
    "date": "2026-12-07T14:53:02Z",
    "checks": [
      { "id": "connection.initialize", "label": "Client starts the server", "group": "Connection", "status": "works", "value": "vscode-agent-host 1.149.0" },
      { "id": "note_card.view_drew", "label": "View draws", "group": "show: a note's card", "scenario": "note_card", "status": "works", "value": "Buy milk", "note": "shows \"Buy milk\"" }
    ]
  }
]
```

`group` is the heading that the check appears under in the matrix: `Connection`, a scenario's `title`, or `What the host lets a view do`.

## Connection checks

These describe how the client connected to the server in this client surface. A client may connect more than once. The last connection that the client surface used counts, except for declaring views, which counts when any of the surface's server processes was told of them.

| Id | Label | What decides it |
|---|---|---|
| `connection.initialize` | Client starts the server | `works` with the client's name and version, as the client gave them to the server. `untested` when the client never said who it is, and then the other two connection checks are not made. |
| `connection.protocol` | Protocol version | The MCP protocol version that the client chose. |
| `connection.declares_views` | Declares MCP Apps views | `works`, with what the client declared, when the client declared the MCP Apps extension (`io.modelcontextprotocol/ui`). `not here` when it did not, which does not mean that it draws no views. The note says when only some of the surface's server processes were told. |

A client may also state who it is in each request's `_meta` instead of in `initialize`, as the stateless protocol does. The checks read both.

## Scenario checks

A scenario's checks have ids that start with the scenario's `name`, such as `note_card.offered`. The scenario's tool is the tool of its first script.

| Id | Label | What decides it |
|---|---|---|
| `<scenario>.ran` | Scenario ran | Only for a scenario that was skipped: `untested`, with the needs it lacked as the note. |
| `<scenario>.offered` | Model is offered the tool | `works` with the name under which the client offered the tool to the model, such as `mcp__notes__show`, `notes-show`, or `exec (code mode)` in Codex. `not here` when the client did not offer it. |
| `<scenario>.called` | Model's call reaches the server | `works` with the number of calls the server saw, such as `1 call(s)`. `fails` when the model called the tool and the server saw no call, or when the model never called it. When the server saw no call, the checks below this row are not made for the scenario, so an expected file that holds them shows each as `got no such check`. |
| `<scenario>.answered` | Conversation finishes | Present only when the scenario did not finish as answered: `fails` with the driver's status, `timeout` or `failed`, and its note. `not here` when the client draws no views and the scenario presses a button. |
| `<scenario>.result_form` | What the model gets back | `works`, with the form in which the tool's result reached the model as the value: `text`, `structuredContent`, `text + structuredContent`, `whole result` (the content and structuredContent together, as Codex's code returns them), or `other` (something else, with its first line as the note). `fails` when the server answered with an error. `untested` when the server did not answer, or when no result reached the model. |
| `<scenario>.view_read` | Client reads the view's page | Only when the tool's listing names a `ui://` page. `works` with the page's URI when the client read it in the scenario, or read it earlier in the run and kept it (the note says so). `not here` when the client never read it. |
| `<scenario>.view_drew` | View draws | Only when the tool's listing names a `ui://` page. `works` when every text of `expect_view_text` appears somewhere in the text that the views drew. The value is the first line of that text, cut to 80 bytes. `fails` when one of those texts is missing (the note names it) or when no text appeared. `untested` when the client's driver cannot read views. `not here` when the client never reads a view's page. |
| `<scenario>.view_calls` | View's own calls reach the server | Only when the tool's listing names a `ui://` page. `works` with the names of the tools that the view called itself as the value, and how often in the note. A call counts as the view's when it comes after the model's first call of the scenario's tool, and its tool is not one that the scenario scripts. So a view that calls a scripted tool is not counted here. `partly` when some of the view's calls failed or went unanswered. `untested` when the view made no call of its own. `not here` when the client never reads a view's page. |
| `<scenario>.expect.<path>` | the expectation's `label` | `works` with the value found, when it equals the expectation. `fails` with the value found and `want <value>` in the note. |
| `<scenario>.page_report` | View's report reaches the server | Only in a scenario of the `page_report` tool, and only when no report arrived. When a report arrives, the scenario has host rows instead ([Host rows](#host-rows)). `fails` when the scenario has more than one message and no report came back. `untested` when the scenario has one message, so it never asks for the report back. `not here` when the client never read a view's page. |

The call counts of a view vary, because a view calls again when it resizes or comes into sight. So the value of `view_calls` is which tools were called, and the counts are only in the note, which the verdict does not compare.

## The client's own tools

A scenario with `client_tool: true` ([scenarios.md](scenarios.md#the-clients-own-tools)) has these checks for the client's tool, decided from the model's log:

| Id | Label | What decides it |
|---|---|---|
| `<scenario>.client_tool.offered` | Model is offered the client's tool | `works` with the name the client offered. `not here` when it did not, and then neither check below is made. |
| `<scenario>.client_tool.called` | Model calls the client's tool | Only when the client offered the tool and the model never called it: `fails`. |
| `<scenario>.client_tool.answers` | The client's tool answers | Only when the model called the tool. `works` with the first line of the tool's answer. `fails` when no result reached the model. |

## Host rows

When `page_report` names a tool and its view reports on its host, the record holds a host row for each thing the report measured. Their ids start with `host.` and they appear under the heading "What the host lets a view do".

The harness reads two shapes of report, both made by servers whose views measure their host. One is made by the `diagnose` view of bb, an MCP server for Bitbucket. The other is made by the `check_views` view of mm-mcp, an MCP server for Mattermost. A report in another shape gives one row, `host.report`, which is `untested` and names the report's keys. A documented shape that any server can use is not defined yet ([assumptions.md](../assumptions.md)). Some rows come from one shape alone: the `host.press.*` rows come from bb's view, whose links use Bitbucket's own scheme, and rows such as `host.sees.*` come from mm-mcp's view.

| Id | Label |
|---|---|
| `host.info` | Host, as the view meets it |
| `host.declares.serverTools` | Declares: a view's tool calls |
| `host.declares.serverResources` | Declares: a view's resource reads |
| `host.declares.openLinks` | Declares: open a link |
| `host.declares.message` | Declares: send a message |
| `host.declares.updateModelContext` | Declares: update the model's context |
| `host.declares.downloadFile` | Declares: download a file |
| `host.declares.logging` | Declares: a view's log messages |
| `host.fullscreen` | Offers full screen |
| `host.container` | Room for an inline view |
| `host.tools_call` | A view's tool call reaches the server |
| `host.resources_read` | A view's resource reads are answered |
| `host.meta_kib` | Largest _meta a view's call carries |
| `host.model_context` | A view's context update is taken |
| `host.data_image` | A data: image draws |
| `host.csp_blocks` | An unlisted address is blocked by policy |
| `host.report` | The view's report is read |
| `host.press.fullscreen` | Full screen on request |
| `host.press.inline` | Back inline |
| `host.press.clipboard` | A view writes the clipboard |
| `host.press.message` | A view's message reaches the chat |
| `host.press.link_own_scheme` | A view's link opens, Bitbucket's scheme |
| `host.press.link_other_scheme` | A view's link opens, the other scheme |
| `host.press.window_open` | window.open opens a page |
| `host.press.plain_link` | A plain link opens a page |
| `host.result` | The tool's result reaches the view whole |
| `host.page_age` | The view's page is the server's build |
| `host.csp_image` | An unlisted image is blocked by policy |
| `host.csp_listed` | A declared address's fetch gets through |
| `host.csp_listed_img` | A declared address's image gets through |
| `host.policy` | The policy matches what the host approved |
| `host.size` | The frame follows the view's height |
| `host.sees.buttons` | A person sees: buttons |
| `host.sees.pictures` | A person sees: pictures |
| `host.sees.links` | A person sees: links |
| `host.sees.fullscreen` | A person sees: full screen |

`host.press.message` says where a message that the view sent ended up: `sent` when the model was given it in the scenario, `draft` when it waited unsent in the person's message box, or `not sent`.

## The expected file

An expected file holds what one client surface is expected to measure. `verify -accept` writes it from a run.

```json
{
  "client": "vscode",
  "version": "1.149.0",
  "surface": "chat",
  "checks": [
    { "id": "connection.initialize", "label": "Client starts the server", "status": "works", "value": "vscode-agent-host 1.149.0" },
    { "id": "note_card.view_calls", "label": "View's own calls reach the server", "status": "works", "value": "refresh_view" },
    { "id": "host.container", "label": "Room for an inline view", "status": "works", "match": "status" }
  ]
}
```

- Each check holds the expected status, and the expected value unless `match` is `"status"`.
- `"match": "status"` compares the status alone, because the check's value varies from run to run. `stability -mark` sets it ([running.md](running.md#a-value-that-varies-between-runs)).
- Notes are not kept, so a note never makes a run fail.

## Differences

The verdict compares each record with its expected file. These differences fail a run:

| Difference | Printed as |
|---|---|
| The client's version changed | `<client> (<surface>) [client version]: expected 1.148.0, got 1.149.0` |
| A check's status or value changed | `<client> (<surface>) <id> [<label>]: expected works: Buy milk, got fails (no view's text appeared)` |
| An expected check was not measured | `... <id> [<label>]: expected works: ..., got no such check` |
| A check was measured that is not expected | `... <id> [<label>]: expected no such check, got works: ...` |
| A client surface has no expected file | `<client> (<surface>): expected an expected file /consumer/expected/<client>-<surface>.json, got none` |
| An expected client surface was not recorded | `<client> (<surface>): expected a record of the surface (<file>), got none: the driver ran no scenario there` |

A check is missing or new when a scenario is added, renamed or removed, when its expectations change, or when a client starts or stops doing something, such as reading a view's page.

## The matrix

`matrix.md` shows the records as tables: a table of the clients and their modes, then one table for each group of checks, with a row for each check and a column for each client surface. Each cell is the status, then the value, then the note in parentheses. A cell is `-` when the client surface did not make that check. The `matrix` command makes one matrix from several runs, so all clients appear side by side ([running.md](running.md#the-harnesss-commands)).
