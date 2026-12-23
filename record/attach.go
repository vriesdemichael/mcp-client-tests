package record

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

// Attach is a resource of the server's that the person attaches to a message:
// one that the server lists, or one of a template's, whose arguments the
// person picks from what the client offers.
type Attach struct {
	Resource string `json:"resource,omitempty"`
	Template string `json:"template,omitempty"`
	// Arguments are the values that the person picks for the template's
	// variables.
	Arguments map[string]string `json:"arguments,omitempty"`
	// Say is what the person writes after the resource, by which the scripted
	// model knows the message.
	Say string `json:"say"`
	// Answer, when given, is what the model answers, in place of Done.
	Answer string `json:"answer,omitempty"`
}

var (
	templateVariable = regexp.MustCompile(`\{([^{}]*)\}`)
	variableName     = regexp.MustCompile(`^\w+$`)
	environmentName  = regexp.MustCompile(`\$\{\w+\}`)
)

// variables are the template's, in order. A ${NAME} that the run fills in is
// none.
func (a Attach) variables() []string {
	var names []string
	for _, match := range templateVariable.FindAllStringSubmatch(environmentName.ReplaceAllString(a.Template, ""), -1) {
		names = append(names, match[1])
	}
	return names
}

// address is the resource's, with the template's arguments filled in.
func (a Attach) address() string {
	if a.Template == "" {
		return a.Resource
	}
	return templateVariable.ReplaceAllStringFunc(a.Template, func(variable string) string {
		return a.Arguments[strings.Trim(variable, "{}")]
	})
}

// problem is what is wrong in an attach step, or "".
func (a Attach) problem() string {
	switch {
	case a.Resource == "" && a.Template == "":
		return "resource missing. Give the address of a resource that the server lists, such as note://welcome, or a template with its arguments."
	case a.Resource != "" && a.Template != "":
		return "gives both resource and template. Give one of the two."
	case a.Resource != "" && len(a.Arguments) > 0:
		return "arguments go with a template, and this gives a resource."
	}
	if strings.ContainsFunc(a.Resource+a.Template, func(r rune) bool { return r <= ' ' }) {
		return "the address holds white space, which ends it in a message."
	}
	variables := a.variables()
	if a.Template != "" && len(variables) == 0 {
		return fmt.Sprintf("template: %q has no variable. Give it as resource.", a.Template)
	}
	for _, name := range variables {
		if !variableName.MatchString(name) {
			return fmt.Sprintf("template: {%s} is more than a variable's name, which no driver fills in.", name)
		}
		if value := a.Arguments[name]; value == "" || strings.ContainsFunc(value, func(r rune) bool { return r <= ' ' }) {
			return fmt.Sprintf("arguments: %s: %q is empty or holds white space. Give a value that the server offers for it.", name, value)
		}
	}
	for name := range a.Arguments {
		if !slices.Contains(variables, name) {
			return fmt.Sprintf("arguments: %s is no variable of the template.", name)
		}
	}
	if a.Say == "" {
		return "say missing. Give what the person writes after the resource, by which the scripted model knows the message."
	}
	if problem := wordsProblem(a.Say); problem != "" {
		return "say: " + problem
	}
	if problem := wordsProblem(a.Answer); problem != "" {
		return "answer: " + problem
	}
	return ""
}

// AttachSeen is what a driver did for an attach step, as it keeps it in
// <scenario>-<surface>.attach-<step>.json.
type AttachSeen struct {
	// Step is the step's place in the scenario, from 1.
	Step int       `json:"step"`
	Time time.Time `json:"time"`
	// Ran is whether the client has a way to attach a server's resource, which
	// the driver then used. Typed is the message it sent.
	Ran   bool   `json:"ran"`
	Typed string `json:"typed,omitempty"`
	// Held is what the client's message box held when the message was sent.
	Held string `json:"held,omitempty"`
	// Offered are the template's variables for which the client offered the
	// person the value to pick.
	Offered []string `json:"offered,omitempty"`
	// Suggested is what the client suggested last for each variable, picked or
	// not.
	Suggested map[string][]string `json:"suggested,omitempty"`
}

// readAttached reads what the driver did for the attach steps in a run's
// folder, by <scenario>-<surface>.
func readAttached(dir string) (map[string][]AttachSeen, error) {
	seen := map[string][]AttachSeen{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.attach-*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			return nil, err
		}
		var one AttachSeen
		if err := json.Unmarshal(content, &one); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		name, _, _ := strings.Cut(filepath.Base(path), ".attach-")
		seen[name] = append(seen[name], one)
	}
	return seen, nil
}

// attachRow says what came of a resource that the person attached: whether
// the client has a way to, and whether the model got what the resource holds
// or its address alone.
func attachRow(step int, wanted Attach, seen []AttachSeen, exchanged []exchange, requests []scripted.Request) (Status, string, string) {
	at := slices.IndexFunc(seen, func(a AttachSeen) bool { return a.Step == step })
	if at < 0 {
		return Untested, "", "the driver kept nothing of this attachment"
	}
	saw := seen[at]
	if !saw.Ran {
		return NotHere, "", "the client has no way for a person to attach a server's resource"
	}
	address := wanted.address()
	var sent []scripted.Request
	for _, r := range requests {
		if !r.Time.Before(saw.Time) && strings.Contains(spaced(r.Said), spaced(wanted.Say)) {
			sent = append(sent, r)
		}
	}
	got := slices.IndexFunc(exchanged, func(e exchange) bool {
		return e.request.Method == "resources/read" && e.request.Params["uri"] == address && !e.at.Before(saw.Time)
	})
	if got < 0 {
		if slices.ContainsFunc(sent, func(r scripted.Request) bool { return strings.Contains(r.Said, address) }) {
			return Fails, "gives the model the address alone", "the client did not ask the server for " + address
		}
		return Fails, "", "the client did not ask the server for " + address + " after " + cmp.Or(saw.Held, saw.Typed)
	}
	read := exchanged[got]
	switch {
	case read.response == nil:
		return Fails, "", "the server did not answer"
	case read.response.Error != nil:
		return Fails, "", fmt.Sprintf("the server answered with an error: %v", read.response.Error["message"])
	}
	texts := 0
	for _, content := range asList(read.response.Result["contents"]) {
		text, _ := content["text"].(string)
		if spaced(text) == "" {
			continue
		}
		texts++
		if !slices.ContainsFunc(sent, func(r scripted.Request) bool {
			return strings.Contains(spaced(r.Said), spaced(text)) || strings.Contains(spaced(r.Context), spaced(text))
		}) {
			return Fails, "", "the server gave the resource, and no message to the model holds its text"
		}
	}
	if texts == 0 {
		return Untested, "", "the resource holds no text, by which the record would know it"
	}
	return Works, "gives the model the resource's contents", ""
}

const offersValues = "offers the server's values"

// anyVariable is a variable of a template with its operator, such as {id},
// {+path} or {?at}.
var anyVariable = regexp.MustCompile(`\{([+#./;?&]?)([^{}]*)\}`)

// completes reports whether completing the variable name of the template
// brings the value of the step's variable: the template has a variable of that
// name, and what stands before it fits before, the step's address up to there.
// A client may complete against any template that fits what is typed so far.
func completes(template, name, before string) bool {
	pattern, at := "^", 0
	for _, found := range anyVariable.FindAllStringSubmatchIndex(template, -1) {
		pattern += regexp.QuoteMeta(template[at:found[0]])
		operator, names := template[found[2]:found[3]], template[found[4]:found[5]]
		if strings.TrimSuffix(names, "*") == name {
			fits, err := regexp.MatchString(pattern+"$", before)
			return err == nil && fits
		}
		if operator == "" {
			pattern += `[^/?#]+`
		} else {
			pattern += `.*`
		}
		at = found[1]
	}
	return false
}

// completionRow says whether the client offered the person the server's
// values for a template's variables.
func completionRow(step int, wanted Attach, seen []AttachSeen, exchanged []exchange) Check {
	at := slices.IndexFunc(seen, func(a AttachSeen) bool { return a.Step == step })
	if at < 0 {
		return Check{Status: Untested, Note: "the driver kept nothing of this attachment"}
	}
	saw := seen[at]
	if !saw.Ran {
		return Check{Status: NotHere, Note: "the client has no way for a person to attach a server's resource"}
	}
	var unasked, ungiven, unoffered, offered, others []string
	variables := wanted.variables()
	for _, name := range variables {
		before, _, _ := strings.Cut(wanted.Template, "{"+name+"}")
		before = Attach{Template: before, Arguments: wanted.Arguments}.address()
		asked, given, other := false, false, ""
		for _, e := range exchanged {
			ref, _ := e.request.Params["ref"].(map[string]any)
			argument, _ := e.request.Params["argument"].(map[string]any)
			template, _ := ref["uri"].(string)
			if e.request.Method != "completion/complete" || e.at.Before(saw.Time) || argument["name"] != name ||
				template != wanted.Template && !completes(template, name, before) {
				continue
			}
			asked = true
			if template != wanted.Template {
				other = template
			}
			if e.response == nil {
				continue
			}
			completion, _ := e.response.Result["completion"].(map[string]any)
			values, _ := completion["values"].([]any)
			given = given || slices.Contains(values, any(wanted.Arguments[name]))
		}
		if other != "" {
			others = append(others, name+" as a variable of "+other)
		}
		switch {
		case !asked:
			unasked = append(unasked, name)
		case !given:
			ungiven = append(ungiven, name)
		case !slices.Contains(saw.Offered, name):
			unoffered = append(unoffered, name)
		default:
			offered = append(offered, name)
		}
	}
	row := Check{Status: Fails, offered: strings.Join(offered, ", ")}
	switch {
	case len(unasked) == len(variables):
		row.Status, row.Note = NotHere, "the client never asks the server to complete an argument"
	case len(unasked) > 0:
		row.Note = "the client did not ask the server to complete " + strings.Join(unasked, ", ")
	case len(ungiven) > 0:
		row.Note = "the server's answers do not hold the value to pick for " + strings.Join(ungiven, ", ")
	case len(unoffered) > 0:
		row.Note = "the server gave the value, and the client did not offer it for " + strings.Join(unoffered, ", ")
	default:
		row.Status, row.Value = Works, offersValues
	}
	if len(others) > 0 {
		row.Note = joinNotes(row.Note, "the client asks for "+strings.Join(others, ", "))
	}
	return row
}
