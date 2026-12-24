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

`report_scenario` is the scenario whose view's report the host rows come from: the last scenario that reported, because a later report's rows take the places of an earlier one's. It is missing when no view reported. The image of that scenario's view, `<report_scenario>-<surface>.view.png` in the run's folder, is the picture of what the host rows measured ([The pictures of each client surface](#the-pictures-of-each-client-surface)).

## Connection checks

These describe how the client connected to the server in this client surface. A client may connect more than once. The last connection that the client surface used counts, except for declaring views or elicitation, which counts when any of the surface's server processes was told of them.

| Id | Label | What decides it |
|---|---|---|
| `connection.initialize` | Client starts the server | `works` with the client's name and version, as the client gave them to the server. `untested` when the client never said who it is, and then the other connection checks are not made. |
| `connection.protocol` | Protocol version | The MCP protocol version that the client chose. |
| `connection.declares_views` | Declares MCP Apps views | `works`, with what the client declared, when the client declared the MCP Apps extension (`io.modelcontextprotocol/ui`). `not here` when it did not, which does not mean that it draws no views. The note says when only some of the surface's server processes were told. |
| `connection.declares_elicitation_form` | Declares questions to the person, as a form | `works` when the client declared elicitation in form mode to any of the surface's connections: the server can ask the person to fill in a form in the client. `not here` when it did not. An `elicitation` capability without a mode is form mode. It says what the client declares, not that it shows a form. |
| `connection.declares_elicitation_url` | Declares questions to the person, at an address | The same for URL mode: the server can ask the person to open an address. |
| `connection.lists_resources` | Asks for the server's resources | `works` when the client asked for them (`resources/list`) before it first read a view's page. `not here` when it never asked. `untested` when it asked only after it had read a view's page, because a view can ask its host for the resources too and the request then looks the same, or when the server does not say that it serves resources. |
| `connection.lists_resource_templates` | Asks for the server's resource templates | The same for `resources/templates/list`. |
| `connection.lists_prompts` | Asks for the server's prompts | The same for `prompts/list`, and for a server that says it serves prompts. What the client asks while a `prompt` step runs is left out, because Goose looks a server's prompts up only then: such a client is `not here` in this row and `works` in the next. `untested` also when the client spoke to the server only during such a step. |
| `connection.runs_prompts` | Runs a prompt of the server's for a person | Only when a scenario has a `prompt` step. The result of the last prompt that worked in the client surface, or else of the last one, as its `<scenario>.prompt.<n>` row gives it. |
| `connection.attaches_resources` | Attaches a resource of the server's for a person | Only when a scenario has an `attach` step with a `resource`. The result of the last one that worked in the client surface, or else of the last one, as its `<scenario>.attach.<n>` row gives it. |
| `connection.attaches_template_resources` | Attaches a resource of a template's for a person | The same for an `attach` step with a `template`, from its `<scenario>.template.<n>` row. |
| `connection.completes_arguments` | Offers a person the server's values for an argument | The same, from its `<scenario>.completion.<n>` row. Also `works` when the client offered the server's value for some of a step's variables and not for all; the note names both. |

A client may also state who it is in each request's `_meta` instead of in `initialize`, as the stateless protocol does. The checks read both.

## Scenario checks

A scenario's checks have ids that start with the scenario's `name`, such as `note_card.offered`. The scenario's tool is the tool of its first script.

| Id | Label | What decides it |
|---|---|---|
| `<scenario>.ran` | Scenario ran | Only for a scenario that was skipped: `untested`, with the needs it lacked as the note. |
| `<scenario>.offered` | Model is offered the tool | `works` with the name under which the client offered the tool to the model, such as `mcp__notes__show`, `notes-show`, `notes-show (after tool_search_tool)` where VS Code offered the tool only after the model searched for it, or `exec (code mode)` in Codex. `not here` when the client did not offer it. |
| `<scenario>.called` | Model's call reaches the server | `works` with the number of calls the server saw, such as `1 call(s)`. `fails` when the model called the tool and the server saw no call, with the last result that the model was given back as the note, or when the model never called it. When the server saw no call, the checks below this row are not made for the scenario, so an expected file that holds them shows each as `got no such check`. |
| `<scenario>.answered` | Conversation finishes | Present only when the scenario did not finish as answered. `fails` with the driver's status as the value, `timeout` or `failed`, and why as the note: the step that failed, as the driver says it. When a press failed and the client read no view's page in the client surface, the note says so too, because the conversation then went wrong before any view was there to press, and it ends with the last result that the model was given back in the scenario, which holds the client's own words for a call that went wrong. `not here`, without a value, in a client whose driver says that it draws no views, Claude Code's CLI, when the scenario presses a button: the scenario asks for what the client does not have. `not here` in the same way when the server answered each call that has a view with an error, in a client that declares no views: Claude Desktop draws no view of an error. `not here` too when the client showed a question of the server's with no way to give the scenario's answer (`<scenario>.question.<n>`), so that the call never ended. |
| `<scenario>.result_form` | What the model gets back | `works`, with the form in which the tool's result reached the model as the value: `text`, `structuredContent`, `text + structuredContent`, `whole result` (the content and structuredContent together, as Codex's code returns them), or `other` (something else, with its first line as the note). `fails` when the server answered with an error, in the result (`isError`) or as a JSON-RPC error. When the scenario expects that error (`expect_error` in [scenarios.md](scenarios.md#an-error-that-is-right)), it is `works`, the value ends with `the expected error`, and the note holds the error's first line; another error, or none, is `fails`. `untested` when the server did not answer, or when no result reached the model. |
| `<scenario>.view_read` | Client reads the view's page | Only when the tool's listing names a `ui://` page. `works` with the page's URI when the client read it in the scenario, or read it earlier in the run and kept it (the note says so). `not here` when the client never read it. Also `not here` when the server answered each of the scenario's calls that have a view with an error, in a client that declares no views (the note says so). |
| `<scenario>.view_drew` | View draws | Only when the tool's listing names a `ui://` page. `works` when every text of `expect_view_text` appears somewhere in the text that the views drew. The value is the first line of that text, cut to 80 bytes. `fails` when one of those texts is missing (the note names it) or when no text appeared. `untested` when the client's driver cannot read views. `not here` when the client never reads a view's page. Also `not here` when the server answered each of the scenario's calls that have a view with an error, in a client that declares no views (the note says so). |
| `<scenario>.view_fits` | View fits the width in sight | Only when the tool's listing names a `ui://` page. The driver measures the scenario's last view when the scenario ends: the width of its frame, how much of that width the client shows, and how far to the right the view's text, pictures and controls reach. `works` when they end within what the client shows, also when the frame itself is wider. `fails` when a part of them is out of sight to the side. What a box of the view's own cuts off or scrolls counts as in sight, and so does a view that scrolls up and down. The note gives the three widths. `untested` when the driver measured no view or could not tell, with the reason. `not here` when the client never reads a view's page. Also `not here` when the server answered each of the scenario's calls that have a view with an error, in a client that declares no views (the note says so). |
| `<scenario>.view_calls` | View's own calls reach the server | Only when the tool's listing names a `ui://` page. `works` with the names of the tools that the view called itself as the value, and how often in the note. A call counts as the view's when it comes after the model's first call of the scenario's tool, and its tool is not one that the scenario scripts. So a view that calls a scripted tool is not counted here. `partly` when some of the view's calls failed or went unanswered. `untested` when the view made no call of its own. `not here` when the client never reads a view's page. Also `not here` when the server answered each of the scenario's calls that have a view with an error, in a client that declares no views (the note says so). |
| `<scenario>.question.<n>` | Question answered: the answer | For each call with a `question`, counted from 1 in the scenario ([scenarios.md](scenarios.md#a-question-during-a-call)). The value says whether the client asked the person, and what it answered the server. `works` when the client showed the question and the server got the answer and the values that the driver gave. `fails` when the server got another answer or none, and when a client that declares such questions answers without asking the person. `not here` when the client does not declare questions of that mode, when its form has no way to give the answer, and when the client runs without a person, as `claude -p` does. `untested` when the driver could not answer, with the reason. |
| `<scenario>.prompt.<n>` | Prompt runs: the prompt's name | For each `prompt` step, counted from 1 in the scenario ([scenarios.md](scenarios.md#prompt)). `works` when the server was asked for the prompt with the arguments that the person gave, and a message to the model held the text of all the prompt's messages. `fails` when the client never asked the server for it, when the server got other arguments (the value is `changes the arguments`, and the note holds what was typed and what the server got), when the server answered with an error, and when the text did not reach the model, with the client's own words in the note when it refused the prompt. `not here` when the client has no way to run a prompt and never asks for the prompts. `untested` when the client does ask for them and the driver knows no way to run one, which says that the driver is behind the client. |
| `<scenario>.attach.<n>` | Resource attached: the address | For each `attach` step with a `resource`, counted from 1 in the scenario ([scenarios.md](scenarios.md#attach)). `works` when the client read the resource from the server after the person attached it, and the model got its text with the person's message. `fails` when the client never read it, with the value `gives the model the address alone` when the message held its address, and when the server answered with an error or the text did not reach the model. `not here` when the client has no way for a person to attach a resource. `untested` when the resource holds no text. |
| `<scenario>.template.<n>` | Template's resource attached: the address | The same for each `attach` step with a `template`. |
| `<scenario>.completion.<n>` | Arguments completed: the template | For each `attach` step with a `template`. `works` when, for each variable, the client asked the server (`completion/complete`), as a variable of this template or of another one that fits the address up to there, the server's values held the one to pick, and the client offered it to the person. `fails` when one of these did not happen for a variable, which the note names. The note also names another template that the client asked with. `not here` when the client asked for none of them, or has no way for a person to attach a resource. |
| `<scenario>.link.<n>` | Link opens: the press's button | For each press with a `link`, counted from 1 in the scenario ([scenarios.md](scenarios.md#press)). The value says whether the client asked the person first, and the address it opened: handed to the system's browser, or shown in a page of its own (`in the client itself`). With `link` `open`, `works` when an address opened, `fails` when none did, and `untested` with the value `opens it where the run cannot see` when the client's own log says that it handed the link on and no address reached the container, as Codex does with an `http` link. With `cancel`, `works` when the client asked and nothing opened, `fails` when something opened anyway, and `not here` when the client did not ask, whether or not something opened, so that there was nothing to cancel. `untested` when the driver could not answer the client's question, with the reason. `not here` when the client never reads a view's page. |
| `<scenario>.expect.<path>` | the expectation's `label` | `works` with the value found, when it equals the expectation. `fails` with the value found and `want <value>` in the note. `not here` when the server answered with the error that the scenario expects (`expect_error`). |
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

A view hands its report to its server in a call of its own, and the harness reads it from that call ([scenarios.md](scenarios.md#a-view-that-reports-on-its-host)). The harness reads three shapes of report:

- The host-report shape, which [the next section](#the-host-report-shape) documents, so that any server's view can make it. The harness's own probe ([`probe/`](../../probe)) makes it. A report whose `shape` names it is read as this shape, whatever else the report holds.
- The shape of the `diagnose` view of bb, an MCP server for Bitbucket.
- The shape of the `check_views` view of mm-mcp, an MCP server for Mattermost.

The readers of bb's and mm-mcp's shapes stay until those servers make the host-report shape. A report in any other shape gives one row, `host.report`, which is `untested` and names the report's keys.

The column "In the shape" says where the host-report shape gives each row: from `initialize`, which the record reads itself, or from the view's own verdict under `checks` or `presses`. A row that only a person can decide is never made by the probe, whose runs have no person.

| Id | Label | In the shape |
|---|---|---|
| `host.info` | Host, as the view meets it | `initialize` |
| `host.declares.serverTools` | Declares: a view's tool calls | `initialize` |
| `host.declares.serverResources` | Declares: a view's resource reads | `initialize` |
| `host.declares.openLinks` | Declares: open a link | `initialize` |
| `host.declares.message` | Declares: send a message | `initialize` |
| `host.declares.updateModelContext` | Declares: update the model's context | `initialize` |
| `host.declares.downloadFile` | Declares: download a file | `initialize` |
| `host.declares.logging` | Declares: a view's log messages | `initialize` |
| `host.fullscreen` | Offers full screen | `initialize` |
| `host.pip` | Offers picture-in-picture | `initialize` |
| `host.container` | Room for an inline view | `initialize` |
| `host.result` | The tool's result reaches the view whole | `checks` |
| `host.page_age` | The view's page is the server's build | `checks` |
| `host.tool_input` | The view is given the model's arguments | `checks` |
| `host.tools_call` | A view's tool call reaches the server | `checks` |
| `host.model_only_call` | A view's call of a model-only tool is refused | `checks` |
| `host.tools_list` | A view's tools/list is answered | `checks` |
| `host.resources_list` | A view's resources/list is answered | `checks` |
| `host.resources_read` | A view's resource reads are answered | `checks` |
| `host.meta_kib` | Largest _meta a view's call carries | `checks` |
| `host.model_context` | A view's context update is taken | `checks` |
| `host.data_image` | A data: image draws | `checks` |
| `host.csp_blocks` | An unlisted address is blocked by policy | `checks` |
| `host.csp_image` | An unlisted image is blocked by policy | `checks` |
| `host.csp_listed` | A declared address's fetch gets through | `checks` |
| `host.csp_listed_img` | A declared address's image gets through | `checks` |
| `host.policy` | The policy matches what the host approved | `checks` |
| `host.size` | The frame follows the view's height | `checks` |
| `host.press.fullscreen` | Full screen on request | `presses` |
| `host.press.inline` | Back inline | `presses` |
| `host.press.clipboard` | A view writes the clipboard | `presses` |
| `host.press.message` | A view's message reaches the chat | `presses` |
| `host.press.link_own_scheme` | A view's link opens, the server's scheme | `presses` |
| `host.press.link_other_scheme` | A view's link opens, the other scheme | `presses` |
| `host.press.window_open` | window.open opens a page | `presses`, by a person |
| `host.press.plain_link` | A plain link opens a page | `presses`, by a person |
| `host.sees.buttons` | A person sees: buttons | `checks`, by a person |
| `host.sees.pictures` | A person sees: pictures | `checks`, by a person |
| `host.sees.links` | A person sees: links | `checks`, by a person |
| `host.sees.fullscreen` | A person sees: full screen | `checks`, by a person |
| `host.report` | The view's report is read | made by the record |

`host.press.message` says where a message that the view sent ended up: `sent` when the model was given it in the scenario, `draft` when it waited unsent in the person's message box, or `not sent`. The record decides this from the model's log and the client's message box, so the view reports only whether the host answered. The record finds the message by its text, which the view's report gives in `presses.message.text`, whatever its white space. In Codex it goes by Codex's own words for a message a view sent, because Codex gives the model the text apart from the turn. Give a whole sentence that nothing else in the scenario holds. When the report gives no text, any text that waited in the message box counts as the message, and a message found in neither place leaves the row without a value, with a note that says the text is missing.

A link press opens the link through the host (`ui/open-link`). "The server's scheme" is the scheme of the server's own address as the client reaches it, `http` for the probe, and of the site the server works with for bb. The other press tries the other of `http` and `https`. These rows say what the host answered the view. What the client then did, whether it asked the person and which address it opened, is in the scenario's `<scenario>.link.<n>`: a host can answer that it opened a link that it did not open. VS Code and Claude Desktop answer the view only once the person has chosen in a dialog of their own, so a view that waits for the answer must wait as long as a person takes.

### The host-report shape

A view that reports in this shape calls a tool of its server with the report as an argument, as a JSON object or as JSON text. The probe calls `probe_report` with the argument `report`. The scenario names that call in its `await_view_call` ([scenarios.md](scenarios.md#a-view-that-reports-on-its-host)). The view reports once its checks are done, and again after each press, each time the whole report.

The top level:

| Field | Required | What it holds |
|---|---|---|
| `shape` | yes | Always `"mcp-client-tests/host-report"`. The record picks its reader by this field alone. |
| `shape_version` | yes | `1`. A record that reads a lower version than the report's gives one row, `host.report`, `untested`, and no other. |
| `probe` | no | `{name, version, page_build}`: who made the report. `name` is the value of `host.report`. |
| `measured_at` | no | When the view made the report, as an ISO 8601 time. |
| `initialize` | yes | What the host's answer to `ui/initialize` gave, as the host sent it: `protocol_version`, `host_info`, `host_capabilities` and `host_context`. The record makes `host.info`, `host.declares.*`, `host.fullscreen`, `host.pip` and `host.container` from it. A view may count `host_context.styles.variables` rather than copy them, so the report stays small. |
| `asked` | no | What the server asked for in the page's `_meta.ui`, such as `csp`, kept beside what the host approved. The record does not read it. |
| `checks` | yes | The view's verdict on each row it measured without a press, keyed by the row's id without its start, so `tools_call` for `host.tools_call`. |
| `presses` | no | The view's verdict on each press that was made, keyed by the row's id without its start, so `fullscreen` for `host.press.fullscreen`. |
| `policy_violations` | no | Every `securitypolicyviolation` the page saw: `{directive, blocked, original_policy}`. The first keeps `original_policy`. The record does not read it. |
| `methods` | no | Each request the view sent the host, by its method and, for `tools/call`, the tool, with what came of the last one: `answered`, `refused`, `unknown` (the host answered `-32601`, method not found) or `no answer`. The record does not read it. |

Each entry of `checks` and `presses` is an object:

| Field | Required | What it holds |
|---|---|---|
| `status` | yes | The row's status, in the record's own words: `works`, `partly`, `not here`, `fails` or `untested` ([Statuses](#statuses)). |
| `value` | no | The row's value, a string. It is compared, so it holds only what holds from run to run. |
| `note` | no | The row's note, a string, such as why a check failed or a size in pixels. It is not compared. |
| `same_as` | no | The ids of tests in alpic's MCP Apps conformance suite (and ext-apps issue #743) that mean the same or nearly the same. The record does not read it. |
| `text` | no | For the press `message`, the text the view sent with `ui/message`. The record looks for it to say where the message went. |
| `error_code` | no | For a press, the JSON-RPC error code the host answered with. The record does not read it. |

The record reads the report this way:

- Each key of `checks` becomes the host row of that id, such as `host.tools_call` for `tools_call`, with the label from the table above and the status, value and note the view gave. A key that is not in the table, or that names a row the record makes from `initialize`, makes no row.
- Each key of `presses` becomes the press row of that id, such as `host.press.fullscreen` for `fullscreen`. When the report holds any press, each of `fullscreen`, `inline`, `clipboard` and `message` that was not pressed is a row too, `untested` with the note `not pressed`, because a host answers these without a person.
- A status that is not one of the five makes the row `untested`, and its note says which status the view gave.
- `host.report` comes last: `works`, with `probe.name` as the value. Its note names every key the record did not read, such as a check the record has no row for yet, so a newer view never breaks an older record.

A full report, as the probe made it in VS Code's Agents Window after its four presses, with the policy cut to one line and the host's error cut short:

```json
{
  "shape": "mcp-client-tests/host-report",
  "shape_version": 1,
  "probe": { "page_build": "69f9b0ff4555", "name": "mcp-client-tests probe", "version": "1.0.0" },
  "measured_at": "2026-12-08T14:36:02.512Z",
  "initialize": {
    "protocol_version": "2026-01-26",
    "host_info": { "name": "Visual Studio Code", "version": "1.149.0" },
    "host_capabilities": {
      "openLinks": {},
      "serverTools": { "listChanged": true },
      "serverResources": { "listChanged": true },
      "logging": {},
      "sandbox": {
        "csp": { "connectDomains": ["http://127.0.0.1:18090"], "resourceDomains": ["http://127.0.0.1:18090"] },
        "permissions": { "clipboardWrite": {} }
      },
      "updateModelContext": { "audio": {}, "image": {}, "resourceLink": {}, "resource": {}, "structuredContent": {} },
      "downloadFile": {}
    },
    "host_context": {
      "theme": "dark",
      "styles": { "variables": 76 },
      "displayMode": "inline",
      "availableDisplayModes": ["inline", "fullscreen"],
      "locale": "en-us",
      "platform": "desktop",
      "deviceCapabilities": { "touch": false, "hover": true },
      "containerDimensions": { "width": 902, "maxHeight": 675 },
      "toolCall": { "toolCallId": "call_21", "toolName": "probe-probe" }
    }
  },
  "asked": {
    "permissions": { "clipboardWrite": {} },
    "csp": { "connectDomains": ["http://127.0.0.1:18090"], "resourceDomains": ["http://127.0.0.1:18090"] }
  },
  "checks": {
    "data_image": { "status": "works" },
    "tools_list": { "status": "not here", "note": "the host does not know tools/list" },
    "model_context": { "status": "works" },
    "resources_list": { "status": "not here", "note": "the host does not know resources/list", "same_as": ["capabilities/server-passthrough"] },
    "resources_read": { "status": "works", "value": "3 of 3" },
    "model_only_call": { "status": "works", "value": "refused", "note": "refused (-32000): Error: Request session.mcp.apps.callTool failed with message: Tool probe_model_only on probe is not callable from MCP Apps", "same_as": ["visibility/app-tool-call-guard"] },
    "tools_call": { "status": "works", "same_as": ["tools/proxy-call"] },
    "result": { "status": "works", "same_as": ["lifecycle/tool-result"] },
    "page_age": { "status": "works" },
    "tool_input": { "status": "works", "value": "{\"label\":\"presses\"}", "same_as": ["lifecycle/tool-input"] },
    "csp_blocks": { "status": "works", "value": "connect-src", "same_as": ["security/csp-no-loosening"] },
    "csp_image": { "status": "works", "value": "img-src" },
    "csp_listed": { "status": "works", "same_as": ["security/csp-allow-declared"] },
    "csp_listed_img": { "status": "works" },
    "policy": { "status": "works", "value": "{\"connectDomains\":[\"http://127.0.0.1:18090\"],\"resourceDomains\":[\"http://127.0.0.1:18090\"]}", "same_as": ["security/csp-construct-from-domains"] },
    "size": { "status": "partly", "note": "the frame grew, and stopped short of the view: 370 px, grown 675 px, shrunk 370 px", "same_as": ["dimensions/listen-size-changed"] },
    "meta_kib": { "status": "works", "value": "4096 KiB", "note": "the largest size tried" }
  },
  "presses": {
    "fullscreen": { "status": "works", "value": "fullscreen" },
    "inline": { "status": "works", "value": "inline" },
    "clipboard": { "status": "works" },
    "message": { "status": "not here", "note": "the host refused it", "text": "This is a test message from the mcp-client-tests probe. Please ignore it." }
  },
  "policy_violations": [
    { "directive": "connect-src", "blocked": "https://probe-unlisted.invalid/ping", "original_policy": "default-src 'none'; script-src 'self' 'unsafe-inline' 'unsafe-eval' http://127.0.0.1:18090; style-src 'self' 'unsafe-inline' 'unsafe-eval' http://127.0.0.1:18090; connect-src 'self' http://127.0.0.1:18090; img-src 'self' data: http://127.0.0.1:18090; font-src 'self' http://127.0.0.1:18090; media-src 'self' data: http://127.0.0.1:18090; frame-src 'none'; object-src 'none'; base-uri 'self';" },
    { "directive": "img-src", "blocked": "https://probe-unlisted.invalid/pixel.png" }
  ],
  "methods": {
    "ui/initialize": "answered",
    "tools/list": "unknown",
    "ui/update-model-context": "answered",
    "resources/list": "unknown",
    "resources/read": "answered",
    "tools/call probe_echo": "answered",
    "tools/call probe_model_only": "refused",
    "tools/call probe_meta": "answered",
    "tools/call probe_report": "answered",
    "ui/request-display-mode": "answered",
    "ui/message": "answered"
  }
}
```

What each check of the probe tries, and what decides its status, is in [`probe/README.md`](../../probe/README.md). A view of another server gives the same rows the same meaning: `works` when the host did what the row's label says, `not here` when it did not or does not offer it, `partly` when it did in part, and `untested` when the view could not tell.

## The expected file

An expected file holds what one client surface is expected to measure. `verify -accept` writes it from a run.

```json
{
  "client": "vscode",
  "version": "1.149.0",
  "surface": "chat",
  "mode": "scripted model through a language-model provider extension",
  "checks": [
    { "id": "connection.initialize", "label": "Client starts the server", "status": "works", "value": "vscode-agent-host 1.149.0" },
    { "id": "note_card.view_calls", "label": "View's own calls reach the server", "status": "works", "value": "refresh_view" },
    { "id": "host.container", "label": "Room for an inline view", "status": "works", "match": "status" }
  ]
}
```

- `mode` is how the client ran, as its driver says, such as Claude Desktop's gateway mode, because a signed-in mode of the same client can measure otherwise. A file without a `mode` is not compared by it, and `verify -accept` writes it.
- Each check holds the expected status, and the expected value unless `match` is `"status"`.
- `note` is what the record said of the check when it was accepted, such as why it fails. It is never compared, so a note that varies makes no difference. `verify -accept` keeps the note of a check whose status and value stayed the same while the run's note says the same but for its numbers, or the run gives none. Otherwise it writes the run's note. `verify` names each note that accepting the run would write, because the file has none or words it otherwise, and passes all the same: a new release of the harness can explain a row better, and accepting the run brings that into the file. The file is committed, and a note can quote what your server answered, so read the notes in the diff as you read the values.
- `"match": "status"` compares the status alone, because the check's value varies from run to run. `stability -mark` sets it ([running.md](running.md#a-value-that-varies-between-runs)).

### The history of earlier client versions

A consumer folder may keep the expected files of the client versions that it ran before, in a folder `history/` beside `expected/`. Make the folder, empty, to turn this on; without it, nothing is kept. The harness's probe keeps its history so, and its compatibility pages show it ([View compatibility](../compatibility/README.md)).

When `verify -accept` writes an expected file whose client version differs from the version of the file it replaces, it first copies the old file, unchanged, to `history/<client>/<version>/<client>-<surface>.json`, and prints `kept <path>`. A character of the version that a file system may refuse, such as the colon of a Debian epoch, is `_` in the folder's name. A file that the history already holds for that version is replaced. `drift move` keeps the history in the same way when it moves a pin ([releases.md](releases.md#how-the-pins-move)).

Each version's folder holds expected files named as in `expected/`, so `verify -expected history/<client>/<version>` judges a run of that version against them.

### The pictures of each client surface

A consumer folder may keep pictures of each client surface, in a folder `images/` beside `expected/`. Make the folder, empty, to turn this on. Each client surface has a folder of its own, `images/<client>-<surface>/`, with a picture `<name>.png` for each of these, where its run holds one:

| Name | The picture |
|---|---|
| `card` | the image of the view of the scenario whose report the host rows come from (`report_scenario` in `records.json`) |
| a press's `picture` | the picture of the client's window after that press, in the scenario whose report the host rows come from, with the driver's `<name>.json` beside it: the press's step, its button and what the driver said ([scenarios.md](scenarios.md#press)) |
| a scenario's `view_picture` | the image of that scenario's last view |
| a scenario's `window_picture` | the screenshot of the client's window when that scenario ended |

Every picture is kept at one image pixel to a CSS pixel. A view's image and a press's picture have two pixels to a CSS pixel in the run's folder, and each pixel of the kept picture is the mean of the four it stands for. A window's screenshot has one already, and is kept as it is. A client surface whose view never reported, such as Claude Code's CLI, has no `card` and no press's pictures. The harness's probe keeps its pictures so, and its compatibility pages show them ([View compatibility](../compatibility/README.md)).

The pictures change with the client version, and otherwise only when asked:

- `verify -accept` writes a client surface's pictures from the run when the run's client version differs from the expected file's, or when the surface had no expected file. In a folder that also keeps a history, the pictures it replaces go to `history/<client>/<version>/<client>-<surface>/`, beside the expected file of that version. A picture that the run does not give is removed, because it shows the old version.
- `drift move` does the same when it moves a pin, with the pictures of the drift run ([releases.md](releases.md#how-the-pins-move)).
- `images -expected expected out/vscode ...` writes the pictures of each client surface from a run that measured what its expected file holds, version included, and writes none for a surface that differs ([running.md](running.md#the-harnesss-commands)). A picture that the run does not give keeps the one the folder has. It writes the pictures the first time, and after a change to a view that the expected files accepted at the same client version.

## Differences

The verdict compares each record with its expected file. These differences fail a run:

| Difference | Printed as |
|---|---|
| The client's version changed | `<client> (<surface>) [client version]: expected 1.148.0, got 1.149.0` |
| The client ran in another mode | `<client> (<surface>) [client mode]: expected 3P gateway mode, scripted Anthropic Messages, got <the driver's mode>` |
| A check's status or value changed | `<client> (<surface>) <id> [<label>]: expected works: Buy milk, got fails (no view's text appeared)` |
| An expected check was not measured | `... <id> [<label>]: expected works: ..., got no such check` |
| A check was measured that is not expected | `... <id> [<label>]: expected no such check, got works: ...` |
| A client surface has no expected file | `<client> (<surface>): expected an expected file /consumer/expected/<client>-<surface>.json, got none` |
| An expected client surface was not recorded | `<client> (<surface>): expected a record of the surface (<file>), got none: the driver ran no scenario there` |

A check is missing or new when a scenario is added, renamed or removed, when its expectations change, or when a client starts or stops doing something, such as reading a view's page.

## The matrix

`matrix.md` shows the records as tables: a table of the clients and their modes, then one table for each group of checks, with a row for each check and a column for each client surface. Each cell is the status, then the value, then the note in parentheses. A cell is `-` when the client surface did not make that check. The `matrix` command makes one matrix from several runs, so all clients appear side by side ([running.md](running.md#the-harnesss-commands)).
