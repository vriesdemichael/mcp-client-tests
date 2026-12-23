package record

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

const promptedConfig = `{"server":"notes","scenarios":[{"name":"sum","title":"a prompt","conversation_title":"A summary","steps":[
	{"prompt":{"name":"summarize","arguments":{"id":"17","as":"list"},"text":"Summarize the note","answer":"It is short."}}]}]}`

func TestAPromptStepReachesTheModelAndTheDriver(t *testing.T) {
	t.Parallel()
	config, problems := ParseConfig([]byte(promptedConfig))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	written, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	// A client can take the arguments by their place.
	if id, as := strings.Index(string(written), `"id"`), strings.Index(string(written), `"as"`); id < 0 || as < id {
		t.Errorf("the driver's config has the arguments in another order: %s", written)
	}
	again, problems := ParseConfig(written)
	if len(problems) > 0 {
		t.Fatalf("the config written for the driver has problems: %v", problems)
	}
	lines := again.Lines()
	want := scripted.Line{Words: "Summarize the note", Prompt: true, Answer: "It is short.", Title: "A summary"}
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("the model's lines are %+v, want %+v", lines, want)
	}
}

func TestAPromptThatNoDriverCanRunIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ prompt, want string }{
		"no name":            {`{"text":"a"}`, "name missing"},
		"no text":            {`{"name":"p"}`, "text missing"},
		"a text like a tag":  {`{"name":"p","text":"<b>"}`, "starts with SCRIPT or <"},
		"a number":           {`{"name":"p","text":"a","arguments":{"id":17}}`, "not a JSON object of texts"},
		"a list":             {`{"name":"p","text":"a","arguments":["17"]}`, "not a JSON object of texts"},
		"an empty argument":  {`{"name":"p","text":"a","arguments":{"id":""}}`, "is empty"},
		"an answer in lines": {`{"name":"p","text":"a","answer":"b\nc"}`, "answer: "},
	} {
		_, problems := ParseConfig([]byte(`{"server":"s","scenarios":[{"name":"a","title":"t","steps":[{"prompt":` + c.prompt + `}]}]}`))
		if got := strings.Join(problems, "\n"); !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", name, got, c.want)
		}
	}
}

func TestAPromptsRowSaysWhatTheServerAndTheModelGot(t *testing.T) {
	t.Parallel()
	const text = "Summarize the note 17 as a list."
	wanted := Prompt{Name: "summarize", Arguments: json.RawMessage(`{"id":"17","as":"a list"}`), Text: "Summarize the note"}
	at := func(seconds int) time.Time { return questionsStart.Add(time.Duration(seconds) * time.Second) }
	list := exchange{at: at(1), request: message{Method: "prompts/list"}}
	get := func(as string, response *message) exchange {
		return exchange{at: at(2), request: message{Method: "prompts/get", Params: map[string]any{"name": "summarize", "arguments": map[string]any{"id": "17", "as": as}}}, response: response}
	}
	gave := &message{Result: map[string]any{"messages": []any{map[string]any{"role": "user", "content": map[string]any{"type": "text", "text": text}}}}}
	refused := &message{Error: map[string]any{"message": "no such note"}}
	said := func(s string) []scripted.Request { return []scripted.Request{{Time: at(3), Said: s}} }
	for _, c := range []struct {
		name      string
		seen      []PromptSeen
		exchanged []exchange
		requests  []scripted.Request
		status    Status
		note      string
	}{
		{"given", []PromptSeen{{Step: 2, Time: at(0), Ran: true}}, []exchange{list, get("a list", gave)}, said("<command-name>/s</command-name>\nSummarize the note 17\nas a list."), Works, ""},
		{"split", []PromptSeen{{Step: 2, Time: at(0), Ran: true, Typed: "/summarize 17 a list"}}, []exchange{list, get("a", gave)}, said(text), Fails, "typed /summarize 17 a list"},
		{"refused", []PromptSeen{{Step: 2, Time: at(0), Ran: true}}, []exchange{list, get("a list", refused)}, nil, Fails, "no such note"},
		{"kept from the model", []PromptSeen{{Step: 2, Time: at(0), Ran: true}}, []exchange{list, get("a list", gave)}, said("/summarize 17"), Fails, "no message to the model"},
		{"refused by the client", []PromptSeen{{Step: 2, Time: at(0), Ran: true, Said: "Expected Assistant message"}}, []exchange{list, get("a list", gave)}, nil, Fails, "the client refused it: Expected Assistant message"},
		{"not asked for", []PromptSeen{{Step: 2, Time: at(0), Ran: true}}, []exchange{list}, said("/summarize 17"), Fails, "did not ask the server"},
		{"asked for before", []PromptSeen{{Step: 2, Time: at(3), Ran: true}}, []exchange{list, get("a list", gave)}, said(text), Fails, "did not ask the server"},
		{"no way", []PromptSeen{{Step: 2, Time: at(0)}}, nil, nil, NotHere, "no way"},
		{"a way the driver does not know", []PromptSeen{{Step: 2, Time: at(0)}}, []exchange{list}, nil, Untested, "the driver knows no way"},
		{"nothing kept", nil, nil, nil, Untested, "kept nothing"},
	} {
		status, _, note := promptRow(2, wanted, c.seen, c.exchanged, c.requests, c.exchanged)
		if status != c.status || !strings.Contains(note, c.note) {
			t.Errorf("%s: got %s (%s), want %s (%s)", c.name, status, note, c.status, c.note)
		}
	}
}

func TestAskingForPromptsAsAPersonRunsOneIsNotOfItsOwnAccord(t *testing.T) {
	t.Parallel()
	at := func(seconds int) time.Time { return questionsStart.Add(time.Duration(seconds) * time.Second) }
	hello := exchange{at: at(0), request: message{Method: "initialize"}, response: &message{Result: map[string]any{"capabilities": map[string]any{"prompts": map[string]any{}}}}}
	list := exchange{at: at(5), request: message{Method: "prompts/list"}}
	during := []span{{at(4), at(6)}}
	for _, c := range []struct {
		name    string
		all     []exchange
		prompts []span
		want    Status
	}{
		{"during a prompt", []exchange{hello, list}, during, NotHere},
		{"outside a prompt", []exchange{hello, list}, nil, Works},
		{"nothing but a prompt", []exchange{list}, during, Untested},
	} {
		if got, note := askedForPrompts(c.all, c.prompts); got != c.want {
			t.Errorf("%s: got %s (%s), want %s", c.name, got, note, c.want)
		}
	}
}

func TestTheConnectionHasTheRowOfThePromptThatWorked(t *testing.T) {
	t.Parallel()
	first := Check{ID: "connection.initialize", Group: ConnectionGroup}
	checks := personRows([]Check{first,
		{ID: "a.prompt.1", Scenario: "a", Status: Works, Value: "v"},
		{ID: "b.prompt.1", Scenario: "b", Status: Fails, Note: "n"}})
	if len(checks) != 4 || checks[1].ID != "connection.runs_prompts" || checks[1].Status != Works || checks[1].Value != "v" {
		t.Errorf("got %+v", checks)
	}
	if without := personRows([]Check{first}); len(without) != 1 {
		t.Errorf("a run without prompts has the rows %+v", without)
	}
}
