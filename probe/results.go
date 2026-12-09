package main

// The client check's results: what the saved reports add up to, at
// /results.json and as a page at /results. They are counted twice: for each
// app and surface the reports tell apart (clients), with every step and row
// in the check's own words, and, as the first results were, by the client's
// name, the host's name and the month (groups). The summary holds counts,
// dates and what the apps said of themselves: no checkRun id, no person's whole
// user agent, no note and no answer of one person, which stay in the reports
// folder.

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// resultsShape names the summary's shape, for a reader that takes it in.
const resultsShape = "mcp-client-tests/client-check-results"

//go:embed results.html
var resultsPage string

var resultsTemplate = template.Must(template.New("results").Funcs(template.FuncMap{
	"mark":   func(status string) string { return statusMarks[status] },
	"kind":   func(status string) string { return statusKinds[status] },
	"plural": plural,
	"span":   span,
}).Parse(resultsPage))

// Results is the summary of every saved report.
type Results struct {
	Shape        string    `json:"shape"`
	ShapeVersion int       `json:"shape_version"`
	MadeAt       time.Time `json:"made_at"`
	// CheckRevision is the revision of the check this server serves.
	CheckRevision int `json:"check_revision"`
	// Steps are the check's steps with their answers, in the check's words,
	// and Rows every row of the comparison in its order: the steps, then
	// what the check measures by itself.
	Steps []CheckStep `json:"steps"`
	Rows  []RowLabel  `json:"rows"`
	// Clients are the results for each app and surface the reports tell
	// apart.
	Clients []ClientResult `json:"clients"`
	// Groups are the same runs by the client's name, the host's name and
	// the month, in ids alone.
	Groups []ResultGroup `json:"groups"`
}

// RowLabel names a row of the comparison.
type RowLabel struct {
	ID string `json:"id"`
	// Kind is "step" for a step of the check and "measured" for a row the
	// check measures by itself.
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

// ClientResult is what the runs in one app and surface add up to.
type ClientResult struct {
	// ID names the client within these results, and its section of the page.
	ID string `json:"id"`
	// Label is the client as a heading: Name, Surface and Version together.
	Label   string `json:"label"`
	Name    string `json:"name"`
	Surface string `json:"surface"`
	Version string `json:"version"`
	// SurfaceFrom says which field of the reports the surface was read from.
	SurfaceFrom string    `json:"surface_from"`
	Runs        int       `json:"runs"`
	Finished    int       `json:"finished"`
	Notes       int       `json:"notes"`
	First       time.Time `json:"first"`
	Last        time.Time `json:"last"`
	// Revisions count the runs by the revision of the check that made them;
	// revision 0 is a check from before reports carried one.
	Revisions []RevisionCount `json:"check_revisions"`
	// Seen are the strings the reports carry that tell the client apart,
	// each with the runs that carried it.
	Seen []SeenField `json:"seen"`
	Rows []RowResult `json:"rows"`
}

// RevisionCount is the runs one revision of the check made.
type RevisionCount struct {
	Revision int `json:"revision"`
	Runs     int `json:"runs"`
}

// SeenField is one field that tells a client apart, with its values.
type SeenField struct {
	// Field is where the value comes from, in the protocol's own names.
	Field  string      `json:"field"`
	Label  string      `json:"label"`
	Values []SeenValue `json:"values"`
}

// SeenValue is a value of a field and the runs that carried it.
type SeenValue struct {
	Value string `json:"value"`
	Runs  int    `json:"runs"`
}

// RowResult is one row of a client: a step, or a row the check measures.
type RowResult struct {
	RowLabel
	// Asked says the row holds what people answered; false where the check
	// made the outcome itself.
	Asked bool `json:"asked"`
	// Of is how many runs the outcomes are out of: for a step the runs that
	// reached it in an app that offers it, for a measured row the runs that
	// measured it.
	Of       int       `json:"of"`
	Outcomes []Outcome `json:"outcomes"`
	// NoAnswer counts the runs that reached the step and left no answer.
	NoAnswer int `json:"no_answer,omitempty"`
	// NotOffered counts the runs in which the app did not offer the step to
	// apps.
	NotOffered int `json:"not_offered,omitempty"`
	// Earlier counts the runs of a check before the step's since, whose
	// answers are not counted.
	Earlier int `json:"earlier_check,omitempty"`
	// Measured are the rows the check measured for this step.
	Measured []RowResult `json:"measured,omitempty"`
	// Differs are the runs in which the app's own answer and the person
	// disagree.
	Differs []Difference `json:"differs,omitempty"`
}

// Outcome is an answer or a status and the runs that gave it.
type Outcome struct {
	// ID is the answer's id, or for a measured row its status.
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status string `json:"status"`
	Runs   int    `json:"runs"`
}

// Difference is a disagreement between what the app answered and what the
// person saw.
type Difference struct {
	// Row is the measured row that holds the app's answer.
	Row       string `json:"row"`
	RowLabel  string `json:"row_label"`
	RowStatus string `json:"row_status"`
	Answer    string `json:"answer"`
	Label     string `json:"answer_label"`
	Runs      int    `json:"runs"`
	// Of is the runs that hold both the row and an answer.
	Of int `json:"of"`
}

// differing is how many runs of the row hold a disagreement.
func (r RowResult) differing() int {
	n := 0
	for _, d := range r.Differs {
		n += d.Runs
	}
	return n
}

// ResultGroup is what the runs of one client, host and month add up to.
type ResultGroup struct {
	// Client is the client's name and version from the connection; Host is
	// what the view was told in ui/initialize. Either may be empty.
	Client string `json:"client"`
	Host   string `json:"host"`
	// Month is when the runs were saved, as 2026-12: a web app reports one
	// version for months, so the month tells its results apart.
	Month    string `json:"month"`
	Runs     int    `json:"runs"`
	Finished int    `json:"finished"`
	// Notes counts the runs whose person wrote a note. The notes stay in the
	// reports folder: free text may hold what a person did not mean to
	// publish.
	Notes int       `json:"notes"`
	First time.Time `json:"first"`
	Last  time.Time `json:"last"`
	// Via counts how the reports reached the server: "tool call" or "post".
	Via map[string]int `json:"via"`
	// Checks and Presses count each row's statuses, Answers each step's
	// answers.
	Checks  map[string]map[string]int `json:"checks"`
	Presses map[string]map[string]int `json:"presses"`
	Answers map[string]map[string]int `json:"answers"`
}

// A checkRun is one saved report, as the results read it.
type checkRun struct {
	saved    SavedReport
	who      identity
	revision int
	reached  int
	finished bool
	noted    bool
	answers  map[string]string
	// rows holds each measured row's status: a check by its id, a press by
	// "press." and its id.
	rows map[string]string
}

// readRun reads a saved report.
func readRun(saved SavedReport) checkRun {
	r := checkRun{saved: saved, who: identify(saved), answers: map[string]string{}, rows: map[string]string{}}
	if n, ok := asMap(saved.Report["probe"])["check_revision"].(float64); ok {
		r.revision = int(n)
	}
	if n, ok := saved.Report["reached"].(float64); ok {
		r.reached = int(n)
	}
	r.finished, _ = saved.Report["finished"].(bool)
	r.noted = len(asMap(saved.Report["notes"])) > 0
	for step, answer := range asMap(saved.Report["answers"]) {
		if text, ok := answer.(string); ok {
			r.answers[step] = text
		}
	}
	for kind, prefix := range map[string]string{"checks": "", "presses": "press."} {
		for id, row := range asMap(saved.Report[kind]) {
			if status, _ := asMap(row)["status"].(string); status != "" {
				r.rows[prefix+id] = status
			}
		}
	}
	return r
}

// load reads every report in the folder, the oldest first.
func (s *checkStore) load() ([]SavedReport, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return nil, err
	}
	var reports []SavedReport
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // the reports folder
		if err != nil {
			continue
		}
		var saved SavedReport
		if json.Unmarshal(data, &saved) != nil || saved.Report == nil {
			continue
		}
		reports = append(reports, saved)
	}
	sort.SliceStable(reports, func(i, j int) bool { return reports[i].SavedAt.Before(reports[j].SavedAt) })
	return reports, nil
}

// summarize adds up the reports in the folder.
func (s *checkStore) summarize() (Results, error) {
	reports, err := s.load()
	if err != nil {
		return Results{}, err
	}
	out := Results{Shape: resultsShape, ShapeVersion: 1, MadeAt: time.Now().UTC(), CheckRevision: checkRevision,
		Steps: checkSteps, Rows: rowLabels(), Clients: clientResults(reports), Groups: resultGroups(reports)}
	return out, nil
}

// rowLabels are the comparison's rows: the steps, then what the check
// measures by itself.
func rowLabels() []RowLabel {
	var rows []RowLabel
	for _, step := range checkSteps {
		rows = append(rows, RowLabel{ID: step.ID, Kind: "step", Label: step.Title})
	}
	for _, id := range comparedRows {
		rows = append(rows, RowLabel{ID: id, Kind: "measured", Label: measuredLabels[id]})
	}
	return rows
}

var notSlug = regexp.MustCompile(`[^a-z0-9]+`)

// clientResults counts the reports for each app and surface.
func clientResults(reports []SavedReport) []ClientResult {
	byLabel := map[string][]checkRun{}
	for _, saved := range reports {
		r := readRun(saved)
		byLabel[r.who.label()] = append(byLabel[r.who.label()], r)
	}
	clients := []ClientResult{}
	for label, runs := range byLabel {
		who := runs[0].who
		client := ClientResult{
			ID: strings.Trim(notSlug.ReplaceAllString(strings.ToLower(label), "-"), "-"), Label: label,
			Name: who.Name, Surface: who.Surface, Version: who.Version, SurfaceFrom: who.Told,
			Runs: len(runs), First: runs[0].saved.SavedAt, Last: runs[len(runs)-1].saved.SavedAt,
		}
		revisions := map[int]int{}
		for _, r := range runs {
			if r.finished {
				client.Finished++
			}
			if r.noted {
				client.Notes++
			}
			revisions[r.revision]++
		}
		for revision, n := range revisions {
			client.Revisions = append(client.Revisions, RevisionCount{Revision: revision, Runs: n})
		}
		sort.Slice(client.Revisions, func(i, j int) bool { return client.Revisions[i].Revision > client.Revisions[j].Revision })
		client.Seen = seenFields(runs)
		for number, step := range checkSteps {
			client.Rows = append(client.Rows, stepResult(step, number+1, runs))
		}
		for _, id := range comparedRows {
			client.Rows = append(client.Rows, measuredResult(id, runs))
		}
		clients = append(clients, client)
	}
	sort.Slice(clients, func(i, j int) bool { return clients[i].Label < clients[j].Label })
	return clients
}

// stepResult counts a step's answers in the runs of one client. number is
// the step's place in the check, from 1, which a report's reached counts in.
func stepResult(step CheckStep, number int, runs []checkRun) RowResult {
	row := RowResult{RowLabel: RowLabel{ID: step.ID, Kind: "step", Label: step.Title}, Asked: step.ID != "pictures", Outcomes: []Outcome{}}
	answers := step.Answers
	if !row.Asked {
		answers = pictureAnswers
	}
	measures := stepMeasures[step.ID]
	counts := map[string]int{}
	type pair struct{ status, answer string }
	differs := map[pair]int{}
	both := 0
	for _, r := range runs {
		answer := r.answers[step.ID]
		if !row.Asked {
			answer = picturesAnswer(r.rows)
		}
		switch {
		case !step.offered(r.saved.Report) && answer == "":
			row.NotOffered++
			continue
		case r.reached < number && answer == "":
			continue
		case r.revision < step.Since:
			row.Earlier++
			continue
		}
		row.Of++
		if answer == "" {
			row.NoAnswer++
			continue
		}
		counts[answer]++
		said := r.rows[measures.says]
		if !row.Asked || said == "" {
			continue
		}
		// The app and the person disagree where the app answered that it
		// did what was asked and the person saw anything less, or where the
		// app refused and the person saw it happen all the same.
		known, ok := step.answer(answer)
		if !ok {
			continue
		}
		both++
		if (said == statusWorks && known.Status != statusWorks) || (said == statusNotHere && known.Status != statusFails) {
			differs[pair{said, answer}]++
		}
	}
	for _, known := range answers {
		if counts[known.ID] > 0 {
			row.Outcomes = append(row.Outcomes, Outcome{ID: known.ID, Label: known.Label, Status: known.Status, Runs: counts[known.ID]})
			delete(counts, known.ID)
		}
	}
	// An answer today's check does not offer, from an earlier one.
	for _, id := range sortedKeys(counts) {
		row.Outcomes = append(row.Outcomes, Outcome{ID: id, Label: fmt.Sprintf("An answer the check no longer offers (%s)", id), Status: statusUntested, Runs: counts[id]})
	}
	for _, id := range measures.rows {
		if measured := measuredResult(id, runs); measured.Of > 0 {
			row.Measured = append(row.Measured, measured)
		}
	}
	for d, n := range differs {
		label := d.answer
		if known, ok := step.answer(d.answer); ok {
			label = known.Label
		}
		row.Differs = append(row.Differs, Difference{Row: measures.says, RowLabel: measuredLabels[measures.says], RowStatus: d.status, Answer: d.answer, Label: label, Runs: n, Of: both})
	}
	sort.Slice(row.Differs, func(i, j int) bool {
		a, b := row.Differs[i], row.Differs[j]
		if a.Runs != b.Runs {
			return a.Runs > b.Runs
		}
		return a.RowStatus+a.Answer < b.RowStatus+b.Answer
	})
	return row
}

// measuredResult counts a measured row's statuses in the runs of one client.
func measuredResult(id string, runs []checkRun) RowResult {
	row := RowResult{RowLabel: RowLabel{ID: id, Kind: "measured", Label: measuredLabels[id]}, Outcomes: []Outcome{}}
	counts := map[string]int{}
	for _, r := range runs {
		if status := r.rows[id]; status != "" {
			if statusMarks[status] == "" {
				status = statusUntested
			}
			counts[status]++
			row.Of++
		}
	}
	for _, status := range []string{statusWorks, statusPartly, statusNotHere, statusFails, statusUntested} {
		if counts[status] > 0 {
			row.Outcomes = append(row.Outcomes, Outcome{ID: status, Label: status, Status: status, Runs: counts[status]})
		}
	}
	return row
}

// seenFields are the strings that tell a client apart, as its runs carried
// them. The view's own user agent is shown reduced: the whole of it is one
// person's build of a browser and a system.
func seenFields(runs []checkRun) []SeenField {
	fields := []struct {
		field, label string
		read         func(checkRun) string
	}{
		{"initialize clientInfo", "The client's name and version in the MCP connection", func(r checkRun) string { return nameVersion(r.saved.Client) }},
		{"ui/initialize hostInfo", "The host's name and version, as it told the view", func(r checkRun) string {
			return nameVersion(asMap(asMap(r.saved.Report["initialize"])["host_info"]))
		}},
		{"ui/initialize hostContext.platform", "The host's platform, as it told the view", func(r checkRun) string { return hostContext(r, "platform") }},
		{"ui/initialize hostContext.userAgent", "The host's own identifier, as it told the view", func(r checkRun) string { return hostContext(r, "userAgent") }},
		{"HTTP User-Agent", "The MCP client's User-Agent on its HTTP request to the server", func(r checkRun) string { return r.saved.ClientUserAgent }},
		{"navigator.userAgent", "The browser or shell the view ran in, reduced from its user agent", func(r checkRun) string {
			agent, _ := asMap(r.saved.Report["client"])["user_agent"].(string)
			return readBrowserAgent(agent).reduced()
		}},
		{"location.ancestorOrigins", "The site of the page around the view's frame", func(r checkRun) string {
			var sites []string
			parents, _ := asMap(r.saved.Report["client"])["parent_sites"].([]any)
			for _, parent := range parents {
				if site, _ := parent.(string); site != "" {
					sites = append(sites, site)
				}
			}
			return strings.Join(sites, ", inside ")
		}},
		{"location.origin", "The site of the view's own frame", func(r checkRun) string {
			site, _ := asMap(r.saved.Report["client"])["frame_site"].(string)
			return site
		}},
	}
	seen := []SeenField{}
	for _, field := range fields {
		counts := map[string]int{}
		for _, r := range runs {
			counts[field.read(r)]++
		}
		out := SeenField{Field: field.field, Label: field.label, Values: []SeenValue{}}
		for _, value := range sortedKeys(counts) {
			out.Values = append(out.Values, SeenValue{Value: value, Runs: counts[value]})
		}
		// The value most runs carried comes first; the runs without one last.
		sort.SliceStable(out.Values, func(i, j int) bool {
			a, b := out.Values[i], out.Values[j]
			if (a.Value == "") != (b.Value == "") {
				return b.Value == ""
			}
			return a.Runs > b.Runs
		})
		seen = append(seen, out)
	}
	return seen
}

func hostContext(r checkRun, name string) string {
	value, _ := asMap(asMap(r.saved.Report["initialize"])["host_context"])[name].(string)
	return value
}

func sortedKeys(counts map[string]int) []string {
	keys := make([]string, 0, len(counts))
	for key := range counts {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// resultGroups counts the reports by client, host and month.
func resultGroups(reports []SavedReport) []ResultGroup {
	groups := map[string]*ResultGroup{}
	for _, saved := range reports {
		client := nameVersion(saved.Client)
		var host string
		if initialized, ok := saved.Report["initialize"].(map[string]any); ok {
			host = nameVersion(asMap(initialized["host_info"]))
		}
		month := saved.SavedAt.UTC().Format("2006-01")
		key := client + "\x00" + host + "\x00" + month
		group := groups[key]
		if group == nil {
			group = &ResultGroup{Client: client, Host: host, Month: month, First: saved.SavedAt, Last: saved.SavedAt,
				Via: map[string]int{}, Checks: map[string]map[string]int{}, Presses: map[string]map[string]int{}, Answers: map[string]map[string]int{}}
			groups[key] = group
		}
		group.Runs++
		if finished, _ := saved.Report["finished"].(bool); finished {
			group.Finished++
		}
		if saved.SavedAt.Before(group.First) {
			group.First = saved.SavedAt
		}
		if saved.SavedAt.After(group.Last) {
			group.Last = saved.SavedAt
		}
		group.Via[saved.Via]++
		if notes := asMap(saved.Report["notes"]); len(notes) > 0 {
			group.Notes++
		}
		countStatuses(group.Checks, asMap(saved.Report["checks"]))
		countStatuses(group.Presses, asMap(saved.Report["presses"]))
		for step, answer := range asMap(saved.Report["answers"]) {
			if text, ok := answer.(string); ok {
				if group.Answers[step] == nil {
					group.Answers[step] = map[string]int{}
				}
				group.Answers[step][text]++
			}
		}
	}
	out := []ResultGroup{}
	for _, group := range groups {
		out = append(out, *group)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Month != b.Month {
			return a.Month > b.Month
		}
		if a.Client != b.Client {
			return a.Client < b.Client
		}
		return a.Host < b.Host
	})
	return out
}

func countStatuses(into map[string]map[string]int, rows map[string]any) {
	for id, row := range rows {
		status, _ := asMap(row)["status"].(string)
		if status == "" {
			continue
		}
		if into[id] == nil {
			into[id] = map[string]int{}
		}
		into[id][status]++
	}
}

func asMap(value any) map[string]any {
	m, _ := value.(map[string]any)
	return m
}

func nameVersion(info map[string]any) string {
	name, _ := info["name"].(string)
	version, _ := info["version"].(string)
	switch {
	case name == "":
		return ""
	case version == "":
		return name
	default:
		return name + " " + version
	}
}

// statusKinds are the page's classes for the statuses, which colour a mark.
var statusKinds = map[string]string{statusWorks: "good", statusPartly: "part", statusNotHere: "bad", statusFails: "bad", statusUntested: "unknown"}

// span is the days the runs were saved on, as words.
func span(first, last time.Time) string {
	const day = "2 January 2006"
	if first.UTC().Format(day) == last.UTC().Format(day) {
		return "on " + first.UTC().Format(day)
	}
	return "from " + first.UTC().Format(day) + " to " + last.UTC().Format(day)
}

// Alone are the client's rows that the check measures by itself and that
// belong to no step.
func (c ClientResult) Alone() []RowResult {
	inStep := map[string]bool{}
	for _, measures := range stepMeasures {
		for _, id := range measures.rows {
			inStep[id] = true
		}
	}
	var rows []RowResult
	for _, row := range c.Rows {
		if row.Kind == "measured" && !inStep[row.ID] {
			rows = append(rows, row)
		}
	}
	return rows
}

// plural is a count with its noun: 1 checkRun, 2 runs.
func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// A resultsView is what the page is drawn from: the results, and for each
// row of the comparison every client's cell.
type resultsView struct {
	Results
	Table []tableRow
	// Earlier says some checkRun came from a check before reports carried a
	// revision.
	Earlier bool
}

type tableRow struct {
	RowLabel
	// First marks the first measured row, which a rule sets apart.
	First bool
	Cells []tableCell
}

type tableCell struct {
	Client ClientResult
	Row    RowResult
}

// Differing is how many runs of the cell hold a disagreement.
func (c tableCell) Differing() int { return c.Row.differing() }

func view(results Results) resultsView {
	out := resultsView{Results: results}
	for i, label := range results.Rows {
		row := tableRow{RowLabel: label, First: label.Kind == "measured" && (i == 0 || results.Rows[i-1].Kind != "measured")}
		for _, client := range results.Clients {
			row.Cells = append(row.Cells, tableCell{Client: client, Row: client.Rows[i]})
		}
		out.Table = append(out.Table, row)
	}
	for _, client := range results.Clients {
		for _, revision := range client.Revisions {
			out.Earlier = out.Earlier || revision.Revision == 0
		}
	}
	return out
}

// handleResults serves the summary as JSON at /results.json and as a page at
// /results.
func (s *checkStore) handleResults(w http.ResponseWriter, r *http.Request) {
	if preflight(w, r) {
		return
	}
	results, err := s.summarize()
	if err != nil {
		http.Error(w, "the results could not be read", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Path == "/results.json" {
		w.Header().Set("Content-Type", "application/json")
		encoder := json.NewEncoder(w)
		encoder.SetIndent("", "  ")
		_ = encoder.Encode(results)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_ = resultsTemplate.Execute(w, view(results))
}
