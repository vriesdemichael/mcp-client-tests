package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// madeUp is the summary of the made-up reports in testdata/reports: a chat app
// on the web twice, once more from a check before reports said what tells a
// surface apart, its desktop app twice, an editor, and a phone app.
func madeUp(t *testing.T) Results {
	t.Helper()
	results, err := (&checkStore{dir: "testdata/reports"}).summarize()
	if err != nil {
		t.Fatal(err)
	}
	return results
}

func clientOf(t *testing.T, results Results, label string) ClientResult {
	t.Helper()
	var labels []string
	for _, client := range results.Clients {
		if client.Label == label {
			return client
		}
		labels = append(labels, client.Label)
	}
	t.Fatalf("no client %q among %q", label, labels)
	return ClientResult{}
}

func rowOf(t *testing.T, client ClientResult, id string) RowResult {
	t.Helper()
	for _, row := range client.Rows {
		if row.ID == id {
			return row
		}
	}
	t.Fatalf("%s has no row %s", client.Label, id)
	return RowResult{}
}

func runsOf(row RowResult, outcome string) int {
	for _, o := range row.Outcomes {
		if o.ID == outcome {
			return o.Runs
		}
	}
	return 0
}

// The steps, their answers and the check's revision are read from the page,
// and every answer and row the page writes into a report has a label.
func TestEveryStepAnswerAndRowHasALabel(t *testing.T) {
	var ids []string
	for _, step := range checkSteps {
		ids = append(ids, step.ID)
		if step.Title == "" {
			t.Errorf("step %s has no title", step.ID)
		}
		if step.ID != "pictures" && len(step.Answers) < 2 {
			t.Errorf("step %s has the answers %v: the results need its options in STEPS", step.ID, step.Answers)
		}
		if _, ok := stepMeasures[step.ID]; !ok {
			t.Errorf("step %s is not in stepMeasures, which says what the check measures for it", step.ID)
		}
	}
	if got := strings.Join(ids, " "); got != "pictures fullscreen message context clipboard link" {
		t.Errorf("the steps read from guided.html are %q", got)
	}
	if checkRevision < 2 {
		t.Errorf("the check's revision is %d", checkRevision)
	}
	steps := map[string]CheckStep{}
	for _, step := range checkSteps {
		steps[step.ID] = step
	}
	for id := range stepMeasures {
		if _, ok := steps[id]; !ok {
			t.Errorf("stepMeasures names %s, which is no step", id)
		}
	}

	// Every answer the page gives a step.
	given := regexp.MustCompile(`report\.answers\.(\w+) = "(\w+)"`).FindAllStringSubmatch(guided, -1)
	for _, found := range regexp.MustCompile(`answered\("(\w+)"\)`).FindAllStringSubmatch(guided, -1) {
		given = append(given, []string{"", "context", found[1]})
	}
	if len(given) < 7 {
		t.Fatalf("found only %d answers that guided.html gives: update this test to how the page gives them now", len(given))
	}
	for _, found := range given {
		step, answer := found[1], found[2]
		if step == "context_via" {
			if askedVia[answer] == "" {
				t.Errorf("the page gives context_via the answer %s, which VIA has no label for", answer)
			}
			continue
		}
		if _, ok := steps[step].answer(answer); !ok {
			t.Errorf("the page gives step %s the answer %s, which the step's options in STEPS have no label for", step, answer)
		}
	}

	// Every row the page measures, and no label for a row it does not.
	written := map[string]bool{}
	for _, found := range regexp.MustCompile(`report\.checks\.(\w+) =`).FindAllStringSubmatch(guided, -1) {
		written[found[1]] = true
	}
	for _, found := range regexp.MustCompile(`report\.presses\.(\w+) =`).FindAllStringSubmatch(guided, -1) {
		written["press."+found[1]] = true
	}
	for _, found := range regexp.MustCompile(`displayMode\("\w+", "(\w+)"\)`).FindAllStringSubmatch(guided, -1) {
		written["press."+found[1]] = true
	}
	if len(written) < 16 {
		t.Fatalf("found only %d rows that guided.html writes: update this test to how the page writes them now", len(written))
	}
	placed := map[string]int{}
	for _, id := range comparedRows {
		placed[id]++
	}
	for step, measures := range stepMeasures {
		holds := measures.says == ""
		for _, id := range measures.rows {
			holds = holds || id == measures.says
			if !strings.HasPrefix(id, "press.") && placed[id] == 0 {
				t.Errorf("step %s's row %s is not in comparedRows", step, id)
			}
			placed[id]++
		}
		if !holds {
			t.Errorf("step %s's app answer %s is not among its rows", step, measures.says)
		}
	}
	for id := range written {
		if measuredLabels[id] == "" {
			t.Errorf("guided.html writes the row %s, which measuredLabels has no label for", id)
		}
		if placed[id] == 0 {
			t.Errorf("guided.html writes the row %s, which neither a step in stepMeasures nor comparedRows shows", id)
		}
	}
	for id := range measuredLabels {
		if !written[id] {
			t.Errorf("measuredLabels names the row %s, which guided.html does not write", id)
		}
	}

	// A row the harness's records have too carries the record's label.
	source, err := os.ReadFile("../record/host.go")
	if err != nil {
		t.Fatal(err)
	}
	block := regexp.MustCompile(`(?s)var hostLabels = map\[string\]string\{(.*?)\n\}`).FindSubmatch(source)
	if block == nil {
		t.Fatal("record/host.go has no hostLabels")
	}
	same := 0
	for _, found := range regexp.MustCompile(`"([\w.]+)":\s+"([^"]+)",`).FindAllSubmatch(block[1], -1) {
		id, label := string(found[1]), string(found[2])
		if mine, ok := measuredLabels[id]; ok {
			same++
			if mine != label {
				t.Errorf("the row %s reads %q here and %q in record/host.go", id, mine, label)
			}
		}
	}
	if same < 14 {
		t.Errorf("only %d rows were compared with record/host.go", same)
	}
}

// A page whose steps the results cannot read stops the server, so a step
// without an id, an answer without a rating, or a step offered by a rule the
// results cannot read from a report is an error.
func TestAStepTheResultsCannotRead(t *testing.T) {
	page := func(step string) string { return "\nconst STEPS = [\n  {\n" + step + "\n  },\n];" }
	for name, step := range map[string]string{
		"no title":          `    id: "x",` + "\n" + `    offered: () => true,`,
		"no offered":        `    id: "x", title: "X", icon: "x",`,
		"an unknown rule":   `    id: "x", title: "X",` + "\n" + `    offered: () => host.name === "Y",`,
		"an unrated answer": `    id: "x", title: "X",` + "\n" + `    offered: () => true,` + "\n" + `    options: [["a", "A"]],`,
	} {
		if steps, err := readSteps(page(step)); err == nil {
			t.Errorf("%s: read as %+v", name, steps)
		}
	}
	steps, err := readSteps(page(`    id: "x", title: "X",` + "\n" + `    offered: () => Boolean(host.capabilities.message),` + "\n" + `    since: 3,` + "\n" + `    options: [["a", "A", "good"], ["b", "B", "bad"]],`))
	if err != nil || len(steps) != 1 || steps[0].Since != 3 || steps[0].needsCapability != "message" || steps[0].Answers[1] != (CheckAnswer{ID: "b", Label: "B", Status: statusFails}) {
		t.Errorf("a step read as %+v, %v", steps, err)
	}
}

// What a view sees of its surroundings tells an app's surfaces apart where
// its names do not.
func TestWhichSurfaceAReportCameFrom(t *testing.T) {
	const chrome = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36"
	for name, test := range map[string]struct {
		agent, platform string
		parents         []any
		label, reduced  string
	}{
		"an Electron shell":           {agent: "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Claude/1.2.3456 Chrome/140.0.7339.133 Electron/38.2.1 Safari/537.36", platform: "web", parents: []any{"claude.ai"}, label: "Host, desktop app 1.2", reduced: "Chrome 140 on macOS, in Electron 38.2 as Claude 1.2.3456"},
		"a shell that names its app":  {agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) ExampleChat/18.35363.2 Chrome/156.0.8078.129 Safari/537.36", parents: []any{"chat.example"}, label: "Host, desktop app 18.35363", reduced: "Chrome 156 on Windows, as ExampleChat 18.35363.2"},
		"a browser with its own name": {agent: "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/142.0.0.0 Safari/537.36 Vivaldi/7.6", parents: []any{"chat.example"}, label: "Host, web", reduced: "Chrome 142 on Windows"},
		"a page in a browser":         {agent: chrome, parents: []any{"sandbox.example", "claude.ai"}, label: "Host, web", reduced: "Chrome 142 on Windows"},
		"a browser that says no more": {agent: chrome, label: "Host, surface not known", reduced: "Chrome 142 on Windows"},
		"a frame in a custom scheme":  {agent: chrome, parents: []any{"app:"}, label: "Host, surface not known", reduced: "Chrome 142 on Windows"},
		"the host's word":             {agent: chrome, platform: "desktop", label: "Host, desktop app", reduced: "Chrome 142 on Windows"},
		"an Android web view":         {agent: "Mozilla/5.0 (Linux; Android 16; Pixel 9 Build/AP4A; wv) AppleWebKit/537.36 (KHTML, like Gecko) Version/4.0 Chrome/142.0.0.0 Mobile Safari/537.36", label: "Host, mobile app", reduced: "Chrome 142 on Android, in an Android web view"},
		"an iOS web view":             {agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Mobile/15E148", label: "Host, mobile app", reduced: "WebKit on iOS, in an iOS web view"},
		"a phone's browser":           {agent: "Mozilla/5.0 (iPhone; CPU iPhone OS 19_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/19.1 Mobile/15E148 Safari/604.1", parents: []any{"chat.example"}, label: "Host, mobile web", reduced: "Safari 19 on iOS"},
		"Firefox":                     {agent: "Mozilla/5.0 (X11; Linux x86_64; rv:145.0) Gecko/20100101 Firefox/145.0", label: "Host, web", reduced: "Firefox 145 on Linux"},
		"nothing":                     {label: "Host, surface not known"},
	} {
		saved := SavedReport{Report: map[string]any{
			"initialize": map[string]any{"host_info": map[string]any{"name": "Host", "version": "1.0.0"}, "host_context": map[string]any{"platform": test.platform}},
			"client":     map[string]any{"user_agent": test.agent, "parent_sites": test.parents},
		}}
		who := identify(saved)
		if who.label() != test.label || who.Told == "" {
			t.Errorf("%s: read as %q, because %q", name, who.label(), who.Told)
		}
		if got := readBrowserAgent(test.agent).reduced(); got != test.reduced {
			t.Errorf("%s: the user agent is reduced to %q", name, got)
		}
	}
	// Without a host's name, the client's title or name from the connection.
	for want, client := range map[string]map[string]any{
		"Example Chat, surface not known": {"name": "example-chat", "title": "Example Chat"},
		"example-chat, surface not known": {"name": "example-chat"},
		noName + ", surface not known":    nil,
	} {
		if got := identify(SavedReport{Client: client, Report: map[string]any{}}).label(); got != want {
			t.Errorf("the client %v is called %q", client, got)
		}
	}
}

// The results count the made-up reports for each app and surface, in the
// check's words, out of the runs that reached each step.
func TestTheResultsForEachClient(t *testing.T) {
	results := madeUp(t)
	var labels []string
	for _, client := range results.Clients {
		labels = append(labels, client.Label)
	}
	if got := strings.Join(labels, "; "); got != "Example Chat, desktop app 1.2; Example Chat, surface not known; Example Chat, web; Example Editor, desktop app 1.106; Pocket Chat, mobile app" {
		t.Fatalf("the clients are %s", got)
	}

	web := clientOf(t, results, "Example Chat, web")
	if web.Runs != 2 || web.Finished != 1 || web.Notes != 1 || web.First.Format("2006-01-02") != "2026-12-08" || web.Last.Format("2006-01-02") != "2026-12-09" ||
		!reflect.DeepEqual(web.Revisions, []RevisionCount{{Revision: 2, Runs: 2}}) || !strings.Contains(web.SurfaceFrom, "chat.example") {
		t.Errorf("the chat app on the web is %+v", web)
	}
	// Both people reached full screen and said a side pane opened, while the
	// app answered that it went full screen: the row flags it.
	full := rowOf(t, web, "fullscreen")
	if full.Of != 2 || runsOf(full, "side_pane") != 2 || full.Outcomes[0].Label != "It opened in a side pane or tab" || full.Outcomes[0].Status != statusPartly ||
		!reflect.DeepEqual(full.Differs, []Difference{{Row: "press.fullscreen", RowLabel: "Full screen on request", RowStatus: statusWorks, Answer: "side_pane", Label: "It opened in a side pane or tab", Runs: 2, Of: 2}}) {
		t.Errorf("its full screen row is %+v", full)
	}
	if len(full.Measured) != 2 || full.Measured[0].ID != "press.fullscreen" || full.Measured[0].Of != 2 || full.Measured[1].Of != 1 {
		t.Errorf("beside full screen the check measured %+v", full.Measured)
	}
	// The second person stopped at the third step: they count there without
	// an answer, and not at the fourth.
	if message := rowOf(t, web, "message"); message.Of != 2 || runsOf(message, "in_box") != 1 || message.NoAnswer != 1 || message.differing() != 1 {
		t.Errorf("its message row is %+v", message)
	}
	if context := rowOf(t, web, "context"); context.Of != 1 || runsOf(context, "knew") != 1 || len(context.Differs) != 0 {
		t.Errorf("its context row is %+v", context)
	}
	if pictures := rowOf(t, web, "pictures"); pictures.Asked || pictures.Of != 2 || runsOf(pictures, "all") != 2 {
		t.Errorf("its pictures row is %+v", pictures)
	}
	if measured := rowOf(t, web, "tools_call"); measured.Kind != "measured" || measured.Label != "A view's tool call reaches the server" || measured.Of != 2 || runsOf(measured, statusWorks) != 2 {
		t.Errorf("its tools_call row is %+v", measured)
	}

	// The desktop app gave the same names as the web. One person said the
	// model did not know the word, though the app took the update.
	desktop := clientOf(t, results, "Example Chat, desktop app 1.2")
	context := rowOf(t, desktop, "context")
	if desktop.Runs != 2 || desktop.Version != "1.2" || runsOf(context, "knew") != 1 || runsOf(context, "not_known") != 1 ||
		!reflect.DeepEqual(context.Differs, []Difference{{Row: "model_context", RowLabel: "A view's context update is taken", RowStatus: statusWorks, Answer: "not_known", Label: "It didn't know the word", Runs: 1, Of: 2}}) {
		t.Errorf("the desktop app is %+v, its context row %+v", desktop, context)
	}
	if full := rowOf(t, desktop, "fullscreen"); runsOf(full, "filled") != 2 || len(full.Differs) != 0 {
		t.Errorf("its full screen row is %+v", full)
	}

	// The editor offers no full screen, and where the app refused the clipboard
	// and nothing pasted, the two agree.
	code := clientOf(t, results, "Example Editor, desktop app 1.106")
	if full := rowOf(t, code, "fullscreen"); full.NotOffered != 1 || full.Of != 0 || len(full.Outcomes) != 0 {
		t.Errorf("the editor's full screen row is %+v", full)
	}
	if clipboard := rowOf(t, code, "clipboard"); runsOf(clipboard, "could_not") != 1 || clipboard.Outcomes[0].Status != statusFails || len(clipboard.Differs) != 0 {
		t.Errorf("the editor's clipboard row is %+v", clipboard)
	}
	if runsOf(rowOf(t, code, "pictures"), "some") != 1 || runsOf(rowOf(t, code, "model_only_call"), statusFails) != 1 {
		t.Errorf("the editor's rows are %+v", code.Rows)
	}

	// A phone app is told by the web view it runs in, and a step no run reached
	// has no outcome.
	phone := clientOf(t, results, "Pocket Chat, mobile app")
	if !strings.Contains(phone.SurfaceFrom, "iOS web view") || phone.Finished != 0 || rowOf(t, phone, "message").Of != 0 || runsOf(rowOf(t, phone, "fullscreen"), "filled") != 1 {
		t.Errorf("the phone app is %+v", phone)
	}
}

// A report from before the check saved its revision and its surroundings is
// still read and counted, as an earlier check's, and its answer to a step
// that changed meaning since is counted apart.
func TestAReportOfAnEarlierCheck(t *testing.T) {
	results := madeUp(t)
	old := clientOf(t, results, "Example Chat, surface not known")
	if old.Runs != 1 || old.Finished != 1 || !reflect.DeepEqual(old.Revisions, []RevisionCount{{Revision: 0, Runs: 1}}) || old.Surface != "" {
		t.Errorf("the earlier report is %+v", old)
	}
	if context := rowOf(t, old, "context"); context.Earlier != 1 || context.Of != 0 || len(context.Outcomes) != 0 {
		t.Errorf("its context row is %+v", context)
	}
	if full := rowOf(t, old, "fullscreen"); runsOf(full, "other") != 1 || full.differing() != 1 {
		t.Errorf("its full screen row is %+v", full)
	}
	var since int
	for _, step := range results.Steps {
		if step.ID == "context" {
			since = step.Since
		}
	}
	if since != 2 {
		t.Errorf("the context step counts answers since revision %d", since)
	}
	// An answer the check no longer offers is shown as one, not dropped.
	step := checkSteps[1]
	row := stepResult(step, 2, []checkRun{readRun(SavedReport{Report: map[string]any{"answers": map[string]any{"fullscreen": "retired"}, "presses": map[string]any{"fullscreen": map[string]any{"status": "works"}}}})})
	if row.Of != 1 || len(row.Outcomes) != 1 || row.Outcomes[0].Status != statusUntested || !strings.Contains(row.Outcomes[0].Label, "no longer offers (retired)") || len(row.Differs) != 0 {
		t.Errorf("an answer of an earlier check reads %+v", row)
	}
}

func resultsServer(t *testing.T) string {
	t.Helper()
	web := httptest.NewServer(httpHandlerWith(listed, &checkStore{dir: "testdata/reports", keys: map[string]keyed{}}))
	t.Cleanup(web.Close)
	return web.URL
}

func get(t *testing.T, address string) string {
	t.Helper()
	response, err := http.Get(address) //nolint:noctx,gosec // a test's own server
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = response.Body.Close() }()
	body, _ := io.ReadAll(response.Body)
	return string(body)
}

// /results.json keeps the shape its first readers took: the groups by
// client, host and month, in ids. What came since is beside them, and the
// README names every field.
func TestTheResultsShape(t *testing.T) {
	body := get(t, resultsServer(t)+"/results.json")
	var got struct {
		Shape        string `json:"shape"`
		ShapeVersion int    `json:"shape_version"`
		MadeAt       string `json:"made_at"`
		Revision     int    `json:"check_revision"`
		Groups       []map[string]json.RawMessage
		Clients      []map[string]json.RawMessage
		Steps        []map[string]json.RawMessage
		Rows         []map[string]json.RawMessage
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Shape != resultsShape || got.ShapeVersion != 1 || got.MadeAt == "" || got.Revision != checkRevision || len(got.Clients) != 5 || len(got.Steps) != 6 || len(got.Rows) != 6+len(comparedRows) {
		t.Fatalf("the results are %s", body)
	}
	// One group: every report of the made-up chat app gave the same names, in two
	// months.
	if len(got.Groups) != 4 {
		t.Errorf("the results hold %d groups", len(got.Groups))
	}
	for _, field := range []string{"client", "host", "month", "runs", "finished", "notes", "first", "last", "via", "checks", "presses", "answers"} {
		if _, ok := got.Groups[0][field]; !ok {
			t.Errorf("a group lacks %s, which a reader of the first results takes", field)
		}
	}
	var group ResultGroup
	for _, g := range madeUp(t).Groups {
		if g.Month == "2026-12" && g.Client == "ExampleCo/ExampleChat 1.0.0" {
			group = g
		}
	}
	if group.Host != "Example Chat 1.0.0" || group.Runs != 4 || group.Answers["fullscreen"]["side_pane"] != 2 || group.Presses["fullscreen"][statusWorks] != 4 || group.Via["tool call"] != 4 {
		t.Errorf("December's group of the chat app is %+v", group)
	}

	// The results give away no run, no person's own browser and no note.
	for _, private := range []string{"11111111-aaaa", "Mozilla", "AppleWebKit", "537.36", "made-up note", "user_agent", "run_id"} {
		if strings.Contains(body, private) {
			t.Errorf("the results give away %q", private)
		}
	}

	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	for _, shape := range []any{Results{}, CheckStep{}, CheckAnswer{}, RowLabel{}, ClientResult{}, RevisionCount{}, SeenField{}, SeenValue{}, RowResult{}, Outcome{}, Difference{}, ResultGroup{}} {
		kind := reflect.TypeOf(shape)
		for i := range kind.NumField() {
			name, _, _ := strings.Cut(kind.Field(i).Tag.Get("json"), ",")
			if name != "" && !strings.Contains(string(readme), "`"+name+"`") {
				t.Errorf("README.md does not name %s's field %s", kind.Name(), name)
			}
		}
	}
}

// The page shows the comparison and each client in the check's words, with
// the counts' denominators and the disagreements, runs no script and loads
// nothing.
func TestTheResultsPage(t *testing.T) {
	page := get(t, resultsServer(t)+"/results")
	for _, want := range []string{
		`<a href="#example-chat-web">Example Chat, web</a><span class="n">2 runs</span>`,
		`<th scope="row">Full screen</th>`,
		`<span class="m part">~</span> It opened in a side pane or tab <span class="n">2 of 2</span>`,
		`<a href="#example-chat-web-fullscreen">The app's own answer differs in 2 runs</a>`,
		`The app and the person disagree in 2 of 2 runs. Full screen on request: works. The person answered: “It opened in a side pane or tab”.`,
		`The app and the person disagree in 1 of 2 runs. A view&#39;s context update is taken: works. The person answered: “It didn&#39;t know the word”.`,
		`<span class="m unknown">?</span> No answer <span class="n">1 of 2</span>`,
		`<span class="m bad">✗</span> not here: the app does not offer this to apps <span class="n">1 run</span>`,
		`<span class="m unknown">?</span> untested <span class="n">no run reached this step</span>`,
		`Not counted: 1 run of an earlier check`,
		`1 by an earlier check, from before a report said which revision made it.`,
		`2 runs, 1 sent as complete, from 8 December 2026 to 9 December 2026. 2 by revision 2 of the check. 1 left a note, which stays with the reports.`,
		`A view&#39;s call of a model-only tool is refused: <span class="m bad">✗</span> fails <span class="n">1 of 1</span>`,
		`<code>ExampleCo/ExampleChat 1.0.0</code>`,
		`<code>Chrome 140 on Windows, in Electron 38.2 as ExampleChat 1.2.3456</code>`,
		`<code>pocket-chat-ios/2026.12.1</code>`,
		`The surface is not known: the view ran in Chrome 141 on macOS, which a browser and a desktop app&#39;s web view both report`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
	for _, unwanted := range []string{"<script", " src=", "@import", "url(", "11111111-aaaa", "Mozilla", "made-up note", "in_box", "side_pane", "csp_listed_img", "context_via"} {
		if strings.Contains(page, unwanted) {
			t.Errorf("the page holds %q", unwanted)
		}
	}
	if links := regexp.MustCompile(`https?://[^"<\s]+`).FindAllString(page, -1); len(links) != 1 || !strings.HasSuffix(links[0], "/compatibility/") {
		t.Errorf("the page names the addresses %q", links)
	}
	// A server without reports says so, and draws no table.
	empty := httptest.NewServer(httpHandlerWith(listed, &checkStore{dir: t.TempDir(), keys: map[string]keyed{}}))
	t.Cleanup(empty.Close)
	if page := get(t, empty.URL+"/results"); !strings.Contains(page, "No runs are reported yet.") || strings.Contains(page, "<table") {
		t.Errorf("the page without reports is %s", page)
	}
}
