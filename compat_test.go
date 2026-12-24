package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// compatPNG is a PNG of width by height pixels.
func compatPNG(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewNRGBA(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// compatFolder writes a consumer folder like the probe's in a temporary
// folder: the probe's page, a config with two scenarios, expected files for
// VS Code's chat, Codex and Claude Code, the history of VS Code 1.148.0 and
// 1.147.0, and the pictures of VS Code's chat at 1.149.0 (its card, the
// window when probe ended, and the message press with its note), of its
// card at 1.148.0, and of Codex's card. It returns the folder.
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
	page, err := os.ReadFile(filepath.Join("probe", "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	write("page.html", page)
	write("clienttests.json", []byte(`{
  "server": "probe",
  "scenarios": [
    { "name": "probe", "title": "probe: the view measures its host", "window_picture": "inline", "steps": [{ "call": { "tool": "probe" } }] },
    { "name": "app_only", "title": "a tool for the view alone", "steps": [{ "call": { "tool": "probe_report" } }] },
    { "name": "probe_showcase", "title": "the showcase", "view_picture": "showcase", "steps": [{ "call": { "tool": "probe_showcase" } }] }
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
			check("host.tools_list", "A view's tools/list is answered", record.NotHere, ""),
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
	write("images/vscode-chat/card.png", compatPNG(t, 273, 400))
	write("images/vscode-chat/inline.png", compatPNG(t, 720, 450))
	write("images/vscode-chat/message.png", compatPNG(t, 720, 450))
	write("images/vscode-chat/message.json", []byte(`{"step": 9, "button": "Send a message", "picture": "message", "said": "written; the host refused it"}`))
	write("images/codex-chat/card.png", compatPNG(t, 292, 300))
	write("history/vscode/1.148.0/vscode-chat/card.png", compatPNG(t, 270, 390))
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

func rowOf(t *testing.T, site compatSite, id string) compatRow {
	t.Helper()
	at := slices.IndexFunc(site.rows, func(r compatRow) bool { return r.ID == id })
	if at < 0 {
		t.Fatalf("no row %s", id)
	}
	return site.rows[at]
}

// The columns are the client surfaces in the order the harness lists its
// clients; the rows are the connection checks, the first scenario's checks
// but its expectations, and the host rows, in that order.
func TestCompatColumnsAndRows(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	var columns []string
	for _, c := range site.columns {
		columns = append(columns, c.Name+" "+c.Surface+" "+c.Version+" "+c.pictures[record.KeptCard].Site)
	}
	if want := []string{"VS Code chat 1.149.0 vscode-chat/card.png", "Codex (the ChatGPT desktop app) chat 26.1201.41126 codex-chat/card.png", "Claude Code's CLI cli 2.1.337 "}; !slices.Equal(columns, want) {
		t.Errorf("columns %q, want %q", columns, want)
	}
	if got := site.columns[0].pictures[record.KeptCard]; got.Width != 273 || got.Height != 400 {
		t.Errorf("VS Code's card is %+v, want its size, 273 by 400", got)
	}
	if got := site.columns[0].pictures["message"].Press; got.Button != "Send a message" || got.Said != "written; the host refused it" {
		t.Errorf("VS Code's message picture has the note %+v, want the driver's", got)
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
		"host host.tools_list host-tools-list",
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
		history = append(history, h.Version+" "+h.Path+" "+h.pictures[record.KeptCard].Site)
	}
	if want := []string{"1.148.0 probe/history/vscode/1.148.0/vscode-chat.json vscode/1.148.0/vscode-chat/card.png", "1.147.0 probe/history/vscode/1.147.0/vscode-chat.json "}; !slices.Equal(history, want) {
		t.Errorf("history %q, want the newest version first, each with its image if it has one: %q", history, want)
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
		// The filter and the links to the groups stand above them.
		`<input type="checkbox" id="compat-differing">`,
		"[Connection](#connection) ·",
		"\n## probe: the view measures its host {#scenario}\n",
		"\n## What the host lets a view do {#host}\n",
		// The head names each client once, with its version, over its surfaces,
		// and each surface links to its line in the table of the surfaces.
		`<span class="compat-version">1.149.0</span></th>`,
		`<th scope="col"><a href="#surface-vscode-chat">chat</a></th>`,
		// That line names the client, which links to its file, its surface,
		// version and mode.
		`<tr id="surface-vscode-chat"><th scope="row"><a class="compat-client" href="https://github.com/o/r/blob/abc123/probe/expected/vscode-chat.json" target="_blank" rel="noreferrer">VS Code</a> <code>chat</code></th><td>1.149.0</td><td>a language-model provider extension</td></tr>`,
		// Each row links to its page.
		`<th scope="row"><a href="./host-container/">Room for an inline view</a></th>`,
		// A status is a mark and a word, and the whole cell links to its
		// proof, with the value that the surfaces differ in, whole: a value that
		// is JSON written out, with the file's own text as its title.
		`<td class="compat-cell"><a href="./host-container/vscode-chat"><span class="compat-mark" data-status="works">✓ works</span> <code class="compat-value" title="{&#34;maxHeight&#34;:675,&#34;width&#34;:249}">maxHeight: 675; width: 249</code></a></td>`,
		`<code class="compat-value" title="{&#34;image&#34;:{},&#34;resource&#34;:{},&#34;resourceLink&#34;:{},&#34;text&#34;:{}}">image, resource, resourceLink, text</code>`,
		`<td class="compat-cell"><a href="./host-press-message/vscode-chat"><span class="compat-mark" data-status="not here">✗ not here</span></a></td>`,
		`<span class="compat-mark" data-status="untested">? untested</span>`,
		// A check the surface did not make is a dash, which links nowhere.
		`<td><span class="compat-none" title="no such check">–</span></td>`,
		"Select a status to see its proof",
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
}

func TestCompatRowPage(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	page := site.rowPage(rowOf(t, site, "host.press.message"))
	for _, want := range []string{
		"---\ntitle: \"A view's message reaches the chat\"\neditLink: false\n---\n\n# A view's message reaches the chat\n",
		"`host.press.message` is a row of \"What the host lets a view do\" in [the table](../#host). [Records and checks](../../agents/records#host-rows)",
		"[The probe's README](https://github.com/o/r/blob/abc123/probe/README.md#the-view)",
		"## At the pinned versions",
		"## At earlier versions",
		// Every value in full, here the value no other row shows, and each
		// status a link to its proof.
		`<td class="compat-cell"><a href="./codex-chat"><span class="compat-mark" data-status="works">✓ works</span> <code class="compat-value">sent</code></a></td>`,
		// An earlier version links to its place on the proof page.
		`<a href="./vscode-chat#version-1-148-0">`,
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
	if !strings.Contains(page, "The history holds no earlier version of these clients ([How the results are kept](../#how-the-results-are-kept)).") {
		t.Errorf("a page without history does not say so:\n%s", page)
	}
	if strings.Contains(page, "README.md#the-view") {
		t.Errorf("a connection row's page points at how the probe's view measures it:\n%s", page)
	}
}

// A proof page of a row that a picture proves: the verdict, the client and
// its mode, the picture with what it is, the check as the file holds it with
// its lines on GitHub, and the card, smaller, under a heading of its own; and
// the same at each earlier version, which may keep fewer pictures.
func TestCompatProofPageOfARowWithAPicture(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	row := rowOf(t, site, "host.container")
	page := site.proofPage(row, &site.columns[0], site.earlier(), []compatVersion{site.columns[1]})
	for _, want := range []string{
		"---\ntitle: \"Room for an inline view in VS Code chat\"\neditLink: false\nsearch: false\nprev: false\nnext: false\n---\n\n# Room for an inline view in VS Code `chat`\n",
		"[Room for an inline view in every client surface](./) · [The table](../#host) · In the other client surfaces: [Codex (the ChatGPT desktop app) `chat`](./codex-chat)\n",
		"## At the pinned version {#pinned}\n\n" + `<p class="compat-verdict" v-pre><span class="compat-mark" data-status="works">✓ works</span> <code class="compat-value" title="{&#34;maxHeight&#34;:675,&#34;width&#34;:249}">maxHeight: 675; width: 249</code></p>`,
		"VS Code `chat` 1.149.0, in the mode \"a language-model provider extension\".",
		`<figure class="compat-card compat-proof compat-window"><img src="../images/vscode-chat/inline.png" width="720" height="450" alt="VS Code chat 1.149.0&#39;s window when the scenario probe ended" loading="lazy"><figcaption>VS Code chat 1.149.0&#39;s window when the scenario probe ended.</figcaption></figure>`,
		"The check as [`probe/expected/vscode-chat.json` holds it, lines 25 to 30](https://github.com/o/r/blob/abc123/probe/expected/vscode-chat.json#L25-L30):\n\n```json\n{\n  \"id\": \"host.container\",\n  \"label\": \"Room for an inline view\",\n  \"status\": \"works\",\n  \"value\": \"{\\\"maxHeight\\\":675,\\\"width\\\":249}\"\n}\n```\n",
		"\n### The probe's report of itself {#card}\n\n" + `<figure class="compat-card compat-card-small"><img src="../images/vscode-chat/card.png" width="273" height="400" alt="The probe&#39;s card as VS Code chat 1.149.0 drew it" loading="lazy"><figcaption>On the card: the line under the title.</figcaption></figure>`,
		"### 1.148.0 {#version-1-148-0}",
		"The repository keeps no picture inline of this client surface at this version.",
		"#### The probe's report of itself {#card-version-1-148-0}",
		`<img src="../images/vscode/1.148.0/vscode-chat/card.png" width="270" height="390"`,
		"### 1.147.0 {#version-1-147-0}",
		"The repository keeps no picture of the probe's card in this client surface at this version.",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
	// The picture comes before the source, and the card after it.
	if picture, source, card := strings.Index(page, "inline.png"), strings.Index(page, "The check as"), strings.Index(page, "{#card}"); !(picture < source && source < card) {
		t.Errorf("the page does not show the picture, the source and the card in that order:\n%s", page)
	}
	// A press's picture says which press, and what the driver noted.
	press := site.proofPage(rowOf(t, site, "host.press.message"), &site.columns[0], nil, nil)
	if want := `<figcaption>VS Code chat 1.149.0&#39;s window after a press of &#34;Send a message&#34; in the probe&#39;s view. The driver noted: the host refused it.</figcaption>`; !strings.Contains(press, want) {
		t.Errorf("the press's picture lacks its caption %s:\n%s", want, press)
	}
	if want := `<figure class="compat-card compat-proof compat-window"><img src="../images/vscode-chat/message.png"`; !strings.Contains(press, want) {
		t.Errorf("the press's picture is not marked as a window's %s:\n%s", want, press)
	}
	// A phone fits a window's picture to the page; the card and a view keep
	// their own size.
	for name, want := range map[string]bool{"inline": true, "message": true, "showcase": false, record.KeptCard: false} {
		if got := site.ofWindow(name, site.columns[0].pictures[name]); got != want {
			t.Errorf("ofWindow(%s) = %v, want %v", name, got, want)
		}
	}
}

// A row on the card that no picture proves has the card, full size, above
// the check, as its proof.
func TestCompatProofPageOfARowTheCardProves(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	page := site.proofPage(rowOf(t, site, "host.tools_list"), &site.columns[0], nil, nil)
	want := `<figure class="compat-card"><img src="../images/vscode-chat/card.png" width="273" height="400" alt="The probe&#39;s card as VS Code chat 1.149.0 drew it" loading="lazy"><figcaption>On the card: &#34;Lists the tools&#34; under &#34;What a view can do&#34;.</figcaption></figure>`
	if !strings.Contains(page, want) || strings.Index(page, want) > strings.Index(page, "The check as") {
		t.Errorf("the page does not show the card above the check:\n%s", page)
	}
	if strings.Contains(page, "report of itself") {
		t.Errorf("the card is shown twice:\n%s", page)
	}
}

// A row that the card does not show has the check alone as its proof, and a
// version that did not make the check says so.
func TestCompatProofPageOfARowOffTheCard(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	page := site.proofPage(rowOf(t, site, "connection.initialize"), &site.columns[2], nil, nil)
	for _, want := range []string{
		"# Client starts the server in Claude Code's CLI `cli`",
		"[Records and checks](../../agents/records#connection-checks) says what decides its status and its value.",
		"The probe's card does not show this row, so its proof is the check alone.",
		"The history holds no earlier version of Claude Code's CLI `cli` ([How the results are kept](../#how-the-results-are-kept)).",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s:\n%s", want, page)
		}
	}
	if strings.Contains(page, "<figure") {
		t.Errorf("a connection row's proof shows the card:\n%s", page)
	}
	press := site.proofPage(rowOf(t, site, "host.press.message"), &site.columns[0], site.earlier(), nil)
	if !strings.Contains(press, "VS Code `chat` 1.147.0 holds no such check ([its expected file](https://github.com/o/r/blob/abc123/probe/history/vscode/1.147.0/vscode-chat.json)).") {
		t.Errorf("1.147.0, which made no such check, does not say so:\n%s", press)
	}
	if !strings.Contains(press, `On the card: &#34;Pressed: message&#34; under &#34;Presses&#34;.`) {
		t.Errorf("the press row's proof does not say where the card shows it:\n%s", press)
	}
}

// The pages that compat writes, and every link between them, which resolves
// to a page or an image that it wrote.
func TestCompatWrite(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	out := filepath.Join(t.TempDir(), "compatibility")
	if err := os.MkdirAll(out, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := site.write(out); err == nil {
		t.Error("compat wrote the pages without the staged index.md")
	}
	index := filepath.Join(out, "index.md")
	for _, content := range []string{"# View compatibility\n\nNo marker.\n", compatMarker + "\n" + compatMarker + "\n", "---\ntitle: x\n---\n" + compatMarker + "\n"} {
		if err := os.WriteFile(index, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := site.write(out); err == nil {
			t.Errorf("compat filled an index.md that is\n%s", content)
		}
	}
	if err := os.WriteFile(index, []byte("# View compatibility\n\nWhat it measures.\n\n"+compatMarker+"\n\n## How the results are kept\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pages, err := site.write(out)
	if err != nil {
		t.Fatal(err)
	}
	filled, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if want := "---\naside: false\n---\n\n# View compatibility\n\nWhat it measures.\n\n<ul class=\"compat-legend\" v-pre>"; !strings.HasPrefix(string(filled), want) {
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
	if len(sidebar) != len(site.rows) || sidebar[0] != (sidebarItem{Text: "Client starts the server", Link: "/compatibility/connection-initialize/"}) {
		t.Errorf("rows.json holds %+v", sidebar)
	}

	// Each page's links, resolved as a browser resolves them from the page's
	// address: index.md is its folder, another page its name without .md.
	var written []string
	checked := 0
	links := regexp.MustCompile(`(?:href|src)="(\.[^"#]*)|\]\((\.[^)#]*)`)
	err = filepath.WalkDir(out, func(file string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() || filepath.Ext(file) != ".md" {
			return err
		}
		written = append(written, file)
		rel, _ := filepath.Rel(out, file)
		address := "/compatibility/" + strings.TrimSuffix(strings.TrimSuffix(filepath.ToSlash(rel), ".md"), "index")
		content, err := os.ReadFile(file)
		if err != nil {
			return err
		}
		for _, link := range links.FindAllStringSubmatch(string(content), -1) {
			target := link[1] + link[2]
			base, _ := url.Parse(address)
			resolved := base.ResolveReference(&url.URL{Path: target}).Path
			inside, ok := strings.CutPrefix(resolved, "/compatibility/")
			if !ok {
				continue // the docs for agents, which the site build checks
			}
			want := filepath.Join(out, filepath.FromSlash(inside))
			switch {
			case strings.HasSuffix(inside, "/") || inside == "":
				want = filepath.Join(want, "index.md")
			case path.Ext(inside) != ".png":
				want += ".md"
			}
			checked++
			if _, err := os.Stat(want); err != nil {
				t.Errorf("%s links %s, which leads to %s, which compat did not write", rel, target, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// The table, the row pages and the proof pages link each other many
	// times over; a handful would mean the links were not found.
	if checked < 100 {
		t.Errorf("checked %d links, want the pages' links between them", checked)
	}
	if pages != len(written) {
		t.Errorf("compat says it wrote %d pages, and wrote %d", pages, len(written))
	}
	// A proof page for each row in each client surface that holds it, at
	// the pinned version or an earlier one; none for a dash.
	for _, file := range []string{"host-container/index.md", "host-container/vscode-chat.md", "host-container/codex-chat.md", "probe-view-drew/claude-code-cli.md", "images/vscode-chat/card.png", "images/vscode-chat/message.png", "images/vscode/1.148.0/vscode-chat/card.png"} {
		if _, err := os.Stat(filepath.Join(out, filepath.FromSlash(file))); err != nil {
			t.Errorf("compat did not write %s: %v", file, err)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "host-container", "claude-code-cli.md")); !os.IsNotExist(err) {
		t.Errorf("a proof page of a check that Claude Code's CLI did not make: %v", err)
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

func TestCheckLinesAndSource(t *testing.T) {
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
	v := compatVersion{content: encoded, lines: lines}
	if got, _ := v.source("host.size"); got != "{\n  \"id\": \"host.size\",\n  \"label\": \"Size\",\n  \"status\": \"partly\",\n  \"match\": \"status\"\n}" {
		t.Errorf("the source of host.size is\n%s", got)
	}
	if got, _ := v.source("host.info"); !strings.HasPrefix(got, "{\n") || !strings.HasSuffix(got, "\n}") {
		t.Errorf("the source of host.info, which a comma follows, is\n%s", got)
	}
	if _, ok := v.source("host.none"); ok {
		t.Error("a check the file does not hold has a source")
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

// Where the card shows a row is read from the probe's page, and every host
// row of the probe's expected files is on the card or known not to be.
func TestCardPlaces(t *testing.T) {
	t.Parallel()
	page, err := os.ReadFile(filepath.Join("probe", "page.html"))
	if err != nil {
		t.Fatal(err)
	}
	places, err := cardPlaces(page)
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{
		"host.size":             `On the card: "Frame follows the height" under "What a view can do".`,
		"host.policy":           `On the card: "Policy matches approval" under "Policy".`,
		"host.press.message":    `On the card: "Pressed: message" under "Presses".`,
		"host.declares.message": `On the card: the chip "message" under "What the host declares".`,
		"host.pip":              `On the card: the chip "pip" under "What the host declares".`,
		"host.info":             "On the card: the line under the title.",
		"host.container":        "On the card: the line under the title.",
	} {
		if got := places[id].caption(); got != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	site, err := loadCompat("probe", "probe", "https://github.com/vriesdemichael/mcp-client-tests", "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range site.rows {
		_, placed := places[row.ID]
		_, known := notOnCard[row.ID]
		switch {
		case row.Group.ID != "host" && placed:
			t.Errorf("%s, a row of %q, is on the card", row.ID, row.Group.Title)
		case row.Group.ID == "host" && placed == known:
			t.Errorf("%s is on the card %v and listed in notOnCard %v: want one of the two", row.ID, placed, known)
		}
	}
	for id := range notOnCard {
		if !slices.ContainsFunc(site.rows, func(r compatRow) bool { return r.ID == id }) {
			t.Errorf("notOnCard lists %s, which is no row of the table", id)
		}
	}
	if _, err := cardPlaces([]byte("<html></html>")); err == nil {
		t.Error("a page without the card's tables was read")
	}
}

// The pages made from the probe itself: every connection and host row of
// its expected files is a row, each surface whose view reported has its
// image, and the sections the pages link to exist.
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
		_, reported := column.checks["host.report"]
		_, card := column.pictures[record.KeptCard]
		if reported != card {
			t.Errorf("%s has host rows %v and a card %v: want both or neither", column.Path, reported, card)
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

// Every row of the probe's table says which picture proves it, or none, and
// every picture it names is one that the probe's folder keeps (a press's
// picture, a scenario's view_picture or window_picture, or the card) and
// holds for at least one client surface.
func TestProofPicturesNameEveryRow(t *testing.T) {
	t.Parallel()
	site, err := loadCompat("probe", "probe", "https://github.com/vriesdemichael/mcp-client-tests", "main")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range site.rows {
		if _, ok := proofPictures[row.ID]; !ok {
			t.Errorf("proofPictures does not say which picture proves %s, or that none does", row.ID)
		}
	}
	for id := range proofPictures {
		if !slices.ContainsFunc(site.rows, func(r compatRow) bool { return r.ID == id }) {
			t.Errorf("proofPictures names %s, which is no row of the table", id)
		}
	}
	config, err := record.LoadConfig(filepath.Join("probe", "clienttests.json"))
	if err != nil {
		t.Fatal(err)
	}
	kept := map[string]bool{record.KeptCard: true}
	for _, scenario := range config.Scenarios {
		for _, name := range []string{scenario.ViewPicture, scenario.WindowPicture} {
			kept[name] = name != ""
		}
		for _, step := range scenario.Steps {
			if step.Press != nil && step.Press.Picture != "" {
				kept[step.Press.Picture] = true
			}
		}
	}
	for id, name := range proofPictures {
		if name == "" {
			continue
		}
		if !kept[name] {
			t.Errorf("%s is proved by %q, which probe/clienttests.json does not ask a folder to keep", id, name)
		}
		if !slices.ContainsFunc(site.columns, func(c compatVersion) bool { _, ok := c.pictures[name]; return ok }) {
			t.Errorf("%s is proved by %q, which probe/images holds for no client surface", id, name)
		}
	}
}

// compatPageLink is a link to a compatibility page that only the site's build
// makes: a row's page, or its proof in one client surface. A page of the
// repository links to one by its address on the site (site/stage.mjs).
var compatPageLink = regexp.MustCompile(`https://vriesdemichael\.github\.io/mcp-client-tests/compatibility/([^/)#\s]+)/?([^/)#\s]*)`)

// A page that states what a row measured links to the row, and the row's
// page is made from the probe's expected files. So a link to a row that
// those files no longer hold, or to its proof in a client surface that no
// longer holds it, leads nowhere, and the page states what nothing measures.
func TestDocsLinkToCompatibilityRowsThatExist(t *testing.T) {
	t.Parallel()
	site, err := loadCompat("probe", "probe", "https://github.com/vriesdemichael/mcp-client-tests", "main")
	if err != nil {
		t.Fatal(err)
	}
	pages := []string{"README.md"}
	err = filepath.WalkDir("docs", func(file string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && strings.HasSuffix(file, ".md") {
			pages = append(pages, file)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	links := map[string]int{}
	for _, page := range pages {
		content, err := os.ReadFile(page) //nolint:gosec // a page of the repository
		if err != nil {
			t.Fatal(err)
		}
		for _, link := range compatPageLink.FindAllStringSubmatch(string(content), -1) {
			links[filepath.ToSlash(page)]++
			at := slices.IndexFunc(site.rows, func(r compatRow) bool { return r.Slug == link[1] })
			if at < 0 {
				t.Errorf("%s links to %s, and the probe's expected files hold no row with the page %s: link to a row they hold, or take out what the page says of it", page, link[0], link[1])
				continue
			}
			if link[2] == "" {
				continue
			}
			row := site.rows[at]
			holds := slices.ContainsFunc(site.columns, func(c compatVersion) bool {
				_, ok := c.checks[row.ID]
				return ok && c.key() == link[2]
			})
			if !holds {
				t.Errorf("%s links to %s, and no expected file of the client surface %s holds %s", page, link[0], link[2], row.ID)
			}
		}
	}
	// The page for authors rests on rows alone, so it is the page this test
	// is for: without its links the test would pass and check nothing.
	if links["docs/building-views.md"] == 0 {
		t.Errorf("docs/building-views.md links to no row of the compatibility pages, in %d pages read: each of its sections names the rows it comes from", len(pages))
	}
}

// A value that a cell has no room for is never cut, because two values can
// differ in their last characters alone: the cell says that the proof has it.
func TestALongValueIsNotCutInTheTable(t *testing.T) {
	t.Parallel()
	row := compatRow{ID: "host.tools_list"}
	version := func(value string) compatVersion {
		return compatVersion{checks: map[string]record.ExpectedCheck{row.ID: {ID: row.ID, Status: record.Works, Value: value}}}
	}
	fits, long := strings.Repeat("é", tableValueLimit), strings.Repeat("é", tableValueLimit+1)
	if got := tableCell(version(fits), row, true, false, "./p"); !strings.Contains(got, ">"+fits+"</code>") {
		t.Errorf("a value that fits is not shown whole: %s", got)
	}
	got := tableCell(version(long), row, true, false, "./p")
	if want := `<td class="compat-cell"><a href="./p"><span class="compat-mark" data-status="works">✓ works</span> <span class="compat-more" title="` + long + `">see the value</span></a></td>`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	if got := tableCell(version(long), row, false, false, "./p"); strings.Contains(got, "see the value") {
		t.Errorf("a row that shows no values points at one: %s", got)
	}
}

// The filter hides the rows in which the client surfaces that made the
// check agree, and keeps one whose statuses or whose shown values differ.
func TestCompatRowsThatAreAlike(t *testing.T) {
	t.Parallel()
	site := loadTestCompat(t, compatFolder(t))
	for id, want := range map[string]bool{
		"host.press.link_own_scheme": true,  // one surface made it
		"host.tools_list":            true,  // not here wherever it was made
		"host.container":             false, // the values differ
		"probe.view_drew":            false, // the statuses differ
	} {
		if got := site.alike(rowOf(t, site, id)); got != want {
			t.Errorf("%s alike: %v, want %v", id, got, want)
		}
	}
	if table := site.table(); strings.Count(table, `<tr class="compat-alike">`) != 2 {
		t.Errorf("the table marks other rows than the two that are alike:\n%s", table)
	}
}
