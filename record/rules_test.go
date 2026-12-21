package record

import (
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

func TestLookupIndexesLists(t *testing.T) {
	t.Parallel()
	value := map[string]any{"posts": []any{map[string]any{"id": "a"}, map[string]any{"id": "b"}}, "shown": true}
	for path, want := range map[string]any{"posts.1.id": "b", "shown": true, "posts.2.id": nil, "posts.x": nil, "shown.0": nil} {
		if got := lookup(value, path); got != want {
			t.Errorf("lookup(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestDraftedNeedsTheViewsMessageInTheScenariosTime(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	ran := RanScenario{Surface: "chat", Start: start, End: start.Add(time.Minute)}
	const sentence = "This is a test from the notes server's own view."
	message := ComposerEntry{Time: start.Add(30 * time.Second), Surface: "chat", Text: sentence + "\n"}
	for _, text := range []string{sentence, ""} {
		if !drafted([]ComposerEntry{message}, ran, text) {
			t.Errorf("with the report's text %q, the view's message waiting in the composer was not a draft", text)
		}
	}
	other := message
	other.Text = "something the person typed"
	later := message
	later.Time = start.Add(2 * time.Minute)
	code := message
	code.Surface = "code"
	for name, entry := range map[string]ComposerEntry{"other text": other, "after the scenario": later, "another surface": code} {
		if drafted([]ComposerEntry{entry}, ran, sentence) {
			t.Errorf("%s counted as the view's draft", name)
		}
	}
}

func TestMessageLandedSaysDraftWhenItWaitedInTheComposer(t *testing.T) {
	t.Parallel()
	rows := []Check{{ID: "host.press.message", Status: Works}}
	got := messageLanded(rows, "", nil, true)
	if got[0].Value != "draft" || got[0].Status != Works {
		t.Errorf("message row %+v", got[0])
	}
}

func TestClientToolChecksTakeEitherName(t *testing.T) {
	t.Parallel()
	tool := "mcp__ccd_session__read_widget_context|mcp__cowork__read_widget_context"
	requests := []scripted.Request{
		{Said: "SCRIPT_" + tool, Tools: []string{"ToolSearch", "mcp__cowork__read_widget_context"}, Call: "mcp__cowork__read_widget_context"},
		{Result: "What bb's diagnose page measured in this client:\n{...}"},
	}
	var checks []Check
	add := func(name, label string, status Status, value, note string) {
		checks = append(checks, Check{ID: name, Status: status, Value: value, Note: note})
	}
	clientToolChecks("bb", tool, requests, add)
	if len(checks) != 2 || checks[0].Value != "mcp__cowork__read_widget_context" || checks[1].Value != "What bb's diagnose page measured in this client:" {
		t.Errorf("checks %+v", checks)
	}
	checks = nil
	clientToolChecks("bb", tool, []scripted.Request{{Said: "SCRIPT_" + tool, Tools: []string{"Bash"}}}, add)
	if len(checks) != 1 || checks[0].Status != NotHere {
		t.Errorf("a client without the tool: %+v", checks)
	}
}

// Codex offers every tool through code mode's exec, so a script there calls
// a client's tool that Codex does not have, and only fails (measured
// 2026-12-07).
func TestClientToolChecksDoNotTakeCodeModeForTheTool(t *testing.T) {
	t.Parallel()
	tool := "mcp__ccd_session__read_widget_context|mcp__cowork__read_widget_context"
	requests := []scripted.Request{
		{Said: "SCRIPT_" + tool, Tools: []string{"exec"}, CodeMode: true, Call: "exec",
			Arguments: "const r = await tools.mcp__ccd_session__read_widget_context({});"},
		{Tools: []string{"exec"}, CodeMode: true, Result: "Script failed\nTypeError: tools.mcp__ccd_session__read_widget_context is not a function"},
	}
	var checks []Check
	clientToolChecks("example", tool, requests, func(name, _ string, status Status, value, note string) {
		checks = append(checks, Check{ID: name, Status: status, Value: value, Note: note})
	})
	if len(checks) != 1 || checks[0].ID != "client_tool.offered" || checks[0].Status != NotHere {
		t.Errorf("code mode counted as an offer of the client's tool: %+v", checks)
	}
}

// Codex opens full screen in a side panel, a second copy of the page whose
// report holds only the presses made in it, and which report comes last
// varies (measured 2026-12-06).
func TestViewReportMergesThePressesOfEveryCopyOfThePage(t *testing.T) {
	t.Parallel()
	report := func(presses map[string]any) exchange {
		return exchange{request: message{Method: "tools/call", Params: map[string]any{
			"name": "diagnose_check", "arguments": map[string]any{"report": map[string]any{"initialize": map[string]any{}, "presses": presses}},
		}}}
	}
	exchanged := []exchange{
		report(map[string]any{"fullscreen": "first"}),
		report(map[string]any{"fullscreen": "first", "clipboard": "ok"}),
		report(map[string]any{"inline": "side panel"}),
	}
	got, ok := viewReport(exchanged, ViewCall{Tool: "diagnose_check", Argument: "report"})
	if !ok {
		t.Fatal("no report")
	}
	presses, _ := got["presses"].(map[string]any)
	if len(presses) != 3 || presses["fullscreen"] != "first" || presses["inline"] != "side panel" || presses["clipboard"] != "ok" {
		t.Errorf("presses %v", presses)
	}
}

func TestErrorTextIsTheFirstLine(t *testing.T) {
	t.Parallel()
	response := &message{Result: map[string]any{"isError": true, "content": []any{map[string]any{"type": "text", "text": "this client renders no views\nmore"}}}}
	if got := errorText(response); got != "this client renders no views" {
		t.Errorf("errorText = %q", got)
	}
}

// The scripted model names a tool in code mode as a key in quotes, so that
// a name with a hyphen is one name; records of earlier runs name it as a
// property that is called.
func TestCalledInCodeReadsBothForms(t *testing.T) {
	t.Parallel()
	for script, want := range map[string]bool{
		`const r = await tools["mcp__notes__show"]({});`:                                        true,
		`const r = await (tools["mcp__notes__get-time"] ?? tools["mcp__notes__get_time"])({});`: false,
		`const r = await tools.mcp__notes__show({});`:                                           true,
		`const r = await tools["mcp__ccd__read"]({"tool_name":"mcp__notes__show"});`:            false,
		`const r = await tools["mcp__notes__list"]({});`:                                        false,
	} {
		if got := calledInCode("notes", "show", script); got != want {
			t.Errorf("calledInCode(show, %s) = %v, want %v", script, got, want)
		}
	}
	if !calledInCode("notes", "get-time", `const r = await (tools["mcp__notes__get-time"] ?? tools["mcp__notes__get_time"])({});`) {
		t.Error("a tool with a hyphen in its name is not seen as called")
	}
}

func TestAViewFitsWhenItsContentIsInSight(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		fit      ViewFit
		measured bool
		want     Status
	}{
		"in sight":                              {ViewFit{Frame: 736, Shown: 736, Reach: 700}, true, Works},
		"a wider frame whose content is not":    {ViewFit{Frame: 800, Shown: 736, Reach: 736}, true, Works},
		"cut off by the client":                 {ViewFit{Frame: 800, Shown: 736, Reach: 790}, true, Fails},
		"wider than its own frame":              {ViewFit{Frame: 736, Shown: 736, Reach: 3000}, true, Fails},
		"a driver that could not measure it":    {ViewFit{Why: "it kept moving"}, true, Untested},
		"a scenario whose view no driver found": {ViewFit{}, false, Untested},
	} {
		if got, note := c.fit.judge(c.measured); got != c.want || note == "" {
			t.Errorf("%s: %s (%s), want %s", name, got, note, c.want)
		}
	}
}
