package record

import (
	"cmp"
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
// measures no size of _meta, so it makes no meta_kib row. The host's name and
// protocol come from host_info and protocol_version where the report has
// them, and else from the host row's words, which are English only in an
// English host.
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

	if info, ok := report["host_info"].(map[string]any); ok {
		// The host as the view met it, where the report says so in fields of
		// its own, as bb's does.
		var named []string
		for _, part := range []any{info["name"], info["version"]} {
			if s, ok := part.(string); ok && s != "" {
				named = append(named, s)
			}
		}
		rows.add("info", Works, strings.Join(named, " "), "protocol "+stringOr(report["protocol_version"]))
	} else if _, detail, ok := row("host"); ok {
		// Else as the check writes it for a person, in the host's language:
		// "{name}, MCP Apps {protocol}, display modes: {modes}" in English.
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
	total, good, skipped, failed := 0, 0, []string{}, []string{}
	for _, id := range []string{"read_page", "read_image", "read_text", "read_pdf", "read_template"} {
		status, detail, ok := row(id)
		switch {
		case !ok:
		case status == "skipped":
			skipped = append(skipped, id)
		default:
			total++
			if status == "works" {
				good++
			} else {
				failed = append(failed, id+": "+cmp.Or(detail, status))
			}
		}
	}
	if total > 0 {
		if len(skipped) > 0 {
			failed = append(failed, "not tried: "+strings.Join(skipped, ", "))
		}
		rows.add("resources_read", portion(good, total), fmt.Sprintf("%d of %d", good, total), strings.Join(failed, "; "))
	}
	if status, detail, ok := row("model_context"); ok {
		rows.add("model_context", answered(status == "works"), "", unlessWorks(status, detail))
	}
	if status, _, ok := row("data_image"); ok {
		rows.add("data_image", answered(status == "works"), "", "")
	}
	// The check gives a policy violation 50 ms to arrive before it decides a
	// row, and a host may report it later: then the row says no answer, and
	// the report's own list of violations says what stopped it.
	late := func(directive, address string) string {
		for _, violation := range asList(report["policy_violations"]) {
			found, _ := violation["directive"].(string)
			stopped, _ := violation["blocked"].(string)
			if found == directive && (stopped == address || strings.HasPrefix(stopped, address+"/")) {
				return found
			}
		}
		return ""
	}
	if status, detail, ok := row("fetch_unlisted"); ok {
		rows.blocked("csp_blocks", status, detail, late("connect-src", mmMCPUnlisted))
	}

	// What only mm-mcp's check reports.
	for _, id := range []string{"result", "page_age"} {
		if status, detail, ok := row(id); ok {
			rows.add(id, mmMCPStatus(status), "", unlessWorks(status, detail))
		}
	}
	if status, detail, ok := row("image_unlisted"); ok {
		rows.blocked("csp_image", status, detail, late("img-src", mmMCPUnlisted))
	}
	// approved is whether the host says it lets the frame reach the server's
	// address, which the report writes as <server>, under domains.
	csp := map[string]any{}
	if sandbox, ok := capabilities["sandbox"].(map[string]any); ok {
		csp, _ = sandbox["csp"].(map[string]any)
	}
	approved := func(domains string) bool {
		for _, domain := range stringsOf(csp[domains]) {
			if strings.HasPrefix(domain, mmMCPServer) {
				return true
			}
		}
		return false
	}
	stoppedLate := false
	for _, listed := range []struct{ id, check, directive, domains string }{
		{"csp_listed", "fetch_server", "connect-src", "connectDomains"},
		{"csp_listed_img", "image_server", "img-src", "resourceDomains"},
	} {
		status, detail, ok := row(listed.check)
		switch {
		case !ok:
		case status == "reached":
			rows.add(listed.id, Works, "", "")
		case status == "blocked":
			rows.add(listed.id, NotHere, cutAfter(detail, ": "), "the frame's policy stopped it")
		case late(listed.directive, mmMCPServer) != "":
			rows.add(listed.id, NotHere, listed.directive, "the frame's policy stopped it, reported after the check's row said no answer")
			stoppedLate = stoppedLate || approved(listed.domains)
		default:
			// Nothing came back and no policy stopped it: the address did
			// not answer, which says nothing of the host.
			rows.add(listed.id, Untested, "", detail)
		}
	}
	if status, detail, ok := row("policy"); ok {
		if status == "works" && stoppedLate {
			// As the check itself says when it sees the violation in time.
			rows.add("policy", Partly, "", "the app says it approved the server's address, and the frame still stopped it")
		} else {
			rows.add("policy", mmMCPStatus(status), "", unlessWorks(status, detail))
		}
	}
	if status, detail, ok := row("size"); ok {
		rows.add("size", mmMCPStatus(status), "", unlessWorks(status, detail))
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

// The addresses as mm-mcp's check report writes them: the server's own,
// which it scrubs, and the one it declares nowhere (check.js's UNLISTED).
const (
	mmMCPServer   = "<server>"
	mmMCPUnlisted = "https://mm-mcp-check.invalid"
)

// blocked makes the row for an address the view declares nowhere, which a
// host's policy should stop; late is the directive of a violation that
// stopped it after the check had decided its row, if any.
func (rows *hostRows) blocked(id, status, detail, late string) {
	switch {
	case status == "blocked":
		rows.add(id, Works, cutAfter(detail, ": "), "")
	case status == "reached":
		rows.add(id, NotHere, "", "it got through")
	case late != "":
		rows.add(id, Works, late, "reported after the check's row said no answer")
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

// stringOr is a report's string, or "?" where it gave none, as the check
// writes a protocol it was not given.
func stringOr(value any) string {
	if s, ok := value.(string); ok && s != "" {
		return s
	}
	return "?"
}

// cutAfter is what follows the last sep in s, or s where there is none.
func cutAfter(s, sep string) string {
	if at := strings.LastIndex(s, sep); at >= 0 {
		return s[at+len(sep):]
	}
	return s
}
