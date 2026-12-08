package main

// The client check's results: what the saved reports add up to, grouped by
// the client, the host the view met, and the month, at /results.json and as
// a page at /results. The summary holds counts and dates alone: no run id,
// no browser and no answer of one person, which stay in the reports folder.

import (
	_ "embed"
	"encoding/json"
	"html/template"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// resultsShape names the summary's shape, for a reader that takes it in.
const resultsShape = "mcp-client-tests/client-check-results"

//go:embed results.html
var resultsPage string

var resultsTemplate = template.Must(template.New("results").Parse(resultsPage))

// Results is the summary of every saved report.
type Results struct {
	Shape        string        `json:"shape"`
	ShapeVersion int           `json:"shape_version"`
	MadeAt       time.Time     `json:"made_at"`
	Groups       []ResultGroup `json:"groups"`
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

// summarize adds up the reports in the folder.
func (s *checkStore) summarize() (Results, error) {
	files, err := filepath.Glob(filepath.Join(s.dir, "*.json"))
	if err != nil {
		return Results{}, err
	}
	groups := map[string]*ResultGroup{}
	for _, file := range files {
		data, err := os.ReadFile(file) //nolint:gosec // the reports folder
		if err != nil {
			continue
		}
		var saved SavedReport
		if json.Unmarshal(data, &saved) != nil || saved.Report == nil {
			continue
		}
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
	out := Results{Shape: resultsShape, ShapeVersion: 1, MadeAt: time.Now().UTC(), Groups: []ResultGroup{}}
	for _, group := range groups {
		out.Groups = append(out.Groups, *group)
	}
	sort.Slice(out.Groups, func(i, j int) bool {
		a, b := out.Groups[i], out.Groups[j]
		if a.Month != b.Month {
			return a.Month > b.Month
		}
		if a.Client != b.Client {
			return a.Client < b.Client
		}
		return a.Host < b.Host
	})
	return out, nil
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
	_ = resultsTemplate.Execute(w, results)
}
