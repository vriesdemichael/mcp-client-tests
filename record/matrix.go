package record

import (
	"fmt"
	"sort"
	"strings"
)

// Matrix writes the records side by side as Markdown: one column a client
// surface, one row a check, grouped as the checks are. A cell is the status,
// with the measured value where there is one.
func Matrix(records []Record) string {
	sort.SliceStable(records, func(i, j int) bool { return records[i].Column() < records[j].Column() })
	type row struct{ id, label, group string }
	var rows []row
	seen := map[string]bool{}
	cells := map[string]map[string]Check{}
	for _, record := range records {
		cells[record.Column()] = map[string]Check{}
		for _, check := range record.Checks {
			if !seen[check.ID] {
				seen[check.ID] = true
				rows = append(rows, row{check.ID, check.Label, check.Group})
			}
			cells[record.Column()][check.ID] = check
		}
	}
	// A check only a later column has, such as a timeout there, joins its
	// group's other rows rather than opening the group a second time.
	groupAt := map[string]int{}
	for _, r := range rows {
		if _, ok := groupAt[r.group]; !ok {
			groupAt[r.group] = len(groupAt)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return groupAt[rows[i].group] < groupAt[rows[j].group] })
	var out strings.Builder
	out.WriteString("| Client | Version | Surface | Mode | Run |\n|---|---|---|---|---|\n")
	for _, record := range records {
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s |\n", record.Client, record.Version, record.Surface, record.Mode, record.Date.Format("2006-01-02 15:04 UTC"))
	}
	group := ""
	for _, r := range rows {
		if r.group != group {
			group = r.group
			fmt.Fprintf(&out, "\n### %s\n\n| Check |", group)
			for _, record := range records {
				fmt.Fprintf(&out, " %s |", record.Column())
			}
			out.WriteString("\n|---|")
			for range records {
				out.WriteString("---|")
			}
			out.WriteString("\n")
		}
		fmt.Fprintf(&out, "| %s |", r.label)
		for _, record := range records {
			check, ok := cells[record.Column()][r.id]
			if !ok {
				out.WriteString(" - |")
				continue
			}
			fmt.Fprintf(&out, " %s |", cell(check))
		}
		out.WriteString("\n")
	}
	out.WriteString("\nworks: measured working. partly: some of it works. not here: measured absent. fails: the scenario broke. untested: not measured in this run. - : no such check for this client.\n")
	return out.String()
}

func cell(check Check) string {
	text := string(check.Status)
	if check.Value != "" {
		value := check.Value
		if len(value) > 60 {
			value = cutRunes(value, 57) + "..."
		}
		text += ": " + value
	}
	if check.Note != "" {
		text += " (" + check.Note + ")"
	}
	return strings.ReplaceAll(text, "|", "\\|")
}
