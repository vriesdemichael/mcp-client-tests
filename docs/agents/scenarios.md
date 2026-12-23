# Scenarios: clienttests.json

`clienttests.json` names the server and holds the scenarios. A scenario is one conversation in a client: messages to send, buttons to press in a view, and calls to wait for. Each scenario runs in a new conversation, in every client surface, in the order the file gives.

## A complete example

```json
{
  "$schema": "https://vriesdemichael.github.io/mcp-client-tests/clienttests.schema.json",
  "server": "notes",
  "scenarios": [
    {
      "name": "note_card",
      "title": "show: a note's card",
      "steps": [
        { "say": "SCRIPT show {\"kind\":\"note\",\"id\":${NOTE_ID}}" }
      ],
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
        { "call": { "tool": "show", "arguments": { "kind": "note", "id": 17 } } },
        { "press": { "button": "Edit", "view_text": "Buy milk" } },
        { "await_view_call": { "tool": "refresh_view", "argument": "kind" } }
      ],
      "expect_view_text": ["Save"]
    },
    {
      "name": "list",
      "title": "list_notes, a tool without a view",
      "steps": [
        { "call": { "tool": "list_notes" } }
      ],
      "expect": [
        { "label": "the third note is number 3", "path": "notes.2.id", "equals": 3 }
      ]
    }
  ]
}
```

The first scenario uses a `say` step, because its note's id is a variable that must reach the tool as a number ([Variables](#variables)). The others use `call` steps, which say the same in plain JSON.

## The top level

| Field | Required | What it is |
|---|---|---|
| `$schema` | no | The JSON Schema that an editor checks the file against: `https://vriesdemichael.github.io/mcp-client-tests/clienttests.schema.json` ([Checking the file](#checking-the-file)). The harness ignores it. |
| `server` | yes | The name that clients give the server. Clients put it before the tool names they offer the model, such as `mcp__notes__show` or `notes-show`. Use lowercase letters, digits, `-` and `_`, such as `bb`. Clients rewrite a name with dots, spaces or capitals, and the scripted model then cannot find the server's tools, so the harness refuses such a name. |
| `scenarios` | yes | The scenarios, in the order they run. |
| `page_report` | no | The name of a tool whose view reports on its host. The record then holds host rows ([records.md](records.md#host-rows)). Leave it out when no view reports. |
| `args` | no | The server's arguments when the harness is run from its own source with `run`. A Compose run starts the server from `mcp.json` and ignores this field. |

## A scenario

| Field | Required | What it is |
|---|---|---|
| `name` | yes | The scenario's id. It starts the id of every check the scenario makes, such as `note_card.view_drew`, and names its screenshots and view text, such as `note_card-chat.png`. Use letters, digits and underscores, and give each scenario a name of its own. |
| `title` | yes | What a person reads in the matrix, as the heading of the scenario's checks. |
| `steps` | one of the two | What the person does, in order ([Steps](#steps)). |
| `messages` | one of the two | The short form of a scenario that only sends scripts: each message is a `say` step. |
| `expect` | no | Values that the result must hold, of the last call of the scenario's tool, which is the tool of its first script ([Expectations](#expectations)). |
| `expect_error` | no | When the scenario's last call is right to answer with an error ([An error that is right](#an-error-that-is-right)). |
| `expect_view_text` | no | Texts that the views must show once the scenario is done, such as what a press opened. The drivers of VS Code and Codex wait for these texts before they read the views. Claude Desktop's driver waits only until each view shows some text ([clients.md](clients.md#claude-desktop)). The record checks every text in all three. |
| `await_view_call` | no | With `messages`: a call the view makes once it has done its work. After each message but the last, the driver waits for this call before it sends the next message. With `steps`, use an `await_view_call` step instead. |
| `needs` | no | What the scenario needs besides the server, such as seeded data ([Needs](#needs)). |
| `client_tool` | no | `true` when the last tool that the scenario scripts is the client's own tool, not the server's ([The client's own tools](#the-clients-own-tools)). |
| `view_picture` | no | In a consumer folder that keeps pictures (`images/`): the name under which it keeps the image of the scenario's last view ([The pictures of each client surface](records.md#the-pictures-of-each-client-surface)). |
| `window_picture` | no | In the same folder: the name under which it keeps the screenshot of the client's window when the scenario ends. |
| `conversation_title` | no | The title that the scripted model gives the scenario's conversation when the client asks for one ([A person's words](#a-persons-words)). |

A scenario gives `steps` or `messages`, not both.

## Steps

A step is exactly one of six things: `call`, `say`, `prompt`, `attach`, `press` or `await_view_call`. The driver finishes each step before it starts the next.

### call

```json
{ "call": { "tool": "show", "arguments": { "kind": "note", "id": 17 } } }
```

The scripted model calls the tool with the arguments. The step ends when the model ends its turn, as for a `say` step.

| Field | Required | What it is |
|---|---|---|
| `tool` | yes | The server's tool name, without the client's prefix, such as `show`. A name may hold a hyphen, such as `get-time`. Alternatives are written `a\|b`: the model calls the first that the client offers ([The script syntax](#the-script-syntax)). |
| `arguments` | no | The tool's arguments, as a JSON object. Leave it out for a tool without arguments. |
| `say` | no | What the driver types, in a person's words, in place of a script ([A person's words](#a-persons-words)). |
| `answer` | no | What the model answers after the tool's result, in place of `Done.`. |
| `question` | no | What the person answers when the server asks a question during the call ([A question during a call](#a-question-during-a-call)). |

A `call` step without a `say` is a `say` step written for you: the harness turns it into the script `SCRIPT_show{"kind":"note","id":17}`, and the driver types that. Use `say` when an argument is a variable that must reach the tool as a number ([Variables](#variables)).

### A question during a call

```json
{ "call": { "tool": "sign", "question": { "answer": "accept", "values": { "name": "Ada", "agree": true } } } }
```

A server can ask the person a question before it finishes a call, through the client: an elicitation. The call then ends only once the question is answered. The driver waits until the server asks, looks whether the client shows the question, and answers it in the client's own form.

| Field | Required | What it is |
|---|---|---|
| `answer` | yes | What the person answers: `accept`, `decline` or `cancel`. For a question that asks the person to open an address, `accept` opens it. |
| `values` | no | With `accept`: what the driver fills in first, by the name of the form's property. A value is a text, a number, `true` or `false`. |

The record has a row for the question, `<scenario>.question.<n>` ([records.md](records.md#scenario-checks)), which says whether the client showed it and which answer reached the server. A `question` answers the first question of its call. When a call asks a question and its step gives no `question`, nobody answers, and the step times out in a client that waits for the person.

### say

```json
{ "say": "SCRIPT show {\"kind\":\"note\",\"id\":17}" }
```

The driver types the message into the client and sends it. The step ends when the model ends its turn: when the client has passed the tool's result back to the model and the model has answered it, or when the client does not offer the script's tool and the model has said so (see [The script syntax](#the-script-syntax)). The driver waits for the views once, after the scenario's last step, and before that only where a `press` or an `await_view_call` step needs a view.

The message must start with a script that calls a tool. The scripted model answers any other message with text and calls nothing, so no tool's result comes back, and the step would time out. The harness therefore refuses a `say` that is not a script before the run starts ([Checking the file](#checking-the-file)).

### prompt

```json
{ "prompt": { "name": "summarize", "arguments": { "id": "17", "style": "short" }, "text": "Summarize the note" } }
```

The person runs one of the server's prompts, the way they do in that client, such as with a slash command ([clients.md](clients.md#prompts)). The client asks the server for the prompt with the arguments, and gives the model what the server answers. The scripted model answers it with text and calls no tool, and the step then ends.

| Field | Required | What it is |
|---|---|---|
| `name` | yes | The prompt's name, as the server lists it. |
| `arguments` | no | What the person gives, by the argument's name. Each value is a text on one line. Give them in the order in which the prompt declares its arguments, and leave none out before one that you give, because Claude Code takes them by their place. |
| `text` | yes | How the prompt's message to the model starts. The scripted model knows the message by it. Give a start that holds none of the arguments, so that the model knows the message also when a client changes them. |
| `answer` | no | What the model answers, in place of `Done.`. |

The record has a row for the prompt, `<scenario>.prompt.<n>` ([records.md](records.md#scenario-checks)), and one for the client, `connection.runs_prompts`. In a client that has no way to run a server's prompt, the step does nothing, the row is `not here`, and the scenario goes on.

A scenario may hold prompts alone. Its record then has no rows for a tool.

### attach

```json
{ "attach": { "resource": "note://welcome", "say": "When does the harbour open?" } }
```

The person attaches a resource of the server's to a message, the way they do in that client ([clients.md](clients.md#resources)), and sends it. The scripted model answers with `answer`, or `Done.`, and calls nothing. The step ends then.

A resource that a template stands for is given by the template and its values:

```json
{ "attach": { "template": "note://{project}/{id}", "arguments": { "project": "harbour", "id": "17" }, "say": "What does it say?" } }
```

The driver types each value a letter at a time, until the client offers the value, and picks it. The server therefore has to answer `completion/complete` for each variable with the value among its values. A value that the client never offers is typed whole, and so is one whose suggestion leads to another template's address ([clients.md](clients.md#resources)).

| Field | Required | What it is |
|---|---|---|
| `resource` | this or `template` | The address of a resource, as the server lists it. |
| `template` | this or `resource` | A resource template, as the server lists it. Each variable is a plain name in braces, such as `{id}`. A template with an operator, such as `{+path}`, is refused. |
| `arguments` | with `template` | The value to pick for each variable of the template. It holds no white space. |
| `say` | yes | What the person writes after the resource, on one line. The scripted model knows the message by it. |
| `answer` | no | What the model answers, in place of `Done.` |

The record has a row for each resource, `<scenario>.attach.<n>`, or `<scenario>.template.<n>` and `<scenario>.completion.<n>` for a template ([records.md](records.md#scenario-checks)), and rows for the client. In a client where a person cannot attach a resource, the step does nothing, and its rows are `not here`.

A resource that holds only a picture or other bytes gives an `untested` row, because the record knows a resource in the model's messages by its text.

A scenario may hold `attach` steps alone. Its record then has no rows for a tool.

### press

```json
{ "press": { "button": "Edit", "view_text": "Buy milk", "picture": "editor" } }
```

The driver presses a button inside a view.

- `button` is the button's accessible name. The name comes from the element that `aria-labelledby` points to, or else from `aria-label`, or else from the button's visible text, with a space where the text goes on to another line. The drivers of VS Code and Codex press a button or a link with exactly this name. Claude Desktop's driver presses any element in the view's accessibility tree that has exactly this name and can be pressed. Paths through a page's layout, such as CSS selectors, are never used.
- `view_text` picks the view when several are drawn: the driver presses in the view that shows this text. Leave it out when one view is drawn.
- `picture` asks for a picture of the client's whole window once the press has had its effect, such as the view in full screen after `Full screen`, or the conversation after `Send a message`. The driver writes it as `<scenario>-<surface>.picture-<name>.png`, where `<name>` is this field ([running.md](running.md#the-runs-folder)). The name is lower case letters, digits and `_`, it is not `view` or `card`, and no other press of the scenario has it. A picture that cannot be taken costs the picture, never the run. How each driver decides that a press has had its effect is in [clients.md](clients.md#pictures-after-a-press).
- `link` says that the press opens a link, through the host (`ui/open-link`), and what the driver chooses when the client asks the person about it first: `open` or `cancel`. The driver answers the client's question by role and name. Where the client asks nothing, there is nothing to choose, and the link opens. The record then has a check for the press, `<scenario>.link.<n>`, with whether the client asked and which address it opened ([records.md](records.md#scenario-checks)). Give `link` on every press that opens a link: without it, the question of a client that asks stays over the app, and the steps and scenarios after it cannot run. The driver does not follow the link in a browser: the container's stand-in for one keeps the address and opens nothing. How each client opens a link is in [clients.md](clients.md#links).

A press in a client that draws no views cannot happen. Claude Code's driver then stops the scenario at the press, so its later steps do not run, and the scenario's "Conversation finishes" check is `not here`, not a failure.

### await_view_call

```json
{ "await_view_call": { "tool": "refresh_view", "argument": "kind" } }
```

The driver waits until the view calls the server's tool `tool`. When `argument` is given, the call's arguments must hold that key. After the call, the driver also waits until the server's traffic pauses, so that the view's other calls from the same action belong to this scenario. When the call does not come in time, the step fails with `the view never called refresh_view with kind within <time>`. The driver skips the step where no view can come: in a client that draws no views, and in Claude Desktop when the server answered with an error ([clients.md](clients.md#claude-desktop)).

## The script syntax

The scripted model answers each message by reading a script at its start:

```
SCRIPT <tool> <JSON arguments>
SCRIPT_<tool>{JSON arguments}
```

- The model calls `<tool>` with the JSON arguments. Without arguments, it calls the tool with `{}`.
- The second form has no spaces, for clients whose typing drops spaces.
- `<tool>` is the server's tool name, without the client's prefix. The model finds the tool whatever the client puts before its name: `mcp__notes__show`, `notes-show`, `notes__show` or `mcp_notes_show`.
- `SCRIPT_a|b` names alternatives: the model calls the first of them that the client offers. In Codex, the model always calls the first alternative, because Codex does not list its tools one by one.
- When the client offers its tools in a group or behind a search, the model opens the group or searches first, then calls the tool. In Codex, which offers tools through code, the model writes the code that calls the tool ([clients.md](clients.md#codex)).
- After the tool's result, the model answers with the `answer` of the `call` step, or else with the text `Done.`.
- When the client does not offer the tool at all, the model answers `no tool offered is <tool>.` and calls nothing. That answer ends its turn as well, so the scenario goes on, and the record says that the tool was not offered. This is how a scenario can name a client's own tool, such as Claude's `read_widget_context`, and still run in a client that has no such tool.
- A message that is neither a script nor the `say` of a `call` step gets an answer in text and calls no tool. So a client's side requests, such as asking for a conversation's title, never call a tool.

A scenario may call several tools, one per `call` or `say` step. The scenario's tool, which the checks measure, is the tool of its first script.

## A person's words

A picture of a client's window can go in a server's docs when the conversation in it reads as a person's. A `call` step can say what the person types and what the model answers, and a scenario can name its conversation:

```json
{
  "server": "notes",
  "scenarios": [
    {
      "name": "note_card",
      "title": "show: the note's card",
      "conversation_title": "The shopping note",
      "window_picture": "note",
      "steps": [
        { "call": {
          "tool": "show",
          "arguments": { "kind": "note", "id": 17 },
          "say": "Show me my shopping note",
          "answer": "Here is your shopping note."
        } }
      ]
    }
  ]
}
```

The driver types `Show me my shopping note`. The message carries no script: the scripted model reads the same `clienttests.json` and finds the call by the words. The checks are the same as for a script, and `model.jsonl` holds both the words (`said`) and the script that they stand for (`script`).

- Every message that does something else needs other words, in the whole file, because the words are all that the model has to go by. White space does not tell two messages apart. The harness refuses a file in which the same words have another call, answer or `conversation_title`.
- `say`, `answer` and `conversation_title` are one line, and start with neither `SCRIPT` nor `<`.
- `conversation_title` is not the text of a message. VS Code names a conversation after its first message and does not ask the model, so its driver types the title as the message that opens the conversation ([clients.md](clients.md#vs-code)).
- Without a `conversation_title`, a client that asks the model for a title gets the message's own words, and VS Code's conversation opens with `Hello`.
- When the client does not offer the tool, the model still answers `no tool offered is <tool>.`, so that the picture shows what happened.
- Keep the answer short. VS Code's chat view unloads a view that has scrolled out of sight, and its text can then not be read.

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
| `without_views` | no | The value expected instead where the client draws no view: in a client that draws none, such as Claude Code's CLI, and in one that declares no views when the server answered with an error. Use it when the server answers differently there, as a `show` tool that says it showed nothing does. |

Each expectation is a check with the id `<scenario>.expect.<path>`.

### An error that is right

```json
"expect_error": { "without_views": "Nothing was shown", "declined": "The reaction was not added" }
```

An error makes "What the model gets back" fail, whether the server gives it as a result with `isError` or as a JSON-RPC error. Some errors are the right answer: a `show` tool that has nothing to show a client without views, a write that must be confirmed in a client that cannot ask the person, or a write that the person declined. `expect_error` belongs to the scenario, beside `expect`, and says when its last call is right to answer with an error. Give one field or more.

| Field | The error is expected |
|---|---|
| `without_views` | In a client that declares no views, which is all that a server knows of it. That includes Claude Desktop's gateway mode, which draws views and does not declare them. |
| `without_form_questions` | In a client that does not declare questions to the person as a form (`connection.declares_elicitation_form` in [records.md](records.md#connection-checks)). |
| `without_url_questions` | In a client that does not declare questions to the person at an address (`connection.declares_elicitation_url`). |
| `declined` | Once a question of the call was answered with `decline` or `cancel`, by the person or by a client that closes the question on its own, as `claude -p` does. |

The value is the text that the error starts with, which for a JSON-RPC error is its `message`, or `true` for any error. Give the text, because `true` also accepts an error that a broken server gives.

The check `<scenario>.result_form` is then `works`, and its value ends with `the expected error`. It is `fails` when the error starts with another text, when an error comes where none is expected, and when the expected error does not come. The scenario's `expect` checks are `not here` with the expected error, because an error holds no `structuredContent` to look in, unless their `without_views` value applies.

## Variables

`${NAME}` inside any JSON string of a scenario is filled with the value of `CLIENTTESTS_VAR_NAME` from `clienttests.env` or the client container's environment ([consumer-folder.md](consumer-folder.md#clienttestsenv)).

- `clienttests.json` is read as JSON before variables are filled, so `${NAME}` can only stand inside a string. `"equals": ${NOTE_ID}` is not valid JSON, and `"equals": "${NOTE_ID}"` compares a string. The same holds for a `call` step's arguments: `{"id": "${NOTE_ID}"}` gives the tool a string. Inside a `say` step's script, `{\"id\":${NOTE_ID}}` gives the tool a number, because the script's arguments are read as JSON after the variable is filled.
- A value may not hold quotes, backslashes or control characters, because it lands inside JSON strings, often inside a message that holds JSON itself.
- A `${NAME}` that no variable fills, in a scenario that runs, fails the run with `scenario <name> holds ${NAME}, which no -var fills`.
- A scenario that is skipped for its needs is not filled, so its variables may be missing.

## Needs

`needs` lists what the scenario needs besides the server, such as `["seeded"]`. The run provides what `CLIENTTESTS_HAVE` lists. A scenario whose needs are not all provided does not run. Its record holds one check, `<scenario>.ran`, with the status `untested` and the note `needs [seeded]`.

The expected file holds that `untested` check too. So when a run that provided the needs is accepted, a later run without them differs, and the other way round. Run the same needs in every run that is compared with the same expected files.

## The client's own tools

A client may offer the model tools of its own, such as Claude Desktop's `read_widget_context`, which reads what a view put into the model's context. A scenario whose last script calls such a tool sets `client_tool: true`.

The scripted model removes only the server's prefix from a tool's name, so a script names a client's tool as the client offers it. Claude Desktop offers `read_widget_context` under another prefix in each client surface, so the step names both as alternatives:

```json
{ "call": { "tool": "mcp__cowork__read_widget_context|mcp__ccd_session__read_widget_context" } }
```

The server sees no call of a client's tool, so the model's log decides the scenario's checks for it ([records.md](records.md#the-clients-own-tools)). When the scenario's only script calls the client's tool, the record makes no checks of a server's tool. When an earlier script calls a server's tool, the record makes both sets of checks.

## A view that reports on its host

When `page_report` names a tool, a scenario that calls that tool reads the report that its view makes of its host, and the record gets a host row for each thing the report measured ([records.md](records.md#host-rows)). A view that reports should use the host-report shape, which any server can make ([records.md](records.md#the-host-report-shape)). The harness also reads the shapes of bb's `diagnose` view and mm-mcp's `check_views` view. The harness finds the report in one of two places:

- In a call that the view makes. The view calls a tool of the server and passes the report in one of the call's arguments, as an object or as JSON text. Give that call as an `await_view_call` step after the scenario's first `call` or `say`, with `argument` set to the name of that argument. The driver waits for the call, and the harness reads the report from that argument. This is the way the host-report shape is meant to travel.
- In the tool's result. The result of the `page_report` tool holds the report under `structuredContent.page_report`. The harness reads the last call of the tool in the scenario. When the view hands its report to the server in some other way, the scenario calls the tool a second time, so that the second result carries the report.

When no report arrives in either place, the scenario gets the check `<scenario>.page_report` instead of host rows.

A view may report several times in one scenario, such as once when its checks are done and again after each press. The record then takes the rows of what the view measured without a press from the last report, and the rows of the presses from every report, so a press counts whichever copy of the view it was made in. Codex, for one, opens a view in full screen as a second copy beside the first.

Several scenarios of one client surface may carry reports. The surface's host rows then come from the last of those scenarios whose report the record read, and that scenario's rows replace the earlier ones whole. So put every press in one scenario, after a scenario that only opens the view. A scenario that presses any button gives each press a host answers alone (full screen, back inline, the clipboard and a message) a row, `untested` where it did not press it, and that row replaces a pressed one from an earlier scenario.

The record finds a view's message by its text, so a view that sends one gives that text in its report ([The host-report shape](records.md#the-host-report-shape)). A message that Claude Desktop leaves unsent in the person's message box is found when the driver types the next message, so a scenario that presses a button that sends a message ends with one more `call` step. A `call` of a tool without a view keeps the pressed view the last one that reported. A `call` of the `page_report` tool again draws a new view, and the record then takes the rows of what the view measured without a press from the last report before that call, so the new view, which nobody pressed, does not count.

The probe's `clienttests.json` ([`probe/`](../../probe)) is a complete example: a scenario that opens the view and waits for its report, and a scenario that opens it again, presses each button, each press followed by an `await_view_call` for the report it makes, and ends with the model calling `probe_model_only`, a tool without a view.

## Checking the file

The harness checks `clienttests.json` when it reads it, so a mistake stops a run before any client starts. It names every problem it finds, with the scenario and the step where it is:

- a field that the harness does not know, such as a misspelt `expect_view_txt`, with the field it most likely means, because the harness would otherwise ignore it and check nothing;
- a missing `server`, `name`, `title`, tool, button, `label` or `path`, and a server name that clients would rewrite;
- two scenarios with the same name, because their checks and files would mix;
- a press's `picture` that holds other characters than lower case letters, digits and `_`, that is `view` or `card`, or that another press of the scenario has, because the picture's file would be named wrong, taken twice, or kept in place of the card;
- a `view_picture` or `window_picture` that holds other characters, that is `view` or `card`, or that a press's picture or another scenario's `view_picture` or `window_picture` has, because the kept picture's file would be named wrong or written twice;
- a step that is empty, or that gives more than one of `call`, `say`, `prompt`, `attach`, `press` and `await_view_call`;
- an `attach` without a `say`, with both or neither of `resource` and `template`, with an address or a value that holds white space, and with `arguments` that are not the template's variables;
- a `prompt` without a `name` or a `text`, a `text` that starts with `SCRIPT` or `<`, and arguments that are not a JSON object of texts, or that are empty or hold more than one line;
- a `say` or a message that is not a script, a script whose arguments are not a JSON object, and text after the arguments, because the model would call nothing, or call the tool with `{}`;
- an empty `expect_view_text`, which any view shows;
- an `expect_error` without a field, with a value that is neither `true` nor a text, or with `client_tool`;
- a `page_report` tool that no scenario calls.

`clienttests check` runs the same checks on a whole consumer folder, without starting anything. It also reads `mcp.json` and the expected files, and finds an expected file whose name does not match the client surface it holds, which a run would never read:

```sh
docker run --rm -v "$PWD/tests/clients:/consumer" -w /consumer --entrypoint clienttests \
  "$CLIENTTESTS_IMAGE" check
```

An editor can check the file as you type. `clienttests.schema.json`, a JSON Schema at `https://vriesdemichael.github.io/mcp-client-tests/clienttests.schema.json`, describes every field. Give its address as the file's `$schema`, as the examples on this page do, and VS Code and other editors mark a misspelt field and explain each field when you point at it. The schema cannot see everything that `check` sees, such as two scenarios with the same name.

## Writing good scenarios

- Write one scenario for each thing a person does with a view, such as opening it, pressing each button that stays inside the view, and following each flow that a press starts.
- Give every scenario that draws a view an `expect_view_text` with text that only a correct view shows. Without it, "View draws" passes on any text.
- Give every press the text that the press should make appear, in `expect_view_text`, so the check fails when the press does nothing.
- Expect values in `structuredContent` that prove the right thing was shown, such as an id, not values that change from run to run, such as times.
- Keep scenarios independent. Each runs in a new conversation, but the backend's data is shared across scenarios and clients, so a scenario that changes data changes what later scenarios see.
