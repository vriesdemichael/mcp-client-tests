// Package record turns what a client run left behind into a record of checks:
// the scripted model's log (what the model was offered and given), the tap's
// log (what the server was asked and answered, a view's own calls included)
// and the driver's account (which scenario ran when). The matrix is made of
// these records.
package record

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"

	"github.com/vriesdemichael/bitbucket-data-center-cli/tools/clienttests/scripted"
)

// Config is what a server's repository gives the harness: how to start the
// server, and the scenarios to run in each client.
type Config struct {
	// Server is the name clients are given for the server; tools reach the
	// model as mcp__<server>__<tool> and the like.
	Server string `json:"server"`
	// Args start the server, after its binary.
	Args []string `json:"args"`
	// Scenarios run in order, each in a conversation of its own.
	Scenarios []Scenario `json:"scenarios"`
	// PageReport names the tool whose result carries a view's own report of
	// its host, under structuredContent.page_report, as bb's diagnose and
	// mm-mcp's check_views do. Empty for none.
	PageReport string `json:"page_report,omitempty"`
}

// Scenario is one conversation: its steps, or, the short form, the person's
// messages, each a script.
type Scenario struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Steps are done one after the other, each finished before the next. A
	// config gives steps or messages; LoadConfig fills in each from the other.
	Steps []Step `json:"steps,omitempty"`
	// Messages are the steps' says, in order, sent one after the other, each
	// answered before the next.
	Messages []string `json:"messages"`
	// Needs names what the scenario needs besides the server, such as a
	// Bitbucket with data; a run without it skips the scenario and says so.
	Needs []string `json:"needs,omitempty"`
	// Expect holds what the last call's structuredContent must hold.
	Expect []Expectation `json:"expect,omitempty"`
	// ExpectViewText holds text the views must show once the scenario is
	// done, such as what a press opened. A driver that reads views waits for
	// it before it reads them.
	ExpectViewText []string `json:"expect_view_text,omitempty"`
	// AwaitViewCall, when set, is a call the view makes once it has done its
	// work, such as handing on its report: after each message but the last,
	// the driver waits for it before it sends the next.
	AwaitViewCall *ViewCall `json:"await_view_call,omitempty"`
	// ClientTool is true when the scripted tool is the client's own, not the
	// server's, such as Claude's read_widget_context: the server sees no call,
	// and the record keeps what the model got back.
	ClientTool bool `json:"client_tool,omitempty"`
}

// Step is one thing the person does: say a message, press a button in a view,
// or wait for a call the view makes. Exactly one is set.
type Step struct {
	// Say is a message, a script, answered before the next step.
	Say string `json:"say,omitempty"`
	// Press presses a button inside a view.
	Press *Press `json:"press,omitempty"`
	// AwaitViewCall waits for a call the view makes, such as its report.
	AwaitViewCall *ViewCall `json:"await_view_call,omitempty"`
}

// Press is a press inside a view: the button by its visible text, in the view
// that shows ViewText when several are drawn.
type Press struct {
	Button   string `json:"button"`
	ViewText string `json:"view_text,omitempty"`
}

// ViewCall is a tool a view calls, with an argument that marks the call.
type ViewCall struct {
	Tool     string `json:"tool"`
	Argument string `json:"argument,omitempty"`
}

// Expectation is one value in a result's structuredContent.
type Expectation struct {
	Label  string `json:"label"`
	Path   string `json:"path"`
	Equals any    `json:"equals"`
	// WithoutViews, when given, is the value expected instead in a client
	// that draws no views, such as show's shown: false.
	WithoutViews *any `json:"without_views,omitempty"`
}

// lastTool is the tool the scenario's last message calls.
func (s Scenario) lastTool() string {
	for i := len(s.Messages) - 1; i >= 0; i-- {
		if tool, _, ok := scripted.Parse(s.Messages[i]); ok {
			return tool
		}
	}
	return ""
}

// presses reports whether the scenario presses inside a view.
func (s Scenario) presses() bool {
	for _, step := range s.Steps {
		if step.Press != nil {
			return true
		}
	}
	return false
}

// Tool is the tool a scenario's first message calls.
func (s Scenario) Tool() string {
	for _, message := range s.Messages {
		if tool, _, ok := scripted.Parse(message); ok {
			return tool
		}
	}
	return ""
}

// normalize fills in steps from messages, or messages from steps. Steps made
// from messages wait for AwaitViewCall after each message but the last.
func (s *Scenario) normalize() error {
	switch {
	case len(s.Steps) == 0:
		for i, message := range s.Messages {
			s.Steps = append(s.Steps, Step{Say: message})
			if s.AwaitViewCall != nil && i < len(s.Messages)-1 {
				s.Steps = append(s.Steps, Step{AwaitViewCall: s.AwaitViewCall})
			}
		}
	case len(s.Messages) == 0:
		for _, step := range s.Steps {
			if step.Say != "" {
				s.Messages = append(s.Messages, step.Say)
			}
			if step.AwaitViewCall != nil && s.AwaitViewCall == nil {
				s.AwaitViewCall = step.AwaitViewCall
			}
		}
	default:
		// A config LoadConfig filled in, as run mounts it, gives both: the
		// messages are then the steps' says.
		var says []string
		for _, step := range s.Steps {
			if step.Say != "" {
				says = append(says, step.Say)
			}
		}
		if !slices.Equal(says, s.Messages) {
			return fmt.Errorf("scenario %s gives both steps and messages", s.Name)
		}
	}
	for i, step := range s.Steps {
		set := 0
		for _, given := range []bool{step.Say != "", step.Press != nil, step.AwaitViewCall != nil} {
			if given {
				set++
			}
		}
		if set != 1 {
			return fmt.Errorf("scenario %s, step %d: a step is one of say, press or await_view_call", s.Name, i+1)
		}
	}
	if len(s.Messages) == 0 {
		return fmt.Errorf("scenario %s says nothing", s.Name)
	}
	return nil
}

// LoadConfig reads a config file.
func LoadConfig(path string) (Config, error) {
	content, err := os.ReadFile(path) //nolint:gosec // a path the person gives
	if err != nil {
		return Config{}, err
	}
	var config Config
	if err := json.Unmarshal(content, &config); err != nil {
		return Config{}, fmt.Errorf("%s: %w", path, err)
	}
	if config.Server == "" || len(config.Scenarios) == 0 {
		return Config{}, fmt.Errorf("%s: a config needs a server name and scenarios", path)
	}
	for i := range config.Scenarios {
		if err := config.Scenarios[i].normalize(); err != nil {
			return Config{}, fmt.Errorf("%s: %w", path, err)
		}
	}
	return config, nil
}
