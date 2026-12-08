package record

import (
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
)

// The host-report shape is the one documented shape of a view's report of its
// host (docs/agents/records.md, "The host-report shape"). The probe makes it,
// and any server's view may. A report names the shape in shape, and its
// version in shape_version.
const (
	hostReportShape   = "mcp-client-tests/host-report"
	hostReportVersion = 1
)

// hostReportKeys are the keys of a report in the shape that this reader
// knows. Any other key is named in the host.report row's note.
var hostReportKeys = []string{"shape", "shape_version", "probe", "measured_at", "initialize", "asked", "checks", "presses", "policy_violations", "methods"}

// hostReportOrder is the order in which the rows of a report's checks
// appear, after the rows made from initialize. A row the report gives that
// is not here follows, by id.
var hostReportOrder = []string{
	"result", "page_age", "tool_input", "tools_call", "model_only_call", "tools_list", "resources_list",
	"resources_read", "meta_kib", "model_context", "data_image", "csp_blocks", "csp_image", "csp_listed",
	"csp_listed_img", "policy", "size",
}

// pressOrder is the order of the presses, as hostRows.presses keeps them.
var pressOrder = []string{"fullscreen", "inline", "clipboard", "message", "link_own_scheme", "link_other_scheme", "window_open", "plain_link"}

// hostReportChecks read a report in the host-report shape. The rows of
// initialize are made here, by the code bb's reader uses; every other row is
// the view's own, under checks and presses by its id, with its status, value
// and note as the view gave them. A key the reader does not know makes no
// row, and the host.report row names it, so a newer view never breaks an
// older record. A newer shape_version gives one host.report row and no
// other.
func hostReportChecks(report map[string]any) []Check {
	var rows hostRows
	version, ok := report["shape_version"].(float64)
	switch {
	case !ok || version < 1 || version != math.Trunc(version):
		rows.add("report", Untested, "", fmt.Sprintf("the report gives no shape_version of %s that a record reads", hostReportShape))
		return rows
	case version > hostReportVersion:
		rows.add("report", Untested, fmt.Sprintf("shape_version %v", version),
			fmt.Sprintf("this harness reads shape_version %d of %s, and a newer harness reads this one", hostReportVersion, hostReportShape))
		return rows
	}
	var unread []string
	for key := range report {
		if !slices.Contains(hostReportKeys, key) {
			unread = append(unread, key)
		}
	}

	if initialize, ok := report["initialize"].(map[string]any); ok {
		info, _ := initialize["host_info"].(map[string]any)
		rows.add("info", Works, named(info), "protocol "+stringOr(initialize["protocol_version"]))
		capabilities, _ := initialize["host_capabilities"].(map[string]any)
		rows.declares(capabilities)
		context, _ := initialize["host_context"].(map[string]any)
		modes := stringsOf(context["availableDisplayModes"])
		rows.fullscreen(modes)
		rows.offersMode("pip", "pip", modes)
		if container, ok := context["containerDimensions"].(map[string]any); ok {
			rows.add("container", Works, compact(container), "")
		}
	}

	checks, _ := report["checks"].(map[string]any)
	ids := make([]string, 0, len(checks))
	for id := range checks {
		if viewsOwnRow(id) {
			ids = append(ids, id)
		} else {
			unread = append(unread, "checks."+id)
		}
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := slices.Index(hostReportOrder, ids[i]), slices.Index(hostReportOrder, ids[j])
		switch {
		case a >= 0 && b >= 0:
			return a < b
		case a >= 0 || b >= 0:
			return a >= 0
		}
		return ids[i] < ids[j]
	})
	for _, id := range ids {
		rows.given(id, checks[id])
	}

	presses, _ := report["presses"].(map[string]any)
	for name := range presses {
		if !slices.Contains(pressOrder, name) {
			unread = append(unread, "presses."+name)
		}
	}
	if len(presses) > 0 {
		for _, name := range pressOrder {
			if done, ok := presses[name]; ok {
				rows.given("press."+name, done)
			} else if slices.Contains(hostAnswers, name) {
				rows.add("press."+name, Untested, "", "not pressed")
			}
		}
	}

	probe, _ := report["probe"].(map[string]any)
	name, _ := probe["name"].(string)
	note := ""
	if len(unread) > 0 {
		sort.Strings(unread)
		note = "not read: " + strings.Join(unread, ", ")
	}
	rows.add("report", Works, name, note)
	return rows
}

// viewsOwnRow is whether a report's checks may give the row id: a host row
// that the reader does not make itself from initialize, and not a press.
func viewsOwnRow(id string) bool {
	if _, labelled := hostLabels[id]; !labelled || strings.HasPrefix(id, "press.") || strings.HasPrefix(id, "declares.") {
		return false
	}
	return !slices.Contains([]string{"info", "fullscreen", "pip", "container", "report"}, id)
}

// given adds the row a view decided: its status, value and note as the
// report gives them. A status the record does not know makes the row
// untested, and its note says so.
func (rows *hostRows) given(id string, raw any) {
	found, _ := raw.(map[string]any)
	status, _ := found["status"].(string)
	value, note := textOf(found["value"]), textOf(found["note"])
	switch Status(status) {
	case Works, Partly, NotHere, Fails, Untested:
		rows.add(id, Status(status), value, note)
	default:
		rows.add(id, Untested, value, joinNotes(fmt.Sprintf("the view gave the status %q, which the record does not know", status), note))
	}
}

// textOf is a report's value or note as text: a string as it is, anything
// else as JSON, and nothing as nothing.
func textOf(value any) string {
	if value == nil {
		return ""
	}
	return compact(value)
}

// named is a host's name and version, as host_info gives them.
func named(info map[string]any) string {
	var parts []string
	for _, part := range []any{info["name"], info["version"]} {
		if s, ok := part.(string); ok && s != "" {
			parts = append(parts, s)
		}
	}
	return strings.Join(parts, " ")
}
