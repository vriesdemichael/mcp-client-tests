package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// compatFolder writes a consumer folder like the probe's in a temporary
// folder: a config with three scenarios, expected files for VS Code's chat,
// Codex and Claude Code, and the history of VS Code 1.148.0 and 1.147.0. It
// returns the folder.
func compatFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	write := func(rel string, content []byte) {
		t.Helper()
		path := filepath.Join(folder, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clienttests.json", []byte(`{
  "server": "probe",
  "scenarios": [
    { "name": "probe", "title": "probe: the view measures its host", "steps": [{ "call": { "tool": "probe" } }] },
    { "name": "app_only", "title": "a tool for the view alone", "steps": [{ "call": { "tool": "probe_report" } }] }
  ]
}`))
	expected := func(rel string, e record.Expected) {
		t.Helper()
		encoded, err := json.MarshalIndent(e, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		write(rel, append(encoded, '\n'))
	}
	check := func(id, label string, status record.Status, value string) record.ExpectedCheck {
		return record.ExpectedCheck{ID: id, Label: label, Status: status, Value: value}
	}
	vscode := func(version, width string) record.Expected {
		return record.Expected{Client: "vscode", Version: version, Surface: "chat", Mode: "a language-model provider extension", Checks: []record.ExpectedCheck{
			check("connection.initialize", "Client starts the server", record.Works, "vscode-agent-host "+version),
			check("probe.view_drew", "View draws", record.Works, "mcp-client-tests probe"),
			check("probe.expect.arguments.label", "probe gives back its arguments", record.Works, "probe-run"),
			check("host.container", "Room for an inline view", record.Works, `{"maxHeight":675,"width":`+width+`}`),
			check("host.declares.message", "Declares: send a message", record.Works, `{"text":{}}`),
			check("host.press.message", "A view's message reaches the chat", record.NotHere, ""),
			check("app_only.offered", "Model is offered the tool", record.NotHere, ""),
		}}
	}
	expected("expected/vscode-chat.json", vscode("1.149.0", "249"))
	expected("expected/codex-chat.json", record.Expected{Client: "codex", Version: "26.1201.41126", Surface: "chat", Mode: "custom Responses provider, signed out", Checks: []record.ExpectedCheck{
		check("connection.initialize", "Client starts the server", record.Works, "codex-mcp-client 0.174.0"),
		check("probe.view_drew", "View draws", record.Works, "mcp-client-tests probe"),
		check("host.container", "Room for an inline view", record.Works, `{"maxWidth":736}`),
		check("host.declares.message", "Declares: send a message", record.Works, `{"image":{},"resource":{},"resourceLink":{},"text":{}}`),
		check("host.press.message", "A view's message reaches the chat", record.Works, "sent"),
		check("host.press.link_own_scheme", "A view's link opens, the server's scheme", record.Untested, ""),
	}})
	expected("expected/claude-code-cli.json", record.Expected{Client: "claude-code", Version: "2.1.337", Surface: "cli", Mode: "ANTHROPIC_BASE_URL gateway", Checks: []record.ExpectedCheck{
		check("connection.initialize", "Client starts the server", record.Works, "claude-code 2.1.337"),
		check("probe.view_drew", "View draws", record.NotHere, ""),
	}})
	older := vscode("1.147.0", "240")
	older.Checks = slices.DeleteFunc(older.Checks, func(c record.ExpectedCheck) bool { return c.ID == "host.press.message" })
	expected("history/vscode/1.147.0/vscode-chat.json", older)
	expected("history/vscode/1.148.0/vscode-chat.json", vscode("1.148.0", "248"))
	write("history/README.md", []byte("# The history\n"))
	return folder
}

func loadTestCompat(t *testing.T, folder string) compatSite {
	t.Helper()
	site, err := loadCompat(folder, "probe", "https://github.com/o/r/", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	return site
}

// The columns are the client surfaces in the order the harness lists its
// clients; the rows are the connection checks, the first scenario's checks
// but its expectations, and the host rows, in that order.
func TestCompatColumnsAndRows(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	var columns []string
	for _, c := range site.columns {
		columns = append(columns, c.Name+" "+c.Surface+" "+c.Version)
	}
	if want := []string{"VS Code chat 1.149.0", "Codex (the ChatGPT desktop app) chat 26.1201.41126", "Claude Code's CLI cli 2.1.337"}; !slices.Equal(columns, want) {
		t.Errorf("columns %q, want %q", columns, want)
	}
	var rows []string
	for _, r := range site.rows {
		rows = append(rows, r.Group.ID+" "+r.ID+" "+r.Slug)
	}
	want := []string{
		"connection connection.initialize connection-initialize",
		"scenario probe.view_drew probe-view-drew",
		"host host.container host-container",
		"host host.declares.message host-declares-message",
		"host host.press.message host-press-message",
		"host host.press.link_own_scheme host-press-link-own-scheme",
	}
	if !slices.Equal(rows, want) {
		t.Errorf("rows\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	if site.groups[1].Title != "probe: the view measures its host" {
		t.Errorf("the first scenario's group is titled %q, want its title", site.groups[1].Title)
	}
	var history []string
	for _, h := range site.history {
		history = append(history, h.Version+" "+h.Path)
	}
	if want := []string{"1.148.0 probe/history/vscode/1.148.0/vscode-chat.json", "1.147.0 probe/history/vscode/1.147.0/vscode-chat.json"}; !slices.Equal(history, want) {
		t.Errorf("history %q, want the newest version first: %q", history, want)
	}
}

func TestCompatTable(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	table := site.table()
	for _, want := range []string{
		// Each group is a heading of its own, with a table that Vue leaves as
		// it is.
		"\n## Connection {#connection}\n\n<table class=\"compat-table\" v-pre>",
		"\n## probe: the view measures its host {#scenario}\n",
		"\n## What the host lets a view do {#host}\n",
		// Each column names its client, which links to its file, its surface,
		// version and mode.
		`<a class="compat-client" href="https://github.com/o/r/blob/abc123/probe/expected/vscode-chat.json" target="_blank" rel="noreferrer">VS Code</a> <code>chat</code><span class="compat-version">1.149.0</span><span class="compat-mode">a language-model provider extension</span>`,
		// Each row links to its page.
		`<th scope="row"><a href="./host-container">Room for an inline view</a></th>`,
		// A status is a mark and a word, which link to the check's lines.
		`<a data-status="works" class="compat-status" href="https://github.com/o/r/blob/abc123/probe/expected/vscode-chat.json#L7-L12" target="_blank" rel="noreferrer">✓ works</a>`,
		`<a data-status="not here" class="compat-status"`, ">✗ not here</a>",
		`<a data-status="untested" class="compat-status"`, ">? untested</a>",
		// A value the surfaces differ in is shown whole, also where two
		// values differ only at their end.
		`<code class="compat-value">{&#34;maxHeight&#34;:675,&#34;width&#34;:249}</code>`,
		`<code class="compat-value">{&#34;image&#34;:{},&#34;resource&#34;:{},&#34;resourceLink&#34;:{},&#34;text&#34;:{}}</code>`,
		// A check the surface did not make is a dash.
		`<td><span class="compat-none" title="no such check">–</span></td>`,
	} {
		if !strings.Contains(table, want) {
			t.Errorf("the table lacks %s:\n%s", want, table)
		}
	}
	// A value that every surface shares says nothing, so it is not shown.
	if strings.Contains(table, ">mcp-client-tests probe</code>") {
		t.Error("the table shows a value that every surface that made the check shares")
	}
	// Each table is one HTML block: a blank line would end it.
	for _, part := range strings.Split(table, "<table")[1:] {
		if inside, _, _ := strings.Cut(part, "</table>"); strings.Contains(inside, "\n\n") {
			t.Errorf("a table holds a blank line, which ends its HTML block:\n%s", inside)
		}
	}
	if strings.Contains(table, "compat-image") {
		t.Error("a cell links a picture although no column has one")
	}
}

// A column with a picture of the probe's view links it from each of its
// cells (#15).
func TestCompatCellLinksThePicture(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	site.columns[0].Image = "https://example.com/vscode-chat.png"
	cell := site.cell(site.columns[0], site.rows[0], false)
	if !strings.HasSuffix(cell, ` <a class="compat-image" href="https://example.com/vscode-chat.png" target="_blank" rel="noreferrer">picture</a>`) {
		t.Errorf("the cell does not link its picture: %s", cell)
	}
}

func TestCompatRowPage(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	at := slices.IndexFunc(site.rows, func(r compatRow) bool { return r.ID == "host.press.message" })
	page := site.rowPage(site.rows[at])
	for _, want := range []string{
		"---\ntitle: \"A view's message reaches the chat\"\neditLink: false\n---\n\n# A view's message reaches the chat\n",
		"`host.press.message` is a row of \"What the host lets a view do\" in [the table](./#host). [Records and checks](../agents/records#host-rows)",
		"[The probe's README](https://github.com/o/r/blob/abc123/probe/README.md#the-view)",
		"## At the pinned versions",
		"## At earlier versions",
		// Every value in full, here the value no other row shows.
		`<code class="compat-value">sent</code>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
	_, earlier, _ := strings.Cut(page, "## At earlier versions")
	newer := strings.Index(earlier, "probe/history/vscode/1.148.0/vscode-chat.json")
	older := strings.Index(earlier, "probe/history/vscode/1.147.0/vscode-chat.json")
	if newer < 0 || older < 0 || newer > older {
		t.Errorf("the earlier versions are not there newest first:\n%s", earlier)
	}
	// 1.147.0 made no such check.
	if !strings.Contains(earlier[older:], `<span class="compat-none" title="no such check">–</span>`) {
		t.Errorf("1.147.0, which made no such check, has no dash:\n%s", earlier)
	}
}

func TestCompatRowPageWithoutHistory(t *testing.T) {
	t.Parallel()
	folder := compatFolder(t)
	if err := os.RemoveAll(filepath.Join(folder, "history")); err != nil {
		t.Fatal(err)
	}
	site := loadTestCompat(t, folder)
	page := site.rowPage(site.rows[0])
	if !strings.Contains(page, "The history holds no earlier version of these clients ([How the results are kept](./#how-the-results-are-kept)).") {
		t.Errorf("a page without history does not say so:\n%s", page)
	}
	if strings.Contains(page, "README.md#the-view") {
		t.Errorf("a connection row's page points at how the probe's view measures it:\n%s", page)
	}
}

func TestCompatWrite(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	out := filepath.Join(t.TempDir(), "compatibility")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := site.write(out); err == nil {
		t.Error("compat wrote the pages without the staged index.md")
	}
	index := filepath.Join(out, "index.md")
	for _, content := range []string{"# View compatibility\n\nNo marker.\n", compatMarker + "\n" + compatMarker + "\n", "---\ntitle: x\n---\n" + compatMarker + "\n"} {
		if err := os.WriteFile(index, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := site.write(out); err == nil {
			t.Errorf("compat filled an index.md that is\n%s", content)
		}
	}
	if err := os.WriteFile(index, []byte("# View compatibility\n\nWhat it measures.\n\n"+compatMarker+"\n\n## How the results are kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := site.write(out); err != nil {
		t.Fatal(err)
	}
	filled, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\naside: false\n---\n\n# View compatibility\n\nWhat it measures.\n\nEach column is a client surface"; !strings.HasPrefix(string(filled), want) {
		t.Errorf("index.md starts\n%s\nwant\n%s", string(filled)[:min(len(filled), 200)], want)
	}
	if strings.Contains(string(filled), compatMarker) || !strings.HasSuffix(string(filled), "</table>\n\n## How the results are kept\n") {
		t.Errorf("the marker was not replaced by the table:\n%s", filled)
	}
	var sidebar []sidebarItem
	content, err := os.ReadFile(filepath.Join(out, "rows.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(content, &sidebar); err != nil {
		t.Fatal(err)
	}
	if len(sidebar) != len(site.rows) || sidebar[0] != (sidebarItem{Text: "Client starts the server", Link: "/compatibility/connection-initialize"}) {
		t.Errorf("rows.json holds %+v", sidebar)
	}
	for _, item := range sidebar {
		if _, err := os.Stat(filepath.Join(out, strings.TrimPrefix(item.Link, "/compatibility/")+".md")); err != nil {
			t.Errorf("%s has no page: %v", item.Link, err)
		}
	}
	// Every row the table links has its page.
	for _, link := range regexp.MustCompile(`href="\./([a-z0-9-]+)"`).FindAllStringSubmatch(string(filled), -1) {
		if _, err := os.Stat(filepath.Join(out, link[1]+".md")); err != nil {
			t.Errorf("the table links %s, which has no page", link[1])
		}
	}
}

// The pages name each column's mode, so an expected file without one is
// refused rather than shown without it.
func TestCompatRefusesAFileWithoutAMode(t *testing.T) {
	t.Parallel()
	folder := compatFolder(t)
	path := filepath.Join(folder, "expected", "codex-chat.json")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content = regexp.MustCompile(`\n  "mode": "[^"]*",`).ReplaceAll(content, nil)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadCompat(folder, "probe", "https://github.com/o/r", "main"); err == nil || !strings.Contains(err.Error(), "codex-chat.json names no mode") {
		t.Errorf("got %v, want an error naming the file without a mode", err)
	}
}

func TestCheckLines(t *testing.T) {
	t.Parallel()
	encoded, err := json.MarshalIndent(record.Expected{Client: "vscode", Version: "1.149.0", Surface: "chat", Checks: []record.ExpectedCheck{
		{ID: "host.info", Label: "Host", Status: record.Works, Value: `"id": "host.fake"`},
		{ID: "host.size", Label: "Size", Status: record.Partly, Match: "status"},
	}}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	lines := checkLines(encoded)
	if len(lines) != 2 || lines["host.info"] != [2]int{6, 11} || lines["host.size"] != [2]int{12, 17} {
		t.Errorf("lines %v, want host.info at 6-11 and host.size at 12-17 of\n%s", lines, encoded)
	}
}

// The marks are the probe's view's own, so the pages and the card agree.
func TestCompatMarksAreTheProbes(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile(filepath.Join("probe", "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	marks := regexp.MustCompile(`(?m)^const MARKS = \{.*\};$`).Find(page)
	if marks == nil {
		t.Fatal("probe/page.html has no line const MARKS = {...};")
	}
	for status, mark := range compatMarks {
		if want := `"` + mark + " " + string(status) + `"`; !strings.Contains(string(marks), want) {
			t.Errorf("the probe's view does not show %s as %s: %s", status, want, marks)
		}
	}
}

// The pages made from the probe itself: every connection and host row of
// its expected files is a row, and the sections the pages link to exist.
func TestCompatOfTheProbe(t *testing.T) {
	t.Parallel()
	site, err := loadCompat("probe", "probe", "https://github.com/vriesdemichael/mcp-client-tests", "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, column := range site.columns {
		for _, check := range column.Checks {
			wanted := strings.HasPrefix(check.ID, "connection.") || strings.HasPrefix(check.ID, "host.")
			if has := slices.ContainsFunc(site.rows, func(r compatRow) bool { return r.ID == check.ID }); wanted && !has {
				t.Errorf("%s of %s is not a row", check.ID, column.Path)
			}
		}
	}
	headings := func(file string) []string {
		t.Helper()
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var found []string
		for _, heading := range regexp.MustCompile(`(?m)^#{2,3} (.+)$`).FindAllStringSubmatch(string(content), -1) {
			found = append(found, strings.ReplaceAll(strings.ToLower(heading[1]), " ", "-"))
		}
		return found
	}
	records := headings(filepath.Join("docs", "agents", "records.md"))
	for _, anchor := range []string{"statuses", site.groups[0].Doc, site.groups[1].Doc, site.groups[2].Doc} {
		if !slices.Contains(records, anchor) {
			t.Errorf("docs/agents/records.md has no section #%s, which the pages link to", anchor)
		}
	}
	if !slices.Contains(headings(filepath.Join("probe", "README.md")), "the-view") {
		t.Error("probe/README.md has no section #the-view, which the host rows' pages link to")
	}
	intro := filepath.Join("docs", "compatibility", "README.md")
	if !slices.Contains(headings(intro), "how-the-results-are-kept") {
		t.Errorf("%s has no section #how-the-results-are-kept, which the row pages link to", intro)
	}
	content, err := os.ReadFile(intro)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(content), compatMarker+"\n"); n != 1 {
		t.Errorf("%s holds the line %s %d times, want once", intro, compatMarker, n)
	}
}
