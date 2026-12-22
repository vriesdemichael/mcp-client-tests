package record

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// A call step is written as the script a say step would give, which is what
// a driver types, and a run's filled-in config loads again unchanged.
func TestCallStepsBecomeScripts(t *testing.T) {
	t.Parallel()
	config, problems := ParseConfig([]byte(`{"server": "notes", "scenarios": [
		{"name": "show_note", "title": "show a note", "steps": [
			{"call": {"tool": "show_note", "arguments": { "id": 1, "kind": "note" }}},
			{"press": {"button": "Edit"}},
			{"call": {"tool": "list_notes"}}]}]}`))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	scenario := config.Scenarios[0]
	want := []string{`SCRIPT_show_note{"id":1,"kind":"note"}`, "SCRIPT_list_notes{}"}
	if !reflect.DeepEqual(scenario.Messages, want) {
		t.Errorf("messages %q, want %q", scenario.Messages, want)
	}
	if scenario.Steps[0].Call != nil || scenario.Steps[0].Say != want[0] || scenario.Tool() != "show_note" {
		t.Errorf("first step %+v, tool %q", scenario.Steps[0], scenario.Tool())
	}
	mounted, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	again, problems := ParseConfig(mounted)
	if len(problems) > 0 || !reflect.DeepEqual(again, config) {
		t.Errorf("loaded again as %+v (%v), want %+v", again, problems, config)
	}
}

// What the configs in this repository and the docs' examples write loads.
func TestConfigsThatLoad(t *testing.T) {
	t.Parallel()
	for name, config := range map[string]string{
		"a variable in a say": `{"server": "notes", "scenarios": [{"name": "a", "title": "a",
			"steps": [{"say": "SCRIPT show {\"kind\":\"note\",\"id\":${NOTE_ID}}"}], "needs": ["seeded"]}]}`,
		"alternatives": `{"server": "notes", "scenarios": [{"name": "a", "title": "a", "client_tool": true,
			"steps": [{"call": {"tool": "mcp__ccd_session__read_widget_context|mcp__cowork__read_widget_context", "arguments": {"tool_name": "x"}}}]}]}`,
		"a script without arguments": `{"server": "bb", "page_report": "diagnose", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_diagnose", "SCRIPT diagnose {}"]}]}`,
		"a schema for editors":       `{"$schema": "https://example.com/s.json", "server": "notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_show"]}]}`,
	} {
		if _, problems := ParseConfig([]byte(config)); len(problems) > 0 {
			t.Errorf("%s: %v", name, problems)
		}
	}
}

// Each mistake is named, with where it is, in words its author can act on.
func TestConfigProblems(t *testing.T) {
	t.Parallel()
	scenario := func(fields string) string {
		return `{"server": "notes", "scenarios": [{"name": "show_note", "title": "show a note", ` + fields + `}]}`
	}
	for _, c := range []struct{ name, config, want string }{
		{"not JSON", `{"server": `, "not JSON"},
		{"a misspelt field", scenario(`"messages": ["SCRIPT_show"], "expect_view_txt": ["x"]`), `scenario 1 (show_note): unknown field "expect_view_txt", which the harness would ignore. Did you mean "expect_view_text"?`},
		{"a misspelt field in a step", scenario(`"steps": [{"say": "SCRIPT_show"}, {"press": {"buton": "Edit"}}]`), `step 2, press: unknown field "buton"`},
		{"a misspelt top-level field", `{"sever": "notes", "server": "notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}]}`, `unknown field "sever", which the harness would ignore. Did you mean "server"?`},
		{"a wrong type", `{"server": 1, "scenarios": []}`, "cannot unmarshal number"},
		{"no server", `{"scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}]}`, "server: missing"},
		{"a server name clients rewrite", `{"server": "My.Notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}]}`, `server: "My.Notes" has capitals, spaces or dots`},
		{"no scenarios", `{"server": "notes", "scenarios": []}`, "scenarios: none"},
		{"no name", `{"server": "notes", "scenarios": [{"title": "a", "messages": ["SCRIPT_a"]}]}`, "scenario 1: name: missing"},
		{"a name with a space", `{"server": "notes", "scenarios": [{"name": "show note", "title": "a", "messages": ["SCRIPT_a"]}]}`, `name: "show note" holds characters`},
		{"two names alike", `{"server": "notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}, {"name": "a", "title": "b", "messages": ["SCRIPT_b"]}]}`, "scenario 2 (a): the name is also scenario 1's"},
		{"no title", `{"server": "notes", "scenarios": [{"name": "a", "messages": ["SCRIPT_a"]}]}`, "title: missing"},
		{"no steps", scenario(`"expect": []`), "no steps"},
		{"steps and messages", scenario(`"steps": [{"say": "SCRIPT_a"}], "messages": ["SCRIPT_b"]`), "gives both steps and messages"},
		{"an empty step", scenario(`"steps": [{"say": "SCRIPT_a"}, {}]`), "step 2: empty. A step is one of call, say, prompt, attach, press and await_view_call."},
		{"a step of two", scenario(`"steps": [{"say": "SCRIPT_a", "press": {"button": "Edit"}}]`), "step 1: gives say and press"},
		{"only presses", scenario(`"steps": [{"press": {"button": "Edit"}}]`), "no call, say, prompt or attach step"},
		{"a message that is no script", scenario(`"messages": ["please show note 1"]`), `message 1: "please show note 1" does not start with a script`},
		{"a say that is no script", scenario(`"steps": [{"say": "show note 1"}]`), `step 1, say: "show note 1" does not start with a script`},
		{"broken arguments", scenario(`"steps": [{"say": "SCRIPT show_note {\"id\": 1"}]`), "step 1, say: the arguments of show_note are not a JSON object"},
		{"arguments that are a list", scenario(`"steps": [{"say": "SCRIPT show_note [1]"}]`), `"[1]" follows the tool's name, and it is not a JSON object`},
		{"text after the arguments", scenario(`"messages": ["SCRIPT_show_note{\"id\":1} please"]`), "message 1: text follows the arguments of show_note"},
		{"a call without a tool", scenario(`"steps": [{"call": {"arguments": {"id": 1}}}]`), "step 1, call: tool missing"},
		{"a call of a prefixed tool", scenario(`"steps": [{"call": {"tool": "mcp notes show"}}]`), `step 1, call: tool "mcp notes show" holds characters`},
		{"call arguments that are a list", scenario(`"steps": [{"call": {"tool": "show_note", "arguments": [1]}}]`), "step 1, call: arguments are not a JSON object"},
		{"a press without a button", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"view_text": "x"}}]`), "step 2, press: button missing"},
		{"a picture with capitals", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"button": "Edit", "picture": "Full screen"}}]`), `step 2, press: picture: "Full screen" holds characters`},
		{"a picture named view", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"button": "Edit", "picture": "view"}}]`), `step 2, press: picture: "view" is the name of the view's own image`},
		{"a picture named card", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"button": "Edit", "picture": "card"}}]`), `step 2, press: picture: "card" is the name under which a folder that keeps pictures keeps its card`},
		{"two pictures alike", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"button": "Edit", "picture": "after"}}, {"press": {"button": "Save", "picture": "after"}}]`), `scenario 1 (show_note): step 3, press: picture: "after" is also step 2's picture`},
		{"a kept picture with capitals", scenario(`"messages": ["SCRIPT_a"], "view_picture": "Showcase"`), `scenario 1 (show_note): view_picture: "Showcase" holds characters`},
		{"a kept picture named card", scenario(`"messages": ["SCRIPT_a"], "window_picture": "card"`), `window_picture: "card" is the name of a picture the folder keeps already`},
		{"a kept picture named as a press's", scenario(`"steps": [{"say": "SCRIPT_a"}, {"press": {"button": "Edit", "picture": "after"}}], "view_picture": "after"`), `view_picture: "after" is also a press's picture`},
		{"two kept pictures alike", `{"server": "notes", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"], "view_picture": "shown"}, {"name": "b", "title": "b", "messages": ["SCRIPT_b"], "window_picture": "shown"}]}`, `scenario 2 (b): window_picture: "shown" is also scenario 1 (a), view_picture`},
		{"an await without a tool", scenario(`"steps": [{"say": "SCRIPT_a"}, {"await_view_call": {"argument": "x"}}]`), "step 2, await_view_call: tool missing"},
		{"an expectation without a label", scenario(`"messages": ["SCRIPT_a"], "expect": [{"path": "id", "equals": 1}]`), "expect 1: label missing"},
		{"an expectation without a path", scenario(`"messages": ["SCRIPT_a"], "expect": [{"label": "x", "equals": 1}]`), "expect 1: path missing"},
		{"an empty view text", scenario(`"messages": ["SCRIPT_a"], "expect_view_text": [" "]`), "expect_view_text 1: empty"},
		{"a page report no scenario calls", `{"server": "notes", "page_report": "check_views", "scenarios": [{"name": "a", "title": "a", "messages": ["SCRIPT_a"]}]}`, "page_report: no scenario calls check_views"},
	} {
		_, problems := ParseConfig([]byte(c.config))
		if !strings.Contains(strings.Join(problems, "\n"), c.want) {
			t.Errorf("%s: problems %q, want one with %q", c.name, problems, c.want)
		}
	}
}

// LoadConfig names the file and lists every problem.
func TestLoadConfigListsEveryProblem(t *testing.T) {
	t.Parallel()
	path := writeConfig(t, `{"server": "notes", "scenarios": [{"name": "a", "messages": ["hello"]}]}`)
	_, err := LoadConfig(path)
	if err == nil || !strings.HasPrefix(err.Error(), path+" has 2 problems:\n- ") || !strings.Contains(err.Error(), "title: missing") {
		t.Errorf("error %v", err)
	}
}
