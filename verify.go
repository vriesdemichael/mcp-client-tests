package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// errDiffers is the verdict when a run differs from what is expected.
var errDiffers = errors.New("the clients do not measure what is expected")

// runVerify compares every record found under the roots with the expected
// file of its client surface. With -accept it writes those files from the
// records instead, for a change of behaviour that is meant.
func runVerify(args []string) error {
	flags := flag.NewFlagSet("verify", flag.ExitOnError)
	dir := flags.String("expected", "tests/clients/expected", "the folder of expected files, one a client surface")
	accept := flags.Bool("accept", false, "write the expected files from the records, for a change that is meant")
	asJSON := flags.Bool("json", false, "print the verdict as JSON")
	_ = flags.Parse(args)
	roots := flags.Args()
	if len(roots) == 0 {
		roots = []string{".tmp/clienttests"}
	}
	found, err := record.FindRecords(roots...)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return fmt.Errorf("no records.json under %s: run the clients first", strings.Join(roots, ", "))
	}
	if *accept {
		return acceptAll(*dir, found)
	}
	differences, err := judge(*dir, found)
	if err != nil {
		return err
	}
	stale, err := staleNotes(*dir, found)
	if err != nil {
		return err
	}
	summary := record.Summary(differences, len(found))
	if *asJSON {
		encoded, err := json.MarshalIndent(map[string]any{"pass": len(differences) == 0, "summary": summary, "differences": differences, "stale_notes": stale}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(encoded))
	} else {
		fmt.Println(summary)
		for _, d := range differences {
			fmt.Println("  " + d.String())
			if d.Evidence != "" {
				fmt.Println("    evidence: " + d.Evidence)
			}
		}
		if len(differences) > 0 {
			fmt.Printf("A difference is a change of behaviour: fix it, or, when it is meant, accept it with\n  clienttests verify -accept -expected %s %s\nand say why in the change.\n", *dir, strings.Join(roots, " "))
		}
		printStaleNotes(stale)
	}
	if len(differences) > 0 {
		return errDiffers
	}
	return nil
}

// staleNotes names, for the records whose surface has an expected file in dir,
// each check that measures what is expected and that the run explains
// otherwise than the file does.
func staleNotes(dir string, found []record.FoundRecord) ([]record.Difference, error) {
	stale := []record.Difference{}
	for _, f := range found {
		expected, ok, err := record.LoadExpected(dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return nil, err
		}
		if ok {
			stale = append(stale, record.StaleNotes(expected, f.Record)...)
		}
	}
	return stale, nil
}

// printStaleNotes says which notes of a run the expected files lack or word
// otherwise. It is information: the verdict stands without it.
func printStaleNotes(stale []record.Difference) {
	if len(stale) == 0 {
		return
	}
	fmt.Printf("The run gives %d note(s) that the expected files lack or word otherwise, which is no difference. verify -accept writes the run's notes:\n", len(stale))
	for _, s := range stale {
		fmt.Println(staleNoteLine(s))
	}
}

// staleNoteMark starts each line that names a stale note. The action finds
// the lines in a client's log by it, for the job summary (action.yml).
const staleNoteMark = "  note: "

func staleNoteLine(s record.Difference) string {
	file := "the file has none"
	if s.Expected != "" {
		file = fmt.Sprintf("the file says %q", s.Expected)
	}
	return fmt.Sprintf("%s%s (%s) %s [%s]: %s, the run says %q", staleNoteMark, s.Client, s.Surface, s.Check, s.Label, file, s.Got)
}

// judge compares each record with the expected file of its client surface
// in dir; a surface with no expected file is a difference too.
func judge(dir string, found []record.FoundRecord) ([]record.Difference, error) {
	return judgeAdjusted(dir, found, nil)
}

// judgeAdjusted is judge with each expected file changed by adjust, when
// adjust is not nil, before it is compared with its record. The drift check moves the
// client's version in it this way.
func judgeAdjusted(dir string, found []record.FoundRecord, adjust func(*record.Expected, record.Record)) ([]record.Difference, error) {
	var differences []record.Difference
	for _, f := range found {
		expected, ok, err := record.LoadExpected(dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return nil, err
		}
		if ok && adjust != nil {
			adjust(&expected, f.Record)
		}
		if !ok {
			differences = append(differences, record.Difference{Client: f.Record.Client, Surface: f.Record.Surface,
				Expected: "an expected file " + filepath.Join(dir, record.ExpectedName(f.Record.Client, f.Record.Surface)),
				Got:      "none", Evidence: f.Dir})
			continue
		}
		differences = append(differences, record.Verify(expected, f.Record, f.Dir)...)
	}
	return differences, nil
}

// acceptAll writes the expected file of each record. In a consumer folder
// that keeps a history (record.KeepsHistory), an expected file of another
// client version than the record's is kept there first, as it was, so the
// results of the version the client moved away from stay. In one that keeps
// pictures (record.KeepsImages), a surface whose client version changes, or
// that had no expected file, gets the pictures of its run (movedPictures).
func acceptAll(dir string, found []record.FoundRecord) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	keep, images := record.KeepsHistory(dir), record.KeepsImages(dir)
	var config record.Config
	if images {
		var err error
		if config, err = folderConfig(dir); err != nil {
			return err
		}
	}
	for _, f := range found {
		earlier, ok, err := record.LoadExpected(dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return err
		}
		path := filepath.Join(dir, record.ExpectedName(f.Record.Client, f.Record.Surface))
		var previous *record.Expected
		if ok {
			previous = &earlier
			if keep && earlier.Version != f.Record.Version {
				content, err := os.ReadFile(path) //nolint:gosec // a file of the repository
				if err != nil {
					return err
				}
				kept, err := record.KeepInHistory(dir, earlier, content)
				if err != nil {
					return err
				}
				fmt.Println("kept " + kept)
			}
		}
		// A surface's pictures change with its client version; otherwise only
		// `clienttests images` writes them.
		if images && (previous == nil || previous.Version != f.Record.Version) {
			old := ""
			if previous != nil {
				old = previous.Version
			}
			changes, err := movedPictures(dir, f.Record.Client, f.Record.Surface, old, keep, &f, config)
			if err != nil {
				return err
			}
			if err := applyChanges(changes, os.Stdout); err != nil {
				return err
			}
		}
		encoded, err := json.MarshalIndent(record.Accept(f.Record, previous), "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil { //nolint:gosec // a file of the repository
			return err
		}
		fmt.Println("wrote " + path)
	}
	return nil
}

// runImages writes the pictures of each client surface of a run into the
// consumer folder's images (refreshedPictures), for a run that measured what
// the surface's expected file holds, version included, so a picture never
// stands beside results it did not come from. A surface that differs keeps
// its pictures, and the command fails and names it; a picture that the run
// does not give stays as it is. It is how the pictures are first written,
// and how they are written anew without a change of client version, such as
// after a change of the probe's page.
func runImages(args []string) error {
	flags := flag.NewFlagSet("images", flag.ExitOnError)
	dir := flags.String("expected", "tests/clients/expected", "the folder of expected files, beside which images/ is")
	_ = flags.Parse(args)
	if flags.NArg() == 0 {
		return errors.New("usage: clienttests images -expected E RUN [RUN]")
	}
	if !record.KeepsImages(*dir) {
		return fmt.Errorf("%s has no folder beside it to keep images in: make %s first", *dir, record.ImagesFolder(*dir))
	}
	config, err := folderConfig(*dir)
	if err != nil {
		return err
	}
	found, err := record.FindRecords(flags.Args()...)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return fmt.Errorf("no records.json under %s: run the clients first", strings.Join(flags.Args(), ", "))
	}
	var refused []string
	for _, f := range found {
		differences, err := judge(*dir, []record.FoundRecord{f})
		if err != nil {
			return err
		}
		if len(differences) > 0 {
			refused = append(refused, fmt.Sprintf("%s (%s): %d difference(s) from its expected file", f.Record.Client, f.Record.Surface, len(differences)))
			continue
		}
		changes, err := refreshedPictures(*dir, f, config)
		if err != nil {
			return err
		}
		if err := applyChanges(changes, os.Stdout); err != nil {
			return err
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("no picture written for %s; run verify to see the differences", strings.Join(refused, "; "))
	}
	return nil
}

// runStability compares several runs of the same clients, each a folder of
// records, and names the checks that did not measure the same every time:
// those must be compared by status alone, or fixed, before they gate.
func runStability(args []string) error {
	flags := flag.NewFlagSet("stability", flag.ExitOnError)
	mark := flags.String("mark", "", "a folder of expected files: mark each check that measured differently to be compared by status alone")
	expectedDir := flags.String("expected", "", "a folder of expected files: leave out each check that they compare by status alone and whose status was the same in every run")
	_ = flags.Parse(args)
	if flags.NArg() < 2 {
		return errors.New("usage: clienttests stability <run folder> <run folder> [more run folders]")
	}
	var runs [][]record.Record
	surfaces := map[string][2]string{}
	for _, root := range flags.Args() {
		found, err := record.FindRecords(root)
		if err != nil {
			return err
		}
		var records []record.Record
		for _, f := range found {
			records = append(records, f.Record)
			surfaces[f.Record.Column()] = [2]string{f.Record.Client, f.Record.Surface}
		}
		runs = append(runs, records)
	}
	unstable := record.Unstable(runs)
	if *expectedDir != "" {
		known, err := leaveOutStatusOnly(*expectedDir, unstable, surfaces, len(runs))
		if err != nil {
			return err
		}
		if known > 0 {
			fmt.Printf("%d check(s) varied in value only, and the expected files compare them by status\n", known)
		}
	}
	absent := record.Absent(runs)
	missing := make([]string, 0, len(absent))
	for column := range absent {
		missing = append(missing, column)
	}
	sort.Strings(missing)
	for _, column := range missing {
		fmt.Printf("%s: no record in %d of %d runs, so compared among the others\n", column, absent[column], len(runs))
	}
	if len(unstable) == 0 {
		if len(absent) > 0 {
			return fmt.Errorf("%d client surface(s) recorded nothing in some runs; every check measured the same in the runs that hold them", len(absent))
		}
		fmt.Printf("clienttests stability: every check measured the same in all %d runs\n", len(runs))
		return nil
	}
	columns := make([]string, 0, len(unstable))
	for column := range unstable {
		columns = append(columns, column)
	}
	sort.Strings(columns)
	for _, column := range columns {
		ids := make([]string, 0, len(unstable[column]))
		for id := range unstable[column] {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			fmt.Printf("%s %s: %s\n", column, id, strings.Join(unstable[column][id], " | "))
		}
	}
	if *mark != "" {
		return markStatusOnly(*mark, unstable, surfaces)
	}
	return fmt.Errorf("%d client surface(s) measured differently from run to run", len(unstable))
}

// leaveOutStatusOnly takes out of unstable each check that the expected files
// compare by status alone and whose status was the same in every run: its
// value is known to vary. It gives how many it took out.
func leaveOutStatusOnly(dir string, unstable map[string]map[string][]string, surfaces map[string][2]string, runs int) (int, error) {
	known := 0
	for column, checks := range unstable {
		surface := surfaces[column]
		expected, ok, err := record.LoadExpected(dir, surface[0], surface[1])
		if err != nil {
			return 0, err
		}
		if !ok {
			continue
		}
		byStatus := map[string]bool{}
		for _, check := range expected.Checks {
			byStatus[check.ID] = check.Match == "status"
		}
		for id, values := range checks {
			if byStatus[id] && len(values) == runs && sameStatus(values) {
				delete(checks, id)
				known++
			}
		}
		if len(checks) == 0 {
			delete(unstable, column)
		}
	}
	return known, nil
}

// markStatusOnly has the expected files compare the unstable checks by
// status alone. A check whose status itself varied is not marked: it needs a
// fix, not a looser comparison.
func markStatusOnly(dir string, unstable map[string]map[string][]string, surfaces map[string][2]string) error {
	var notMarked []string
	for column, checks := range unstable {
		surface := surfaces[column]
		expected, ok, err := record.LoadExpected(dir, surface[0], surface[1])
		if err != nil {
			return err
		}
		if !ok {
			return fmt.Errorf("no expected file for %s: accept a run first", column)
		}
		for id, values := range checks {
			if !sameStatus(values) {
				notMarked = append(notMarked, column+" "+id)
				continue
			}
			for i := range expected.Checks {
				if expected.Checks[i].ID == id {
					expected.Checks[i].Match, expected.Checks[i].Value = "status", ""
				}
			}
		}
		encoded, err := json.MarshalIndent(expected, "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, record.ExpectedName(surface[0], surface[1]))
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil { //nolint:gosec // a file of the repository
			return err
		}
		fmt.Println("marked in " + path)
	}
	if len(notMarked) > 0 {
		sort.Strings(notMarked)
		return fmt.Errorf("these changed status from run to run and need a fix, not a mark: %s", strings.Join(notMarked, ", "))
	}
	return nil
}

// sameStatus reports whether every value measured has the same status.
func sameStatus(values []string) bool {
	first, _, _ := strings.Cut(values[0], ":")
	for _, v := range values[1:] {
		if status, _, _ := strings.Cut(v, ":"); status != first {
			return false
		}
	}
	return true
}
