package record

import (
	"fmt"
	"slices"
)

// hostChecks read a view's own report of its host, in the shape bb's diagnose
// page gives it under structuredContent.page_report.
func hostChecks(report map[string]any) []Check {
	const group = "What the host lets a view do"
	var checks []Check
	add := func(id, label string, status Status, value, note string) {
		checks = append(checks, Check{ID: "host." + id, Label: label, Group: group, Status: status, Value: value, Note: note})
	}
	initialize, _ := report["initialize"].(map[string]any)
	info, _ := initialize["host_info"].(map[string]any)
	add("info", "Host, as the view meets it", Works, fmt.Sprintf("%v %v", info["name"], info["version"]), fmt.Sprint("protocol ", initialize["protocol_version"]))

	capabilities, _ := initialize["host_capabilities"].(map[string]any)
	for _, capability := range []struct{ key, label string }{
		{"serverTools", "Declares: a view's tool calls"},
		{"serverResources", "Declares: a view's resource reads"},
		{"openLinks", "Declares: open a link"},
		{"message", "Declares: send a message"},
		{"updateModelContext", "Declares: update the model's context"},
		{"downloadFile", "Declares: download a file"},
	} {
		if value, ok := capabilities[capability.key]; ok {
			add("declares."+capability.key, capability.label, Works, compact(value), "")
		} else {
			add("declares."+capability.key, capability.label, NotHere, "", "")
		}
	}

	modes := stringsOf(initialize["available_display_modes"])
	if slices.Contains(modes, "fullscreen") {
		add("fullscreen", "Offers full screen", Works, compact(modes), "")
	} else {
		add("fullscreen", "Offers full screen", NotHere, compact(modes), "")
	}
	if container, ok := initialize["container_dimensions"].(map[string]any); ok {
		add("container", "Room for an inline view", Works, compact(container), "")
	}

	if call, ok := report["tools_call"].(map[string]any); ok {
		add("tools_call", "A view's tool call reaches the server", answered(call["answered"] == true && call["reached_server"] == true), "", "")
	}
	if reads, ok := report["resources_read"].(map[string]any); ok {
		total, good := 0, 0
		for _, read := range reads {
			total++
			if r, ok := read.(map[string]any); ok && r["answered"] == true {
				good++
			}
		}
		status := Partly
		switch good {
		case total:
			status = Works
		case 0:
			status = NotHere
		}
		add("resources_read", "A view's resource reads are answered", status, fmt.Sprintf("%d of %d", good, total), "")
	}
	if sizes, ok := report["meta_size"].(map[string]any); ok {
		largest, failedAt := sizes["view_call_largest_kib"], sizes["view_call_failed_at_kib"]
		switch {
		case failedAt != nil:
			add("meta_kib", "Largest _meta a view's call carries", Partly, fmt.Sprintf("%v KiB", largest), fmt.Sprintf("lost at %v KiB", failedAt))
		case largest != nil:
			add("meta_kib", "Largest _meta a view's call carries", Works, fmt.Sprintf("%v KiB", largest), "the largest size tried")
		}
	}
	if context, ok := report["model_context"].(map[string]any); ok {
		add("model_context", "A view's context update is taken", answered(context["answered"] == true), "", "")
	}
	if image, ok := report["data_image"].(bool); ok {
		add("data_image", "A data: image draws", answered(image), "", "")
	}
	if network, ok := report["network"].(map[string]any); ok {
		unlisted, _ := network["unlisted_fetch"].(map[string]any)
		if unlisted["policy_violation"] != nil {
			add("csp_blocks", "An unlisted address is blocked by policy", Works, fmt.Sprint(unlisted["policy_violation"]), "")
		} else {
			add("csp_blocks", "An unlisted address is blocked by policy", NotHere, "", "no policy violation reported")
		}
	}
	return checks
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
