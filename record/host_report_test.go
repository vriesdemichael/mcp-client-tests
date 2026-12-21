package record

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

// documentedHostReport is the full example of the host-report shape in
// docs/agents/records.md, so the example a server copies is one the record
// reads whole.
func documentedHostReport(t *testing.T) map[string]any {
	t.Helper()
	doc := readDoc(t, "records.md")
	block := regexp.MustCompile("(?s)```json\n(\\{\n  \"shape\": \"mcp-client-tests/host-report\".*?)\n```").FindStringSubmatch(doc)
	if block == nil {
		t.Fatal("docs/agents/records.md has no example of the host-report shape")
	}
	var report map[string]any
	if err := json.Unmarshal([]byte(block[1]), &report); err != nil {
		t.Fatalf("the example of the host-report shape is not JSON: %v", err)
	}
	return report
}

func TestTheDocumentedHostReportIsReadWhole(t *testing.T) {
	t.Parallel()
	report := documentedHostReport(t)
	rows := hostChecks(report)
	byID := hostRowsByID(rows)
	if got := byID["host.report"]; got.Status != Works || got.Note != "" {
		t.Errorf("host.report is %+v, want works with nothing left unread", got)
	}
	// Every key of every part of the example is in the shape: each check and
	// press has its row, and nothing at the top is unread.
	for _, part := range []string{"checks", "presses"} {
		given, _ := report[part].(map[string]any)
		if len(given) == 0 {
			t.Fatalf("the example gives no %s", part)
		}
		for id := range given {
			if part == "presses" {
				id = "press." + id
			}
			if _, ok := byID["host."+id]; !ok {
				t.Errorf("the example's %s.%s makes no row", part, id)
			}
		}
	}
	for key := range report {
		if !slices.Contains(hostReportKeys, key) {
			t.Errorf("the example has the key %s, which the reader does not know", key)
		}
	}
	for _, row := range rows {
		if row.Group != HostGroup || row.Label == "" {
			t.Errorf("row %+v has no label or the wrong group", row)
		}
	}
	hostRowsHold(t, rows, map[string]hostWant{
		"host.info":                 {Works, "Visual Studio Code 1.149.0", "protocol 2026-01-26"},
		"host.declares.serverTools": {Works, `{"listChanged":true}`, ""},
		"host.declares.message":     {NotHere, "", ""},
		"host.fullscreen":           {Works, `["inline","fullscreen"]`, ""},
		"host.pip":                  {NotHere, `["inline","fullscreen"]`, ""},
		"host.container":            {Works, `{"maxHeight":675,"width":902}`, ""},
		"host.tools_call":           {Works, "", ""},
		"host.tools_list":           {NotHere, "", "does not know tools/list"},
		"host.meta_kib":             {Works, "4096 KiB", ""},
		"host.model_only_call":      {Works, "refused", ""},
		"host.size":                 {Partly, "", "stopped short"},
		"host.press.fullscreen":     {Works, "fullscreen", ""},
		"host.press.message":        {NotHere, "", "the host refused it"},
		"host.report":               {Works, "mcp-client-tests probe", ""},
	})
	// The rows of initialize come first, in the order bb's reader makes them,
	// and host.report last.
	if rows[0].ID != "host.info" || rows[len(rows)-1].ID != "host.report" {
		t.Errorf("rows run from %s to %s", rows[0].ID, rows[len(rows)-1].ID)
	}
}

// hostReport is a report in the host-report shape with the given parts.
func hostReport(parts map[string]any) map[string]any {
	report := map[string]any{"shape": hostReportShape, "shape_version": float64(1), "probe": map[string]any{"name": "a probe"},
		"initialize": map[string]any{"protocol_version": "2026-01-26", "host_info": map[string]any{"name": "Host", "version": "2"},
			"host_capabilities": map[string]any{"serverTools": map[string]any{}},
			"host_context":      map[string]any{"availableDisplayModes": []any{"inline", "pip"}}}}
	for key, value := range parts {
		report[key] = value
	}
	return report
}

func TestHostReportIsChosenByItsShapeAlone(t *testing.T) {
	t.Parallel()
	// A report that also has what the other two readers look for, checks
	// with host_capabilities, and initialize, is still read as its shape says.
	report := hostReport(map[string]any{"host_capabilities": map[string]any{},
		"checks": map[string]any{"size": map[string]any{"status": "partly", "value": "", "note": "a scrollbar stayed"}}})
	hostRowsHold(t, hostChecks(report), map[string]hostWant{
		"host.size":   {Partly, "", "a scrollbar stayed"},
		"host.pip":    {Works, `["inline","pip"]`, ""},
		"host.report": {Works, "a probe", "not read: host_capabilities"},
	})
}

func TestHostReportNamesWhatItDoesNotRead(t *testing.T) {
	t.Parallel()
	rows := hostChecks(hostReport(map[string]any{
		"checks": map[string]any{
			"a_new_check":   map[string]any{"status": "works"},
			"info":          map[string]any{"status": "fails"},
			"press.message": map[string]any{"status": "works"},
			"tools_call":    map[string]any{"status": "works", "value": map[string]any{"took_ms": 3}},
			"csp_listed":    map[string]any{"status": "maybe"},
		},
		"presses": map[string]any{"a_new_press": map[string]any{"status": "works"}},
		"later":   true,
	}))
	byID := hostRowsByID(rows)
	if got := byID["host.report"].Note; got != "not read: checks.a_new_check, checks.info, checks.press.message, later, presses.a_new_press" {
		t.Errorf("host.report's note is %q", got)
	}
	if _, ok := byID["host.a_new_check"]; ok {
		t.Error("a check the record has no label for made a row")
	}
	if got := byID["host.info"]; got.Status != Works {
		t.Errorf("a report's checks overruled the row the reader makes from initialize: %+v", got)
	}
	hostRowsHold(t, rows, map[string]hostWant{
		"host.tools_call": {Works, `{"took_ms":3}`, ""},
		"host.csp_listed": {Untested, "", `the status "maybe"`},
	})
	// A report that presses something has a row for each press a host
	// answers alone, untested where it was not pressed.
	hostRowsHold(t, rows, map[string]hostWant{"host.press.fullscreen": {Untested, "", "not pressed"}})
}

func TestHostReportOfANewerShapeIsOneRow(t *testing.T) {
	t.Parallel()
	for version, want := range map[any]hostWant{
		float64(2): {Untested, "shape_version 2", "a newer harness reads this one"},
		"1":        {Untested, "", "no shape_version"},
		nil:        {Untested, "", "no shape_version"},
		1.5:        {Untested, "", "no shape_version"},
	} {
		rows := hostChecks(hostReport(map[string]any{"shape_version": version, "checks": map[string]any{"size": map[string]any{"status": "works"}}}))
		if len(rows) != 1 {
			t.Errorf("shape_version %v gives %d rows, want host.report alone", version, len(rows))
			continue
		}
		hostRowsHold(t, rows, map[string]hostWant{"host.report": want})
	}
}

func TestHostReportWithoutPressesHasNoPressRows(t *testing.T) {
	t.Parallel()
	for _, row := range hostChecks(hostReport(nil)) {
		if strings.HasPrefix(row.ID, "host.press.") {
			t.Errorf("a report without presses has the row %s", row.ID)
		}
	}
}

func TestAViewsMessageIsFoundByTheTextItsReportGives(t *testing.T) {
	t.Parallel()
	const sentence = "This is a test from bb's client check, to see whether a view can send to the chat. Please ignore it."
	report := hostReport(map[string]any{"presses": map[string]any{"message": map[string]any{"status": "works", "text": sentence}}})
	rows, text := hostChecks(report), messageText(report)
	if text != sentence {
		t.Fatalf("the report's text is %q", text)
	}
	ran := RanScenario{Surface: "chat"}
	hostRowsHold(t, messageLanded(rows, text, nil, drafted([]ComposerEntry{{Surface: "chat", Text: sentence}}, ran, text)),
		map[string]hostWant{"host.press.message": {Works, "draft", "waited in the person's composer"}})
	hostRowsHold(t, messageLanded(rows, text, []scripted.Request{{Said: "SCRIPT_probe"}, {Said: sentence}}, false),
		map[string]hostWant{"host.press.message": {Works, "sent", ""}})
	hostRowsHold(t, messageLanded(rows, text, []scripted.Request{{Said: "SCRIPT_probe"}}, false),
		map[string]hostWant{"host.press.message": {Works, "not sent", "no message from the view"}})
}
