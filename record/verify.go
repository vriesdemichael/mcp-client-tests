package record

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Expected is what a client surface is expected to measure: kept in the
// repository, one file each, and changed only on purpose, in the change that
// changes the behaviour, so every difference is reviewed.
type Expected struct {
	Client  string `json:"client"`
	Version string `json:"version"`
	Surface string `json:"surface"`
	// Mode is how the client ran, as its driver says, such as Claude
	// Desktop's gateway mode: a signed-in mode of the same client can
	// measure otherwise. A file without one is not compared by it.
	Mode string `json:"mode,omitempty"`
	// Checks are the checks the surface measures, in the record's order.
	Checks []ExpectedCheck `json:"checks"`
}

// ExpectedCheck is one check's expected status, and value unless Match says
// the value varies from run to run.
type ExpectedCheck struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Status Status `json:"status"`
	Value  string `json:"value,omitempty"`
	// Match is "status" when only the status is compared, because the value
	// is not the same from one run to the next (stability says which).
	Match string `json:"match,omitempty"`
	// Note is what the record said of the check when it was accepted, such as
	// why it fails. It is for the reader and is never compared.
	Note string `json:"note,omitempty"`
}

// Difference is one way a run differs from what is expected.
type Difference struct {
	Client   string `json:"client"`
	Surface  string `json:"surface"`
	Check    string `json:"check,omitempty"`
	Label    string `json:"label,omitempty"`
	Expected string `json:"expected"`
	Got      string `json:"got"`
	// Evidence is the run's folder, which holds the logs, screenshots and the
	// text the views drew.
	Evidence string `json:"evidence,omitempty"`
}

func (d Difference) String() string {
	where := d.Client + " (" + d.Surface + ")"
	if d.Check != "" {
		where += " " + d.Check
	}
	if d.Label != "" {
		where += " [" + d.Label + "]"
	}
	return fmt.Sprintf("%s: expected %s, got %s", where, d.Expected, d.Got)
}

// ExpectedName is the file a client surface's expectations are kept in.
func ExpectedName(client, surface string) string {
	return client + "-" + surface + ".json"
}

// FoundRecord is a record and the run folder it was found in.
type FoundRecord struct {
	Record Record
	Dir    string
}

// FindRecords reads every records.json under the roots.
func FindRecords(roots ...string) ([]FoundRecord, error) {
	var found []FoundRecord
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || entry.Name() != "records.json" {
				return err
			}
			content, err := os.ReadFile(path) //nolint:gosec // reports the harness wrote
			if err != nil {
				return err
			}
			var records []Record
			if err := json.Unmarshal(content, &records); err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			for _, r := range records {
				found = append(found, FoundRecord{Record: r, Dir: filepath.Dir(path)})
			}
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return found, nil
}

// Verify compares a record with what is expected of its client surface.
func Verify(expected Expected, got Record, evidence string) []Difference {
	var out []Difference
	differ := func(check, label, want, have string) {
		out = append(out, Difference{Client: got.Client, Surface: got.Surface, Check: check, Label: label, Expected: want, Got: have, Evidence: evidence})
	}
	if expected.Version != got.Version {
		differ("", "client version", expected.Version, got.Version)
	}
	if expected.Mode != "" && expected.Mode != got.Mode {
		differ("", "client mode", expected.Mode, got.Mode)
	}
	have := map[string]Check{}
	for _, check := range got.Checks {
		have[check.ID] = check
	}
	wanted := map[string]bool{}
	for _, want := range expected.Checks {
		wanted[want.ID] = true
		check, ok := have[want.ID]
		if !ok {
			differ(want.ID, want.Label, describe(want.Status, want.Value), "no such check")
			continue
		}
		if check.Status != want.Status || (want.Match != "status" && check.Value != want.Value) {
			value := want.Value
			if want.Match == "status" {
				value = ""
			}
			differ(want.ID, want.Label, describe(want.Status, value), describe(check.Status, check.Value)+notePart(check.Note))
		}
	}
	for _, check := range got.Checks {
		if !wanted[check.ID] {
			differ(check.ID, check.Label, "no such check", describe(check.Status, check.Value)+notePart(check.Note))
		}
	}
	return out
}

func describe(status Status, value string) string {
	if value == "" {
		return string(status)
	}
	return string(status) + ": " + value
}

func notePart(note string) string {
	if note == "" {
		return ""
	}
	return " (" + note + ")"
}

// StaleNotes names the checks of a record that measure what is expected and
// whose note says something else than the expected file's (sameNote), or says
// something where the file has no note. It is no difference: accepting the run
// writes the run's note, and these are the notes that it writes.
func StaleNotes(expected Expected, got Record) []Difference {
	have := map[string]Check{}
	for _, check := range got.Checks {
		have[check.ID] = check
	}
	var stale []Difference
	for _, want := range expected.Checks {
		check, ok := have[want.ID]
		if !ok || check.Status != want.Status || (want.Match != "status" && check.Value != want.Value) || sameNote(want.Note, check.Note) {
			continue
		}
		stale = append(stale, Difference{Client: got.Client, Surface: got.Surface, Check: want.ID, Label: want.Label, Expected: want.Note, Got: check.Note})
	}
	return stale
}

// numbers are what varies in a note from run to run: a time, a count, a size.
var numbers = regexp.MustCompile("[0-9]+")

// sameNote is whether a run's note says what an expected file's note says,
// whatever its numbers. A run that gives no note says nothing against it.
func sameNote(was, now string) bool {
	return now == "" || numbers.ReplaceAllString(was, "0") == numbers.ReplaceAllString(now, "0")
}

// Accept makes the expectations of a record, keeping which checks an earlier
// expectation compared by status alone. A check that measures what the earlier
// expectation holds keeps its note too while the run's note says the same
// (sameNote), so that accepting a run changes only the rows that measured
// something else, or that the record now explains otherwise.
func Accept(got Record, earlier *Expected) Expected {
	before := map[string]ExpectedCheck{}
	if earlier != nil {
		for _, check := range earlier.Checks {
			before[check.ID] = check
		}
	}
	expected := Expected{Client: got.Client, Version: got.Version, Surface: got.Surface, Mode: got.Mode}
	for _, check := range got.Checks {
		want := ExpectedCheck{ID: check.ID, Label: check.Label, Status: check.Status, Value: check.Value, Note: check.Note}
		was := before[check.ID]
		if was.Match == "status" {
			want.Value, want.Match = "", "status"
		}
		if was.Note != "" && was.Status == want.Status && was.Value == want.Value && sameNote(was.Note, check.Note) {
			want.Note = was.Note
		}
		expected.Checks = append(expected.Checks, want)
	}
	return expected
}

// LoadExpected reads a client surface's expectations; ok is false when there
// are none yet.
func LoadExpected(dir, client, surface string) (Expected, bool, error) {
	content, err := os.ReadFile(filepath.Join(dir, ExpectedName(client, surface))) //nolint:gosec // the repository's own file
	if os.IsNotExist(err) {
		return Expected{}, false, nil
	}
	if err != nil {
		return Expected{}, false, err
	}
	var expected Expected
	if err := json.Unmarshal(content, &expected); err != nil {
		return Expected{}, false, fmt.Errorf("%s: %w", ExpectedName(client, surface), err)
	}
	return expected, true, nil
}

// Absent names each client surface that some runs hold and others do not,
// with how many runs lack it. A run in which a client recorded nothing has
// no checks to compare, so Unstable compares that surface among the runs
// that hold it.
func Absent(runs [][]Record) map[string]int {
	held := map[string]int{}
	for _, run := range runs {
		for _, r := range run {
			held[r.Column()]++
		}
	}
	absent := map[string]int{}
	for column, n := range held {
		if n < len(runs) {
			absent[column] = len(runs) - n
		}
	}
	return absent
}

// Unstable compares runs of the same client surfaces and names, per surface,
// the checks whose status or value was not the same in every run that holds
// the surface, with what each run measured.
func Unstable(runs [][]Record) map[string]map[string][]string {
	seen := map[string]map[string][]string{}
	held := map[string]int{}
	for _, run := range runs {
		for _, r := range run {
			column := r.Column()
			held[column]++
			if seen[column] == nil {
				seen[column] = map[string][]string{}
			}
			for _, check := range r.Checks {
				seen[column][check.ID] = append(seen[column][check.ID], describe(check.Status, check.Value))
			}
		}
	}
	unstable := map[string]map[string][]string{}
	for column, checks := range seen {
		for id, values := range checks {
			distinct := map[string]bool{}
			for _, v := range values {
				distinct[v] = true
			}
			if len(distinct) > 1 || len(values) != held[column] {
				if unstable[column] == nil {
					unstable[column] = map[string][]string{}
				}
				sorted := append([]string(nil), values...)
				sort.Strings(sorted)
				unstable[column][id] = sorted
			}
		}
	}
	return unstable
}

// Summary is the one line a verdict starts with.
func Summary(differences []Difference, surfaces int) string {
	if len(differences) == 0 {
		return fmt.Sprintf("clienttests verify: %d client surfaces as expected", surfaces)
	}
	byColumn := map[string]bool{}
	for _, d := range differences {
		byColumn[d.Client+" ("+d.Surface+")"] = true
	}
	columns := make([]string, 0, len(byColumn))
	for c := range byColumn {
		columns = append(columns, c)
	}
	sort.Strings(columns)
	return fmt.Sprintf("clienttests verify: %d difference(s) in %s", len(differences), strings.Join(columns, ", "))
}
