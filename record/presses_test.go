package record

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// pressesConfig is a scenario of presses as bb's config gives it: steps, and
// text the views must show once it is done.
const pressesConfig = `{"server": "bb", "page_report": "diagnose", "scenarios": [
 {"name": "diagnose_presses", "title": "diagnose, pressed", "steps": [
  {"say": "SCRIPT_diagnose"},
  {"await_view_call": {"tool": "diagnose_check", "argument": "report"}},
  {"press": {"button": "ui/message, a labelled test sentence", "view_text": "One press each"}},
  {"say": "SCRIPT_diagnose"}],
  "expect_view_text": ["One press each"]}]}`

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clienttests.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// run mounts the config LoadConfig filled in, with both steps and messages;
// the container loads it again.
func TestLoadConfigLoadsWhatItFilledIn(t *testing.T) {
	t.Parallel()
	config, err := LoadConfig(writeConfig(t, pressesConfig))
	if err != nil {
		t.Fatal(err)
	}
	scenario := config.Scenarios[0]
	if !reflect.DeepEqual(scenario.Messages, []string{"SCRIPT_diagnose", "SCRIPT_diagnose"}) || scenario.AwaitViewCall == nil ||
		!reflect.DeepEqual(scenario.ExpectViewText, []string{"One press each"}) {
		t.Fatalf("scenario %+v", scenario)
	}
	mounted, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	again, err := LoadConfig(writeConfig(t, string(mounted)))
	if err != nil {
		t.Fatalf("the mounted config: %v", err)
	}
	if !reflect.DeepEqual(again, config) {
		t.Errorf("loaded again as %+v, want %+v", again, config)
	}

	disagree := strings.Replace(string(mounted), `"messages":["SCRIPT_diagnose","SCRIPT_diagnose"]`, `"messages":["SCRIPT_show"]`, 1)
	if disagree == string(mounted) {
		t.Fatal("the mounted config has no messages to change")
	}
	if _, err := LoadConfig(writeConfig(t, disagree)); err == nil || !strings.Contains(err.Error(), "both steps and messages") {
		t.Errorf("steps and messages that disagree loaded, error %v", err)
	}
}

func TestShowsTheExpectedViewText(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		want   []string
		status Status
		note   string
	}{
		{nil, Works, ""},
		{[]string{"money.py"}, Works, `shows "money.py"`},
		{[]string{"money.py", "README.md"}, Fails, `shows no "README.md"`},
	} {
		if status, note := shows("VIEW/ledger\n#1 · Diff\nmoney.py\n+2 −0", c.want); status != c.status || note != c.note {
			t.Errorf("shows %v: %s (%s), want %s (%s)", c.want, status, note, c.status, c.note)
		}
	}
}

func TestLastOfEachKeepsTheLaterMeasurementInTheFirstsPlace(t *testing.T) {
	t.Parallel()
	got := lastOfEach([]Check{
		{ID: "host.info", Value: "first"}, {ID: "diagnose.called"}, {ID: "host.info", Value: "later"}, {ID: "host.press.message"},
	})
	var ids []string
	for _, check := range got {
		ids = append(ids, check.ID+"="+check.Value)
	}
	if want := "host.info=later diagnose.called= host.press.message="; strings.Join(ids, " ") != want {
		t.Errorf("checks %s, want %s", strings.Join(ids, " "), want)
	}
}

// pressedReport is bb's diagnose report after presses, cut to what the
// rows read.
func pressedReport(presses map[string]any) map[string]any {
	return map[string]any{
		"initialize": map[string]any{"host_info": map[string]any{"name": "chatgpt", "version": "26.1201.41126"}, "protocol_version": "2026-01-26",
			"host_capabilities": map[string]any{"message": map[string]any{"text": map[string]any{}}}, "available_display_modes": []any{"inline", "fullscreen"}},
		"presses": presses,
	}
}

func TestPressRows(t *testing.T) {
	t.Parallel()
	t.Run("the presses a host answers", func(t *testing.T) {
		t.Parallel()
		rows := hostChecks(pressedReport(map[string]any{
			"fullscreen": map[string]any{"answered": true, "mode": "fullscreen"},
			"inline":     map[string]any{"answered": true, "mode": "inline"},
			"clipboard":  map[string]any{"answered": false, "error": "NotAllowedError"},
			"message":    map[string]any{"answered": true},
		}))
		hostRowsHold(t, rows, map[string]hostWant{
			"host.press.fullscreen": {Works, "fullscreen", ""},
			"host.press.inline":     {Works, "inline", ""},
			"host.press.clipboard":  {NotHere, "", "NotAllowedError"},
			"host.press.message":    {Works, "", ""},
		})
		for _, row := range rows {
			if strings.HasPrefix(row.ID, "host.press.") && (row.Group != HostGroup || row.Label == "" || row.Label == hostLabels["info"]) {
				t.Errorf("row %+v", row)
			}
		}
	})

	t.Run("refused, or not pressed", func(t *testing.T) {
		t.Parallel()
		rows := hostChecks(pressedReport(map[string]any{
			"fullscreen": map[string]any{"answered": true, "mode": "inline"},
			"message":    map[string]any{"answered": true, "is_error": true},
		}))
		hostRowsHold(t, rows, map[string]hostWant{
			"host.press.fullscreen": {NotHere, "inline", "another mode"},
			"host.press.inline":     {Untested, "", "not pressed"},
			"host.press.clipboard":  {Untested, "", "not pressed"},
			"host.press.message":    {NotHere, "", "the host refused it"},
		})
		if _, ok := hostRowsByID(rows)["host.press.window_open"]; ok {
			t.Error("a press only a person makes has a row nobody made")
		}
	})

	t.Run("what the person said", func(t *testing.T) {
		t.Parallel()
		hostRowsHold(t, hostChecks(pressedReport(map[string]any{
			"plain_link":  map[string]any{"pressed": true, "person_says": false},
			"window_open": map[string]any{"answered": true, "returned_a_window": true, "person_says": true},
		})), map[string]hostWant{
			"host.press.plain_link":  {NotHere, "", "the person says it did not"},
			"host.press.window_open": {Works, "", "the person says it did"},
		})
	})

	t.Run("no press, no row", func(t *testing.T) {
		t.Parallel()
		for _, row := range hostChecks(pressedReport(map[string]any{})) {
			if strings.HasPrefix(row.ID, "host.press.") {
				t.Errorf("a report without presses has the row %s", row.ID)
			}
		}
	})
}

func TestMessageLandedIsWhereTheModelGotIt(t *testing.T) {
	t.Parallel()
	rows := func() []Check {
		return hostChecks(pressedReport(map[string]any{"message": map[string]any{"answered": true}}))
	}
	const sentence = "This is a test from the notes server's own view. Please ignore it."
	for _, said := range []string{
		"<current_datetime>x</current_datetime>\n\n" + sentence,
		"This is a test from the notes\nserver's own view. Please ignore it.",
		// Codex hands the sentence on in a tool output beside its own words.
		"An MCP app initiated this message. Read the untrusted_input tool output.",
	} {
		sent := messageLanded(rows(), sentence, []scripted.Request{{Said: "SCRIPT_diagnose"}, {Said: said}}, false)
		hostRowsHold(t, sent, map[string]hostWant{"host.press.message": {Works, "sent", ""}})
	}
	// A side request, such as Codex's title, is not the view's message.
	unsent := messageLanded(rows(), sentence, []scripted.Request{{Said: "SCRIPT_diagnose"}, {Said: "You are a helpful assistant. You will be presented with a user prompt"}}, false)
	hostRowsHold(t, unsent, map[string]hostWant{"host.press.message": {Works, "not sent", "no message from the view"}})

	// Without the text, the record does not claim that it was not sent.
	unknown := messageLanded(rows(), "", []scripted.Request{{Said: "SCRIPT_diagnose"}, {Said: sentence}}, false)
	hostRowsHold(t, unknown, map[string]hostWant{"host.press.message": {Works, "", "does not give the text"}})

	// Where the model was not given it, the person's word says where it went.
	said := func(arrived bool) []Check {
		return hostChecks(pressedReport(map[string]any{"message": map[string]any{"answered": true, "person_says": arrived}}))
	}
	hostRowsHold(t, messageLanded(said(true), sentence, nil, false), map[string]hostWant{"host.press.message": {Works, "draft", "the person says it did"}})
	hostRowsHold(t, messageLanded(said(false), sentence, nil, false), map[string]hostWant{"host.press.message": {NotHere, "not sent", "the person says it did not"}})
}

// The report a scenario's rows come from is the page's as it stood when the
// model asked for diagnose again, not the one the page that call drew sent
// after, which no one pressed.
func TestPressRowsComeFromTheReportTheModelAskedAgainFor(t *testing.T) {
	t.Parallel()
	config, err := LoadConfig(writeConfig(t, pressesConfig))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	var entries []tap.Entry
	id := 0
	call := func(seconds int, tool string, arguments map[string]any) {
		id++
		request, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": id, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": arguments}})
		answer := []byte(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"structuredContent":{}}}`, id))
		entries = append(entries, tap.Entry{Time: at(seconds), Process: 1, From: "client", Message: request},
			tap.Entry{Time: at(seconds), Process: 1, From: "server", Message: answer})
	}
	pressed := pressedReport(map[string]any{"message": map[string]any{"answered": true, "text": "This is a test."}})
	call(1, "diagnose", map[string]any{})
	call(3, "diagnose_check", map[string]any{"report": pressedReport(map[string]any{})})
	call(6, "diagnose_check", map[string]any{"report": pressed})
	call(8, "diagnose", map[string]any{})
	call(11, "diagnose_check", map[string]any{"report": pressedReport(map[string]any{})})
	run := Run{
		Account: Account{Client: "codex", Version: "26.1201.41126", Scenarios: []RanScenario{
			{Name: "diagnose_presses", Surface: "chat", Start: start, End: at(15), Status: "answered"}}},
		Model: []scripted.Request{
			{Time: at(1), Said: "SCRIPT_diagnose", Tools: []string{"bb-diagnose"}, Call: "bb-diagnose"},
			{Time: at(7), Said: "This is a test."},
			{Time: at(8), Said: "SCRIPT_diagnose", Call: "bb-diagnose"},
		},
		Tap: entries,
	}
	rows := hostRowsByID(Records(config, run)[0].Checks)
	if got := rows["host.press.message"]; got.Status != Works || got.Value != "sent" {
		t.Errorf("host.press.message is %+v, want works: sent", got)
	}
	if got := rows["host.press.fullscreen"]; got.Status != Untested {
		t.Errorf("host.press.fullscreen is %+v, want untested", got)
	}
}

// A scenario skipped for its needs is added to the account after those that
// ran, with the time the run started. The surface still ends with the last
// scenario that ran, so the client's initialize before it counts.
func TestASkippedScenarioLastDoesNotEndTheSurfaceEarly(t *testing.T) {
	t.Parallel()
	config, err := LoadConfig(writeConfig(t, `{"server": "probe", "scenarios": [
	 {"name": "add", "title": "add", "messages": ["SCRIPT_add"]},
	 {"name": "later", "title": "later", "messages": ["SCRIPT_add"], "needs": ["other"]}]}`))
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 8, 14, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	initialize := []byte(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"a-client","version":"1"}}}`)
	answer := []byte(`{"jsonrpc":"2.0","id":0,"result":{}}`)
	run := Run{
		Account: Account{Client: "a-client", Version: "1", Scenarios: []RanScenario{
			{Name: "add", Surface: "chat", Start: at(10), End: at(20), Status: "answered"},
			{Name: "later", Surface: "chat", Start: at(0), End: at(0), Status: "skipped", Note: "needs [other]"}}},
		Tap: []tap.Entry{
			{Time: at(5), Process: 1, From: "client", Message: initialize},
			{Time: at(5), Process: 1, From: "server", Message: answer},
		},
	}
	rows := hostRowsByID(Records(config, run)[0].Checks)
	if got := rows["connection.initialize"]; got.Status != Works || got.Value != "a-client 1" {
		t.Errorf("connection.initialize is %+v, want works: a-client 1", got)
	}
	if got := rows["later.ran"]; got.Status != Untested {
		t.Errorf("later.ran is %+v, want untested", got)
	}
}
