# Scenarios: clienttests.json

`clienttests.json` names the server and holds the scenarios. A scenario is one conversation in a client: messages to send, buttons to press in a view, and calls to wait for. Each scenario runs in a new conversation, in every client surface, in the order the file gives.

## A complete example

```json
{
  "server": "notes",
  "page_report": "check_views",
  "scenarios": [
    {
      "name": "note_card",
      "title": "show: a note's card",
      "steps": [{ "say": "SCRIPT show {\"kind\":\"note\",\"id\":${NOTE_ID}}" }],
      "expect_view_text": ["Buy milk"],
      "expect": [
        { "label": "show says it was shown", "path": "shown", "equals": true, "without_views": false },
        { "label": "the card names the note", "path": "note.id", "equals": 17 }
      ],
      "needs": ["seeded"]
    },
    {
      "name": "note_edit_press",
      "title": "show, then Edit pressed on the card",
      "steps": [
        { "say": "SCRIPT show {\"kind\":\"note\",\"id\":17}" },
        { "press": { "button": "Edit", "view_text": "Buy milk" } },
        { "await_view_call": { "tool": "refresh_view", "argument": "kind" } }
      ],
      "expect_view_text": ["Save"]
    },
    {
      "name": "list",
      "title": "list_notes, a tool without a view",
      "messages": ["SCRIPT list_notes {}"],
      "expect": [{ "label": "the third note is number 3", "path": "notes.2.id", "equals": 3 }]
    }
  ]
}
```

## The top level

| Field | Required | What it is |
|---|---|---|
| `server` | yes | The name that clients give the server. Clients put it before the tool names they offer the model, such as `mcp__notes__show` or `notes-show`. Use a short name that clients keep as written, such as `bb`. |
| `scenarios` | yes | The scenarios, in the order they run. |
| `page_report` | no | The name of a tool whose view reports on its host. The record then holds host rows ([records.md](records.md#host-rows)). Leave it out when no view reports. |
| `args` | no | The server's arguments when the harness is run from its own source with `run`. A Compose run starts the server from `mcp.json` and ignores this field. |

## A scenario

| Field | Required | What it is |
|---|---|---|
| `name` | yes | The scenario's id. It starts the id of every check the scenario makes, such as `note_card.view_drew`, and names its screenshots and view text, such as `note_card-chat.png`. Use letters, digits and underscores. |
| `title` | yes | What a person reads in the matrix, as the heading of the scenario's checks. |
| `steps` | one of the two | What the person does, in order ([Steps](#steps)). |
| `messages` | one of the two | The short form of a scenario that only sends messages: each message is a `say` step. |
| `expect` | no | Values that the result of the scenario's last tool call must hold ([Expectations](#expectations)). |
| `expect_view_text` | no | Texts that the views must show once the scenario is done, such as what a press opened. A driver that can read views waits for these texts before it reads them. |
| `await_view_call` | no | With `messages`: a call the view makes once it has done its work. After each message but the last, the driver waits for this call before it sends the next message. With `steps`, use an `await_view_call` step instead. |
| `needs` | no | What the scenario needs besides the server, such as seeded data ([Needs](#needs)). |
| `client_tool` | no | `true` when the last tool that the scenario scripts is the client's own tool, not the server's ([The client's own tools](#the-clients-own-tools)). |

A scenario gives `steps` or `messages`, not both.

## Steps

A step is exactly one of three things: `say`, `press` or `await_view_call`. The driver finishes each step before it starts the next.

### say

```json
{ "say": "SCRIPT show {\"kind\":\"note\",\"id\":17}" }
```

The driver types the message into the client and sends it. The step ends when the client has passed the tool's result back to the model and the model has answered, and the view, if there is one, has drawn.

### press

```json
{ "press": { "button": "Edit", "view_text": "Buy milk" } }
```

The driver presses a button inside a view.

- `button` is the button's accessible name, which is its visible text unless the button has an `aria-label`. The driver finds the button by its role (a button or a link) and this name. Paths through a page's layout, such as CSS selectors, are not used.
- `view_text` picks the view when several are drawn: the driver presses in the view that shows this text. Leave it out when one view is drawn.

A press in a client that draws no views cannot happen. The scenario's "Conversation finishes" check is then `not here`, and not a failure.

### await_view_call

```json
{ "await_view_call": { "tool": "refresh_view", "argument": "kind" } }
```

The driver waits until the view calls the server's tool `tool`. When `argument` is given, the call's arguments must hold that key. After the call, the driver also waits until the server's traffic pauses, so that the view's other calls from the same action belong to this scenario. When the call does not come in time, the step fails with `the view never called refresh_view with kind within <time>`.

## The script syntax

The scripted model answers each message by reading a script at its start:

```
SCRIPT <tool> <JSON arguments>
SCRIPT_<tool>{JSON arguments}
```

- The model calls `<tool>` with the JSON arguments. Without arguments, it calls the tool with `{}`.
- The second form has no spaces, for clients whose typing drops spaces.
- `<tool>` is the server's tool name, without the client's prefix. The model finds the tool whatever the client puts before its name: `mcp__notes__show`, `notes-show`, `notes__show` or `mcp_notes_show`.
- `SCRIPT_a|b` names alternatives: the model calls the first of them that the client offers.
- When the client offers its tools in a group or behind a search, the model opens the group or searches first, then calls the tool. In Codex, which offers tools through code, the model writes the code that calls the tool ([clients.md](clients.md)).
- After the tool's result, the model answers with the text `Done.`.
- A message that does not start with a script gets an answer in text and calls no tool. So a client's side requests, such as asking for a conversation's title, never call a tool.

A scenario may say several scripts, one per `say` step. The scenario's tool, which the checks measure, is the tool of its first script.

## Expectations

```json
{ "label": "show says it was shown", "path": "shown", "equals": true, "without_views": false }
```

An expectation is a value in the `structuredContent` of the result of the scenario's last call of its tool.

| Field | Required | What it is |
|---|---|---|
| `label` | yes | What a person reads in the matrix. |
| `path` | yes | Where the value is: keys and list positions separated by dots, such as `note.id` or `notes.2.title`. A path that leads nowhere finds `null`. |
| `equals` | yes | The value expected, as JSON. Numbers, strings, booleans, `null`, lists and objects are compared by value. |
| `without_views` | no | The value expected instead in a client that draws no views, such as Claude Code's CLI. Use it when the server answers differently there, as a `show` tool that says it showed nothing does. |

Each expectation is a check with the id `<scenario>.expect.<path>`.

## Variables

`${NAME}` anywhere in a scenario is filled with the value of `CLIENTTESTS_VAR_NAME` from `clienttests.env` or the client container's environment ([consumer-folder.md](consumer-folder.md#clienttestsenv)).

- A value may not hold quotes, backslashes or control characters, because it lands inside JSON strings, often inside a message that holds JSON itself.
- A `${NAME}` that no variable fills, in a scenario that runs, fails the run with `scenario <name> holds ${NAME}, which no -var fills`.
- A scenario that is skipped for its needs is not filled, so its variables may be missing.

## Needs

`needs` lists what the scenario needs besides the server, such as `["seeded"]`. The run provides what `CLIENTTESTS_HAVE` lists. A scenario whose needs are not all provided does not run. Its record holds one check, `<scenario>.ran`, with the status `untested` and the note `needs [seeded]`.

The expected file holds that `untested` check too. So when a run that provided the needs is accepted, a later run without them differs, and the other way round. Run the same needs in every run that is compared with the same expected files.

## The client's own tools

A client may offer the model tools of its own, such as Claude Desktop's `read_widget_context`, which reads what a view put into the model's context. A scenario whose last script calls such a tool sets `client_tool: true`. The server sees no call of that tool, so the scenario's checks for it are `client_tool.offered`, `client_tool.called` and `client_tool.answers`, which the model's log decides ([records.md](records.md#the-clients-own-tools)).

## A view that reports on its host

When `page_report` names a tool, a scenario that calls that tool reads the report that its view hands back to the server, and the record gets a host row for each thing the report measured ([records.md](records.md#host-rows)). The report reaches the server in one of two ways:

- The view calls a tool of the server with the report. Give that call as the scenario's `await_view_call`, so that the driver waits for it before the next message.
- The view's report reaches the server another way, and the next call of the `page_report` tool returns it under `structuredContent.page_report`. The scenario then says the tool's script a second time.

A scenario that says the script once and gives no `await_view_call` never asks for the report back, so it gets no host rows.

## Writing good scenarios

- Write one scenario for each thing a person does with a view: open it, press each button that stays inside the view, and each flow that a press starts.
- Give every scenario that draws a view an `expect_view_text` with text that only a correct view shows. Without it, "View draws" passes on any text.
- Give every press the text that the press should make appear, in `expect_view_text`, so the check fails when the press does nothing.
- Expect values in `structuredContent` that prove the right thing was shown, such as an id, not values that change from run to run, such as times.
- Keep scenarios independent. Each runs in a new conversation, but the backend's data is shared across scenarios and clients, so a scenario that changes data changes what later scenarios see.
