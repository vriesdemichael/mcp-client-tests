package record

import (
	"encoding/json"
	"fmt"
	"slices"
	"sort"
)

// hostGroup holds the rows a view's report of its host makes.
const hostGroup = "What the host lets a view do"

// hostLabels name the rows a view's report of its host makes, by id. Every
// reader takes its labels from here, so where bb's diagnose page and mm-mcp's
// client check measure the same thing, a matrix has one row for it.
var hostLabels = map[string]string{
	"info":                        "Host, as the view meets it",
	"declares.serverTools":        "Declares: a view's tool calls",
	"declares.serverResources":    "Declares: a view's resource reads",
	"declares.openLinks":          "Declares: open a link",
	"declares.message":            "Declares: send a message",
	"declares.updateModelContext": "Declares: update the model's context",
	"declares.downloadFile":       "Declares: download a file",
	"fullscreen":                  "Offers full screen",
	"container":                   "Room for an inline view",
	"tools_call":                  "A view's tool call reaches the server",
	"resources_read":              "A view's resource reads are answered",
	"meta_kib":                    "Largest _meta a view's call carries",
	"model_context":               "A view's context update is taken",
	"data_image":                  "A data: image draws",
	"csp_blocks":                  "An unlisted address is blocked by policy",
	"report":                      "The view's report is read",
	// What only mm-mcp's check reports.
	"result":          "The tool's result reaches the view whole",
	"page_age":        "The view's page is the server's build",
	"csp_image":       "An unlisted image is blocked by policy",
	"csp_listed":      "A declared address's fetch gets through",
	"csp_listed_img":  "A declared address's image gets through",
	"policy":          "The policy matches what the host approved",
	"size":            "The frame follows the view's height",
	"sees.buttons":    "A person sees: buttons",
	"sees.pictures":   "A person sees: pictures",
	"sees.links":      "A person sees: links",
	"sees.fullscreen": "A person sees: full screen",
}

// declaredCapabilities are the host capabilities a row each says the host
// declares or not.
var declaredCapabilities = []string{"serverTools", "serverResources", "openLinks", "message", "updateModelContext", "downloadFile"}

// hostRows collects a reader's rows, each labelled from hostLabels.
type hostRows []Check

func (rows *hostRows) add(id string, status Status, value, note string) {
	*rows = append(*rows, Check{ID: "host." + id, Label: hostLabels[id], Group: hostGroup, Status: status, Value: value, Note: note})
}

// hostChecks read a view's own report of its host, by the reader its shape
// calls for: mm-mcp's client check keeps what it tried under checks, by id,
// beside the host_capabilities it was given; bb's diagnose page keeps what
// the host said under initialize.
func hostChecks(report map[string]any) []Check {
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
func viewReport(exchanged []exchange, call ViewCall) (map[string]any, bool) {
	for i := len(exchanged) - 1; i >= 0; i-- {
		if callName(exchanged[i]) != call.Tool {
			continue
		}
		arguments, _ := exchanged[i].request.Params["arguments"].(map[string]any)
		if report, ok := pageReportOf(arguments[call.Argument]); ok {
			return report, true
		}
	}
	return nil, false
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
		total, good := 0, 0
		for _, read := range reads {
			total++
			if r, ok := read.(map[string]any); ok && r["answered"] == true {
				good++
			}
		}
		rows.add("resources_read", portion(good, total), fmt.Sprintf("%d of %d", good, total), "")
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
	return rows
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
	if slices.Contains(modes, "fullscreen") {
		rows.add("fullscreen", Works, compact(modes), "")
	} else {
		rows.add("fullscreen", NotHere, compact(modes), "")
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
