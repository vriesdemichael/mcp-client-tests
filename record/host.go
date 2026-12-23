package record

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/scripted"
)

// HostGroup is the heading of the rows a view's report of its host makes.
const HostGroup = "What the host lets a view do"

// hostLabels name the rows a view's report of its host makes, by id. Every
// reader takes its labels from here, so where the probe, bb's diagnose page
// and mm-mcp's client check measure the same thing, a matrix has one row for
// it.
var hostLabels = map[string]string{
	"info":                        "Host, as the view meets it",
	"declares.serverTools":        "Declares: a view's tool calls",
	"declares.serverResources":    "Declares: a view's resource reads",
	"declares.openLinks":          "Declares: open a link",
	"declares.message":            "Declares: send a message",
	"declares.updateModelContext": "Declares: update the model's context",
	"declares.downloadFile":       "Declares: download a file",
	"declares.logging":            "Declares: a view's log messages",
	"fullscreen":                  "Offers full screen",
	"container":                   "Room for an inline view",
	"tools_call":                  "A view's tool call reaches the server",
	"resources_read":              "A view's resource reads are answered",
	"meta_kib":                    "Largest _meta a view's call carries",
	"model_context":               "A view's context update is taken",
	"data_image":                  "A data: image draws",
	"csp_blocks":                  "An unlisted address is blocked by policy",
	"report":                      "The view's report is read",
	// What a press did, where one was made.
	"press.fullscreen":        "Full screen on request",
	"press.inline":            "Back inline",
	"press.clipboard":         "A view writes the clipboard",
	"press.message":           "A view's message reaches the chat",
	"press.link_own_scheme":   "A view's link opens, the server's scheme",
	"press.link_other_scheme": "A view's link opens, the other scheme",
	"press.window_open":       "window.open opens a page",
	"press.plain_link":        "A plain link opens a page",
	// What the probe and mm-mcp's check report, and bb's diagnose page not.
	"result":         "The tool's result reaches the view whole",
	"page_age":       "The view's page is the server's build",
	"csp_image":      "An unlisted image is blocked by policy",
	"csp_listed":     "A declared address's fetch gets through",
	"csp_listed_img": "A declared address's image gets through",
	"policy":         "The policy matches what the host approved",
	"size":           "The frame follows the view's height",
	// What the probe alone reports.
	"pip":             "Offers picture-in-picture",
	"tool_input":      "The view is given the model's arguments",
	"model_only_call": "A view's call of a model-only tool is refused",
	"tools_list":      "A view's tools/list is answered",
	"resources_list":  "A view's resources/list is answered",
	// What only a person says, which mm-mcp's check asks.
	"sees.buttons":    "A person sees: buttons",
	"sees.pictures":   "A person sees: pictures",
	"sees.links":      "A person sees: links",
	"sees.fullscreen": "A person sees: full screen",
}

// declaredCapabilities are the host capabilities a row each says the host
// declares or not.
var declaredCapabilities = []string{"serverTools", "serverResources", "openLinks", "message", "updateModelContext", "downloadFile", "logging"}

// hostRows collects a reader's rows, each labelled from hostLabels.
type hostRows []Check

func (rows *hostRows) add(id string, status Status, value, note string) {
	*rows = append(*rows, Check{ID: "host." + id, Label: hostLabels[id], Group: HostGroup, Status: status, Value: value, Note: note})
}

// hostChecks read a view's own report of its host, by the reader its shape
// calls for: a report in the host-report shape names it in shape; mm-mcp's
// client check keeps what it tried under checks, by id, beside the
// host_capabilities it was given; bb's diagnose page keeps what the host
// said under initialize.
func hostChecks(report map[string]any) []Check {
	if shape, _ := report["shape"].(string); shape == hostReportShape {
		return hostReportChecks(report)
	}
	_, tried := report["checks"].(map[string]any)
	_, declared := report["host_capabilities"]
	_, initialized := report["initialize"]
	switch {
	case tried && declared:
		return mmMCPHostChecks(report)
	case initialized:
		return bbHostChecks(report)
	}
	keys := make([]string, 0, len(report))
	for key := range report {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var rows hostRows
	rows.add("report", Untested, "", "a shape no reader knows, with "+compact(keys))
	return rows
}

// pageReportOf reads a view's report as a view hands it to its server's
// tool: an object, as bb's diagnose page gives diagnose_check, or JSON text,
// as mm-mcp's check gives view_check.
func pageReportOf(value any) (map[string]any, bool) {
	switch typed := value.(type) {
	case map[string]any:
		return typed, true
	case string:
		var report map[string]any
		if json.Unmarshal([]byte(typed), &report) == nil && report != nil {
			return report, true
		}
	}
	return nil, false
}

// viewReport is the report a view last handed its server in a call of its
// own, as the tap saw it: the argument call names, of the last call of call's
// tool that carries one.
//
// What the person pressed is merged from every report: a client may show the
// view twice, as Codex does when it opens full screen in a side panel, and
// each copy of the page reports the presses made in it alone, in whichever
// order they arrive.
func viewReport(exchanged []exchange, call ViewCall) (map[string]any, bool) {
	var reports []map[string]any
	for _, e := range exchanged {
		if callName(e) != call.Tool {
			continue
		}
		arguments, _ := e.request.Params["arguments"].(map[string]any)
		if report, ok := pageReportOf(arguments[call.Argument]); ok {
			reports = append(reports, report)
		}
	}
	if len(reports) == 0 {
		return nil, false
	}
	last := reports[len(reports)-1]
	merged := map[string]any{}
	for _, report := range reports {
		presses, _ := report["presses"].(map[string]any)
		for name, outcome := range presses {
			merged[name] = outcome
		}
	}
	if len(merged) > 0 {
		last["presses"] = merged
	}
	return last, true
}

// bbHostChecks read a view's own report of its host, in the shape bb's
// diagnose page gives it under structuredContent.page_report.
func bbHostChecks(report map[string]any) []Check {
	var rows hostRows
	initialize, _ := report["initialize"].(map[string]any)
	info, _ := initialize["host_info"].(map[string]any)
	rows.add("info", Works, fmt.Sprintf("%v %v", info["name"], info["version"]), fmt.Sprint("protocol ", initialize["protocol_version"]))

	capabilities, _ := initialize["host_capabilities"].(map[string]any)
	rows.declares(capabilities)

	rows.fullscreen(stringsOf(initialize["available_display_modes"]))
	if container, ok := initialize["container_dimensions"].(map[string]any); ok {
		rows.add("container", Works, compact(container), "")
	}

	if call, ok := report["tools_call"].(map[string]any); ok {
		rows.add("tools_call", answered(call["answered"] == true && call["reached_server"] == true), "", "")
	}
	if reads, ok := report["resources_read"].(map[string]any); ok {
		total, good, failed := 0, 0, []string{}
		for _, name := range slices.Sorted(maps.Keys(reads)) {
			total++
			read, _ := reads[name].(map[string]any)
			if read["answered"] == true {
				good++
				continue
			}
			why, _ := read["error"].(string)
			failed = append(failed, name+": "+cmp.Or(why, "no answer"))
		}
		rows.add("resources_read", portion(good, total), fmt.Sprintf("%d of %d", good, total), strings.Join(failed, "; "))
	}
	if sizes, ok := report["meta_size"].(map[string]any); ok {
		largest, failedAt := sizes["view_call_largest_kib"], sizes["view_call_failed_at_kib"]
		switch {
		case failedAt != nil:
			rows.add("meta_kib", Partly, fmt.Sprintf("%v KiB", largest), fmt.Sprintf("lost at %v KiB", failedAt))
		case largest != nil:
			rows.add("meta_kib", Works, fmt.Sprintf("%v KiB", largest), "the largest size tried")
		}
	}
	if context, ok := report["model_context"].(map[string]any); ok {
		rows.add("model_context", answered(context["answered"] == true), "", "")
	}
	if image, ok := report["data_image"].(bool); ok {
		rows.add("data_image", answered(image), "", "")
	}
	if network, ok := report["network"].(map[string]any); ok {
		unlisted, _ := network["unlisted_fetch"].(map[string]any)
		if unlisted["policy_violation"] != nil {
			rows.add("csp_blocks", Works, fmt.Sprint(unlisted["policy_violation"]), "")
		} else {
			rows.add("csp_blocks", NotHere, "", "no policy violation reported")
		}
	}
	if presses, ok := report["presses"].(map[string]any); ok && len(presses) > 0 {
		rows.presses(presses)
	}
	return rows
}

// The notes on a press the page asked the person about.
const (
	personSaysItDid    = "the person says it did"
	personSaysItDidNot = "the person says it did not"
)

// hostAnswers are the presses a host answers without a person, which a run
// that presses any makes: each has a row, untested where it was not made.
// The others have one where a person made it.
var hostAnswers = []string{"fullscreen", "inline", "clipboard", "message"}

// presses makes a row for each press the page's report holds, as the page
// keeps it under presses, by name: what the host answered, and what the
// person said they saw, where the page asked.
func (rows *hostRows) presses(presses map[string]any) {
	for _, name := range []string{"fullscreen", "inline", "clipboard", "message", "link_own_scheme", "link_other_scheme", "window_open", "plain_link"} {
		done, pressed := presses[name].(map[string]any)
		if !pressed {
			if slices.Contains(hostAnswers, name) {
				rows.add("press."+name, Untested, "", "not pressed")
			}
			continue
		}
		status, value, note := Works, "", ""
		switch {
		case done["is_error"] == true:
			status, note = NotHere, "the host refused it"
		case done["answered"] == false:
			status, note = NotHere, "no answer"
			if why, ok := done["error"].(string); ok && why != "" {
				note = why
			}
		case name == "fullscreen" || name == "inline":
			mode, _ := done["mode"].(string)
			value = mode
			if mode != name {
				status, note = NotHere, "the host answered with another mode"
			}
		case name == "window_open" && done["returned_a_window"] == false:
			status, note = NotHere, "window.open returned no window"
		case name == "plain_link":
			// Only the person sees whether a link opened.
			status = Untested
		}
		switch done["person_says"] {
		case true:
			note = joinNotes(note, personSaysItDid)
			if name == "plain_link" {
				status = Works
			}
		case false:
			note = joinNotes(note, personSaysItDidNot)
			if name == "plain_link" {
				status = NotHere
			}
		}
		rows.add("press."+name, status, value, note)
	}
}

// codexViewMessage is what Codex gives the model in the person's turn for a
// message a view sent: words of its own, with the view's text apart from the
// turn, in a tool output the scripted model's log does not keep.
const codexViewMessage = "An MCP app initiated this message" // Codex 26.1201

// messageText is the text the view says it sent to the chat, as its report
// gives it under presses.message.text; empty when the report gives none.
func messageText(report map[string]any) string {
	presses, _ := report["presses"].(map[string]any)
	message, _ := presses["message"].(map[string]any)
	text, _ := message["text"].(string)
	return spaced(text)
}

// spaced is a text with each run of white space as one space, because a
// client may lay a message out anew in its message box or for its model.
func spaced(text string) string { return strings.Join(strings.Fields(text), " ") }

// messageLanded says how a view's message the host took landed: sent, where
// the model was given it in the scenario; a draft, where it was not and it
// waited in the message box or the person says it arrived; or else not sent,
// which leaves nowhere, as only the person sees. A view's message is known by
// the text its report gives. Where the report gives none, a message that is
// not seen to land has no value, because the record cannot tell.
func messageLanded(rows []Check, text string, requests []scripted.Request, drafted bool) []Check {
	sent := slices.ContainsFunc(requests, func(r scripted.Request) bool {
		return strings.Contains(r.Said, codexViewMessage) || text != "" && strings.Contains(spaced(r.Said), text)
	})
	out := make([]Check, 0, len(rows))
	for _, row := range rows {
		if row.ID == "host.press.message" && row.Status == Works {
			row = landed(row, text != "", sent, drafted)
		}
		out = append(out, row)
	}
	return out
}

// landed is the message row once it says where the view's message went.
func landed(row Check, known, sent, drafted bool) Check {
	notes := strings.Split(row.Note, "; ")
	switch {
	case sent:
		row.Value = "sent"
		return row
	case drafted:
		row.Value = "draft"
		row.Note = joinNotes("the view's message waited in the person's composer, unsent", row.Note)
		return row
	case slices.Contains(notes, personSaysItDid):
		row.Value = "draft"
	case slices.Contains(notes, personSaysItDidNot):
		row.Status, row.Value = NotHere, "not sent"
	case !known:
		row.Note = joinNotes("the view's report does not give the text it sent (presses.message.text), so the record cannot tell whether the model was given it", row.Note)
		return row
	default:
		row.Value = "not sent"
	}
	row.Note = joinNotes("the model was given no message from the view", row.Note)
	return row
}

func joinNotes(a, b string) string {
	if a == "" || b == "" {
		return a + b
	}
	return a + "; " + b
}

// declares makes a row for each capability the host declares or not.
func (rows *hostRows) declares(capabilities map[string]any) {
	for _, capability := range declaredCapabilities {
		if value, ok := capabilities[capability]; ok {
			rows.add("declares."+capability, Works, compact(value), "")
		} else {
			rows.add("declares."+capability, NotHere, "", "")
		}
	}
}

// fullscreen makes the row for whether the host lists the full screen.
func (rows *hostRows) fullscreen(modes []string) {
	rows.offersMode("fullscreen", "fullscreen", modes)
}

// offersMode makes the row id for whether the host lists the display mode,
// with the modes it lists as the value.
func (rows *hostRows) offersMode(id, mode string, modes []string) {
	if slices.Contains(modes, mode) {
		rows.add(id, Works, compact(modes), "")
	} else {
		rows.add(id, NotHere, compact(modes), "")
	}
}

// portion is the status of good of total working: all, some or none.
func portion(good, total int) Status {
	switch good {
	case total:
		return Works
	case 0:
		return NotHere
	}
	return Partly
}

func answered(ok bool) Status {
	if ok {
		return Works
	}
	return NotHere
}

func stringsOf(raw any) []string {
	items, _ := raw.([]any)
	var out []string
	for _, item := range items {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
