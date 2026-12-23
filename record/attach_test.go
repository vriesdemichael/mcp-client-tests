package record

import (
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

const noteTemplate = "note://{project}/notes/{id}"

func TestAnAttachStepReachesTheModelAndTheDriver(t *testing.T) {
	t.Parallel()
	config, problems := ParseConfig([]byte(`{"server":"notes","scenarios":[{"name":"note","title":"a note","conversation_title":"A note","steps":[
		{"attach":{"template":"` + noteTemplate + `","arguments":{"project":"alpha","id":"17"},"say":"What does it say?","answer":"It is short."}}]}]}`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	lines := config.Lines()
	want := scripted.Line{Words: "What does it say?", Attached: true, Answer: "It is short.", Title: "A note"}
	if len(lines) != 1 || lines[0] != want {
		t.Errorf("the model is given %+v, want %+v", lines, want)
	}
	if got := config.Scenarios[0].Steps[0].Attach.address(); got != "note://alpha/notes/17" {
		t.Errorf("the address is %s", got)
	}
}

func TestAnAttachmentThatNoDriverCanMakeIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct{ attach, want string }{
		"nothing to attach":        {`{"say":"a"}`, "resource missing"},
		"both":                     {`{"resource":"n://a","template":"n://{a}","say":"a"}`, "both resource and template"},
		"arguments of a resource":  {`{"resource":"n://a","arguments":{"a":"b"},"say":"a"}`, "arguments go with a template"},
		"an address with a space":  {`{"resource":"n://a b","say":"a"}`, "white space"},
		"a template with no hole":  {`{"template":"n://a","say":"a"}`, "has no variable"},
		"a variable with a sign":   {`{"template":"n://{+a}","arguments":{"+a":"b"},"say":"a"}`, "more than a variable's name"},
		"an argument left out":     {`{"template":"n://{a}","say":"a"}`, "arguments: a: \"\" is empty"},
		"an argument of no hole":   {`{"template":"n://{a}","arguments":{"a":"b","c":"d"},"say":"a"}`, "c is no variable"},
		"no words":                 {`{"resource":"n://a"}`, "say missing"},
		"an answer of two lines":   {`{"resource":"n://a","say":"a","answer":"b\nc"}`, "answer: "},
		"an environment's value":   {`{"resource":"n://${ID}","say":"a"}`, ""},
		"a template and the value": {`{"template":"n://${HOST}/{a}","arguments":{"a":"b"},"say":"a"}`, ""},
	} {
		_, problems := ParseConfig([]byte(`{"server":"s","scenarios":[{"name":"a","title":"t","steps":[{"attach":` + c.attach + `}]}]}`))
		got := strings.Join(problems, "\n")
		if c.want == "" && strings.Contains(got, "attach") || !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", name, got, c.want)
		}
	}
}

func TestAnAttachmentsRowSaysWhatTheModelGot(t *testing.T) {
	t.Parallel()
	wanted := Attach{Resource: "note://17", Say: "What does it say?"}
	at := func(seconds int) time.Time { return questionsStart.Add(time.Duration(seconds) * time.Second) }
	read := func(second int, response *message) []exchange {
		return []exchange{{at: at(second), request: message{Method: "resources/read", Params: map[string]any{"uri": "note://17"}}, response: response}}
	}
	holds := func(content map[string]any) *message {
		return &message{Result: map[string]any{"contents": []any{content}}}
	}
	text := holds(map[string]any{"text": "The harbour\nopens at seven."})
	const sent = "@notes:note://17 What does it say?"
	ran := []AttachSeen{{Step: 1, Time: at(1), Ran: true, Typed: sent}}
	for _, c := range []struct {
		name        string
		seen        []AttachSeen
		exchanged   []exchange
		requests    []scripted.Request
		status      Status
		value, note string
	}{
		{"beside the message", ran, read(2, text), []scripted.Request{{Time: at(3), Said: sent, Context: "Full contents: The harbour opens at seven."}}, Works, "gives the model the resource's contents", ""},
		{"in the message", ran, read(2, text), []scripted.Request{{Time: at(3), Said: "The harbour opens at seven. What does it say?"}}, Works, "gives the model the resource's contents", ""},
		{"the address alone", ran, nil, []scripted.Request{{Time: at(3), Said: sent}}, Fails, "gives the model the address alone", "did not ask"},
		{"read before the step", ran, read(0, text), []scripted.Request{{Time: at(3), Said: sent}}, Fails, "gives the model the address alone", "did not ask"},
		{"another one", []AttachSeen{{Step: 1, Time: at(1), Ran: true, Typed: sent, Held: "@notes:note://1 7"}}, nil, nil, Fails, "", "after @notes:note://1 7"},
		{"kept from the model", ran, read(2, text), []scripted.Request{{Time: at(3), Said: sent}}, Fails, "", "no message to the model"},
		{"told in another message", ran, read(2, text), []scripted.Request{{Time: at(3), Said: "Give a title", Context: "The harbour opens at seven."}}, Fails, "", "no message to the model"},
		{"refused", ran, read(2, &message{Error: map[string]any{"message": "no such note"}}), nil, Fails, "", "no such note"},
		{"unanswered", ran, read(2, nil), nil, Fails, "", "did not answer"},
		{"a picture", ran, read(2, holds(map[string]any{"blob": "AA=="})), nil, Untested, "", "holds no text"},
		{"no way", []AttachSeen{{Step: 1, Time: at(1)}}, nil, nil, NotHere, "", "no way"},
		{"nothing kept", nil, nil, nil, Untested, "", "kept nothing"},
	} {
		status, value, note := attachRow(1, wanted, c.seen, c.exchanged, c.requests)
		if status != c.status || value != c.value || !strings.Contains(note, c.note) {
			t.Errorf("%s: got %s %q (%s), want %s %q (%s)", c.name, status, value, note, c.status, c.value, c.note)
		}
	}
}

func TestACompletionsRowSaysWhatThePersonWasOffered(t *testing.T) {
	t.Parallel()
	wanted := Attach{Template: noteTemplate, Arguments: map[string]string{"project": "alpha", "id": "17"}, Say: "What does it say?"}
	at := func(seconds int) time.Time { return questionsStart.Add(time.Duration(seconds) * time.Second) }
	complete := func(name string, values ...any) exchange {
		return exchange{at: at(2), request: message{Method: "completion/complete", Params: map[string]any{
			"ref": map[string]any{"type": "ref/resource", "uri": noteTemplate}, "argument": map[string]any{"name": name, "value": ""}}},
			response: &message{Result: map[string]any{"completion": map[string]any{"values": values}}}}
	}
	ran := func(offered ...string) []AttachSeen {
		return []AttachSeen{{Step: 1, Time: at(1), Ran: true, Offered: offered}}
	}
	project, id := complete("project", "alpha", "beta"), complete("id", "17")
	for _, c := range []struct {
		name      string
		seen      []AttachSeen
		exchanged []exchange
		status    Status
		note      string
	}{
		{"both", ran("project", "id"), []exchange{project, id}, Works, ""},
		{"none asked", ran(), nil, NotHere, "never asks"},
		{"one asked", ran("project"), []exchange{project}, Fails, "to complete id"},
		{"not the value", ran("project"), []exchange{project, complete("id", "18")}, Fails, "do not hold the value to pick for id"},
		{"not shown", ran("project"), []exchange{project, id}, Fails, "did not offer it for id"},
		{"no way", []AttachSeen{{Step: 1, Time: at(1)}}, nil, NotHere, "no way"},
		{"nothing kept", nil, nil, Untested, "kept nothing"},
	} {
		if got := completionRow(1, wanted, c.seen, c.exchanged); got.Status != c.status || !strings.Contains(got.Note, c.note) {
			t.Errorf("%s: got %s (%s), want %s (%s)", c.name, got.Status, got.Note, c.status, c.note)
		}
	}
}

// The terminal of Claude Code completes a variable against a template that
// fits what is typed so far, which need not be the step's.
func TestACompletionAgainstAnotherTemplateCounts(t *testing.T) {
	t.Parallel()
	wanted := Attach{Template: "repo://{project}/repos/{repo}/pulls/{id}/diff",
		Arguments: map[string]string{"project": "VIEW", "repo": "ledger", "id": "1"}, Say: "What changed?"}
	complete := func(template, name, value string) exchange {
		return exchange{at: questionsStart.Add(time.Second), request: message{Method: "completion/complete", Params: map[string]any{
			"ref": map[string]any{"type": "ref/resource", "uri": template}, "argument": map[string]any{"name": name, "value": ""}}},
			response: &message{Result: map[string]any{"completion": map[string]any{"values": []any{value}}}}}
	}
	const files, pull = "repo://{project}/repos/{repo}/files/{+path}{?at}", "repo://{project}/repos/{repo}/pulls/{id}"
	asked := []exchange{complete(files, "project", "VIEW"), complete(files, "repo", "ledger"), complete(pull, "id", "1")}
	seen := func(offered ...string) []AttachSeen {
		return []AttachSeen{{Step: 1, Time: questionsStart, Ran: true, Offered: offered}}
	}
	all := completionRow(1, wanted, seen("project", "repo", "id"), asked)
	if all.Status != Works || !strings.Contains(all.Note, "id as a variable of "+pull) {
		t.Errorf("every value offered: %+v", all)
	}
	some := completionRow(1, wanted, seen("project", "id"), asked)
	if some.Status != Fails || !strings.Contains(some.Note, "did not offer it for repo") {
		t.Errorf("repo not offered: %+v", some)
	}
	some.ID, some.Scenario = "s.completion.1", "s"
	if rows := personRows([]Check{some}); rows[0].ID != "connection.completes_arguments" || rows[0].Status != Works || !strings.Contains(rows[0].Note, "for project, id") {
		t.Errorf("the client's row: %+v", rows[0])
	}
	for name, c := range map[string]struct {
		template string
		want     bool
	}{
		"a shorter one": {pull, true}, "another place": {"repo://{project}/repos/{repo}/issues/{id}", false},
		"another name": {"repo://{project}/repos/{repo}/pulls/{number}", false}, "a rest before it": {"repo://{+rest}/pulls/{id}", true},
		"longer before it": {"repo://{project}/pulls/{id}", false},
	} {
		if got := completes(c.template, "id", "repo://VIEW/repos/ledger/pulls/"); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

func TestATemplateThatFailsIsNotHiddenByAResourceThatWorks(t *testing.T) {
	t.Parallel()
	checks := personRows([]Check{
		{ID: "a.attach.1", Scenario: "a", Status: Works},
		{ID: "b.template.1", Scenario: "b", Status: Fails, Value: "v"},
		{ID: "b.completion.1", Scenario: "b", Status: Works}})
	got := map[string]Status{}
	for _, check := range checks {
		got[check.ID] = check.Status
	}
	if got["connection.attaches_resources"] != Works || got["connection.attaches_template_resources"] != Fails || got["connection.completes_arguments"] != Works {
		t.Errorf("the connection has the rows %+v", checks)
	}
}
