package record

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// Status is what a check found.
type Status string

const (
	Works    Status = "works"
	Partly   Status = "partly"
	NotHere  Status = "not here"
	Fails    Status = "fails"
	Untested Status = "untested"
)

// Check is one row of the matrix for one client.
type Check struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Group    string `json:"group"`
	Scenario string `json:"scenario,omitempty"`
	Status   Status `json:"status"`
	Value    string `json:"value,omitempty"`
	Note     string `json:"note,omitempty"`
	// offered are a completion row's variables for which the client offered
	// the person the server's value. personRows reads it.
	offered string
}

// Record is one client surface's run.
type Record struct {
	Client  string    `json:"client"`
	Version string    `json:"version"`
	Surface string    `json:"surface"`
	Mode    string    `json:"mode"`
	Date    time.Time `json:"date"`
	// ReportScenario is the scenario whose view's report the host rows come
	// from: the last one that reported. Its view's image is the picture of
	// what the host rows measured. Empty when no view reported.
	ReportScenario string  `json:"report_scenario,omitempty"`
	Checks         []Check `json:"checks"`
}

// Column names the record in the matrix.
func (r Record) Column() string {
	if r.Surface == "" {
		return r.Client + " " + r.Version
	}
	return r.Client + " " + r.Version + " (" + r.Surface + ")"
}

// Account is what a driver writes: the client, and when each scenario ran.
type Account struct {
	Client  string `json:"client"`
	Version string `json:"version"`
	Mode    string `json:"mode"`
	// NoViews says that the client draws no views wherever the driver runs
	// it, as a terminal does not. A scenario that presses in a view asks
	// such a client for what it does not have; in any other client, a
	// press that cannot be made is a failure.
	NoViews   bool          `json:"no_views,omitempty"`
	Scenarios []RanScenario `json:"scenarios"`
}

// RanScenario is one scenario as a driver ran it in one surface.
type RanScenario struct {
	Name    string    `json:"name"`
	Surface string    `json:"surface"`
	Start   time.Time `json:"start"`
	End     time.Time `json:"end"`
	// Status is "answered", "timeout", "skipped" or "failed".
	Status string `json:"status"`
	Note   string `json:"note,omitempty"`
}

// Run is everything a client run left behind.
type Run struct {
	Account Account
	Model   []scripted.Request
	Tap     []tap.Entry
	// Drawn is the text the views drew in each scenario, by
	// "<scenario>-<surface>", where the driver could read it.
	Drawn map[string]string
	// Fits is what the driver measured of the last view's width in each
	// scenario, by "<scenario>-<surface>".
	Fits map[string]ViewFit
	// Links are the presses of links in each scenario, by
	// "<scenario>-<surface>", and Opened the addresses that the client handed
	// the system to open.
	Links map[string][]LinkPress
	// Questions are what the driver saw of the questions that the server
	// asked, by "<scenario>-<surface>".
	Questions map[string][]QuestionSeen
	// Prompts are what the driver did for each prompt step, by
	// "<scenario>-<surface>".
	Prompts map[string][]PromptSeen
	// Attached are what the driver did for each attach step, by
	// <scenario>-<surface>.
	Attached map[string][]AttachSeen
	Opened   []Opened
	// Composer is what a driver found waiting in the client's composer.
	Composer []ComposerEntry
}

// LoadRun reads driver.json, model.jsonl and tap.jsonl from dir.
func LoadRun(dir string) (Run, error) {
	var run Run
	content, err := os.ReadFile(filepath.Join(dir, "driver.json")) //nolint:gosec // the run's own folder
	if err != nil {
		return run, err
	}
	if err := json.Unmarshal(content, &run.Account); err != nil {
		return run, fmt.Errorf("driver.json: %w", err)
	}
	if err := readLines(filepath.Join(dir, "model.jsonl"), &run.Model); err != nil {
		return run, err
	}
	if err := readLines(filepath.Join(dir, "tap.jsonl"), &run.Tap); err != nil {
		return run, err
	}
	run.Drawn = map[string]string{}
	views, _ := filepath.Glob(filepath.Join(dir, "*.view.txt"))
	for _, path := range views {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err == nil {
			run.Drawn[strings.TrimSuffix(filepath.Base(path), ".view.txt")] = string(content)
		}
	}
	run.Fits = map[string]ViewFit{}
	fits, _ := filepath.Glob(filepath.Join(dir, "*.view-fit.json"))
	for _, path := range fits {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			continue
		}
		var fit ViewFit
		if err := json.Unmarshal(content, &fit); err != nil {
			return run, fmt.Errorf("%s: %w", filepath.Base(path), err)
		}
		run.Fits[strings.TrimSuffix(filepath.Base(path), ".view-fit.json")] = fit
	}
	if run.Questions, err = readQuestions(dir); err != nil {
		return Run{}, err
	}
	if run.Attached, err = readAttached(dir); err != nil {
		return Run{}, err
	}
	if run.Prompts, err = readPrompts(dir); err != nil {
		return Run{}, err
	}
	if run.Links, err = readLinks(dir); err != nil {
		return run, err
	}
	if err := readLines(filepath.Join(dir, OpenedFile), &run.Opened); err != nil {
		return run, err
	}
	if err := readLines(filepath.Join(dir, "composer.jsonl"), &run.Composer); err != nil {
		return run, err
	}
	return run, nil
}

func readLines[T any](path string, into *[]T) error {
	file, err := os.Open(path) //nolint:gosec // the run's own folder
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 64<<20)
	for scanner.Scan() {
		var item T
		if json.Unmarshal(scanner.Bytes(), &item) == nil {
			*into = append(*into, item)
		}
	}
	return scanner.Err()
}

// message is a JSON-RPC message as the tap logged it.
type message struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params map[string]any  `json:"params"`
	Result map[string]any  `json:"result"`
	Error  map[string]any  `json:"error"`
}

// failed is whether the answer is an error: a result that says so, or a
// JSON-RPC error, which has no result.
func (m message) failed() bool { return m.Error != nil || m.Result["isError"] == true }

type exchange struct {
	at time.Time
	// conn is the connection the request travelled in (tap.Entry.Connection).
	conn     string
	request  message
	response *message
}

// exchanges pairs each request the client sent with the server's answer: the
// server's message with the same id in the same scope, which is the server
// process for a stdio server and the MCP session for an HTTP server, since
// each counts its ids anew (tap.Entry.Scope). A log written before the tap
// logged each line ahead of passing it on can hold an answer before its
// request, so an answer waits for its request too.
func exchanges(entries []tap.Entry) []exchange {
	var out []exchange
	open := map[string]int{}
	early := map[string]message{}
	for _, entry := range entries {
		var m message
		if json.Unmarshal(entry.Message, &m) != nil {
			continue
		}
		key := entry.Scope() + "/" + string(m.ID)
		switch {
		case entry.From == "client" && m.Method != "" && len(m.ID) > 0:
			e := exchange{at: entry.Time, conn: entry.Connection(), request: m}
			if answer, ok := early[key]; ok {
				e.response = &answer
				delete(early, key)
			} else {
				open[key] = len(out)
			}
			out = append(out, e)
		case entry.From == "server" && m.Method == "" && len(m.ID) > 0:
			if i, ok := open[key]; ok {
				answer := m
				out[i].response = &answer
				delete(open, key)
			} else {
				early[key] = m
			}
		}
	}
	return out
}

func callName(e exchange) string {
	if e.request.Method != "tools/call" {
		return ""
	}
	name, _ := e.request.Params["name"].(string)
	return name
}

// Records makes one record for each surface the run covered.
func Records(config Config, run Run) []Record {
	all := exchanges(run.Tap)
	surfaces := map[string][]RanScenario{}
	var order []string
	for _, ran := range run.Account.Scenarios {
		if _, ok := surfaces[ran.Surface]; !ok {
			order = append(order, ran.Surface)
		}
		surfaces[ran.Surface] = append(surfaces[ran.Surface], ran)
	}
	var records []Record
	var previousEnd time.Time
	for _, surface := range order {
		ran := surfaces[surface]
		record := Record{Client: run.Account.Client, Version: run.Account.Version, Surface: surface, Mode: run.Account.Mode, Date: ran[0].Start.UTC()}
		// The client may have connected while it was being set up, before the
		// first scenario: the last initialize before the surface ended counts.
		// The surface ends with the latest end of its scenarios: a scenario
		// skipped for its needs is added after those that ran, with the time
		// the run started.
		end := ran[0].End
		for _, r := range ran {
			if r.End.After(end) {
				end = r.End
			}
		}
		record.Checks = append(record.Checks, connectionChecks(surfaceExchanges(all, previousEnd, end), promptTimes(run, ran))...)
		previousEnd = end
		for _, scenario := range config.Scenarios {
			for _, r := range ran {
				if r.Name == scenario.Name {
					checks := scenarioChecks(config, scenario, r, run, all)
					// A later scenario's host rows take the earlier's places
					// (lastOfEach), so the last that reported is the one.
					if slices.ContainsFunc(checks, func(c Check) bool { return c.Group == HostGroup }) {
						record.ReportScenario = scenario.Name
					}
					record.Checks = append(record.Checks, checks...)
				}
			}
		}
		record.Checks = personRows(lastOfEach(record.Checks))
		records = append(records, record)
	}
	return records
}

// lastOfEach keeps one check of each id: where two scenarios measure one row,
// as two of a page's reports do, the later measurement, in the first's place.
func lastOfEach(checks []Check) []Check {
	at := map[string]int{}
	var out []Check
	for _, check := range checks {
		if i, ok := at[check.ID]; ok {
			out[i] = check
			continue
		}
		at[check.ID] = len(out)
		out = append(out, check)
	}
	return out
}

func within(all []exchange, start, end time.Time) []exchange {
	var out []exchange
	for _, e := range all {
		if !e.at.Before(start) && !e.at.After(end) {
			out = append(out, e)
		}
	}
	return out
}

// surfaceExchanges are the exchanges up to end of the connections a surface
// used: the server processes, or the MCP sessions of an HTTP server, with
// traffic after the previous surface ended. A connection may serve several
// surfaces, as Claude Desktop's does, but one only an earlier surface used
// says nothing of this one.
func surfaceExchanges(all []exchange, after, end time.Time) []exchange {
	used := map[string]bool{}
	for _, e := range all {
		if e.at.After(after) && !e.at.After(end) {
			used[e.conn] = true
		}
	}
	var out []exchange
	for _, e := range within(all, time.Time{}, end) {
		if used[e.conn] {
			out = append(out, e)
		}
	}
	return out
}

// ConnectionGroup is the heading of the connection checks.
const ConnectionGroup = "Connection"

// connectionChecks are what the client told the server about itself: in
// initialize, or, in the stateless protocol (2026-07-28), in the _meta of
// each request. A client may connect more than once; the last word counts.
//
// prompts are the times in which a person ran a prompt.
func connectionChecks(inSurface []exchange, prompts []span) []Check {
	const group = ConnectionGroup
	// What each connection was told, the last word of each; a client may
	// start a server process for work of its own that declares less, such as
	// Codex after a view's call, so views count as declared when any
	// connection in the surface was told of them.
	type declaration struct {
		info, capabilities map[string]any
		protocol           any
	}
	var order []string
	told := map[string]declaration{}
	// The modes of elicitation that any connection was told of.
	elicitation := map[string]bool{}
	// A server that gives no session ids has one connection for all its
	// traffic, so each initialize there is counted as a connection of its
	// own: a client that connects again with less would otherwise have the
	// last word for all of them.
	initialized := 0
	for _, e := range inSurface {
		params := e.request.Params
		conn := e.conn
		var d declaration
		switch e.request.Method {
		case "server/discover":
			// A client asks which versions the server speaks before it
			// chooses one, and falls back to initialize when the server
			// lacks the one it asked with: the question is not the version
			// the client then speaks. Over HTTP it travels outside any
			// session, and for a server without sessions it would otherwise
			// be the last word.
			continue
		case "initialize":
			if conn == "http" {
				initialized++
				conn = fmt.Sprintf("http, initialize %d", initialized)
			}
			d.info, _ = params["clientInfo"].(map[string]any)
			d.capabilities, _ = params["capabilities"].(map[string]any)
			d.protocol = params["protocolVersion"]
		default:
			meta, _ := params["_meta"].(map[string]any)
			stated, ok := meta["io.modelcontextprotocol/clientInfo"].(map[string]any)
			if !ok {
				continue
			}
			d.info = stated
			d.capabilities, _ = meta["io.modelcontextprotocol/clientCapabilities"].(map[string]any)
			d.protocol = meta["io.modelcontextprotocol/protocolVersion"]
		}
		if d.info == nil {
			continue
		}
		for _, mode := range []string{"form", "url"} {
			elicitation[mode] = elicitation[mode] || declaresElicitation(d.capabilities, mode)
		}
		if _, seen := told[conn]; !seen {
			order = append(order, conn)
		}
		told[conn] = d
	}
	if len(order) == 0 {
		return []Check{{ID: "connection.initialize", Label: "Client starts the server", Group: group, Status: Untested,
			Note: "the client never said who it is"}}
	}
	viewsOf := func(d declaration) (any, bool) { return viewsDeclared(d.capabilities) }
	chosen := told[order[len(order)-1]]
	declaring := 0
	for _, conn := range order {
		if _, ok := viewsOf(told[conn]); ok {
			declaring++
			chosen = told[conn]
		}
	}
	views := Check{ID: "connection.declares_views", Label: "Declares MCP Apps views", Group: group, Status: NotHere}
	if declared, ok := viewsOf(chosen); ok {
		views.Status, views.Value = Works, compact(declared)
		if declaring < len(order) {
			views.Note = fmt.Sprintf("%d of %d %s were told of them", declaring, len(order), connections(order))
		}
	}
	elicits := func(mode string) Status {
		if elicitation[mode] {
			return Works
		}
		return NotHere
	}
	checks := []Check{
		{ID: "connection.initialize", Label: "Client starts the server", Group: group, Status: Works,
			Value: fmt.Sprintf("%v %v", chosen.info["name"], chosen.info["version"])},
		{ID: "connection.protocol", Label: "Protocol version", Group: group, Status: Works, Value: fmt.Sprint(chosen.protocol)},
		views,
		{ID: "connection.declares_elicitation_form", Label: "Declares questions to the person, as a form", Group: group, Status: elicits("form")},
		{ID: "connection.declares_elicitation_url", Label: "Declares questions to the person, at an address", Group: group, Status: elicits("url")},
	}
	status, note := asked(inSurface, "resources/list", "resources")
	checks = append(checks, Check{ID: "connection.lists_resources", Label: "Asks for the server's resources", Group: group, Status: status, Note: note})
	status, note = asked(inSurface, "resources/templates/list", "resources")
	checks = append(checks, Check{ID: "connection.lists_resource_templates", Label: "Asks for the server's resource templates", Group: group, Status: status, Note: note})
	status, note = askedForPrompts(inSurface, prompts)
	checks = append(checks, Check{ID: "connection.lists_prompts", Label: "Asks for the server's prompts", Group: group, Status: status, Note: note})
	return checks
}

// personRows adds the connection's rows of what a person does with the
// server's prompts and resources, each when a scenario did it: whether the
// client has a way to, and what came of it. Each is the row of the last step
// of its kind that worked, or else of the last one. A client completes
// arguments once it offered one of the server's values, also in a step where
// it did not offer them all.
func personRows(checks []Check) []Check {
	rows := []struct {
		prefix string
		row    Check
	}{
		{"prompt.", Check{ID: "connection.runs_prompts", Label: "Runs a prompt of the server's for a person"}},
		{"attach.", Check{ID: "connection.attaches_resources", Label: "Attaches a resource of the server's for a person"}},
		{"template.", Check{ID: "connection.attaches_template_resources", Label: "Attaches a resource of a template's for a person"}},
		{"completion.", Check{ID: "connection.completes_arguments", Label: "Offers a person the server's values for an argument"}},
	}
	var add []Check
	for _, kind := range rows {
		var ran *Check
		for i, check := range checks {
			_, name, _ := strings.Cut(check.ID, ".")
			if check.Scenario != "" && strings.HasPrefix(name, kind.prefix) && (ran == nil || check.Status == Works || ran.Status != Works && (check.offered != "" || ran.offered == "")) {
				ran = &checks[i]
			}
		}
		if ran == nil {
			continue
		}
		kind.row.Group, kind.row.Status, kind.row.Value, kind.row.Note = ConnectionGroup, ran.Status, ran.Value, ran.Note
		if ran.Status != Works && ran.offered != "" {
			kind.row.Status, kind.row.Value, kind.row.Note = Works, offersValues, "for "+ran.offered+"; "+ran.Note
		}
		add = append(add, kind.row)
	}
	at := 0
	for at < len(checks) && checks[at].Group == ConnectionGroup {
		at++
	}
	return slices.Insert(checks, at, add...)
}

// connections is what the connections in order are: server processes, an
// HTTP server's MCP sessions, or, for an HTTP server that gives no session
// ids, the times the client connected.
func connections(order []string) string {
	if strings.HasPrefix(order[0], "process ") {
		return "server processes"
	}
	if strings.HasPrefix(order[0], "http") {
		return "connections"
	}
	return "MCP sessions"
}

// scenarioChecks follow one scenario through the model's log and the tap's.
func scenarioChecks(config Config, scenario Scenario, ran RanScenario, run Run, all []exchange) []Check {
	tool := scenario.Tool()
	group := scenario.Title
	id := func(name string) string { return scenario.Name + "." + name }
	if ran.Status == "skipped" {
		return []Check{{ID: id("ran"), Label: "Scenario ran", Group: group, Scenario: scenario.Name, Status: Untested, Note: ran.Note}}
	}
	var requests []scripted.Request
	for _, r := range run.Model {
		if !r.Time.Before(ran.Start) && !r.Time.After(ran.End) {
			requests = append(requests, r)
		}
	}
	exchanged := within(all, ran.Start, ran.End)
	checks := []Check{}
	add := func(name, label string, status Status, value, note string) {
		checks = append(checks, Check{ID: id(name), Label: label, Group: group, Scenario: scenario.Name, Status: status, Value: value, Note: note})
	}

	// A scenario whose last tool is the client's own measures it after the
	// server's tool, if it has one.
	clientTool := ""
	if scenario.ClientTool {
		clientTool = scenario.lastTool()
		if tool == clientTool {
			if ran.Status != "answered" {
				add("answered", "Conversation finishes", Fails, ran.Status, ran.Note)
			}
			clientToolChecks(config.Server, clientTool, requests, add)
			return checks
		}
	}
	// Whether the client draws views at all: one that never reads a ui://
	// page, such as Claude Code's CLI, has none, and its view rows are not
	// here rather than failures.
	readsViews := slices.ContainsFunc(all, func(e exchange) bool {
		uri, _ := e.request.Params["uri"].(string)
		return e.request.Method == "resources/read" && strings.HasPrefix(uri, "ui://")
	})

	// Each prompt of the server's that the person runs.
	prompt := 0
	for i, step := range scenario.Steps {
		if step.Prompt == nil {
			continue
		}
		prompt++
		status, value, note := promptRow(i+1, *step.Prompt, run.Prompts[scenario.Name+"-"+ran.Surface], exchanged, requests, all)
		add("prompt."+strconv.Itoa(prompt), "Prompt runs: "+step.Prompt.Name, status, value, note)
	}
	// Each resource of the server's that the person attaches.
	attached, templates := 0, 0
	for i, step := range scenario.Steps {
		if step.Attach == nil {
			continue
		}
		seen := run.Attached[scenario.Name+"-"+ran.Surface]
		status, value, note := attachRow(i+1, *step.Attach, seen, exchanged, requests)
		if step.Attach.Template == "" {
			attached++
			add("attach."+strconv.Itoa(attached), "Resource attached: "+step.Attach.Resource, status, value, note)
			continue
		}
		templates++
		add("template."+strconv.Itoa(templates), "Template's resource attached: "+step.Attach.address(), status, value, note)
		completed := completionRow(i+1, *step.Attach, seen, exchanged)
		completed.ID, completed.Label = id("completion."+strconv.Itoa(templates)), "Arguments completed: "+step.Attach.Template
		completed.Group, completed.Scenario = group, scenario.Name
		checks = append(checks, completed)
	}
	if tool == "" && prompt+attached+templates > 0 {
		// A scenario of prompts and resources alone has the model call nothing.
		if ran.Status != "answered" {
			add("answered", "Conversation finishes", Fails, ran.Status, ran.Note)
		}
		return checks
	}

	// The model is offered the tool, and calls it.
	offered, called := modelUse(config.Server, tool, requests)
	if offered == "" {
		add("offered", "Model is offered the tool", NotHere, "", "")
	} else {
		add("offered", "Model is offered the tool", Works, offered, "")
	}

	// The server is called, as the model asked.
	var calls []exchange
	for _, e := range exchanged {
		if callName(e) == tool {
			calls = append(calls, e)
		}
	}
	// Why this scenario has no view, when it cannot have one.
	refused := onlyErrors(all, exchanged)
	noView := ""
	switch {
	case refused:
		noView = ErrorHasNoView
	case !readsViews:
		noView = "the client never read a view's page"
	}
	switch {
	case len(calls) > 0 && called:
		add("called", "Model's call reaches the server", Works, fmt.Sprintf("%d call(s)", len(calls)), "")
	case called:
		add("called", "Model's call reaches the server", Fails, "", joinNotes("the model called it and the server saw no call", givenBack(requests)))
	default:
		add("called", "Model's call reaches the server", Fails, "", "the model never called it")
	}
	switch {
	case ran.Status == "answered":
	case slices.ContainsFunc(run.Questions[scenario.Name+"-"+ran.Surface], QuestionSeen.unanswerable):
		add("answered", "Conversation finishes", NotHere, "", ran.Note)
	case (run.Account.NoViews && !readsViews || refused) && scenario.presses():
		// Nothing to press in a client that draws no views, as its driver
		// says, or that draws none of an error: the scenario asks for what
		// the client does not have.
		note := ran.Note
		if !strings.Contains(note, noView) {
			note = joinNotes(noView, note)
		}
		add("answered", "Conversation finishes", NotHere, "", note)
	case !readsViews && scenario.presses():
		// A client that draws views and read none here: the conversation
		// went wrong before a view could be pressed.
		add("answered", "Conversation finishes", Fails, ran.Status,
			joinNotes(joinNotes(ran.Note, "the client read no view's page, so there was no view to press"), givenBack(requests)))
	default:
		add("answered", "Conversation finishes", Fails, ran.Status, ran.Note)
	}
	// Each question that the server asks during a call.
	question := 0
	for i, step := range scenario.Steps {
		if step.Call == nil || step.Call.Question == nil {
			continue
		}
		question++
		status, value, note := questionRow(i+1, *step.Call.Question, run.Questions[scenario.Name+"-"+ran.Surface], run.Tap, ran.End, func(mode string) bool {
			return declaresQuestions(all, mode)
		})
		add("question."+strconv.Itoa(question), "Question answered: "+step.Call.Question.Answer, status, value, note)
	}
	if len(calls) == 0 {
		return checks
	}
	last := calls[len(calls)-1]

	// What the model was given back; an answer that is an error is a failure
	// whatever form it takes.
	form, note := resultForm(answeredRequests(config.Server, tool, requests), last.response)
	expectedCame, wrong := false, ""
	if last.response != nil {
		expectedCame, wrong = judgeError(scenario.expectedErrors(all, last, run.Tap, ran.End), last.response)
	}
	switch {
	case wrong != "":
		add("result_form", "What the model gets back", Fails, form, joinNotes(wrong, note))
	case expectedCame && form != "":
		add("result_form", "What the model gets back", Works, form+", the expected error", joinNotes(errorText(last.response), note))
	default:
		add("result_form", "What the model gets back", statusOf(form != ""), form, note)
	}

	// The view: its page is read, and its own calls reach the server, in a
	// client that draws views at all.
	uri := viewURI(all, tool)
	if uri != "" && noView != "" {
		add("view_read", "Client reads the view's page", NotHere, uri, noView)
		add("view_drew", "View draws", NotHere, "", noView)
		add("view_fits", viewFitsLabel, NotHere, "", noView)
		add("view_calls", "View's own calls reach the server", NotHere, "", noView)
	}
	if uri != "" && noView == "" {
		read, readBefore := false, false
		for _, e := range all {
			if e.request.Method == "resources/read" && e.request.Params["uri"] == uri {
				if e.at.Before(ran.Start) {
					readBefore = true
				} else if !e.at.After(ran.End) {
					read = true
				}
			}
		}
		switch {
		case read:
			add("view_read", "Client reads the view's page", Works, uri, "")
		case readBefore:
			add("view_read", "Client reads the view's page", Works, uri, "read earlier in the run and kept")
		default:
			add("view_read", "Client reads the view's page", NotHere, uri, "")
		}
		drawn, read := run.Drawn[scenario.Name+"-"+ran.Surface]
		switch {
		case !read:
			add("view_drew", "View draws", Untested, "", "the driver cannot read this client's views")
		case strings.TrimSpace(drawn) == "":
			add("view_drew", "View draws", Fails, "", "no view's text appeared")
		default:
			status, note := shows(drawn, scenario.ExpectViewText)
			add("view_drew", "View draws", status, firstLine(strings.TrimSpace(drawn)), note)
		}
		fit, measured := run.Fits[scenario.Name+"-"+ran.Surface]
		fits, widths := fit.judge(measured)
		add("view_fits", viewFitsLabel, fits, "", widths)
		// Every tool the scenario scripts is the model's; the rest the view's.
		modelCalled := map[string]bool{}
		for _, message := range scenario.Messages {
			if scripted, _, ok := scripted.Parse(message); ok {
				modelCalled[scripted] = true
			}
		}
		viewCalls, failed := map[string]int{}, 0
		for _, e := range exchanged {
			name := callName(e)
			if name == "" || modelCalled[name] || e.at.Before(calls[0].at) {
				continue
			}
			viewCalls[name]++
			if e.response == nil || e.response.failed() {
				failed++
			}
		}
		// The value is which tools the view called; how often is in the note,
		// since a view calls again as it resizes or comes into sight, which
		// varies from run to run.
		switch {
		case len(viewCalls) == 0:
			add("view_calls", "View's own calls reach the server", Untested, "", "the view made no call of its own")
		case failed > 0:
			add("view_calls", "View's own calls reach the server", Partly, toolNames(viewCalls),
				joinNotes(callCount(viewCalls), fmt.Sprintf("%d failed or went unanswered", failed)))
		default:
			add("view_calls", "View's own calls reach the server", Works, toolNames(viewCalls), callCount(viewCalls))
		}
	}

	// Each press of a link.
	link := 0
	for i, step := range scenario.Steps {
		if step.Press == nil || step.Press.Link == "" {
			continue
		}
		link++
		status, value, note := NotHere, "", noView
		if noView == "" {
			status, value, note = linkRow(scenario.Name+"-"+ran.Surface, i+1, step.Press.Link, run.Links, run.Opened)
		}
		add("link."+strconv.Itoa(link), "Link opens: "+step.Press.Button, status, value, note)
	}

	// What the scenario expects of the result.
	structured := map[string]any{}
	if last.response != nil {
		structured, _ = last.response.Result["structuredContent"].(map[string]any)
	}
	for _, expectation := range scenario.Expect {
		got := lookup(structured, expectation.Path)
		want, note := expectation.Equals, ""
		// A client without views answers otherwise, as it should: show
		// says it showed nothing.
		if noView != "" && expectation.WithoutViews != nil {
			want, note = *expectation.WithoutViews, "a client without views"
		} else if expectedCame {
			add("expect."+expectation.Path, expectation.Label, NotHere, "", "the server answered with the error that the scenario expects")
			continue
		}
		if reflect.DeepEqual(normal(got), normal(want)) {
			add("expect."+expectation.Path, expectation.Label, Works, compact(got), note)
		} else {
			add("expect."+expectation.Path, expectation.Label, Fails, compact(got), joinNotes("want "+compact(want), note))
		}
	}
	if tool == config.PageReport {
		// The view's report as it handed it to its server in a call of its
		// own (bb's diagnose_check, mm-mcp's view_check), or else as the
		// next result carries it (bb's page_report).
		var report map[string]any
		ok := false
		if scenario.AwaitViewCall != nil {
			// As it stood when the model asked again: the page that call
			// draws reports too, before the scenario ends or after.
			report, ok = viewReport(within(exchanged, ran.Start, last.at), *scenario.AwaitViewCall)
			if !ok {
				report, ok = viewReport(exchanged, *scenario.AwaitViewCall)
			}
		}
		if !ok {
			report, ok = pageReportOf(structured["page_report"])
		}
		switch {
		case ok:
			checks = append(checks, messageLanded(hostChecks(report), messageText(report), requests, drafted(run.Composer, ran, messageText(report)))...)
		case !readsViews:
			add("page_report", "View's report reaches the server", NotHere, "", joinNotes("the client never read a view's page", ran.Note))
		case len(scenario.Messages) > 1:
			add("page_report", "View's report reaches the server", Fails, "", "no report came back from the view")
		default:
			add("page_report", "View's report reaches the server", Untested, "", "the scenario does not ask for it back")
		}
	}
	if clientTool != "" {
		clientToolChecks(config.Server, clientTool, requests, add)
	}
	return checks
}

const viewFitsLabel = "View fits the width in sight"

// ViewFit is what a driver measured of a scenario's last view, in CSS pixels
// from the left edge of the view's page.
type ViewFit struct {
	Frame int `json:"frame"` // how wide the view's frame is
	Shown int `json:"shown"` // how much of that width the client shows
	Reach int `json:"reach"` // how far to the right the view's content reaches
	// Why is why the driver could not measure it; then the rest is nothing.
	Why string `json:"why,omitempty"`
}

// judge is whether the view's content is in sight to the side. The widths are
// in the note, because a size in pixels moves with the view's text and fonts.
func (fit ViewFit) judge(measured bool) (Status, string) {
	switch {
	case !measured:
		return Untested, "the driver measured no view"
	case fit.Why != "":
		return Untested, fit.Why
	}
	note := fmt.Sprintf("%d of the frame's %d px are in sight, and the content reaches %d px", fit.Shown, fit.Frame, fit.Reach)
	if fit.Reach > fit.Shown+1 {
		return Fails, fmt.Sprintf("%s, so %d px of it are out of sight", note, fit.Reach-fit.Shown)
	}
	return Works, note
}

// shows is whether the drawn text holds each text the scenario expects of
// its views, and says which it shows or misses.
func shows(drawn string, want []string) (Status, string) {
	var found, missing []string
	for _, text := range want {
		if strings.Contains(drawn, text) {
			found = append(found, strconv.Quote(text))
		} else {
			missing = append(missing, strconv.Quote(text))
		}
	}
	switch {
	case len(missing) > 0:
		return Fails, "shows no " + strings.Join(missing, ", ")
	case len(found) > 0:
		return Works, "shows " + strings.Join(found, ", ")
	}
	return Works, ""
}

func statusOf(ok bool) Status {
	if ok {
		return Works
	}
	return Untested
}

// resultForm says what the model was given for the server's answer: its text,
// its structuredContent, or the whole result (code mode).
// answeredRequests are the requests that carried a result of the tool back to
// the model: each the first with a result after the model's call of it. A side
// request, such as a title, is left out.
func answeredRequests(server, tool string, requests []scripted.Request) []scripted.Request {
	var out []scripted.Request
	waiting := false
	for _, r := range requests {
		if waiting && r.Result != "" {
			out = append(out, r)
			waiting = false
		}
		// The model's call: in a request that carries the person's script, or
		// continues one (after ToolSearch or a group, with nothing said). A
		// side request that quotes the script, such as a title, is not one.
		mainThread := r.Said == ""
		if _, _, ok := scripted.Parse(r.Scripted()); ok {
			mainThread = true
		}
		if mainThread && (scripted.Matches(server, tool, r.Call) || (r.Call == "exec" && calledInCode(server, tool, r.Arguments))) {
			waiting = true
		}
	}
	return out
}

func resultForm(requests []scripted.Request, response *message) (string, string) {
	if response == nil {
		return "", "the server did not answer"
	}
	var textContent string
	for _, block := range asList(response.Result["content"]) {
		if t, ok := block["text"].(string); ok {
			textContent += t
		}
	}
	if said, ok := response.Error["message"].(string); ok {
		textContent = said
	}
	structured := response.Result["structuredContent"]
	for i := len(requests) - 1; i >= 0; i-- {
		got := requests[i].Result
		if got == "" {
			continue
		}
		got = cutReminder(got)
		// The whole of it as JSON: the structuredContent alone, or the whole
		// result, as a code-mode script returns it.
		var whole map[string]any
		if json.Unmarshal([]byte(strings.TrimSpace(trimCodeModeHeader(got))), &whole) == nil {
			if structured != nil && reflect.DeepEqual(normal(whole), normal(structured)) {
				return "structuredContent", ""
			}
			if _, ok := whole["content"]; ok {
				if _, ok := whole["structuredContent"]; ok {
					return "whole result", "content and structuredContent, as the code-mode script returned them"
				}
				return "whole result", "content, as the code-mode script returned it"
			}
		}
		hasText := textContent != "" && strings.Contains(got, firstLine(textContent))
		hasStructured := structured != nil && containsJSON(got, structured)
		switch {
		case hasText && hasStructured:
			return "text + structuredContent", ""
		case hasText:
			return "text", ""
		case hasStructured:
			return "structuredContent", "inside other text"
		}
		return "other", quoted(got)
	}
	return "", "no tool result reached the model"
}

// cutReminder drops what Claude Code appends to a tool's result.
func cutReminder(s string) string {
	if at := strings.Index(s, "\n<system-reminder>"); at >= 0 {
		return s[:at]
	}
	return s
}

// givenBack is "the model was given back: " and the last result that a
// request of the scenario carried back to the model, on one line and cut
// short, or nothing when none did. It holds the client's own words for a
// call that went wrong, which a client's window may not show.
func givenBack(requests []scripted.Request) string {
	for i := len(requests) - 1; i >= 0; i-- {
		if result := strings.Join(strings.Fields(cutReminder(requests[i].Result)), " "); result != "" {
			return "the model was given back: " + quoted(result)
		}
	}
	return ""
}

// quoted is the first line of what a server or a client said, for a note. A
// line longer than 240 bytes is cut after a word, and ends with "…".
func quoted(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	cut := cutRunes(line, 240)
	if cut == line {
		return line
	}
	// A cut before a space already ends with a whole word.
	if at := strings.LastIndex(cut, " "); at > 0 && line[len(cut)] != ' ' {
		cut = cut[:at]
	}
	return cut + "…"
}

// firstLine is the start of a text's first line, for a value, which is
// compared: a change to where it is cut is a difference for every consumer.
func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return cutRunes(line, 80)
}

// cutRunes is s cut to at most n bytes, on a character's boundary.
func cutRunes(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func normal(v any) any {
	encoded, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(encoded, &out)
	return out
}

// viewURI is the ui:// page the tool's listing names.
func viewURI(all []exchange, tool string) string {
	for _, e := range all {
		if e.request.Method != "tools/list" || e.response == nil {
			continue
		}
		for _, listed := range asList(e.response.Result["tools"]) {
			if listed["name"] != tool {
				continue
			}
			meta, _ := listed["_meta"].(map[string]any)
			if ui, ok := meta["ui"].(map[string]any); ok {
				if uri, ok := ui["resourceUri"].(string); ok {
					return uri
				}
			}
			if uri, ok := meta["ui/resourceUri"].(string); ok {
				return uri
			}
		}
	}
	return ""
}

func asList(raw any) []map[string]any {
	items, _ := raw.([]any)
	var out []map[string]any
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// lookup is the value at a dotted path, a number indexing a list.
func lookup(m map[string]any, path string) any {
	var current any = m
	for _, part := range strings.Split(path, ".") {
		switch next := current.(type) {
		case map[string]any:
			current = next[part]
		case []any:
			i, err := strconv.Atoi(part)
			if err != nil || i < 0 || i >= len(next) {
				return nil
			}
			current = next[i]
		default:
			return nil
		}
	}
	return current
}

func compact(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	encoded, _ := json.Marshal(v)
	return string(encoded)
}

// callCount says how many calls a count holds in all.
func callCount(m map[string]int) string {
	total := 0
	for _, n := range m {
		total += n
	}
	if total == 1 {
		return "1 call"
	}
	return fmt.Sprintf("%d calls", total)
}

// toolNames are the tools a count holds, sorted.
func toolNames(m map[string]int) string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

// trimCodeModeHeader drops Codex's "Script completed ... Output:" lines before
// what the script printed.
func trimCodeModeHeader(s string) string {
	if at := strings.Index(s, "Output:\n"); at >= 0 && strings.HasPrefix(s, "Script ") {
		return s[at+len("Output:\n"):]
	}
	return s
}

// containsJSON reports whether text holds want as a JSON object of its own,
// such as one a client appends after a result's text.
func containsJSON(text string, want any) bool {
	for at := strings.Index(text, "{"); at >= 0; {
		decoder := json.NewDecoder(strings.NewReader(text[at:]))
		var value any
		if decoder.Decode(&value) == nil && reflect.DeepEqual(normal(value), normal(want)) {
			return true
		}
		next := strings.Index(text[at+1:], "{")
		if next < 0 {
			return false
		}
		at += next + 1
	}
	return false
}

// modelUse is the name the model was offered the tool by, and whether it
// called it, alternatives and Codex's code mode included. A tool that
// VS Code offered only after the model searched for it says so.
func modelUse(server, tool string, requests []scripted.Request) (offered string, called bool) {
	searched := false
	for _, r := range requests {
		for _, name := range r.Tools {
			if offered == "" && scripted.Matches(server, tool, name) {
				offered = name
				if searched {
					offered += " (after " + scripted.SearchTool + ")"
				}
			}
		}
		if r.Call == scripted.SearchTool {
			searched = true
		}
		if r.CodeMode && offered == "" {
			offered = "exec (code mode)"
		}
		if scripted.Matches(server, tool, r.Call) || (r.Call == "exec" && calledInCode(server, tool, r.Arguments)) {
			called = true
		}
	}
	return offered, called
}

// calledInCode reports whether a code-mode script calls the tool: as a key
// of tools in quotes, as the scripted model writes it, or as a property that
// is called, as it wrote it before. The name alone in quotes is not a call:
// a script may give a tool's name as an argument.
func calledInCode(server, tool, script string) bool {
	for _, name := range strings.Split(tool, "|") {
		qualified := name
		if !strings.Contains(name, "__") {
			qualified = "mcp__" + server + "__" + name
		}
		if strings.Contains(script, `tools["`+qualified+`"]`) || strings.Contains(script, qualified+"(") {
			return true
		}
	}
	return false
}

// clientToolChecks measure a tool of the client's own: the server sees no
// call, so what the model got back is the measurement. A client's tool counts
// as offered only when a request names it: code mode names no tool, and a
// script that calls a tool the client does not have only fails.
func clientToolChecks(server, tool string, requests []scripted.Request, add func(name, label string, status Status, value, note string)) {
	_, called := modelUse(server, tool, requests)
	offered := ""
	for _, r := range requests {
		for _, name := range r.Tools {
			if offered == "" && scripted.Matches(server, tool, name) {
				offered = name
			}
		}
	}
	switch {
	case offered == "":
		add("client_tool.offered", "Model is offered the client's tool", NotHere, "", tool)
		return
	case !called:
		add("client_tool.offered", "Model is offered the client's tool", Works, offered, "")
		add("client_tool.called", "Model calls the client's tool", Fails, "", "the model never called it")
		return
	}
	add("client_tool.offered", "Model is offered the client's tool", Works, offered, "")
	answered := answeredRequests(server, tool, requests)
	if len(answered) == 0 {
		add("client_tool.answers", "The client's tool answers", Fails, "", "no result reached the model")
		return
	}
	add("client_tool.answers", "The client's tool answers", Works, firstLine(cutReminder(answered[len(answered)-1].Result)), "")
}

// errorText is the first line of an error answer's text, as quoted gives it.
func errorText(response *message) string {
	if said := firstText(response); said != "" {
		return quoted(said)
	}
	return "no text"
}

// firstText is the first text of a result's content, a JSON-RPC error's
// message, or "".
func firstText(response *message) string {
	if said, ok := response.Error["message"].(string); ok {
		return said
	}
	for _, block := range asList(response.Result["content"]) {
		if t, ok := block["text"].(string); ok && t != "" {
			return t
		}
	}
	return ""
}

// ComposerEntry is text a driver found waiting in a client's composer before
// it typed, such as a view's message the client did not send.
type ComposerEntry struct {
	Time    time.Time `json:"time"`
	Surface string    `json:"surface"`
	Text    string    `json:"text"`
}

// drafted reports whether a view's message waited in the composer, unsent,
// while the scenario ran: the text the view's report gives or, where it gives
// none, any text, because a driver sends each message it types.
func drafted(entries []ComposerEntry, ran RanScenario, text string) bool {
	return slices.ContainsFunc(entries, func(e ComposerEntry) bool {
		return e.Surface == ran.Surface && !e.Time.Before(ran.Start) && !e.Time.After(ran.End) &&
			strings.TrimSpace(e.Text) != "" && strings.Contains(spaced(e.Text), text)
	})
}
