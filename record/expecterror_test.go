package record

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

func TestAnErrorIsJudgedByWhatTheScenarioExpects(t *testing.T) {
	t.Parallel()
	const (
		views    = `{"extensions":{"io.modelcontextprotocol/ui":{}}}`
		noViews  = `{}`
		answered = `{"structuredContent":{"shown":true},"content":[{"type":"text","text":"Shown."}]}`
	)
	refused := func(text string) string {
		return `{"content":[{"type":"text","text":"` + text + `"}],"isError":true}`
	}
	protocolError := func(text string) string { return `error:{"code":-32021,"message":"` + text + `"}` }
	const urlOnly = `{"elicitation":{"url":{}}}`
	const form = `{"elicitation":{}}`
	long := "Nothing was shown: " + strings.Repeat("this client draws no views, ", 6) + "so say it in words"
	for name, c := range map[string]struct {
		expect       *ExpectedError
		capabilities string
		question     string
		result       string
		status       Status
		value, note  string
		shown        Status
	}{
		"no error expected, and one came":     {nil, noViews, "", refused("Broken"), Fails, "text", "the server answered with an error: Broken", Fails},
		"expected and came":                   {&ExpectedError{WithoutViews: "Nothing was shown"}, noViews, "", refused("Nothing was shown: no views"), Works, "text, the expected error", "Nothing was shown: no views", NotHere},
		"any error":                           {&ExpectedError{WithoutViews: true}, noViews, "", refused("Whatever"), Works, "text, the expected error", "Whatever", NotHere},
		"a long text":                         {&ExpectedError{WithoutViews: long}, noViews, "", refused(long), Works, "text, the expected error", "", NotHere},
		"another error":                       {&ExpectedError{WithoutViews: "Nothing was shown"}, noViews, "", refused("Broken"), Fails, "text", `the server answered with another error than the one expected, which starts with "Nothing was shown": Broken`, Fails},
		"expected and did not come":           {&ExpectedError{WithoutViews: true}, noViews, "", answered, Fails, "text", "the server answered without the error that the scenario expects in a client that declares no views", Works},
		"an error in a client with views":     {&ExpectedError{WithoutViews: true}, views, "", refused("Nothing was shown"), Fails, "text", "the server answered with an error: Nothing was shown", Fails},
		"an answer in a client with views":    {&ExpectedError{WithoutViews: true}, views, "", answered, Works, "text", "", Works},
		"declined":                            {&ExpectedError{Declined: "Not added"}, views, "decline", refused("Not added"), Works, "text, the expected error", "Not added", NotHere},
		"closed":                              {&ExpectedError{Declined: "Not added"}, views, "cancel", refused("Not added"), Works, "text, the expected error", "Not added", NotHere},
		"accepted, and an error":              {&ExpectedError{Declined: "Not added"}, views, "accept", refused("Not added"), Fails, "text", "the server answered with an error: Not added", Fails},
		"declined, and no error":              {&ExpectedError{Declined: true}, views, "decline", answered, Fails, "text", "the server answered without the error that the scenario expects once its question is declined or closed", Works},
		"either of two":                       {&ExpectedError{WithoutViews: "Nothing", Declined: "Not added"}, noViews, "cancel", refused("Not added"), Works, "text, the expected error", "Not added", NotHere},
		"a JSON-RPC error":                    {nil, noViews, "", protocolError("Broken"), Fails, "text", "the server answered with an error: Broken", Fails},
		"no questions, a JSON-RPC error":      {&ExpectedError{WithoutFormQuestions: "Nobody"}, noViews, "", protocolError("Nobody to ask"), Works, "text, the expected error", "Nobody to ask", NotHere},
		"no form, and url declared":           {&ExpectedError{WithoutFormQuestions: true}, urlOnly, "", refused("Nobody"), Works, "text, the expected error", "Nobody", NotHere},
		"a form declared":                     {&ExpectedError{WithoutFormQuestions: true}, form, "", refused("Nobody"), Fails, "text", "the server answered with an error: Nobody", Fails},
		"no url, and a form declared":         {&ExpectedError{WithoutURLQuestions: true}, form, "", refused("Nobody"), Works, "text, the expected error", "Nobody", NotHere},
		"no questions, and no error":          {&ExpectedError{WithoutFormQuestions: true}, noViews, "", answered, Fails, "text", "the server answered without the error that the scenario expects in a client that does not declare questions of mode form", Works},
		"the question's error without asking": {&ExpectedError{Declined: true}, views, "", refused("Not added"), Fails, "text", "the server answered with an error: Not added", Fails},
	} {
		start := questionsStart
		messages := [][2]string{
			{"client", `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"clientInfo":{"name":"c","version":"1"},"capabilities":` + c.capabilities + `}}`},
			{"server", `{"jsonrpc":"2.0","id":1,"result":{}}`},
			{"client", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"show","arguments":{}}}`},
		}
		if c.question != "" {
			messages = append(messages,
				[2]string{"server", `{"jsonrpc":"2.0","id":9,"method":"elicitation/create","params":{"message":"May I?"}}`},
				[2]string{"client", `{"jsonrpc":"2.0","id":9,"result":{"action":"` + c.question + `"}}`})
		}
		answer := `"result":` + c.result
		if said, isError := strings.CutPrefix(c.result, "error:"); isError {
			answer = `"error":` + said
		}
		messages = append(messages, [2]string{"server", `{"jsonrpc":"2.0","id":3,` + answer + `}`})
		var entries []tap.Entry
		for i, m := range messages {
			entries = append(entries, tap.Entry{Time: start.Add(time.Duration(i) * time.Second), Process: 1, From: m[0], Message: json.RawMessage(m[1])})
		}
		var last message
		if err := json.Unmarshal(entries[len(entries)-1].Message, &last); err != nil {
			t.Fatal(err)
		}
		config := Config{Server: "example", Scenarios: []Scenario{{Name: "s", Title: "s", Messages: []string{`SCRIPT show {}`}, ExpectError: c.expect,
			Expect: []Expectation{{Label: "shown", Path: "shown", Equals: true}}}}}
		run := Run{Tap: entries, Model: []scripted.Request{
			{Time: start.Add(time.Second), Said: `SCRIPT show {}`, Call: "mcp__example__show"},
			{Time: start.Add(9 * time.Second), Result: firstText(&last)},
		}, Account: Account{Client: "c", Version: "1", Scenarios: []RanScenario{{Name: "s", Surface: "chat", Start: start, End: start.Add(time.Minute), Status: "answered"}}}}
		found := map[string]Check{}
		for _, check := range Records(config, run)[0].Checks {
			found[check.ID] = check
		}
		got := found["s.result_form"]
		if got.Status != c.status || got.Value != c.value || (got.Note != c.note && name != "a long text") {
			t.Errorf("%s: %+v", name, got)
		}
		if got := found["s.expect.shown"]; got.Status != c.shown {
			t.Errorf("%s: expect.shown is %+v, want %s", name, got, c.shown)
		}
	}
}

func TestAQuestionDeclinedInTheRepeatedCall(t *testing.T) {
	t.Parallel()
	call := func(action string) exchange {
		return exchange{at: questionsStart, request: message{Method: "tools/call", Params: map[string]any{"name": "sign",
			"inputResponses": map[string]any{"book": map[string]any{"action": action}}}}}
	}
	if !questionDeclined(call("decline"), nil, questionsStart) || !questionDeclined(call("cancel"), nil, questionsStart) || questionDeclined(call("accept"), nil, questionsStart) {
		t.Error("the answer in the repeated call is not read")
	}
}

func TestAnExpectedErrorThatExpectsNothingIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		given ExpectedError
		want  int
	}{
		"a text": {ExpectedError{WithoutViews: "Nothing"}, 0}, "true": {ExpectedError{Declined: true}, 0},
		"no form": {ExpectedError{WithoutFormQuestions: "Nobody"}, 0}, "no url, and no text": {ExpectedError{WithoutURLQuestions: ""}, 1},
		"nothing": {ExpectedError{}, 1}, "false": {ExpectedError{Declined: false}, 1},
		"empty": {ExpectedError{WithoutViews: " "}, 1}, "a number": {ExpectedError{WithoutViews: 1.0}, 1},
	} {
		if got := c.given.problems(); len(got) != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
