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

// Scenario is one conversation: the person's messages, each a script.
type Scenario struct {
	Name  string `json:"name"`
	Title string `json:"title"`
	// Messages are sent one after the other, each answered before the next.
	Messages []string `json:"messages"`
	// Needs names what the scenario needs besides the server, such as a
	// Bitbucket with data; a run without it skips the scenario and says so.
	Needs []string `json:"needs,omitempty"`
	// Expect holds what the last call's structuredContent must hold.
	Expect []Expectation `json:"expect,omitempty"`
	// AwaitViewCall, when set, is a call the view makes once it has done its
	// work, such as handing on its report: after each message but the last,
	// the driver waits for it before it sends the next.
	AwaitViewCall *ViewCall `json:"await_view_call,omitempty"`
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
}

// Tool is the tool a scenario's messages call.
func (s Scenario) Tool() string {
	for _, message := range s.Messages {
		if tool, _, ok := scripted.Parse(message); ok {
			return tool
		}
	}
	return ""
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
	return config, nil
}
