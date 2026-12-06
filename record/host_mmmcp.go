package record

import (
	"fmt"
	"strings"
)

// mmMCPHostChecks read a view's own report of its host in the shape mm-mcp's
// client check writes it (mm-mcp's internal/views/page/check.js, reportText),
// which its view hands to view_check as JSON text under report: what the host
// declared, at the top; each thing the check tried, under checks by id, with
// a status and a detail in words; and under views what a person sees of each
// thing on the page. Where it measures what bb's diagnose page measures, the
// rows are bbHostChecks' own; what only mm-mcp's check measures follows. It
// measures no size of _meta, so it makes no meta_kib row.
func mmMCPHostChecks(report map[string]any) []Check {
	tried, _ := report["checks"].(map[string]any)
	// row is one thing the check tried, as its status and detail.
	row := func(id string) (string, string, bool) {
		found, ok := tried[id].(map[string]any)
		if !ok {
			return "", "", false
		}
		status, _ := found["status"].(string)
		detail, _ := found["detail"].(string)
		return status, detail, true
	}
	var rows hostRows

	// The check writes the host's name, the protocol and the display modes
	// as one line: "{name}, MCP Apps {protocol}, display modes: {modes}".
	if _, detail, ok := row("host"); ok {
		name, rest, found := strings.Cut(detail, ", MCP Apps ")
		protocol, _, _ := strings.Cut(rest, ", display modes:")
		if found {
			rows.add("info", Works, name, "protocol "+protocol)
		} else {
			rows.add("info", Works, detail, "")
		}
	}
	capabilities, _ := report["host_capabilities"].(map[string]any)
	rows.declares(capabilities)
	rows.fullscreen(stringsOf(report["available_display_modes"]))
	if container, ok := report["container_dimensions"].(map[string]any); ok {
		rows.add("container", Works, compact(container), "")
	}

	if status, detail, ok := row("tool_call"); ok {
		rows.add("tools_call", answered(status == "works"), "", unlessWorks(status, detail))
	}
	total, good, skipped := 0, 0, []string{}
	for _, id := range []string{"read_page", "read_image", "read_text", "read_pdf", "read_template"} {
		status, _, ok := row(id)
		switch {
		case !ok:
		case status == "skipped":
			skipped = append(skipped, id)
		default:
			total++
			if status == "works" {
				good++
			}
		}
	}
	if total > 0 {
		note := ""
		if len(skipped) > 0 {
			note = "not tried: " + strings.Join(skipped, ", ")
		}
		rows.add("resources_read", portion(good, total), fmt.Sprintf("%d of %d", good, total), note)
	}
	if status, detail, ok := row("model_context"); ok {
		rows.add("model_context", answered(status == "works"), "", unlessWorks(status, detail))
	}
	if status, _, ok := row("data_image"); ok {
		rows.add("data_image", answered(status == "works"), "", "")
	}
	if status, detail, ok := row("fetch_unlisted"); ok {
		rows.blocked("csp_blocks", status, detail)
	}

	// What only mm-mcp's check reports.
	for _, id := range []string{"result", "page_age"} {
		if status, detail, ok := row(id); ok {
			rows.add(id, mmMCPStatus(status), "", unlessWorks(status, detail))
		}
	}
	if status, detail, ok := row("image_unlisted"); ok {
		rows.blocked("csp_image", status, detail)
	}
	for _, listed := range []struct{ id, check string }{{"csp_listed", "fetch_server"}, {"csp_listed_img", "image_server"}} {
		status, detail, ok := row(listed.check)
		switch {
		case !ok:
		case status == "reached":
			rows.add(listed.id, Works, "", "")
		case status == "blocked":
			rows.add(listed.id, NotHere, cutAfter(detail, ": "), "the frame's policy stopped it")
		default:
			// Nothing came back and no policy stopped it: the address did
			// not answer, which says nothing of the host.
			rows.add(listed.id, Untested, "", detail)
		}
	}
	for _, id := range []string{"policy", "size"} {
		if status, detail, ok := row(id); ok {
			rows.add(id, mmMCPStatus(status), "", unlessWorks(status, detail))
		}
	}
	seen, _ := report["views"].(map[string]any)
	for _, feature := range []string{"buttons", "pictures", "links", "fullscreen"} {
		found, ok := seen[feature].(string)
		if !ok {
			continue
		}
		switch found {
		case "offered":
			rows.add("sees."+feature, Untested, found, "the host offers it, and only a press tries it")
		case "trying":
			rows.add("sees."+feature, Untested, found, "still being tried when the report went")
		default:
			rows.add("sees."+feature, mmMCPStatus(found), found, "")
		}
	}
	return rows
}

// blocked makes the row for an address the view declares nowhere, which a
// host's policy should stop.
func (rows *hostRows) blocked(id, status, detail string) {
	switch status {
	case "blocked":
		rows.add(id, Works, cutAfter(detail, ": "), "")
	case "reached":
		rows.add(id, NotHere, "", "it got through")
	default:
		rows.add(id, NotHere, "", "no policy violation reported")
	}
}

// mmMCPStatus is a status of mm-mcp's check, of a row or of what a person
// sees, as a status of the matrix.
func mmMCPStatus(status string) Status {
	switch status {
	case "works", "reached", "declared":
		return Works
	case "partly":
		return Partly
	case "fails", "blocked", "no_answer", "not_declared", "missing":
		return NotHere
	}
	return Untested
}

// unlessWorks is a row's detail where it says why it does not work.
func unlessWorks(status, detail string) string {
	if status == "works" {
		return ""
	}
	return detail
}

// cutAfter is what follows the last sep in s, or s where there is none.
func cutAfter(s, sep string) string {
	if at := strings.LastIndex(s, sep); at >= 0 {
		return s[at+len(sep):]
	}
	return s
}
