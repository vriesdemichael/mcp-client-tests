package record

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

var questionsStart = time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

// traffic is the messages, a client's and a server's in turn as the pairs
// give them, a second apart.
func traffic(messages ...[2]string) []tap.Entry {
	entries := make([]tap.Entry, 0, len(messages))
	for i, m := range messages {
		entries = append(entries, tap.Entry{Time: questionsStart.Add(time.Duration(i) * time.Second), Process: 1, From: m[0], Message: json.RawMessage(m[1])})
	}
	return entries
}

const (
	askedForm = `{"mode":"form","message":"May I?","requestedSchema":{"type":"object","properties":{"name":{"type":"string","title":"Your name"},"agree":{"type":"boolean"}}}}`
	// In the call's result, as protocol 2026-07-28 has it.
	askedInResult = `{"jsonrpc":"2.0","id":1,"result":{"resultType":"input_required","inputRequests":{"q":{"method":"elicitation/create","params":` + askedForm + `}}}}`
	// With a request of the server's own, as the protocols before it have it.
	askedInRequest = `{"jsonrpc":"2.0","id":7,"method":"elicitation/create","params":` + askedForm + `}`
)

func answeredInCall(answer string) string {
	return `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"sign","inputResponses":{"q":` + answer + `}}}`
}

func TestAQuestionAndItsAnswerAreReadInBothProtocols(t *testing.T) {
	const answer = `{"action":"accept","content":{"name":"Ada","agree":true}}`
	for name, entries := range map[string][]tap.Entry{
		"in the call's result": traffic([2]string{"server", askedInResult}, [2]string{"client", answeredInCall(answer)}),
		"with a request": traffic([2]string{"server", askedInRequest},
			// The client's own request with the same id is no answer.
			[2]string{"client", `{"jsonrpc":"2.0","id":7,"method":"tools/list","params":{}}`},
			[2]string{"client", `{"jsonrpc":"2.0","id":7,"result":` + answer + `}`}),
	} {
		t.Run(name, func(t *testing.T) {
			questions := AskedSince(entries, questionsStart)
			if len(questions) != 1 {
				t.Fatalf("read %d questions, want 1", len(questions))
			}
			q := questions[0]
			if q.Mode != "form" || q.Message != "May I?" || q.Answer != "accept" || q.Content["name"] != "Ada" {
				t.Errorf("read %+v", q)
			}
			if len(q.Fields) != 2 || q.Fields[0] != (AskedField{"agree", "agree", "boolean"}) || q.Fields[1] != (AskedField{"name", "Your name", "string"}) {
				t.Errorf("read the fields %+v", q.Fields)
			}
			if later := AskedSince(entries, questionsStart.Add(time.Second)); len(later) != 0 {
				t.Errorf("read %d questions after the question, want none", len(later))
			}
		})
	}
}

func TestAQuestionsRowSaysWhetherTheClientAskedAndWhatItAnswered(t *testing.T) {
	const accepted = `{"action":"accept","content":{"name":"Ada"}}`
	declared := func(string) bool { return true }
	undeclared := func(string) bool { return false }
	accept := Question{Answer: AnswerAccept, Values: map[string]any{"name": "Ada"}}
	for _, test := range []struct {
		name     string
		wanted   Question
		seen     QuestionSeen
		answer   string
		declares func(string) bool
		status   Status
		value    string
	}{
		{"accepted", accept, QuestionSeen{Shown: true, Chose: AnswerAccept}, accepted, declared, Works, "asks the person, answers accept"},
		{"accepted without the value", accept, QuestionSeen{Shown: true, Chose: AnswerAccept}, `{"action":"accept"}`, declared, Fails, "asks the person, answers accept"},
		{"another answer", Question{Answer: AnswerDecline}, QuestionSeen{Shown: true, Chose: AnswerDecline}, `{"action":"cancel"}`, declared, Fails, "asks the person, answers cancel"},
		{"answered and not sent", accept, QuestionSeen{Shown: true, Chose: AnswerAccept}, "", declared, Fails, "asks the person, gives no answer"},
		{"no such answer in the form", Question{Answer: AnswerDecline}, QuestionSeen{Shown: true}, "", declared, NotHere, "asks the person, with no way to decline"},
		{"answered on its own", accept, QuestionSeen{}, `{"action":"cancel"}`, declared, Fails, "answers cancel without asking"},
		{"not declared", accept, QuestionSeen{}, "", undeclared, NotHere, "gives no answer without asking"},
		{"nobody there", accept, QuestionSeen{Nobody: "no person"}, `{"action":"cancel"}`, declared, NotHere, "answers cancel without asking"},
		{"not pressed", accept, QuestionSeen{Shown: true, Why: "no button"}, "", declared, Untested, "asks the person"},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.seen.Step, test.seen.Time = 2, questionsStart
			entries := traffic([2]string{"server", askedInResult})
			if test.answer != "" {
				entries = append(entries, traffic([2]string{"server", `{}`}, [2]string{"client", answeredInCall(test.answer)})[1])
			}
			status, value, note := questionRow(2, test.wanted, []QuestionSeen{test.seen}, entries, questionsStart.Add(time.Minute), test.declares)
			if status != test.status || value != test.value {
				t.Errorf("got %s %q (%s), want %s %q", status, value, note, test.status, test.value)
			}
		})
	}
	seen := []QuestionSeen{{Step: 2, Time: questionsStart}}
	if status, _, _ := questionRow(2, accept, seen, nil, questionsStart, declared); status != Fails {
		t.Errorf("a server that asked nothing of a client that declares questions gives %s, want %s", status, Fails)
	}
	if status, _, _ := questionRow(2, accept, seen, nil, questionsStart, undeclared); status != NotHere {
		t.Errorf("a server that asked nothing of a client that declares none gives %s, want %s", status, NotHere)
	}
}

func TestAQuestionThatNobodyCanAnswerIsRefused(t *testing.T) {
	for _, q := range []Question{
		{},
		{Answer: "yes"},
		{Answer: AnswerDecline, Values: map[string]any{"name": "Ada"}},
		{Answer: AnswerAccept, Values: map[string]any{"name": []any{"Ada"}}},
	} {
		if q.problem() == "" {
			t.Errorf("%+v is taken", q)
		}
	}
	if problem := (Question{Answer: AnswerAccept, Values: map[string]any{"name": "Ada", "age": 36.0, "agree": true}}).problem(); problem != "" {
		t.Errorf("a question with values is refused: %s", problem)
	}
}
