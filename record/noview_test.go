package record

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

func TestAnErrorHasNoViewWhereNoViewsAreDeclared(t *testing.T) {
	t.Parallel()
	at := func(second int) time.Time { return questionsStart.Add(time.Duration(second) * time.Second) }
	hello := func(capabilities map[string]any) exchange {
		return exchange{at: at(0), request: message{Method: "initialize", Params: map[string]any{"clientInfo": map[string]any{"name": "c"}, "capabilities": capabilities}}}
	}
	views := map[string]any{"io.modelcontextprotocol/ui": map[string]any{}}
	silent, declaring := hello(map[string]any{}), hello(map[string]any{"extensions": views})
	stated := exchange{at: at(0), request: message{Method: "tools/list", Params: map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/clientCapabilities": map[string]any{"extensions": views}}}}}
	tools := exchange{at: at(1), request: message{Method: "tools/list"}, response: &message{Result: map[string]any{"tools": []any{
		map[string]any{"name": "show", "_meta": map[string]any{"ui": map[string]any{"resourceUri": "ui://show"}}},
		map[string]any{"name": "refresh"}}}}}
	call := func(tool string, failed bool) exchange {
		return exchange{at: at(2), request: message{Method: "tools/call", Params: map[string]any{"name": tool}}, response: &message{Result: map[string]any{"isError": failed}}}
	}
	unanswered := call("show", false)
	unanswered.response = nil
	for name, c := range map[string]struct {
		client   exchange
		scenario []exchange
		want     bool
	}{
		"an error":                          {silent, []exchange{call("show", true)}, true},
		"each of two":                       {silent, []exchange{call("show", true), call("show", true)}, true},
		"one of two":                        {silent, []exchange{call("show", false), call("show", true)}, false},
		"an answer":                         {silent, []exchange{call("show", false)}, false},
		"no answer yet":                     {silent, []exchange{unanswered}, false},
		"no call":                           {silent, nil, false},
		"an error of a tool without a view": {silent, []exchange{call("refresh", true)}, false},
		"a view whose own call failed":      {silent, []exchange{call("show", false), call("refresh", true)}, false},
		"an error where views are declared": {declaring, []exchange{call("show", true)}, false},
		"an error where a request says so":  {stated, []exchange{call("show", true)}, false},
	} {
		if got := onlyErrors(append([]exchange{c.client, tools}, c.scenario...), c.scenario); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Claude Desktop draws views and declares none: a press in a scenario whose
// call was answered with an error has nothing to press, and the error itself
// still fails.
func TestAPressIsNotHereWhereTheServerAnsweredWithAnError(t *testing.T) {
	t.Parallel()
	config := Config{Server: "example", Scenarios: []Scenario{{
		Name: "show_press", Title: "show, then pressed", Messages: []string{`SCRIPT show {}`}, Steps: []Step{
			{Say: `SCRIPT show {}`},
			{Press: &Press{Button: "Again"}},
		},
	}}}
	start := questionsStart
	model := []scripted.Request{
		{Time: start.Add(4 * time.Second), Said: `SCRIPT show {}`, Call: "mcp__example__show"},
		{Time: start.Add(6 * time.Second), Result: "Nothing was shown."},
	}
	const listed = `{"jsonrpc":"2.0","id":2,"result":{"tools":[{"name":"show","_meta":{"ui":{"resourceUri":"ui://show"}}}]}}`
	of := func(capabilities string) map[string]Check {
		var entries []tap.Entry
		for i, m := range [][2]string{
			{"client", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"c","version":"1"},"capabilities":` + capabilities + `}}`},
			{"server", `{"jsonrpc":"2.0","id":1,"result":{}}`},
			{"client", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`},
			{"server", listed},
			{"client", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show","arguments":{}}}`},
			{"server", `{"jsonrpc":"2.0","id":3,"result":{"content":[{"type":"text","text":"Nothing was shown."}],"isError":true}}`},
		} {
			entries = append(entries, tap.Entry{Time: start.Add(time.Duration(i) * time.Second), Process: 1, From: m[0], Message: json.RawMessage(m[1])})
		}
		found := map[string]Check{}
		for _, check := range Records(config, Run{Tap: entries, Model: model, Account: Account{Client: "claude-desktop", Version: "1", Scenarios: []RanScenario{
			{Name: "show_press", Surface: "chat", Start: start, End: start.Add(time.Minute), Status: "failed", Note: "cannot press Again: " + ErrorHasNoView},
		}}})[0].Checks {
			found[check.ID] = check
		}
		return found
	}
	silent, declaring := of(`{}`), of(`{"extensions":{"io.modelcontextprotocol/ui":{}}}`)
	if got := silent["show_press.answered"]; got.Status != NotHere || got.Note != "cannot press Again: "+ErrorHasNoView {
		t.Errorf("where no views are declared: %+v", got)
	}
	if got := silent["show_press.view_drew"]; got.Status != NotHere || got.Note != ErrorHasNoView {
		t.Errorf("the view: %+v", got)
	}
	if got := silent["show_press.result_form"]; got.Status != Fails {
		t.Errorf("the error itself: %+v", got)
	}
	if got := declaring["show_press.answered"]; got.Status != Fails {
		t.Errorf("where views are declared: %+v", got)
	}
}
