package record

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

const wordedConfig = `{"server":"notes","scenarios":[{"name":"note","title":"a note","conversation_title":"The shopping note","steps":[
	{"call":{"tool":"show","arguments":{"id":17,"mark":"<b>"},"say":"Show me note 17","answer":"Here is note 17."}},
	{"call":{"tool":"list","answer":"Those are all."}},
	{"call":{"tool":"list_tags"}}]}]}`

func TestAStepGivesAPersonsWords(t *testing.T) {
	t.Parallel()
	config, problems := ParseConfig([]byte(wordedConfig))
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	scenario := config.Scenarios[0]
	if scenario.Tool() != "show" || scenario.lastTool() != "list_tags" || len(scenario.Messages) != 3 {
		t.Errorf("the scenario's scripts are %q", scenario.Messages)
	}
	if says := []string{scenario.Steps[0].Say, scenario.Steps[1].Say, scenario.Steps[2].Say}; !reflect.DeepEqual(says, []string{"Show me note 17", "SCRIPT_list{}", "SCRIPT_list_tags{}"}) {
		t.Errorf("the driver types %q", says)
	}
	// The driver's config is read again, by the model and the helpers.
	written, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	again, problems := ParseConfig(written)
	if len(problems) > 0 {
		t.Fatalf("the config written for the driver has problems: %v", problems)
	}
	lines := again.Lines()
	if len(lines) != 3 || lines[0].Words != "Show me note 17" || lines[0].Answer != "Here is note 17." || lines[0].Title != "The shopping note" ||
		lines[1] != (scripted.Line{Words: "SCRIPT_list{}", Script: "SCRIPT_list{}", Answer: "Those are all.", Title: "The shopping note"}) {
		t.Errorf("the model's lines are %+v", lines)
	}
	if tool, _, ok := scripted.Parse(lines[0].Script); !ok || tool != "show" {
		t.Errorf("the words stand for %q", lines[0].Script)
	}
}

func TestWordsTheModelCannotTellApartAreAProblem(t *testing.T) {
	t.Parallel()
	step := func(call string) string { return `{"call":` + call + `}` }
	scenario := func(name, title string, steps ...string) string {
		return `{"name":"` + name + `","title":"t","conversation_title":"` + title + `","steps":[` + strings.Join(steps, ",") + `]}`
	}
	for name, c := range map[string]struct {
		scenarios []string
		want      string
	}{
		"the same words for the same call": {[]string{scenario("a", "", step(`{"tool":"x","say":"Go on"}`), step(`{"tool":"x","say":"Go on"}`))}, ""},
		"the same words for another call":  {[]string{scenario("a", "", step(`{"tool":"x","say":"Go on"}`)), scenario("b", "", step(`{"tool":"y","say":"Go  on"}`))}, "tells messages apart by their words"},
		"another title":                    {[]string{scenario("a", "One", step(`{"tool":"x"}`)), scenario("b", "Two", step(`{"tool":"x"}`))}, "tells messages apart by their words"},
		"a title that is a message":        {[]string{scenario("a", "Go on", step(`{"tool":"x","say":"Go on"}`))}, "is also the message of"},
		"words that are a script":          {[]string{scenario("a", "", step(`{"tool":"x","say":"SCRIPT_y{}"}`))}, "starts with SCRIPT"},
		"words over two lines":             {[]string{scenario("a", "", step(`{"tool":"x","say":"Go\non"}`))}, "on one line"},
		"an answer like context":           {[]string{scenario("a", "", step(`{"tool":"x","answer":"<b>"}`))}, "answer: "},
	} {
		_, problems := ParseConfig([]byte(`{"server":"s","scenarios":[` + strings.Join(c.scenarios, ",") + `]}`))
		got := strings.Join(problems, "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: problems %q, want %q", name, got, c.want)
		}
	}
}
