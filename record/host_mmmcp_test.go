package record

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

// mmMCPFullHost is the report mm-mcp's client check hands view_check, as JSON
// text, from the host of mm-mcp's TestTheCheckFindsWhatAFullHostDoes
// (internal/views/check_browser_test.go at mm-mcp's origin/main 4074edb0).
// Its keys are reportText()'s in internal/views/page/check.js; the host is
// internal/views/testhost/host.js (ALL_CAPABILITIES, the name "mm-mcp's
// host" version "1", inline and fullscreen, a csp of the server's address,
// which the page scrubs to <server>); the protocol is bridge.js's
// APPS_PROTOCOL_VERSION; each status is what that test asserts, and each
// detail is internal/views/page/catalogs/en.json's text for it. The frame's
// origin and the heights are made up, and the whitespace is not the page's.
const mmMCPFullHost = `{
 "check": "mm-mcp client check",
 "mm_mcp": "v0.0.0-test",
 "server_scheme": "https",
 "host_capabilities": {"openLinks": {}, "serverTools": {}, "serverResources": {}, "updateModelContext": {"text": {}}, "message": {"text": {}},
  "sandbox": {"csp": {"connectDomains": ["<server>"]}}},
 "host_context_keys": ["theme", "locale", "timeZone", "displayMode", "availableDisplayModes", "platform", "styles"],
 "available_display_modes": ["inline", "fullscreen"],
 "container_dimensions": null,
 "platform": "desktop",
 "views": {"buttons": "works", "pictures": "works", "links": "offered", "fullscreen": "offered"},
 "checks": {
  "host": {"status": "works", "detail": "mm-mcp's host 1, MCP Apps 2026-01-26, display modes: inline, fullscreen"},
  "message": {"status": "declared"},
  "logging": {"status": "not_declared"},
  "frame": {"status": "works", "detail": "http://127.0.0.1:41234, inside http://127.0.0.1:41234"},
  "result": {"status": "works", "detail": "content, structuredContent and _meta all arrived."},
  "page_age": {"status": "works", "detail": "This page is this build's."},
  "read_page": {"status": "works", "detail": "text/html;profile=mcp-app"},
  "read_image": {"status": "works", "detail": "image/png"},
  "read_text": {"status": "works", "detail": "text/plain"},
  "read_pdf": {"status": "works", "detail": "application/pdf"},
  "read_template": {"status": "works", "detail": "image/png"},
  "tool_call": {"status": "works", "detail": "It reached the server. Seen there so far: reads 3, calls 1."},
  "data_image": {"status": "works"},
  "fetch_server": {"status": "no_answer", "detail": "Nothing came back, and no policy says it stopped it."},
  "image_server": {"status": "no_answer", "detail": "Nothing came back, and no policy says it stopped it."},
  "fetch_unlisted": {"status": "no_answer", "detail": "Nothing came back, and no policy says it stopped it."},
  "image_unlisted": {"status": "no_answer", "detail": "Nothing came back, and no policy says it stopped it."},
  "policy": {"status": "works", "detail": "What got through matches what the app says it approved."},
  "size": {"status": "works", "detail": "Height 380, then 980 when it grew, then 380. Scrollbar width afterwards: 0."},
  "model_context": {"status": "works", "detail": "The app took it. Whether the model reads it is up to the app."}
 },
 "display_changes": [],
 "earlier_display_changes": 0,
 "policy_violations": [],
 "effects": [],
 "not_measured": ["whether the model sees _meta or structuredContent", "whether what a view tells the model reaches it", "where the app keeps a result on disk"]
}`

// bbClaudeDesktop is bb's diagnose page's report, cut down, as Claude Desktop
// gave it in research/mcp-client-testing/prototypes/claude-desktop-container/
// evidence/interactive-requests.json; tools_call is in the shape
// internal/mcp/views/diagnose.js gives it.
const bbClaudeDesktop = `{
 "page": {"build": "82207375204b643d", "older_than_server": false, "server_build": "82207375204b643d"},
 "initialize": {"host_info": {"name": "Claude", "version": "1.0.0"}, "protocol_version": "2026-01-26",
  "host_capabilities": {"downloadFile": {}, "logging": {}, "message": {"text": {}}, "openLinks": {}, "serverResources": {}, "serverTools": {}, "updateModelContext": {"image": {}, "text": {}}},
  "available_display_modes": ["inline", "fullscreen"], "container_dimensions": {"maxHeight": 5000, "width": 734}},
 "tools_call": {"answered": true, "reached_server": true},
 "resources_read": {"image": {"answered": true}, "page": {"answered": true}, "pdf": {"answered": true}, "template": {"answered": true}, "text": {"answered": true}},
 "meta_size": {"view_call_largest_kib": 16384},
 "model_context": {"answered": true},
 "data_image": true,
 "network": {"unlisted_fetch": {"got_through": false, "policy_violation": "connect-src"}}
}`

func decodedReport(t *testing.T, text string) map[string]any {
	t.Helper()
	report, ok := pageReportOf(text)
	if !ok {
		t.Fatalf("the fixture does not read as a report: %s", text)
	}
	return report
}

func hostRowsByID(checks []Check) map[string]Check {
	out := map[string]Check{}
	for _, check := range checks {
		out[check.ID] = check
	}
	return out
}

// hostWant is what a row should hold; an empty value or note is not checked.
type hostWant struct {
	status      Status
	value, note string
}

func hostRowsHold(t *testing.T, checks []Check, wanted map[string]hostWant) {
	t.Helper()
	rows := hostRowsByID(checks)
	for id, w := range wanted {
		got, ok := rows[id]
		switch {
		case !ok:
			t.Errorf("no row %s in %v", id, checks)
		case got.Status != w.status || (w.value != "" && got.Value != w.value) || (w.note != "" && !strings.Contains(got.Note, w.note)):
			t.Errorf("%s is %s %q (%s), want %s %q (%s)", id, got.Status, got.Value, got.Note, w.status, w.value, w.note)
		}
	}
}

func TestMMMCPReportOfAFullHost(t *testing.T) {
	t.Parallel()
	checks := hostChecks(decodedReport(t, mmMCPFullHost))
	hostRowsHold(t, checks, map[string]hostWant{
		"host.info":                        {Works, "mm-mcp's host 1", "protocol 2026-01-26"},
		"host.declares.serverTools":        {Works, "{}", ""},
		"host.declares.updateModelContext": {Works, `{"text":{}}`, ""},
		"host.declares.downloadFile":       {NotHere, "", ""},
		"host.fullscreen":                  {Works, `["inline","fullscreen"]`, ""},
		"host.tools_call":                  {Works, "", ""},
		"host.resources_read":              {Works, "5 of 5", ""},
		"host.model_context":               {Works, "", ""},
		"host.data_image":                  {Works, "", ""},
		"host.csp_blocks":                  {NotHere, "", "no policy violation reported"},
		"host.result":                      {Works, "", ""},
		"host.page_age":                    {Works, "", ""},
		"host.csp_image":                   {NotHere, "", "no policy violation reported"},
		"host.csp_listed":                  {Untested, "", "Nothing came back"},
		"host.csp_listed_img":              {Untested, "", "Nothing came back"},
		"host.policy":                      {Works, "", ""},
		"host.size":                        {Works, "", ""},
		"host.sees.buttons":                {Works, "works", ""},
		"host.sees.pictures":               {Works, "works", ""},
		"host.sees.links":                  {Untested, "offered", "only a press tries it"},
		"host.sees.fullscreen":             {Untested, "offered", "only a press tries it"},
	})
	rows := hostRowsByID(checks)
	// The test host gives no container dimensions, and mm-mcp's check does not
	// measure _meta.
	for _, id := range []string{"host.container", "host.meta_kib"} {
		if got, ok := rows[id]; ok {
			t.Errorf("a row %s from a report without it: %+v", id, got)
		}
	}
}

// mmMCPVariant is the full host's report with checks, views and top-level
// keys changed as one of mm-mcp's browser tests has its host change them.
func mmMCPVariant(t *testing.T, top map[string]any, checks map[string]any, views map[string]any) map[string]any {
	t.Helper()
	report := decodedReport(t, mmMCPFullHost)
	for key, value := range top {
		report[key] = value
	}
	for id, row := range checks {
		report["checks"].(map[string]any)[id] = row
	}
	for feature, found := range views {
		report["views"].(map[string]any)[feature] = found
	}
	return report
}

func mmMCPRow(status, detail string) map[string]any {
	if detail == "" {
		return map[string]any{"status": status}
	}
	return map[string]any{"status": status, "detail": detail}
}

// As mm-mcp's TestTheCheckReportsWhatAPolicyStopsAndWhatTheHostSaidItApproved
// has a client's policy stop each of the four tries of the network.
func TestMMMCPReportUnderAPolicy(t *testing.T) {
	t.Parallel()
	report := mmMCPVariant(t, nil, map[string]any{
		"fetch_server":   mmMCPRow("blocked", "The frame's policy stopped it: connect-src"),
		"image_server":   mmMCPRow("blocked", "The frame's policy stopped it: img-src"),
		"fetch_unlisted": mmMCPRow("blocked", "The frame's policy stopped it: connect-src"),
		"image_unlisted": mmMCPRow("blocked", "The frame's policy stopped it: img-src"),
		"policy":         mmMCPRow("partly", "The app says it approved the server's address, and the frame still stops it."),
	}, nil)
	hostRowsHold(t, hostChecks(report), map[string]hostWant{
		"host.csp_blocks":     {Works, "connect-src", ""},
		"host.csp_image":      {Works, "img-src", ""},
		"host.csp_listed":     {NotHere, "connect-src", "policy stopped it"},
		"host.csp_listed_img": {NotHere, "img-src", "policy stopped it"},
		"host.policy":         {Partly, "", "still stops it"},
	})
}

// As mm-mcp's TestTheCheckSaysWhatAHostLeavesOutMeansForMmMcp has its host
// leave out tool calls and every read but the page's, as Claude Code in the
// Claude desktop app was measured to. Such a report reaches no server through
// a call; a reader may still find it in the model's context.
func TestMMMCPReportOfAHostThatLeavesOutCallsAndReads(t *testing.T) {
	t.Parallel()
	capabilities := map[string]any{"openLinks": map[string]any{}, "serverResources": map[string]any{}, "updateModelContext": map[string]any{"text": map[string]any{}}, "message": map[string]any{"text": map[string]any{}}}
	failed := mmMCPRow("fails", "The app refused it, and did not say why.")
	report := mmMCPVariant(t, map[string]any{"host_capabilities": capabilities, "effects": []any{"A view cannot post, edit, discard, mark read, load more or open a thread in place here."}},
		map[string]any{"read_image": failed, "read_text": failed, "read_pdf": failed, "read_template": failed, "tool_call": mmMCPRow("fails", "The app refused the call.")},
		map[string]any{"buttons": "missing", "pictures": "missing"})
	hostRowsHold(t, hostChecks(report), map[string]hostWant{
		"host.declares.serverTools":     {NotHere, "", ""},
		"host.declares.serverResources": {Works, "{}", ""},
		"host.tools_call":               {NotHere, "", "refused the call"},
		"host.resources_read":           {Partly, "1 of 5", ""},
		"host.sees.buttons":             {NotHere, "missing", ""},
		"host.sees.pictures":            {NotHere, "missing", ""},
	})
}

// A read the check could not try, as when check_views could not read the
// person and gave no picture to read, counts neither way.
func TestMMMCPReportLeavesOutAReadNotTried(t *testing.T) {
	t.Parallel()
	report := mmMCPVariant(t, nil, map[string]any{"read_template": mmMCPRow("skipped", "The result gave no address to read.")}, nil)
	hostRowsHold(t, hostChecks(report), map[string]hostWant{"host.resources_read": {Works, "4 of 4", "not tried: read_template"}})
}

func TestHostChecksReadsEachServersShape(t *testing.T) {
	t.Parallel()
	bb := decodedReport(t, bbClaudeDesktop)
	if got, want := hostChecks(bb), bbHostChecks(bb); !reflect.DeepEqual(got, want) {
		t.Errorf("bb's report was not read as bb's:\n got %v\nwant %v", got, want)
	}
	hostRowsHold(t, hostChecks(bb), map[string]hostWant{
		"host.info":                  {Works, "Claude 1.0.0", "protocol 2026-01-26"},
		"host.declares.downloadFile": {Works, "{}", ""},
		"host.container":             {Works, `{"maxHeight":5000,"width":734}`, ""},
		"host.resources_read":        {Works, "5 of 5", ""},
		"host.meta_kib":              {Works, "16384 KiB", ""},
		"host.csp_blocks":            {Works, "connect-src", ""},
	})
	for _, check := range hostChecks(bb) {
		if strings.HasPrefix(check.ID, "host.sees.") || check.ID == "host.result" {
			t.Errorf("bb's report made mm-mcp's row %s", check.ID)
		}
	}

	mm := decodedReport(t, mmMCPFullHost)
	if got, want := hostChecks(mm), mmMCPHostChecks(mm); !reflect.DeepEqual(got, want) {
		t.Errorf("mm-mcp's report was not read as mm-mcp's:\n got %v\nwant %v", got, want)
	}

	unknown := hostChecks(map[string]any{"summary": "Every check passed.", "checks": []any{}})
	if len(unknown) != 1 || unknown[0].ID != "host.report" || unknown[0].Status != Untested || !strings.Contains(unknown[0].Note, `["checks","summary"]`) {
		t.Errorf("a report of no known shape made %+v", unknown)
	}
}

// Where both servers' views measure the same thing, the row is the same row,
// so a matrix of both lines up.
func TestBothReadersShareTheRowsForTheSameFacts(t *testing.T) {
	t.Parallel()
	bb, mm := hostRowsByID(hostChecks(decodedReport(t, bbClaudeDesktop))), hostRowsByID(hostChecks(decodedReport(t, mmMCPFullHost)))
	for _, id := range []string{
		"host.info", "host.declares.serverTools", "host.declares.serverResources", "host.declares.openLinks", "host.declares.message",
		"host.declares.updateModelContext", "host.declares.downloadFile", "host.fullscreen", "host.tools_call", "host.resources_read",
		"host.model_context", "host.data_image", "host.csp_blocks",
	} {
		b, inBB := bb[id]
		m, inMM := mm[id]
		if !inBB || !inMM || b.Label != m.Label || b.Group != m.Group {
			t.Errorf("%s: bb's row %+v, mm-mcp's %+v", id, b, m)
		}
	}
	for _, rows := range []map[string]Check{bb, mm} {
		for id, check := range rows {
			if check.Label == "" || check.Group != hostGroup {
				t.Errorf("%s has label %q in group %q", id, check.Label, check.Group)
			}
		}
	}
}

func TestViewReportIsTheLastReportAViewHandedOn(t *testing.T) {
	t.Parallel()
	call := func(tool string, arguments map[string]any) exchange {
		return exchange{request: message{Method: "tools/call", Params: map[string]any{"name": tool, "arguments": arguments}}}
	}
	earlier := strings.Replace(mmMCPFullHost, `"v0.0.0-test"`, `"v0.0.0-earlier"`, 1)
	exchanged := []exchange{
		call("check_views", map[string]any{}),
		call("view_check", map[string]any{}),
		call("view_check", map[string]any{"report": earlier}),
		call("view_check", map[string]any{"report": mmMCPFullHost}),
		// What a call holds that is not a report is passed over.
		call("view_check", map[string]any{"report": "not a report"}),
		call("diagnose", map[string]any{}),
	}
	report, ok := viewReport(exchanged, ViewCall{Tool: "view_check", Argument: "report"})
	if !ok || report["mm_mcp"] != "v0.0.0-test" {
		t.Errorf("mm-mcp's report read as %v, %v", report["mm_mcp"], ok)
	}

	var bb map[string]any
	if err := json.Unmarshal([]byte(bbClaudeDesktop), &bb); err != nil {
		t.Fatal(err)
	}
	report, ok = viewReport([]exchange{call("diagnose_check", map[string]any{"report": bb}), call("diagnose_check", map[string]any{"meta_kib": 64})},
		ViewCall{Tool: "diagnose_check", Argument: "report"})
	if !ok || !reflect.DeepEqual(report, bb) {
		t.Errorf("bb's report read as %v, %v", report, ok)
	}

	if report, ok := viewReport(exchanged[:2], ViewCall{Tool: "view_check", Argument: "report"}); ok {
		t.Errorf("a view that handed on no report gave %v", report)
	}
	for _, value := range []any{"null", "[]", 42, nil} {
		if report, ok := pageReportOf(value); ok {
			t.Errorf("pageReportOf(%v) = %v", value, report)
		}
	}
}
