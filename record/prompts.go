package record

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

// Prompt is a prompt of the server's that the person runs in the client.
type Prompt struct {
	Name string `json:"name"`
	// Arguments are what the person gives, a JSON object of texts. It is kept
	// as it is written, because a client can take the arguments by their
	// place, so their order is the one in which the prompt declares them.
	Arguments json.RawMessage `json:"arguments,omitempty"`
	// Text is how the prompt's message starts, by which the scripted model
	// knows it from the other messages.
	Text string `json:"text"`
	// Answer, when given, is what the model answers, in place of Done.
	Answer string `json:"answer,omitempty"`
}

// given are the arguments by name.
func (p Prompt) given() (map[string]string, error) {
	given := map[string]string{}
	if len(p.Arguments) == 0 {
		return given, nil
	}
	if bytes.Equal(bytes.TrimSpace(p.Arguments), []byte("null")) {
		return nil, fmt.Errorf("null is no object")
	}
	err := json.Unmarshal(p.Arguments, &given)
	return given, err
}

// problem is what is wrong in a prompt step, or "".
func (p Prompt) problem() string {
	if p.Name == "" {
		return "name missing. Give the name of the server's prompt, such as summarize."
	}
	if strings.TrimSpace(p.Text) == "" {
		return "text missing. Give how the prompt's message starts, by which the scripted model knows it."
	}
	if strings.HasPrefix(p.Text, "SCRIPT") || strings.HasPrefix(p.Text, "<") {
		return fmt.Sprintf("text: %q starts with SCRIPT or <, which the scripted model reads as a script or as context that a client adds.", p.Text)
	}
	if problem := wordsProblem(p.Answer); problem != "" {
		return "answer: " + problem
	}
	given, err := p.given()
	if err != nil {
		return "arguments are not a JSON object of texts, which is what a prompt takes, such as {\"id\": \"17\"}."
	}
	for name, value := range given {
		if problem := wordsProblem(value); problem != "" || value == "" {
			return fmt.Sprintf("arguments: %s: %q is empty, or no text that a person types in one line.", name, value)
		}
	}
	return ""
}

// PromptSeen is what a driver did for a prompt step, as it keeps it in
// <scenario>-<surface>.prompt-<step>.json.
type PromptSeen struct {
	// Step is the step's place in the scenario, from 1.
	Step int       `json:"step"`
	Time time.Time `json:"time"`
	// Ran is whether the client has a way to run a server's prompt, which the
	// driver then used, by typing Typed.
	Ran   bool   `json:"ran"`
	Typed string `json:"typed,omitempty"`
	// Said is what the client itself wrote in answer, when it ended the turn
	// without the model.
	Said string `json:"said,omitempty"`
}

// readPrompts reads what the driver did for the prompts in a run's folder,
// by <scenario>-<surface>.
func readPrompts(dir string) (map[string][]PromptSeen, error) {
	seen := map[string][]PromptSeen{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.prompt-*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			return nil, err
		}
		var one PromptSeen
		if err := json.Unmarshal(content, &one); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		name, _, _ := strings.Cut(filepath.Base(path), ".prompt-")
		seen[name] = append(seen[name], one)
	}
	return seen, nil
}

// promptRow says what came of a prompt that the person ran: whether the
// client has a way to, whether the server got the person's arguments, and
// whether the model got the prompt's text.
func promptRow(step int, wanted Prompt, seen []PromptSeen, exchanged []exchange, requests []scripted.Request, all []exchange) (Status, string, string) {
	at := slices.IndexFunc(seen, func(p PromptSeen) bool { return p.Step == step })
	if at < 0 {
		return Untested, "", "the driver kept nothing of this prompt"
	}
	saw := seen[at]
	if !saw.Ran {
		// A client shows only prompts that it asked for.
		if slices.ContainsFunc(all, func(e exchange) bool { return e.request.Method == "prompts/list" }) {
			return Untested, "", "the client asks for the server's prompts, and the driver knows no way to run one in it"
		}
		return NotHere, "", "the client has no way to run a server's prompt, and never asks for the prompts"
	}
	got := slices.IndexFunc(exchanged, func(e exchange) bool {
		return e.request.Method == "prompts/get" && e.request.Params["name"] == wanted.Name && !e.at.Before(saw.Time)
	})
	if got < 0 {
		return Fails, "", joinNotes("the client did not ask the server for the prompt after "+saw.Typed, saw.Said)
	}
	asked := exchanged[got]
	arguments, _ := asked.request.Params["arguments"].(map[string]any)
	given, _ := wanted.given()
	for name, value := range given {
		if arguments[name] != value {
			return Fails, "changes the arguments", fmt.Sprintf("the driver typed %s, and the server got %s", saw.Typed, compact(arguments))
		}
	}
	switch {
	case asked.response == nil:
		return Fails, "", "the server did not answer"
	case asked.response.Error != nil:
		return Fails, "", fmt.Sprintf("the server answered with an error: %v", asked.response.Error["message"])
	}
	messages := asList(asked.response.Result["messages"])
	for _, request := range requests {
		if request.Time.Before(asked.at) {
			continue
		}
		if slices.ContainsFunc(messages, func(m map[string]any) bool { return promptText(m) != "" }) &&
			!slices.ContainsFunc(messages, func(m map[string]any) bool { return !strings.Contains(spaced(request.Said), promptText(m)) }) {
			return Works, "gives the model the prompt's text", ""
		}
	}
	if saw.Said != "" {
		return Fails, "", "the server gave the prompt, and the client refused it: " + saw.Said
	}
	return Fails, "", "the server gave the prompt, and no message to the model holds its text"
}

// promptText is the text of a prompt's message, its white space as spaced
// has it.
func promptText(message map[string]any) string {
	content, _ := message["content"].(map[string]any)
	text, _ := content["text"].(string)
	return spaced(text)
}

// span is a time from start to end.
type span struct{ start, end time.Time }

// promptTimes are the times in which the scenarios ran a prompt, each from
// the prompt to the scenario's end.
func promptTimes(run Run, ran []RanScenario) []span {
	var out []span
	for _, r := range ran {
		for _, prompt := range run.Prompts[r.Name+"-"+r.Surface] {
			if prompt.Ran {
				out = append(out, span{prompt.Time, r.End})
			}
		}
	}
	return out
}

// askedForPrompts is whether the client asked for the server's prompts of its
// own accord. What it asked as a person ran a prompt is left out, since a
// client can look the prompt up only then.
func askedForPrompts(inSurface []exchange, prompts []span) (Status, string) {
	var outside []exchange
	for _, e := range inSurface {
		if !slices.ContainsFunc(prompts, func(s span) bool { return !e.at.Before(s.start) && !e.at.After(s.end) }) {
			outside = append(outside, e)
		}
	}
	if len(outside) == 0 {
		return Untested, "the client spoke to the server only as a person ran a prompt"
	}
	return asked(outside, "prompts/list", "prompts")
}
