package record

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// The runs in testdata are real: bb's four scenarios against a local test
// Bitbucket in Codex (the ChatGPT desktop app 26.1201.41126) and in Claude
// Desktop 18.35363.2, Chat and Code tab. They are cut down to what the checks
// read: large results, pages and prompts are cut, and diagnose's
// structuredContent is cut the same way in the model's log and the tap's.
// Codex's model log keeps its side requests: a title request that an older
// scripted model answered with an exec call, which failed. Claude Desktop's
// tap log holds an answer logged before its request (diagnose_check, id 9).

func loadFixture(t *testing.T, client string) (Config, Run) {
	t.Helper()
	config, err := LoadConfig(filepath.Join("testdata", "clienttests.json"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := LoadRun(filepath.Join("testdata", client))
	if err != nil {
		t.Fatal(err)
	}
	return config, run
}

// wantCheck is a check as a record should hold it. bug, when set, names a bug
// in this package that makes the check come out otherwise.
type wantCheck struct {
	id     string
	status Status
	value  string
	note   string
	bug    string
}

const (
	notReadable   = "the driver cannot read this client's views"
	noViewCall    = "the view made no call of its own"
	readEarlier   = "read earlier in the run and kept"
	wholeWithBoth = "content and structuredContent, as the code-mode script returned them"
)

// assertRecord compares what names a record.
func assertRecord(t *testing.T, got, want Record, column string) {
	t.Helper()
	if got.Client != want.Client || got.Version != want.Version || got.Surface != want.Surface || got.Mode != want.Mode || !got.Date.Equal(want.Date) {
		t.Errorf("record %s %s %s %q %s, want %s %s %s %q %s", got.Client, got.Version, got.Surface, got.Mode, got.Date,
			want.Client, want.Version, want.Surface, want.Mode, want.Date)
	}
	if got.Column() != column {
		t.Errorf("column %q, want %q", got.Column(), column)
	}
}

// assertChecks compares a record's checks with the wanted ones: the same
// checks in the same order, each in its group, with its status, value and
// note.
func assertChecks(t *testing.T, config Config, checks []Check, wants []wantCheck) {
	t.Helper()
	gotIDs := make([]string, len(checks))
	got := map[string]Check{}
	for i, check := range checks {
		gotIDs[i] = check.ID
		if _, twice := got[check.ID]; twice {
			t.Errorf("check %s twice", check.ID)
		}
		got[check.ID] = check
	}
	wantIDs := make([]string, len(wants))
	for i, w := range wants {
		wantIDs[i] = w.id
	}
	if strings.Join(gotIDs, "\n") != strings.Join(wantIDs, "\n") {
		t.Errorf("checks:\n%s\nwant:\n%s", strings.Join(gotIDs, "\n"), strings.Join(wantIDs, "\n"))
	}
	for _, w := range wants {
		t.Run(w.id, func(t *testing.T) {
			t.Parallel()
			if w.bug != "" {
				t.Skip("bug: " + w.bug)
			}
			check, ok := got[w.id]
			if !ok {
				t.Fatalf("no check %s", w.id)
			}
			if check.Status != w.status || check.Value != w.value || check.Note != w.note {
				t.Errorf("%s %q (%s), want %s %q (%s)", check.Status, check.Value, check.Note, w.status, w.value, w.note)
			}
			if group := groupOf(config, w.id); check.Group != group {
				t.Errorf("group %q, want %q", check.Group, group)
			}
			if check.Label == "" {
				t.Error("no label")
			}
		})
	}
}

// groupOf is the group a check's row belongs to: the connection's, the
// host's, or its scenario's title.
func groupOf(config Config, id string) string {
	switch {
	case strings.HasPrefix(id, "connection."):
		return "Connection"
	case strings.HasPrefix(id, "host."):
		return "What the host lets a view do"
	}
	name, _, _ := strings.Cut(id, ".")
	for _, scenario := range config.Scenarios {
		if scenario.Name == name {
			return scenario.Title
		}
	}
	return ""
}

func joinExpected(parts ...[]wantCheck) []wantCheck {
	var out []wantCheck
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

// diagnoseHost is what a host told bb's diagnose page, where hosts differ.
type diagnoseHost struct {
	info, message, updateModelContext, container string
	downloadFile, fullscreen                     bool
	modes                                        string
}

// checks are the host's rows, from diagnose's page_report.
func (h diagnoseHost) checks() []wantCheck {
	download := wantCheck{id: "host.declares.downloadFile", status: NotHere}
	if h.downloadFile {
		download = wantCheck{id: "host.declares.downloadFile", status: Works, value: "{}"}
	}
	fullscreen := wantCheck{id: "host.fullscreen", status: NotHere, value: h.modes}
	if h.fullscreen {
		fullscreen.status = Works
	}
	return []wantCheck{
		{id: "host.info", status: Works, value: h.info, note: "protocol 2026-01-26"},
		{id: "host.declares.serverTools", status: Works, value: "{}"},
		{id: "host.declares.serverResources", status: Works, value: "{}"},
		{id: "host.declares.openLinks", status: Works, value: "{}"},
		{id: "host.declares.message", status: Works, value: h.message},
		{id: "host.declares.updateModelContext", status: Works, value: h.updateModelContext},
		download,
		{id: "host.declares.logging", status: Works, value: "{}"},
		fullscreen,
		{id: "host.container", status: Works, value: h.container},
		{id: "host.tools_call", status: Works},
		{id: "host.resources_read", status: Works, value: "5 of 5"},
		{id: "host.meta_kib", status: Works, value: "4096 KiB", note: "the largest size tried"},
		{id: "host.model_context", status: Works},
		{id: "host.data_image", status: Works},
		{id: "host.csp_blocks", status: Works, value: "connect-src"},
	}
}

// showScenario is what a show scenario's checks hold, where runs differ.
type showScenario struct {
	scenario, offered       string
	form, formNote, formBug string
	readNote                string
	drew                    Status
	drewValue, drewNote     string
}

func (s showScenario) checks() []wantCheck {
	id := func(name string) string { return s.scenario + "." + name }
	return []wantCheck{
		{id: id("offered"), status: Works, value: s.offered},
		{id: id("called"), status: Works, value: "1 call(s)"},
		{id: id("result_form"), status: Works, value: s.form, note: s.formNote, bug: s.formBug},
		{id: id("view_read"), status: Works, value: "ui://bb/view", note: s.readNote},
		{id: id("view_drew"), status: s.drew, value: s.drewValue, note: s.drewNote},
		{id: id("view_fits"), status: Untested, note: "the driver measured no view"},
		{id: id("view_calls"), status: Untested, note: noViewCall},
		{id: id("expect.shown"), status: Works, value: "true"},
	}
}

func TestRecordsOfCodex(t *testing.T) {
	t.Parallel()
	config, run := loadFixture(t, "codex")
	records := Records(config, run)
	if len(records) != 1 {
		t.Fatalf("%d records, want 1: Codex ran in its chat only", len(records))
	}
	assertRecord(t, records[0], Record{Client: "codex", Version: "26.1201.41126", Surface: "chat",
		Mode: "custom Responses provider, signed out, scripted model", Date: time.Date(2026, 12, 6, 14, 16, 51, 806688000, time.UTC)},
		"codex 26.1201.41126 (chat)")
	// The host rows come from the diagnose page's report, so its view's
	// image is the picture of them.
	if records[0].ReportScenario != "diagnose" {
		t.Errorf("the host rows come from %q, want diagnose", records[0].ReportScenario)
	}

	show := func(scenario, drew string) []wantCheck {
		return showScenario{scenario: scenario, offered: "exec (code mode)", form: "whole result", formNote: wholeWithBoth,
			drew: Works, drewValue: drew}.checks()
	}
	assertChecks(t, config, records[0].Checks, joinExpected(
		[]wantCheck{
			// Codex speaks the stateless protocol: it says who it is in each
			// request's _meta, and it declares views, though not to the
			// processes it starts for work of its own.
			{id: "connection.initialize", status: Works, value: "codex-mcp-client 0.174.0-alpha.17"},
			{id: "connection.protocol", status: Works, value: "2026-07-28"},
			{id: "connection.declares_views", status: Works, value: `{"mimeTypes":["text/html;profile=mcp-app","text/html+skybridge"]}`,
				note: "4 of 7 server processes were told of them"},
			{id: "connection.declares_elicitation_form", status: Works},
			{id: "connection.declares_elicitation_url", status: Works},
			{id: "connection.lists_resources", status: Works},
			{id: "connection.lists_resource_templates", status: Works},
			{id: "connection.lists_prompts", status: NotHere},
			{id: "diagnose.offered", status: Works, value: "exec (code mode)"},
			{id: "diagnose.called", status: Works, value: "2 call(s)"},
			// The title request's failed script lies between the two calls'
			// results, so the last result read is the second call's.
			{id: "diagnose.result_form", status: Works, value: "whole result", note: wholeWithBoth},
			{id: "diagnose.view_read", status: Works, value: "ui://bb/diagnose"},
			{id: "diagnose.view_drew", status: Works, value: "What this client can do with bb's views"},
			{id: "diagnose.view_fits", status: Untested, note: "the driver measured no view"},
			{id: "diagnose.view_calls", status: Works, value: "diagnose_check", note: "7 calls"},
		},
		diagnoseHost{
			info:               "chatgpt 26.1201.41126",
			message:            `{"image":{},"resource":{},"resourceLink":{},"text":{}}`,
			updateModelContext: `{"image":{},"resource":{},"resourceLink":{},"structuredContent":{},"text":{}}`,
			downloadFile:       true,
			fullscreen:         true,
			modes:              `["inline","fullscreen"]`,
			container:          `{"maxWidth":734}`,
		}.checks(),
		show("pull_request", "VIEW/ledger"),
		show("pull_requests", "Pull requests"),
		show("diff", "VIEW/ledger"),
	))
}

func TestRecordsOfClaudeDesktop(t *testing.T) {
	t.Parallel()
	config, run := loadFixture(t, "claude-desktop")
	records := Records(config, run)
	if len(records) != 2 {
		t.Fatalf("%d records, want 2: Chat and the Code tab", len(records))
	}
	const mode = "3P gateway mode, scripted Anthropic Messages"
	assertRecord(t, records[0], Record{Client: "claude-desktop", Version: "18.35363.2", Surface: "chat", Mode: mode,
		Date: time.Date(2026, 12, 6, 14, 7, 38, 972985971, time.UTC)}, "claude-desktop 18.35363.2 (chat)")
	assertRecord(t, records[1], Record{Client: "claude-desktop", Version: "18.35363.2", Surface: "code", Mode: mode,
		Date: time.Date(2026, 12, 6, 14, 8, 47, 200774651, time.UTC)}, "claude-desktop 18.35363.2 (code)")

	// Both surfaces share one server process, started once, before Chat.
	checks := func(host diagnoseHost, pullRequestRead string) []wantCheck {
		show := func(scenario, readNote string) []wantCheck {
			return showScenario{scenario: scenario, offered: "mcp__bb__show", form: "structuredContent", readNote: readNote,
				drew: Untested, drewNote: notReadable}.checks()
		}
		return joinExpected(
			[]wantCheck{
				{id: "connection.initialize", status: Works, value: "claude-desktop-3p 18.35363.2"},
				{id: "connection.protocol", status: Works, value: "2025-11-25"},
				// It draws views without declaring io.modelcontextprotocol/ui.
				{id: "connection.declares_views", status: NotHere},
				{id: "connection.declares_elicitation_form", status: NotHere},
				{id: "connection.declares_elicitation_url", status: Works},
				{id: "connection.lists_resources", status: NotHere},
				{id: "connection.lists_resource_templates", status: NotHere},
				{id: "connection.lists_prompts", status: NotHere},
				{id: "diagnose.offered", status: Works, value: "mcp__bb__diagnose"},
				{id: "diagnose.called", status: Works, value: "2 call(s)"},
				// The structuredContent as JSON, with Claude's reminder after it.
				{id: "diagnose.result_form", status: Works, value: "structuredContent"},
				{id: "diagnose.view_read", status: Works, value: "ui://bb/diagnose"},
				{id: "diagnose.view_drew", status: Untested, note: notReadable},
				{id: "diagnose.view_fits", status: Untested, note: "the driver measured no view"},
				// Seven calls a page, two pages; in Chat, the first call's answer
				// was logged before the call and still pairs with it.
				{id: "diagnose.view_calls", status: Works, value: "diagnose_check", note: "14 calls"},
			},
			host.checks(),
			show("pull_request", pullRequestRead),
			show("pull_requests", readEarlier),
			show("diff", readEarlier),
		)
	}
	t.Run("chat", func(t *testing.T) {
		t.Parallel()
		assertChecks(t, config, records[0].Checks, checks(diagnoseHost{
			info:               "Claude 1.0.0",
			message:            `{"text":{}}`,
			updateModelContext: `{"image":{},"text":{}}`,
			downloadFile:       true,
			fullscreen:         true,
			modes:              `["inline","fullscreen"]`,
			container:          `{"maxHeight":5000,"width":734}`,
		}, ""))
	})
	t.Run("code", func(t *testing.T) {
		t.Parallel()
		// The Code tab offers no full screen and no download, in a narrower
		// column; it reads the show view's page no more, as Chat read it.
		assertChecks(t, config, records[1].Checks, checks(diagnoseHost{
			info:               "Claude 1.0.0",
			message:            `{"text":{}}`,
			updateModelContext: `{"image":{},"text":{}}`,
			modes:              `["inline"]`,
			container:          `{"maxHeight":5000,"width":472}`,
		}, readEarlier))
	})
}

func TestLoadRun(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		client     string
		scenarios  int
		model, tap int
		drawn      []string
	}{
		{client: "codex", scenarios: 4, model: 18, tap: 74, drawn: []string{"diagnose-chat", "diff-chat", "pull_request-chat", "pull_requests-chat"}},
		{client: "claude-desktop", scenarios: 8, model: 37, tap: 127},
	} {
		t.Run(c.client, func(t *testing.T) {
			t.Parallel()
			_, run := loadFixture(t, c.client)
			if run.Account.Client != c.client || len(run.Account.Scenarios) != c.scenarios {
				t.Errorf("account of %s with %d scenarios, want %s with %d", run.Account.Client, len(run.Account.Scenarios), c.client, c.scenarios)
			}
			if len(run.Model) != c.model || len(run.Tap) != c.tap {
				t.Errorf("%d model requests and %d tap entries, want %d and %d", len(run.Model), len(run.Tap), c.model, c.tap)
			}
			if len(run.Drawn) != len(c.drawn) {
				t.Errorf("drawn %d views, want %v", len(run.Drawn), c.drawn)
			}
			for _, name := range c.drawn {
				if strings.TrimSpace(run.Drawn[name]) == "" {
					t.Errorf("no text drawn for %s", name)
				}
			}
		})
	}
}

func TestLoadRunOfAnIncompleteRun(t *testing.T) {
	t.Parallel()
	write := func(t *testing.T, dir, name, content string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("only the account", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, dir, "driver.json", `{"client":"vscode","version":"1.107.0","scenarios":[]}`)
		run, err := LoadRun(dir)
		if err != nil {
			t.Fatal(err)
		}
		if run.Account.Client != "vscode" || len(run.Model) != 0 || len(run.Tap) != 0 || run.Drawn == nil || len(run.Drawn) != 0 {
			t.Errorf("run %+v", run)
		}
	})

	t.Run("a torn last line", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, dir, "driver.json", `{"client":"vscode"}`)
		write(t, dir, "model.jsonl", `{"time":"2026-12-06T14:07:30Z","wire":"openai-chat","tools":["bb-show"],"call":"bb-show"}`+"\n"+`{"time":"2026-12-06T14:0`)
		run, err := LoadRun(dir)
		if err != nil {
			t.Fatal(err)
		}
		if len(run.Model) != 1 || run.Model[0].Call != "bb-show" {
			t.Errorf("model requests %+v, want the whole line only", run.Model)
		}
	})

	t.Run("no account", func(t *testing.T) {
		t.Parallel()
		if _, err := LoadRun(t.TempDir()); err == nil {
			t.Error("a run without driver.json loaded")
		}
	})

	t.Run("an account that is not JSON", func(t *testing.T) {
		t.Parallel()
		dir := t.TempDir()
		write(t, dir, "driver.json", "client: vscode")
		if _, err := LoadRun(dir); err == nil || !strings.Contains(err.Error(), "driver.json") {
			t.Errorf("error %v, want one naming driver.json", err)
		}
	})
}

func TestScenarioTool(t *testing.T) {
	t.Parallel()
	config, _ := loadFixture(t, "codex")
	tools := map[string]string{}
	for _, scenario := range config.Scenarios {
		tools[scenario.Name] = scenario.Tool()
	}
	want := map[string]string{"diagnose": "diagnose", "pull_request": "show", "pull_requests": "show", "diff": "show"}
	if len(tools) != len(want) {
		t.Errorf("scenarios %v, want %v", tools, want)
	}
	for name, tool := range want {
		if tools[name] != tool {
			t.Errorf("%s calls %q, want %q", name, tools[name], tool)
		}
	}
	if config.Server != "bb" || config.PageReport != "diagnose" {
		t.Errorf("server %q, page report %q", config.Server, config.PageReport)
	}
}

// A scenario the driver skipped, or that did not finish, says so.
func TestRecordsOfSkippedAndUnfinishedScenarios(t *testing.T) {
	t.Parallel()
	config, run := loadFixture(t, "codex")
	for i := range run.Account.Scenarios {
		switch run.Account.Scenarios[i].Name {
		case "pull_request":
			run.Account.Scenarios[i].Status, run.Account.Scenarios[i].Note = "timeout", "no answer in 60 s"
		case "diff":
			run.Account.Scenarios[i].Status, run.Account.Scenarios[i].Note = "skipped", "needs bitbucket"
		}
	}
	checks := Records(config, run)[0].Checks
	var ids []string
	got := map[string]Check{}
	for _, check := range checks {
		ids = append(ids, check.ID)
		got[check.ID] = check
	}

	answered := got["pull_request.answered"]
	if answered.Status != Fails || answered.Value != "timeout" || answered.Note != "no answer in 60 s" {
		t.Errorf("pull_request.answered is %+v", answered)
	}
	at := strings.Index(strings.Join(ids, " "), "pull_request.called pull_request.answered pull_request.result_form")
	if at < 0 {
		t.Errorf("pull_request.answered not between called and result_form: %v", ids)
	}

	ran := got["diff.ran"]
	if ran.Status != Untested || ran.Note != "needs bitbucket" || ran.Group != "show: a pull request's diff" {
		t.Errorf("diff.ran is %+v", ran)
	}
	for _, id := range ids {
		if strings.HasPrefix(id, "diff.") && id != "diff.ran" {
			t.Errorf("a skipped scenario has the check %s", id)
		}
	}
}

// A run in which the client never reached the server or the model.
func TestRecordsOfARunTheClientNeverJoined(t *testing.T) {
	t.Parallel()
	config, _ := loadFixture(t, "codex")
	start := time.Date(2026, 12, 6, 14, 0, 0, 0, time.UTC)
	run := Run{Account: Account{Client: "vscode", Version: "1.107.0", Scenarios: []RanScenario{
		{Name: "pull_request", Start: start, End: start.Add(time.Minute), Status: "answered"},
	}}}
	records := Records(config, run)
	if len(records) != 1 || records[0].Column() != "vscode 1.107.0" {
		t.Fatalf("records %+v", records)
	}
	if records[0].ReportScenario != "" {
		t.Errorf("a run without a view's report names %q as the report's scenario", records[0].ReportScenario)
	}
	assertChecks(t, config, records[0].Checks, []wantCheck{
		{id: "connection.initialize", status: Untested, note: "the client never said who it is"},
		{id: "pull_request.offered", status: NotHere},
		{id: "pull_request.called", status: Fails, note: "the model never called it"},
	})
}

func TestAnsweredRequestsAreTheResultsAfterTheModelsCalls(t *testing.T) {
	t.Parallel()
	const codeMode = "Script completed\nWall time 0.1 seconds\nOutput:\n\n{}"
	requests := []scripted.Request{
		// Claude Code loads the tool first, then calls it.
		{Said: "SCRIPT_show{}", Call: "ToolSearch", Arguments: `{"query":"select:mcp__bb__show","max_results":5}`},
		{Result: "Tool loaded.", Call: "mcp__bb__show", Arguments: "{}"},
		// A suggestion request in between carries no result.
		{Said: "[SUGGESTION MODE: Suggest what the user might naturally type next into Claude Code.]", Text: scripted.Untitled},
		{Result: `{"shown":true}`, Text: scripted.Done},
		// Another tool's call and result.
		{Said: "SCRIPT_diagnose", Call: "mcp__bb__diagnose", Arguments: "{}"},
		{Result: `{"build":{}}`, Text: scripted.Done},
		// Codex calls it in code mode.
		{Said: "SCRIPT_show{}", Call: "exec", Arguments: "const r = await tools.mcp__bb__show({});\ntext(JSON.stringify(r));", CodeMode: true},
		{Result: codeMode, Text: scripted.Done, CodeMode: true},
		// A result no call of the tool asked for.
		{Result: "Done before.", Text: scripted.Done},
	}
	var got []string
	for _, r := range answeredRequests("bb", "show", requests) {
		got = append(got, r.Result)
	}
	want := []string{`{"shown":true}`, codeMode}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("answered %q, want %q", got, want)
	}
}

func TestAnsweredRequestsLeaveOutCodexsTitleRequests(t *testing.T) {
	t.Parallel()
	config, run := loadFixture(t, "codex")
	for _, ran := range run.Account.Scenarios {
		var tool string
		var calls int
		for _, scenario := range config.Scenarios {
			if scenario.Name == ran.Name {
				tool, calls = scenario.Tool(), len(scenario.Messages)
			}
		}
		var requests []scripted.Request
		for _, r := range run.Model {
			if !r.Time.Before(ran.Start) && !r.Time.After(ran.End) {
				requests = append(requests, r)
			}
		}
		answered := answeredRequests(config.Server, tool, requests)
		if len(answered) != calls {
			t.Errorf("%s: %d results, want %d", ran.Name, len(answered), calls)
		}
		for _, r := range answered {
			if !strings.HasPrefix(r.Result, "Script completed") {
				t.Errorf("%s: the side request's result %q", ran.Name, firstLine(r.Result))
			}
		}
	}
}

// tapAnswer is the server's answer to a call, as the tap logs it.
func tapAnswer(t *testing.T, result string) *message {
	t.Helper()
	var m message
	if err := json.Unmarshal([]byte(`{"jsonrpc":"2.0","id":2,"result":`+result+`}`), &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestResultForm(t *testing.T) {
	t.Parallel()
	const text = "Showed the person pull request VIEW/ledger#1 as an interactive card.\n\nIf the person says they see no view, give them what they asked for."
	const structured = `{"kind":"pull_request","limit_reached":false,"shown":true,"target":"VIEW/ledger#1"}`
	quoted, _ := json.Marshal(text)
	textOnly := `{"content":[{"type":"text","text":` + string(quoted) + `}]}`
	both := `{"content":[{"type":"text","text":` + string(quoted) + `}],"structuredContent":` + structured + `}`
	const codeMode = "Script completed\nWall time 0.1 seconds\nOutput:\n\n"
	const reminder = "\n\n<system-reminder>\n<total_tokens>14999998 tokens left</total_tokens>\n</system-reminder>"

	for _, c := range []struct {
		name     string
		response string // empty for none
		results  []string
		form     string
		note     string
	}{
		{name: "text", response: both, results: []string{text}, form: "text"},
		{name: "text of a result without structuredContent", response: textOnly, results: []string{text}, form: "text"},
		{name: "structuredContent", response: both, results: []string{structured}, form: "structuredContent"},
		{name: "structuredContent indented, in another order", response: both,
			results: []string{"{\n  \"target\": \"VIEW/ledger#1\",\n  \"shown\": true,\n  \"limit_reached\": false,\n  \"kind\": \"pull_request\"\n}"}, form: "structuredContent"},
		{name: "structuredContent with Claude's reminder after it", response: both, results: []string{structured + reminder}, form: "structuredContent"},
		// VS Code appends the structuredContent's JSON after the text.
		{name: "text + structuredContent", response: both, results: []string{text + "\n\n" + structured}, form: "text + structuredContent"},
		{name: "whole result", response: both, results: []string{codeMode + both}, form: "whole result", note: wholeWithBoth},
		{name: "whole result without structuredContent", response: textOnly, results: []string{codeMode + textOnly},
			form: "whole result", note: "content, as the code-mode script returned it"},
		{name: "structuredContent inside other text", response: both, results: []string{"The tool answered " + structured + " and nothing else."},
			form: "structuredContent", note: "inside other text"},
		{name: "something else", response: both, results: []string{"Script failed\nWall time 0.0 seconds\nOutput:\n\nScript error:\nTypeError: tools.mcp__bb__show is not a function"},
			form: "other", note: "Script failed"},
		{name: "the last result counts", response: both, results: []string{text, structured, ""}, form: "structuredContent"},
		{name: "no result", response: both, results: []string{""}, note: "no tool result reached the model"},
		{name: "no request", response: both, note: "no tool result reached the model"},
		{name: "no answer", results: []string{text}, note: "the server did not answer"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var answer *message
			if c.response != "" {
				answer = tapAnswer(t, c.response)
			}
			var requests []scripted.Request
			for _, result := range c.results {
				requests = append(requests, scripted.Request{Result: result})
			}
			form, note := resultForm(requests, answer)
			if form != c.form || note != c.note {
				t.Errorf("%q (%s), want %q (%s)", form, note, c.form, c.note)
			}
		})
	}
}

func TestContainsJSON(t *testing.T) {
	t.Parallel()
	one := map[string]any{"a": 1}
	for _, c := range []struct {
		name string
		text string
		want any
		ok   bool
	}{
		{name: "after the text", text: "Shown.\n\n{\"b\":[true,null],\"a\":1}", want: map[string]any{"a": 1, "b": []any{true, nil}}, ok: true},
		{name: "in another order, with spaces", text: `{ "b": 2, "a": 1 }`, want: map[string]any{"a": 1, "b": 2}, ok: true},
		{name: "after a brace that is not JSON", text: `a { b } c {"a":1}`, want: one, ok: true},
		{name: "after another object", text: `{"a":2} {"a":1}`, want: one, ok: true},
		{name: "another value", text: `{"a":2}`, want: one},
		{name: "part of it", text: `{"a":1}`, want: map[string]any{"a": 1, "b": 2}},
		{name: "more than it", text: `{"a":1,"b":2}`, want: one},
		{name: "unclosed", text: `{"a":1`, want: one},
		{name: "no JSON", text: "Done.", want: one},
		{name: "nothing", text: "", want: one},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := containsJSON(c.text, c.want); got != c.ok {
				t.Errorf("containsJSON(%q, %v) = %v", c.text, c.want, got)
			}
		})
	}
}

func TestMatrix(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 6, 14, 16, 51, 0, time.UTC)
	records := []Record{
		{Client: "vscode", Version: "1.107.0", Mode: "development extension", Date: at, Checks: []Check{
			{ID: "connection.initialize", Label: "Client starts the server", Group: "Connection", Status: Works, Value: "Visual Studio Code 1.107.0"},
			{ID: "pull_request.view_drew", Label: "View draws", Group: "show: a pull request's card", Scenario: "pull_request", Status: Works,
				Value: strings.Repeat("x", 70)},
		}},
		{Client: "codex", Version: "26.1201.41126", Surface: "chat", Mode: "custom Responses provider", Date: at.Add(time.Hour), Checks: []Check{
			{ID: "connection.initialize", Label: "Client starts the server", Group: "Connection", Status: Works, Value: "codex-mcp-client 0.174.0-alpha.17"},
			{ID: "connection.declares_views", Label: "Declares MCP Apps views", Group: "Connection", Status: NotHere, Note: "a | in a note"},
		}},
	}
	// Columns in the order of their names; a value over 60 bytes cut; a |
	// escaped; a check a client has not, a dash.
	want := `| Client | Version | Surface | Mode | Run |
|---|---|---|---|---|
| codex | 26.1201.41126 | chat | custom Responses provider | 2026-12-06 15:16 UTC |
| vscode | 1.107.0 |  | development extension | 2026-12-06 14:16 UTC |

### Connection

| Check | codex 26.1201.41126 (chat) | vscode 1.107.0 |
|---|---|---|
| Client starts the server | works: codex-mcp-client 0.174.0-alpha.17 | works: Visual Studio Code 1.107.0 |
| Declares MCP Apps views | not here (a \| in a note) | - |

### show: a pull request's card

| Check | codex 26.1201.41126 (chat) | vscode 1.107.0 |
|---|---|---|
| View draws | - | works: ` + strings.Repeat("x", 57) + `... |

works: measured working. partly: some of it works. not here: measured absent. fails: the scenario broke. untested: not measured in this run. - : no such check for this client.
`
	if got := Matrix(records); got != want {
		t.Errorf("matrix:\n%s\nwant:\n%s", got, want)
	}
}

// lineSet holds the lines of text, to find a whole line in.
func lineSet(text string) map[string]bool {
	out := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		out[line] = true
	}
	return out
}

func TestMatrixOfTheFixtures(t *testing.T) {
	t.Parallel()
	config, claude := loadFixture(t, "claude-desktop")
	_, codex := loadFixture(t, "codex")
	matrix := Matrix(append(Records(config, codex), Records(config, claude)...))
	got := lineSet(matrix)
	for _, line := range []string{
		"| Check | claude-desktop 18.35363.2 (chat) | claude-desktop 18.35363.2 (code) | codex 26.1201.41126 (chat) |",
		"| Client starts the server | works: claude-desktop-3p 18.35363.2 | works: claude-desktop-3p 18.35363.2 | works: codex-mcp-client 0.174.0-alpha.17 |",
		`| Offers full screen | works: ["inline","fullscreen"] | not here: ["inline"] | works: ["inline","fullscreen"] |`,
		"| View draws | untested (" + notReadable + ") | untested (" + notReadable + ") | works: What this client can do with bb's views |",
		"| View's own calls reach the server | works: diagnose_check (14 calls) | works: diagnose_check (14 calls) | works: diagnose_check (7 calls) |",
	} {
		if !got[line] {
			t.Errorf("no line %s in\n%s", line, matrix)
		}
	}
	for _, group := range []string{"Connection", "diagnose: the page that measures the host", "What the host lets a view do", "show: a pull request's diff"} {
		if n := strings.Count(matrix, "\n### "+group+"\n"); n != 1 {
			t.Errorf("group %s %d times", group, n)
		}
	}
}

// A check only a later column has, such as a scenario that timed out there,
// belongs with its group's other rows.
func TestMatrixKeepsEachGroupTogether(t *testing.T) {
	t.Parallel()
	config, claude := loadFixture(t, "claude-desktop")
	_, codex := loadFixture(t, "codex")
	for i := range codex.Account.Scenarios {
		if codex.Account.Scenarios[i].Name == "pull_request" {
			codex.Account.Scenarios[i].Status = "timeout"
		}
	}
	matrix := Matrix(append(Records(config, claude), Records(config, codex)...))
	if n := strings.Count(matrix, "\n### show: a pull request's card\n"); n != 1 {
		t.Errorf("the group is in %d places:\n%s", n, matrix)
	}
}

func TestANoteQuotesAnErrorWholeOrCutAfterAWord(t *testing.T) {
	t.Parallel()
	whole := "disable_auto_merge asks the person to confirm it, and this client cannot show a confirmation"
	if got := quoted(whole + "\nmore"); got != whole {
		t.Errorf("got %q", got)
	}
	got := quoted(strings.Repeat("word ", 60))
	if !strings.HasSuffix(got, " word…") || len(got) > 243 {
		t.Errorf("got %q", got)
	}
	fits := strings.Repeat("abcd ", 47) + "wxyz1" // 240 bytes
	if got := quoted(fits + " more"); got != fits+"…" {
		t.Errorf("the last word that fits is gone: %q", got)
	}
	if got := quoted(fits + "2 more"); got != strings.TrimSuffix(fits, " wxyz1")+"…" {
		t.Errorf("the quote ends inside a word: %q", got)
	}
	if got := quoted(strings.Repeat("→", 100)); !utf8.ValidString(got) || !strings.HasSuffix(got, "→…") {
		t.Errorf("got %q", got)
	}
}

// A view draws text such as "feature/rounding → main" and "#1 · Diff": a
// value cut for the matrix keeps whole characters.
func TestCutsKeepWholeCharacters(t *testing.T) {
	t.Parallel()
	if got := firstLine(strings.Repeat("a", 79) + "→ main"); !utf8.ValidString(got) {
		t.Errorf("firstLine gave %q", got)
	}
	if got := cell(Check{Status: Works, Value: strings.Repeat("a", 56) + "→ main"}); !utf8.ValidString(got) {
		t.Errorf("cell gave %q", got)
	}
}

// A client may start a server process for work of its own that is told less:
// Codex starts one without views right after a view's call. Views count as
// declared when any process in the surface was told of them, whichever spoke
// last.
func TestViewsDeclaredByAnyProcessOfTheSurface(t *testing.T) {
	t.Parallel()
	told := func(process int, views bool) exchange {
		capabilities := map[string]any{}
		if views {
			capabilities["extensions"] = map[string]any{"io.modelcontextprotocol/ui": map[string]any{"mimeTypes": []any{"text/html;profile=mcp-app"}}}
		}
		return exchange{conn: fmt.Sprintf("process %d", process), request: message{Method: "tools/list", Params: map[string]any{"_meta": map[string]any{
			"io.modelcontextprotocol/clientInfo":         map[string]any{"name": "codex-mcp-client", "version": "0.174.0"},
			"io.modelcontextprotocol/clientCapabilities": capabilities,
			"io.modelcontextprotocol/protocolVersion":    "2026-07-28",
		}}}}
	}
	byID := func(checks []Check) map[string]Check {
		out := map[string]Check{}
		for _, check := range checks {
			out[check.ID] = check
		}
		return out
	}
	views := byID(connectionChecks([]exchange{told(1, true), told(2, true), told(3, false)}, nil))["connection.declares_views"]
	if views.Status != Works || views.Value != `{"mimeTypes":["text/html;profile=mcp-app"]}` || views.Note != "2 of 3 server processes were told of them" {
		t.Errorf("one process told less, last: %+v", views)
	}
	views = byID(connectionChecks([]exchange{told(1, false), told(2, false)}, nil))["connection.declares_views"]
	if views.Status != NotHere {
		t.Errorf("no process told of views: %+v", views)
	}
	// A server without session ids: Codex connected eight times in one run
	// of the probe, and its last initialize declared no views (the rounds of
	// 2026-12-19).
	initializes := func(views bool) exchange {
		capabilities := map[string]any{}
		if views {
			capabilities["extensions"] = map[string]any{"io.modelcontextprotocol/ui": map[string]any{"mimeTypes": []any{"text/html;profile=mcp-app"}}}
		}
		return exchange{conn: "http", request: message{Method: "initialize", Params: map[string]any{
			"clientInfo": map[string]any{"name": "codex-mcp-client", "version": "0.176.0"}, "capabilities": capabilities, "protocolVersion": "2025-11-25"}}}
	}
	views = byID(connectionChecks([]exchange{initializes(false), initializes(true), initializes(true), initializes(false)}, nil))["connection.declares_views"]
	if views.Status != Works || views.Note != "2 of 4 connections were told of them" {
		t.Errorf("a server without sessions, the last initialize told less: %+v", views)
	}
	initialize := byID(connectionChecks([]exchange{{conn: "process 1", request: message{Method: "initialize", Params: map[string]any{}}}}, nil))["connection.initialize"]
	if initialize.Status != Untested {
		t.Errorf("an initialize that names no client: %+v", initialize)
	}
}

// A surface's connection is the processes it used: one an earlier surface
// alone used does not declare views for it, and one that serves both, set
// up before the first, does.
func TestSurfaceExchangesAreTheProcessesTheSurfaceUsed(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
	at := func(seconds int, process int) exchange {
		return exchange{at: start.Add(time.Duration(seconds) * time.Second), conn: fmt.Sprintf("process %d", process)}
	}
	processes := func(exchanges []exchange) []string {
		var out []string
		for _, e := range exchanges {
			if !slices.Contains(out, e.conn) {
				out = append(out, e.conn)
			}
		}
		return out
	}
	// Two surfaces, the first ending at 60 s: process 1 served the first
	// alone, process 2 both (started before either), process 3 the second.
	all := []exchange{at(5, 2), at(10, 1), at(50, 1), at(55, 2), at(70, 3), at(80, 2)}
	if got := processes(surfaceExchanges(all, time.Time{}, start.Add(60*time.Second))); !slices.Equal(got, []string{"process 2", "process 1"}) {
		t.Errorf("the first surface used %v", got)
	}
	second := surfaceExchanges(all, start.Add(60*time.Second), start.Add(90*time.Second))
	if got := processes(second); !slices.Equal(got, []string{"process 2", "process 3"}) {
		t.Errorf("the second surface used %v, want 2 and 3", got)
	}
	if second[0].at != start.Add(5*time.Second) {
		t.Errorf("the shared process's set-up before the first surface was left out: %v", second[0].at)
	}
}

// An HTTP server counts request ids anew in each MCP session, as a stdio
// server does in each process, so an answer is paired within its session.
// A request the server answered outside any session is paired within the
// HTTP request that carried both.
func TestExchangesPairAnHTTPServersAnswersPerSession(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 7, 11, 0, 0, 0, time.UTC)
	entry := func(seconds int, session string, request int, from, message string) tap.Entry {
		return tap.Entry{Time: start.Add(time.Duration(seconds) * time.Second), Session: session, Request: request, From: from, Message: json.RawMessage(message)}
	}
	all := exchanges([]tap.Entry{
		entry(1, "", 1, "client", `{"jsonrpc":"2.0","id":1,"method":"server/discover"}`),
		entry(1, "", 2, "client", `{"jsonrpc":"2.0","id":1,"method":"server/discover"}`),
		entry(2, "", 2, "server", `{"jsonrpc":"2.0","id":1,"result":{"second":true}}`),
		entry(2, "", 1, "server", `{"jsonrpc":"2.0","id":1,"result":{"first":true}}`),
		entry(3, "a", 3, "client", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"show"}}`),
		entry(3, "b", 4, "client", `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list"}}`),
		entry(4, "b", 4, "server", `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"from":"b"}}}`),
		entry(5, "a", 3, "server", `{"jsonrpc":"2.0","id":2,"result":{"structuredContent":{"from":"a"}}}`),
	})
	if len(all) != 4 {
		t.Fatalf("%d exchanges, want 4", len(all))
	}
	answered := func(e exchange) string {
		if e.response == nil {
			return "none"
		}
		encoded, _ := json.Marshal(e.response.Result)
		return string(encoded)
	}
	want := []struct{ conn, answer string }{
		{"http", `{"first":true}`},
		{"http", `{"second":true}`},
		{"session a", `{"structuredContent":{"from":"a"}}`},
		{"session b", `{"structuredContent":{"from":"b"}}`},
	}
	for i, w := range want {
		if all[i].conn != w.conn || answered(all[i]) != w.answer {
			t.Errorf("exchange %d (%s) is in %q and answered %s, want %q and %s", i, all[i].request.Method, all[i].conn, answered(all[i]), w.conn, w.answer)
		}
	}
	if note := connections([]string{"session a"}); note != "MCP sessions" {
		t.Errorf("sessions are called %q", note)
	}
}

// A client asks server/discover which versions the server speaks, and falls
// back to initialize when the server lacks the one it asked with. The
// question is not the version it then speaks, even when it comes last, as
// it does in one connection with a server that gives no session ids.
func TestServerDiscoverIsNotTheVersionTheClientSpeaks(t *testing.T) {
	t.Parallel()
	discover := exchange{conn: "http", request: message{Method: "server/discover", Params: map[string]any{"_meta": map[string]any{
		"io.modelcontextprotocol/clientInfo":      map[string]any{"name": "claude-code", "version": "2.1.337"},
		"io.modelcontextprotocol/protocolVersion": "2026-07-28",
	}}}}
	initialize := exchange{conn: "http", request: message{Method: "initialize", Params: map[string]any{
		"clientInfo": map[string]any{"name": "claude-code", "version": "2.1.337"}, "protocolVersion": "2025-11-25",
	}}}
	for _, check := range connectionChecks([]exchange{discover, initialize, discover}, nil) {
		if check.ID == "connection.protocol" && check.Value != "2025-11-25" {
			t.Errorf("the protocol is %q, want the one initialize spoke, 2025-11-25", check.Value)
		}
	}
	if checks := connectionChecks([]exchange{discover}, nil); checks[0].Status != Untested {
		t.Errorf("a client that only asked server/discover: %+v", checks)
	}
}

func TestModelUseSaysHowTheToolWasOffered(t *testing.T) {
	t.Parallel()
	for name, testCase := range map[string]struct {
		requests []scripted.Request
		offered  string
		called   bool
	}{
		"by name": {
			[]scripted.Request{{Said: "SCRIPT_show{}", Tools: []string{"bb-show"}, Call: "bb-show"}}, "bb-show", true,
		},
		// VS Code holds the tool back until the model searches for it.
		"after a search": {
			[]scripted.Request{
				{Said: "SCRIPT_show{}", Tools: []string{"view", scripted.SearchTool}, Call: scripted.SearchTool},
				{Result: "Loaded 1 matching tool(s)", Tools: []string{"view", scripted.SearchTool, "bb-show"}, Call: "bb-show"},
			}, "bb-show (after tool_search_tool)", true,
		},
		"never, where the search tool is offered and the tool is not": {
			[]scripted.Request{{Said: "SCRIPT_show{}", Tools: []string{"view", scripted.SearchTool}, Text: scripted.NotOffered + "show."}}, "", false,
		},
		"through code": {
			[]scripted.Request{{Said: "SCRIPT_show{}", Tools: []string{"exec"}, CodeMode: true, Call: "exec", Arguments: "await tools.mcp__bb__show({});"}}, "exec (code mode)", true,
		},
	} {
		if offered, called := modelUse("bb", "show", testCase.requests); offered != testCase.offered || called != testCase.called {
			t.Errorf("%s: modelUse = %q, %v; want %q, %v", name, offered, called, testCase.offered, testCase.called)
		}
	}
}

// A press that could not be made is a failure in a client that draws views,
// also when the client read no view's page in the run, as when the model's
// call never reached the server. It is not here only in a client whose
// driver says that it draws no views.
func TestAPressThatFailedIsAFailureWhereTheClientDrawsViews(t *testing.T) {
	t.Parallel()
	config := Config{Server: "example", Scenarios: []Scenario{{
		Name: "greet_press", Title: "greet, then pressed", Steps: []Step{
			{Say: `SCRIPT greet {"name":"Ada"}`},
			{Press: &Press{Button: "Greet again"}},
		},
	}}}
	start := time.Date(2026, 12, 11, 14, 0, 0, 0, time.UTC)
	ran := RanScenario{Name: "greet_press", Surface: "chat", Start: start, End: start.Add(time.Minute), Status: "failed", Note: `no button "Greet again"`}
	// The client's own words for the call that went wrong are in what the
	// model was given back, as Codex gives a call of a tool it does not have.
	model := []scripted.Request{
		{Time: start.Add(time.Second), Said: `SCRIPT greet {"name":"Ada"}`, Call: "exec"},
		{Time: start.Add(2 * time.Second), Result: "Script failed\nWall time 0.0 seconds\nOutput:\n\nScript error:\nTypeError: tools.mcp__example__greet is not a function"},
	}
	of := func(account Account) Check {
		account.Scenarios = []RanScenario{ran}
		for _, check := range Records(config, Run{Account: account, Model: model})[0].Checks {
			if check.ID == "greet_press.answered" {
				return check
			}
		}
		t.Fatalf("%s has no greet_press.answered", account.Client)
		return Check{}
	}
	got := of(Account{Client: "codex", Version: "26.1204"})
	if got.Status != Fails || got.Value != "failed" || got.Note != `no button "Greet again"; the client read no view's page, so there was no view to press; the model was given back: Script failed Wall time 0.0 seconds Output: Script error: TypeError: tools.mcp__example__greet is not a function` {
		t.Errorf("in a client that draws views: %+v", got)
	}
	got = of(Account{Client: "claude-code", Version: "2.1", NoViews: true})
	if got.Status != NotHere || got.Value != "" || got.Note != `the client never read a view's page; no button "Greet again"` {
		t.Errorf("in a client that draws no views: %+v", got)
	}
}
