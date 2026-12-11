package main

// The words the results use for the client check's steps, answers and rows.
// A step's title, its answers and the revision of the check are read from the
// check's own page, guided.html, so the results say what the person was
// shown. A row the check measures by itself has the label the harness's
// records give that row (record/host.go in the harness's module), which a
// test compares.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// The statuses, in the harness's words (docs/agents/records.md).
const (
	statusWorks    = "works"
	statusPartly   = "partly"
	statusNotHere  = "not here"
	statusFails    = "fails"
	statusUntested = "untested"
)

// statusMarks are the marks the site's compatibility pages give the
// statuses.
var statusMarks = map[string]string{statusWorks: "✓", statusPartly: "~", statusNotHere: "✗", statusFails: "✗", statusUntested: "?"}

// kindStatuses give the status of an answer by the kind the page rates it:
// the third part of an option in STEPS.
var kindStatuses = map[string]string{"good": statusWorks, "partly": statusPartly, "bad": statusFails}

// CheckAnswer is an answer a step takes, in the words the check shows.
type CheckAnswer struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// Status is how the check rates the answer: works, partly or fails.
	Status string `json:"status"`
}

// CheckStep is a step of the check.
type CheckStep struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// Since is the first revision of the check whose answers to this step
	// count; 0 when every revision's do.
	Since   int           `json:"since,omitempty"`
	Answers []CheckAnswer `json:"answers"`
	// needs is what a host must declare for the check to offer the step: a
	// capability of ui/initialize, or the display mode "fullscreen"; empty
	// for a step every host is offered.
	needsCapability string
	needsMode       string
}

var (
	stepsText   = regexp.MustCompile(`(?s)\nconst STEPS = \[(\n.*?)\n\];`)
	stepHead    = regexp.MustCompile(`id: "([a-z_]+)", title: "([^"]+)"`)
	stepSince   = regexp.MustCompile(`(?m)^\s*since: (\d+),\r?$`)
	stepOptions = regexp.MustCompile(`(?m)^\s*options: (\[\[.*\]\]),\r?$`)
	stepOffered = regexp.MustCompile(`(?m)^\s*offered: \(\) => (.+),\r?$`)
	capability  = regexp.MustCompile(`^Boolean\(host\.capabilities\.(\w+)\)$`)
	revision    = regexp.MustCompile(`(?m)^const CHECK_REVISION = (\d+);`)
	viaText     = regexp.MustCompile(`(?m)^const VIA = (\[\[.*\]\]);`)
)

// The check's steps, its revision, and the ways its question reaches the
// model, read from the page once. A page they cannot be read from stops the
// server when it starts, and fails every test.
var (
	checkSteps    = must(readSteps(guided))
	checkRevision = must(readRevision(guided))
	askedVia      = must(readVia(guided))
)

func must[T any](value T, err error) T {
	if err != nil {
		panic("guided.html: " + err.Error())
	}
	return value
}

// readSteps reads STEPS from the page's source.
func readSteps(page string) ([]CheckStep, error) {
	found := stepsText.FindStringSubmatch(page)
	if found == nil {
		return nil, fmt.Errorf("no STEPS")
	}
	var steps []CheckStep
	for _, block := range strings.Split(found[1], "\n  {")[1:] {
		head := stepHead.FindStringSubmatch(block)
		if head == nil {
			return nil, fmt.Errorf("a step without an id and a title on one line: %s", block)
		}
		step := CheckStep{ID: head[1], Title: head[2], Answers: []CheckAnswer{}}
		if since := stepSince.FindStringSubmatch(block); since != nil {
			step.Since, _ = strconv.Atoi(since[1])
		}
		if options := stepOptions.FindStringSubmatch(block); options != nil {
			answers, err := readAnswers(options[1])
			if err != nil {
				return nil, fmt.Errorf("step %s: %w", step.ID, err)
			}
			step.Answers = answers
		}
		offered := stepOffered.FindStringSubmatch(block)
		switch {
		case offered == nil:
			return nil, fmt.Errorf("step %s does not say when it is offered", step.ID)
		case offered[1] == "true":
		case offered[1] == `host.modes.includes("fullscreen")`:
			step.needsMode = "fullscreen"
		case capability.MatchString(offered[1]):
			step.needsCapability = capability.FindStringSubmatch(offered[1])[1]
		default:
			return nil, fmt.Errorf("step %s is offered when %s, which the results cannot read from a report", step.ID, offered[1])
		}
		steps = append(steps, step)
	}
	if len(steps) == 0 {
		return nil, fmt.Errorf("STEPS holds no step")
	}
	return steps, nil
}

// readAnswers reads a step's options: a list of id, label and kind.
func readAnswers(text string) ([]CheckAnswer, error) {
	var options [][]string
	if err := json.Unmarshal([]byte(text), &options); err != nil {
		return nil, fmt.Errorf("its options are not a list of lists of text: %w", err)
	}
	answers := []CheckAnswer{}
	for _, option := range options {
		if len(option) != 3 || option[0] == "" || option[1] == "" || kindStatuses[option[2]] == "" {
			return nil, fmt.Errorf("the option %q is not an id, a label and good, partly or bad", option)
		}
		answers = append(answers, CheckAnswer{ID: option[0], Label: option[1], Status: kindStatuses[option[2]]})
	}
	return answers, nil
}

func readRevision(page string) (int, error) {
	found := revision.FindStringSubmatch(page)
	if found == nil {
		return 0, fmt.Errorf("no CHECK_REVISION")
	}
	return strconv.Atoi(found[1])
}

// readVia reads VIA: the ways the question reaches the model, by the id
// answers.context_via holds.
func readVia(page string) (map[string]string, error) {
	found := viaText.FindStringSubmatch(page)
	if found == nil {
		return nil, fmt.Errorf("no VIA")
	}
	var ways [][]string
	if err := json.Unmarshal([]byte(found[1]), &ways); err != nil {
		return nil, err
	}
	via := map[string]string{}
	for _, way := range ways {
		if len(way) != 2 {
			return nil, fmt.Errorf("the way %q is not an id and a label", way)
		}
		via[way[0]] = way[1]
	}
	return via, nil
}

// answer is the step's answer of that id.
func (s CheckStep) answer(id string) (CheckAnswer, bool) {
	for _, a := range s.Answers {
		if a.ID == id {
			return a, true
		}
	}
	return CheckAnswer{}, false
}

// offered says whether the host of a report offered the step, as the page
// decided it: from what the host declared in ui/initialize.
func (s CheckStep) offered(report map[string]any) bool {
	initialized := asMap(report["initialize"])
	switch {
	case s.needsMode != "":
		modes, _ := asMap(initialized["host_context"])["availableDisplayModes"].([]any)
		for _, mode := range modes {
			if mode == s.needsMode {
				return true
			}
		}
		return false
	case s.needsCapability != "":
		// As the page's Boolean(): anything but a missing, null, false, zero
		// or empty value.
		switch declared := asMap(initialized["host_capabilities"])[s.needsCapability].(type) {
		case nil:
			return false
		case bool:
			return declared
		case string:
			return declared != ""
		case float64:
			return declared != 0
		default:
			return true
		}
	}
	return true
}

// measuredLabels name the rows the check measures, by the id the report
// holds them under: a check by its id, a press by "press." and its id. Where
// the harness's records have the row, the label is the record's.
var measuredLabels = map[string]string{
	"tools_call":            "A view's tool call reaches the server",
	"result":                "The tool's result reaches the view whole",
	"tool_input":            "The view is given the model's arguments",
	"model_only_call":       "A view's call of a model-only tool is refused",
	"data_image":            "A data: image draws",
	"csp_listed_img":        "A declared address's image gets through",
	"resources_read":        "A view's resource reads are answered",
	"csp_image":             "An unlisted image is blocked by policy",
	"model_context":         "A view's context update is taken",
	"press.fullscreen":      "Full screen on request",
	"press.inline":          "Back inline",
	"press.message":         "A view's message reaches the chat",
	"press.clipboard":       "A view writes the clipboard",
	"press.link_own_scheme": "A view's link opens, the server's scheme",
	// The check's alone: the two ways it asks the model for the word.
	"press.ask_model":     "A view's question to the model reaches the chat",
	"press.copy_question": "A view writes its question to the clipboard",
}

// stepMeasures says which measured rows belong to a step. says is the row
// that holds the app's own answer to what the person was asked about: the
// results flag the runs in which that row and the person disagree.
var stepMeasures = map[string]struct {
	says string
	rows []string
}{
	"pictures":   {rows: []string{"data_image", "csp_listed_img", "resources_read", "csp_image"}},
	"fullscreen": {says: "press.fullscreen", rows: []string{"press.fullscreen", "press.inline"}},
	"message":    {says: "press.message", rows: []string{"press.message"}},
	"context":    {says: "model_context", rows: []string{"model_context", "press.ask_model", "press.copy_question"}},
	"clipboard":  {says: "press.clipboard", rows: []string{"press.clipboard"}},
	"link":       {says: "press.link_own_scheme", rows: []string{"press.link_own_scheme"}},
}

// comparedRows are the measured rows the comparison shows under the steps,
// in its order: what the check measures without a press.
var comparedRows = []string{"tools_call", "result", "tool_input", "model_only_call", "data_image", "csp_listed_img", "resources_read", "csp_image", "model_context"}

// The pictures step asks the person nothing. Its outcome is made from the
// four rows the check measures, as the page's own summary makes it.
var pictureAnswers = []CheckAnswer{
	{ID: "all", Label: "Every picture of the app's drew, and the other site's was blocked", Status: statusWorks},
	{ID: "some", Label: "Some pictures of the app's did not draw, or the other site's was not blocked", Status: statusPartly},
	{ID: "none", Label: "No picture drew", Status: statusFails},
}

// picturesAnswer is the pictures step's outcome in one run, or "" where the
// run measured no picture.
func picturesAnswer(rows map[string]string) string {
	drew, tried := 0, 0
	for _, id := range []string{"data_image", "csp_listed_img", "resources_read"} {
		switch rows[id] {
		case "", statusUntested:
		case statusWorks:
			drew++
			tried++
		default:
			tried++
		}
	}
	switch {
	case tried == 0:
		return ""
	case drew == 0:
		return "none"
	case drew == tried && rows["csp_image"] == statusWorks:
		return "all"
	}
	return "some"
}
