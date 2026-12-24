package scripted

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseReadsBothForms(t *testing.T) {
	t.Parallel()
	for text, want := range map[string][2]string{
		`SCRIPT show {"kind":"pull_request","id":1}`: {"show", `{"kind":"pull_request","id":1}`},
		`SCRIPT_show{"kind":"pull_request"}`:         {"show", `{"kind":"pull_request"}`},
		"SCRIPT_diagnose":                            {"diagnose", "{}"},
		"<current_datetime>2026-12-06T14:18:46Z</current_datetime>\n\nSCRIPT_diagnose":                  {"diagnose", "{}"},
		"<system-reminder>x</system-reminder>\nSCRIPT diagnose {} <system-reminder>y</system-reminder>": {"diagnose", "{}"},
	} {
		tool, arguments, ok := Parse(text)
		if !ok || tool != want[0] || arguments != want[1] {
			t.Errorf("Parse(%q) = %q, %q, %v; want %q, %q", text, tool, arguments, ok, want[0], want[1])
		}
	}
	for _, text := range []string{"no script here", "Generate a title for this prompt:\nSCRIPT_show{\"id\":1}"} {
		if _, _, ok := Parse(text); ok {
			t.Errorf("Parse found a script in %q", text)
		}
	}
}

func TestBareStripsEachClientsPrefix(t *testing.T) {
	t.Parallel()
	for name, want := range map[string]string{
		"mcp__bb__show": "show", "bb__show": "show", "bb-show": "show", "mcp_bb_show": "show", "show": "show", "other-show": "other-show",
	} {
		if got := Bare("bb", name); got != want {
			t.Errorf("Bare(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestDecideFollowsEachClientsWayOfOfferingTools(t *testing.T) {
	t.Parallel()
	script := `SCRIPT show {"id":1}`
	for name, testCase := range map[string]struct {
		turn Turn
		want Answer
	}{
		"a tool offered by name": {
			Turn{Said: script, Tools: []Tool{{Name: "bb-show"}}},
			Answer{Call: "bb-show", Arguments: `{"id":1}`},
		},
		"a result ends the turn": {
			Turn{AfterResult: true, LastCall: "bb-show", Script: script, Tools: []Tool{{Name: "bb-show"}}},
			Answer{Text: Done, Ends: true},
		},
		"a side request without a script": {
			Turn{Said: "Suggest what the person might say next", Script: script, Tools: []Tool{{Name: "bb-show"}}},
			Answer{Text: OK},
		},
		"a deferred tool is loaded first": {
			Turn{Said: script, Tools: []Tool{{Name: "ToolSearch"}}},
			Answer{Call: "ToolSearch", Arguments: `{"query":"select:mcp__bb__show","max_results":5}`},
		},
		"then called once loaded": {
			Turn{AfterResult: true, LastCall: "ToolSearch", Script: script, Tools: []Tool{{Name: "ToolSearch"}, {Name: "mcp__bb__show"}}},
			Answer{Call: "mcp__bb__show", Arguments: `{"id":1}`},
		},
		"a group is opened first": {
			Turn{Said: script, Tools: []Tool{{Name: "activate_bb", Description: "Contains the tools: bb-diagnose, bb-show."}}},
			Answer{Call: "activate_bb", Arguments: "{}"},
		},
		"then the tool in it": {
			Turn{AfterResult: true, LastCall: "activate_bb", Script: script, Tools: []Tool{{Name: "bb-show"}}},
			Answer{Call: "bb-show", Arguments: `{"id":1}`},
		},
		"the first alternative offered": {
			Turn{Said: `SCRIPT_mcp__ccd_session__read_widget_context|mcp__cowork__read_widget_context{"tool_name":"mcp__bb__diagnose"}`,
				Tools: []Tool{{Name: "mcp__cowork__read_widget_context"}}},
			Answer{Call: "mcp__cowork__read_widget_context", Arguments: `{"tool_name":"mcp__bb__diagnose"}`},
		},
		"alternatives loaded together": {
			Turn{Said: "SCRIPT_mcp__ccd_session__read_widget_context|mcp__cowork__read_widget_context", Tools: []Tool{{Name: "ToolSearch"}}},
			Answer{Call: "ToolSearch", Arguments: `{"query":"select:mcp__ccd_session__read_widget_context,mcp__cowork__read_widget_context","max_results":5}`},
		},
		"a tool VS Code defers is searched for by its name": {
			Turn{Said: script, Tools: []Tool{{Name: "view"}, {Name: SearchTool}}, Deferred: []string{"other", "bb-show"}},
			Answer{Call: SearchTool, Arguments: `{"query":"bb-show"}`},
		},
		"then called once the search loaded it": {
			Turn{AfterResult: true, LastCall: SearchTool, Script: script, Tools: []Tool{{Name: SearchTool}, {Name: "bb-show"}}},
			Answer{Call: "bb-show", Arguments: `{"id":1}`},
		},
		"a search that did not load the tool is not tried again": {
			Turn{AfterResult: true, LastCall: SearchTool, Script: script, Tools: []Tool{{Name: SearchTool}}, Deferred: []string{"bb-show"}},
			Answer{Text: NotOffered + "show.", Ends: true},
		},
		"a tool VS Code does not name as deferred is not searched for": {
			Turn{Said: script, Tools: []Tool{{Name: SearchTool}}, Deferred: []string{"other-show"}},
			Answer{Text: NotOffered + "show.", Ends: true},
		},
		"code mode runs JavaScript": {
			Turn{Said: script, CodeMode: true, Tools: []Tool{{Name: "exec"}}},
			Answer{Call: "exec", Arguments: "const r = await tools[\"mcp__bb__show\"]({\"id\":1});\ntext(JSON.stringify(r));"},
		},
		"code mode calls a tool whose name holds a hyphen": {
			Turn{Said: "SCRIPT_get-time{}", CodeMode: true, Tools: []Tool{{Name: "exec"}}},
			Answer{Call: "exec", Arguments: "const r = await (tools[\"mcp__bb__get-time\"] ?? tools[\"mcp__bb__get_time\"])({});\ntext(JSON.stringify(r));"},
		},
	} {
		if got := Decide("bb", testCase.turn); got != testCase.want {
			t.Errorf("%s: Decide = %+v, want %+v", name, got, testCase.want)
		}
	}
}

func post(t *testing.T, model *Model, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	recorder := httptest.NewRecorder()
	model.Handler().ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, path, bytes.NewReader(encoded)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("%s answered %d: %s", path, recorder.Code, recorder.Body)
	}
	return recorder
}

func TestChatCompletionsAnswersWithACall(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "bb"}
	body := map[string]any{
		"messages": []any{map[string]any{"role": "user", "content": "SCRIPT diagnose {}"}},
		"tools":    []any{map[string]any{"type": "function", "function": map[string]any{"name": "bb-diagnose"}}},
	}
	var answer struct {
		Choices []struct {
			Message struct {
				ToolCalls []struct {
					Function struct{ Name string } `json:"function"`
				} `json:"tool_calls"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(post(t, model, "/v1/chat/completions", body).Body.Bytes(), &answer); err != nil {
		t.Fatal(err)
	}
	if got := answer.Choices[0].Message.ToolCalls[0].Function.Name; got != "bb-diagnose" {
		t.Errorf("called %q, want bb-diagnose", got)
	}
	body["stream"] = true
	if streamed := post(t, model, "/chat/completions", body).Body.String(); !strings.Contains(streamed, `"name":"bb-diagnose"`) || !strings.HasSuffix(streamed, "data: [DONE]\n\n") {
		t.Errorf("the stream lacks the call or its end: %s", streamed)
	}
	if requests := model.Requests(); len(requests) != 2 || requests[0].Call != "bb-diagnose" || requests[0].Wire != "openai-chat" {
		t.Errorf("the log kept %+v", requests)
	}
}

func TestMessagesReadsPastClaudeCodesSystemMessage(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "bb"}
	body := map[string]any{
		"model": "claude-sonnet-4-6", "stream": true,
		"messages": []any{
			map[string]any{"role": "user", "content": []any{map[string]any{"type": "text", "text": "SCRIPT_diagnose"}}},
			map[string]any{"role": "system", "content": "reminders"},
		},
		"tools": []any{map[string]any{"name": "mcp__bb__diagnose"}},
	}
	streamed := post(t, model, "/v1/messages", body).Body.String()
	for _, want := range []string{"event: message_start", `"name":"mcp__bb__diagnose"`, `"stop_reason":"tool_use"`, "event: message_stop"} {
		if !strings.Contains(streamed, want) {
			t.Errorf("the stream lacks %s: %s", want, streamed)
		}
	}
	body["stream"] = false
	body["messages"] = append(body["messages"].([]any),
		map[string]any{"role": "assistant", "content": []any{map[string]any{"type": "tool_use", "id": "t", "name": "mcp__bb__diagnose", "input": map[string]any{}}}},
		map[string]any{"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "t", "content": `{"shown":true}`}}})
	if answered := post(t, model, "/v1/messages", body).Body.String(); !strings.Contains(answered, `"text":"Done."`) {
		t.Errorf("a result was not answered with Done: %s", answered)
	}
	if last := model.Requests()[1]; last.Result != `{"shown":true}` {
		t.Errorf("the log kept the result %q", last.Result)
	}
}

func TestResponsesCallsExecInCodeMode(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "bb"}
	body := map[string]any{
		"stream": true,
		"input": []any{
			map[string]any{"type": "additional_tools", "role": "developer", "tools": []any{
				map[string]any{"type": "namespace", "name": "functions", "tools": []any{map[string]any{"name": "exec"}, map[string]any{"name": "wait"}}},
			}},
			map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": "SCRIPT diagnose {}"}}},
		},
	}
	streamed := post(t, model, "/v1/responses", body).Body.String()
	if !strings.Contains(streamed, `"type":"custom_tool_call"`) || !strings.Contains(streamed, `tools[\"mcp__bb__diagnose\"]({})`) || !strings.Contains(streamed, "event: response.completed") {
		t.Errorf("no exec call in code mode: %s", streamed)
	}
	body["input"] = append(body["input"].([]any), map[string]any{"type": "custom_tool_call_output", "call_id": "c", "output": "ok"})
	if answered := post(t, model, "/v1/responses", body).Body.String(); !strings.Contains(answered, `"text":"Done."`) {
		t.Errorf("an output was not answered with Done: %s", answered)
	}
	// Codex names the tools of a server of its own that became ready during
	// the turn after the output, in a message and an item: the request still
	// ends with the output.
	body["input"] = append(body["input"].([]any), map[string]any{"type": "message", "role": "developer", "content": []any{
		map[string]any{"type": "input_text", "text": "This is an incremental tools update."},
	}}, map[string]any{"type": "additional_tools", "role": "developer", "tools": []any{
		map[string]any{"type": "namespace", "name": "functions", "tools": []any{map[string]any{"name": "exec"}}},
	}})
	if answered := post(t, model, "/v1/responses", body).Body.String(); !strings.Contains(answered, `"text":"Done."`) {
		t.Errorf("an output with additional tools after it was not answered with Done: %s", answered)
	}
	// A side request, such as a title, that offers no exec calls nothing.
	title := map[string]any{"input": []any{map[string]any{"type": "message", "role": "user", "content": "SCRIPT diagnose {}"}}}
	if answered := post(t, model, "/v1/responses", title).Body.String(); strings.Contains(answered, "tool_call") {
		t.Errorf("a request without tools called one: %s", answered)
	}
}

// reminder is VS Code's reminder of the tools it defers, as 1.150 sends it.
const reminder = "<system_reminder>\nIMPORTANT: There are additional deferred tools available to you — their full definitions are NOT loaded.\n\n" +
	"mcp_server_id: \"bb\"\ntool_name_prefix: \"bb-\"\ntool_ids:\n- \"diagnose\"\n- \"show\"\n\nother_tool_ids:\n- \"runTests\"\n</system_reminder>"

func TestDeferredToolsReadsVSCodesReminder(t *testing.T) {
	t.Parallel()
	if got, want := strings.Join(DeferredTools(reminder), " "), "bb-diagnose bb-show runTests"; got != want {
		t.Errorf("DeferredTools = %q, want %q", got, want)
	}
	for _, text := range []string{"SCRIPT_show", "<system_reminder>\ntool_ids:\n- \"show\"\n</system_reminder>", "tool_ids:\n- \"show\""} {
		if got := DeferredTools(text); got != nil {
			t.Errorf("DeferredTools(%q) = %q, want none", text, got)
		}
	}
}

// VS Code 1.150 holds a server's tools back behind tool_search_tool, and
// sends its reminder as a message of the person's, before or after their
// own and after a tool's result.
func TestChatSearchesForAToolVSCodeDefers(t *testing.T) {
	t.Parallel()
	model := &Model{Server: "bb"}
	tool := func(name string) map[string]any {
		return map[string]any{"type": "function", "function": map[string]any{"name": name}}
	}
	ask := func(tools []any, messages ...map[string]any) map[string]any {
		t.Helper()
		var reply struct {
			Choices []struct {
				Message map[string]any `json:"message"`
			} `json:"choices"`
		}
		body := map[string]any{"messages": messages, "tools": tools}
		if err := json.Unmarshal(post(t, model, "/v1/chat/completions", body).Body.Bytes(), &reply); err != nil || len(reply.Choices) != 1 {
			t.Fatalf("no answer: %v", err)
		}
		return reply.Choices[0].Message
	}
	called := func(message map[string]any) string {
		calls, _ := message["tool_calls"].([]any)
		if len(calls) != 1 {
			return ""
		}
		function, _ := calls[0].(map[string]any)["function"].(map[string]any)
		return str(function, "name") + " " + str(function, "arguments")
	}
	said := map[string]any{"role": "user", "content": "<current_datetime>2026-12-11T15:12:20Z</current_datetime>\n\nSCRIPT_show{\"id\":1}"}
	reminded := map[string]any{"role": "user", "content": reminder}
	deferred := []any{tool("view"), tool(SearchTool)}

	for name, messages := range map[string][]map[string]any{
		"the reminder before the script": {reminded, said},
		"the reminder after the script":  {said, reminded},
	} {
		if got, want := called(ask(deferred, messages...)), SearchTool+` {"query":"bb-show"}`; got != want {
			t.Errorf("%s: the model called %q, want %q", name, got, want)
		}
	}
	searched := map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
		map[string]any{"id": "call_1", "type": "function", "function": map[string]any{"name": SearchTool, "arguments": `{"query":"bb-show"}`}}}}
	found := map[string]any{"role": "tool", "tool_call_id": "call_1", "content": "Loaded 1 matching tool(s) for the next step:\n- bb-show"}
	loaded := []any{tool("view"), tool(SearchTool), tool("bb-show")}
	if got, want := called(ask(loaded, said, reminded, searched, found, reminded)), `bb-show {"id":1}`; got != want {
		t.Errorf("after the search the model called %q, want %q", got, want)
	}
	shown := map[string]any{"role": "assistant", "content": "", "tool_calls": []any{
		map[string]any{"id": "call_2", "type": "function", "function": map[string]any{"name": "bb-show", "arguments": `{"id":1}`}}}}
	result := map[string]any{"role": "tool", "tool_call_id": "call_2", "content": "shown"}
	if got := ask(loaded, said, reminded, searched, found, reminded, shown, result, reminded); got["content"] != Done {
		t.Errorf("after the result the model answered %v, want %q", got, Done)
	}
	requests := model.Requests()
	last := requests[len(requests)-1]
	if last.Result != "shown" || last.Said != "" || strings.Join(last.Deferred, " ") != "bb-diagnose bb-show runTests" {
		t.Errorf("the log keeps result %q, said %q, deferred %q", last.Result, last.Said, last.Deferred)
	}
	// A tool that the reminder does not name is not here.
	if got := ask(deferred, reminded, map[string]any{"role": "user", "content": "SCRIPT_read_widget_context"}); got["content"] != NotOffered+"read_widget_context." {
		t.Errorf("a tool VS Code does not have was answered with %v", got)
	}
}
