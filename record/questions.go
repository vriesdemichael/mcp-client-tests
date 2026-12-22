package record

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// What a person answers a server's question with, in the protocol's words.
const (
	AnswerAccept  = "accept"
	AnswerDecline = "decline"
	AnswerCancel  = "cancel"
)

// Question is what the person answers when the server asks a question during
// a call (an elicitation).
type Question struct {
	// Answer is accept, decline or cancel.
	Answer string `json:"answer"`
	// Values are what the person fills in before they accept, by the name of
	// the form's property.
	Values map[string]any `json:"values,omitempty"`
}

// problem is what is wrong with a call's question, or "".
func (q Question) problem() string {
	if q.Answer != AnswerAccept && q.Answer != AnswerDecline && q.Answer != AnswerCancel {
		return fmt.Sprintf("answer: %q is none of accept, decline and cancel. Give what the person answers.", q.Answer)
	}
	if len(q.Values) > 0 && q.Answer != AnswerAccept {
		return "values: given with " + q.Answer + ". Only a question that the person accepts takes values."
	}
	for name, value := range q.Values {
		switch value.(type) {
		case string, bool, float64:
		default:
			return fmt.Sprintf("values: %s is neither a text, a number, true nor false.", name)
		}
	}
	return ""
}

// AskedField is a value that a question's form asks for.
type AskedField struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	Type  string `json:"type"`
}

// Asked is a question that the server asked the client to put to the person,
// and what the client answered.
type Asked struct {
	Time    time.Time    `json:"time"`
	Mode    string       `json:"mode"`
	Message string       `json:"message"`
	Fields  []AskedField `json:"fields"`
	// Answer is what the client answered: accept, decline or cancel, or
	// empty while it has not.
	Answer  string         `json:"answer"`
	Content map[string]any `json:"content,omitempty"`

	// How the answer is known: the request's id in its connection, or the
	// question's name in the call that is repeated with the answer.
	conn, id, name string
}

// AskedSince is the questions that the server asked from since on, in order.
// A server asks with a request of its own, elicitation/create, or, from
// protocol 2026-07-28 on, in the result of the call, which the client then
// repeats with the answer.
func AskedSince(entries []tap.Entry, since time.Time) []Asked {
	var questions []Asked
	for _, entry := range entries {
		if entry.Time.Before(since) {
			continue
		}
		var m message
		if json.Unmarshal(entry.Message, &m) != nil {
			continue
		}
		if entry.From == "server" {
			if m.Method == "elicitation/create" {
				q := newAsked(entry.Time, m.Params)
				q.conn, q.id = entry.Connection(), string(m.ID)
				questions = append(questions, q)
			}
			inputs, _ := m.Result["inputRequests"].(map[string]any)
			names := make([]string, 0, len(inputs))
			for name := range inputs {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				input, _ := inputs[name].(map[string]any)
				if input["method"] != "elicitation/create" {
					continue
				}
				params, _ := input["params"].(map[string]any)
				q := newAsked(entry.Time, params)
				q.name = name
				questions = append(questions, q)
			}
			continue
		}
		answers, _ := m.Params["inputResponses"].(map[string]any)
		for i := range questions {
			q := &questions[i]
			if q.Answer != "" {
				continue
			}
			answer := m.Result
			if q.name != "" {
				answer, _ = answers[q.name].(map[string]any)
			} else if m.Method != "" || q.id != string(m.ID) || q.conn != entry.Connection() {
				continue
			}
			q.Answer, _ = answer["action"].(string)
			q.Content, _ = answer["content"].(map[string]any)
		}
	}
	return questions
}

func newAsked(at time.Time, params map[string]any) Asked {
	q := Asked{Time: at, Mode: "form", Fields: []AskedField{}}
	if mode, _ := params["mode"].(string); mode != "" {
		q.Mode = mode
	}
	q.Message, _ = params["message"].(string)
	schema, _ := params["requestedSchema"].(map[string]any)
	properties, _ := schema["properties"].(map[string]any)
	for name, property := range properties {
		field := AskedField{Name: name, Title: name}
		of, _ := property.(map[string]any)
		if title, _ := of["title"].(string); title != "" {
			field.Title = title
		}
		field.Type, _ = of["type"].(string)
		q.Fields = append(q.Fields, field)
	}
	slices.SortFunc(q.Fields, func(a, b AskedField) int { return strings.Compare(a.Name, b.Name) })
	return q
}

// QuestionSeen is what a driver saw of a question during a call, as it keeps
// it in <scenario>-<surface>.question-<step>.json.
type QuestionSeen struct {
	// Step is the call's place among the scenario's steps, from 1.
	Step int `json:"step"`
	// Time is when the driver sent the message that has the model call.
	Time time.Time `json:"time"`
	// Shown is whether the client showed the question to the person.
	Shown bool `json:"shown"`
	// Chose is the answer that the driver gave in the client's own form, and
	// empty when the client's form has no way to give the scenario's answer.
	Chose string `json:"chose,omitempty"`
	// Nobody is why no person could be asked, in a client that ran without
	// one.
	Nobody string `json:"nobody,omitempty"`
	// Why is why the driver could not answer.
	Why string `json:"why,omitempty"`
}

// unanswerable says whether the client showed the question with no way to
// give the scenario's answer, so that the call never ends.
func (q QuestionSeen) unanswerable() bool { return q.Shown && q.Chose == "" && q.Why == "" }

// readQuestions reads what the driver saw of the questions in a run's
// folder, by <scenario>-<surface>.
func readQuestions(dir string) (map[string][]QuestionSeen, error) {
	seen := map[string][]QuestionSeen{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.question-*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			return nil, err
		}
		var one QuestionSeen
		if err := json.Unmarshal(content, &one); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		name, _, _ := strings.Cut(filepath.Base(path), ".question-")
		seen[name] = append(seen[name], one)
	}
	return seen, nil
}

// questionRow says what came of the question that the server asked during a
// call: whether the client showed it, and the answer the server got. declares
// says whether the client declares questions of a mode.
func questionRow(step int, wanted Question, seen []QuestionSeen, entries []tap.Entry, end time.Time, declares func(mode string) bool) (Status, string, string) {
	at := slices.IndexFunc(seen, func(q QuestionSeen) bool { return q.Step == step })
	if at < 0 {
		return Untested, "", "the driver kept nothing of this call"
	}
	saw := seen[at]
	questions := AskedSince(entries, saw.Time)
	if len(questions) == 0 || questions[0].Time.After(end) {
		// A server must not ask what the client does not declare, and the MCP
		// SDKs give an error in its place.
		for _, mode := range []string{"form", "url"} {
			if !declares(mode) {
				return NotHere, "", "the server asked nothing, and the client does not declare questions of mode " + mode
			}
		}
		return Fails, "", "the server asked nothing"
	}
	question := questions[0]
	gave := "gives no answer"
	if question.Answer != "" {
		gave = "answers " + question.Answer
	}
	switch {
	case saw.Why != "":
		return Untested, "asks the person", saw.Why
	case saw.unanswerable():
		return NotHere, "asks the person, with no way to " + wanted.Answer, ""
	case saw.Shown && question.Answer != saw.Chose:
		return Fails, "asks the person, " + gave, "the driver chose " + saw.Chose
	case saw.Shown:
		for name, value := range wanted.Values {
			if got := question.Content[name]; !reflect.DeepEqual(normal(got), normal(value)) {
				return Fails, "asks the person, " + gave, fmt.Sprintf("%s is %s, and the driver gave %s", name, compact(got), compact(value))
			}
		}
		return Works, "asks the person, " + gave, ""
	case saw.Nobody != "":
		return NotHere, gave + " without asking", saw.Nobody
	case !declares(question.Mode):
		return NotHere, gave + " without asking", "the client does not declare questions of mode " + question.Mode
	}
	return Fails, gave + " without asking", ""
}
