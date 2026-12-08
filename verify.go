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
	summary := record.Summary(differences, len(found))
	if *asJSON {
		encoded, err := json.MarshalIndent(map[string]any{"pass": len(differences) == 0, "summary": summary, "differences": differences}, "", "  ")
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
	}
	if len(differences) > 0 {
		return errDiffers
	}
	return nil
}

// judge compares each record with the expected file of its client surface
// in dir; a surface with no expected file is a difference too.
func judge(dir string, found []record.FoundRecord) ([]record.Difference, error) {
	return judgeAdjusted(dir, found, nil)
}

// judgeAdjusted is judge with each expected file changed by adjust, when
// adjust is not nil, before the comparison. The drift check moves the
// client's version in it this way.
func judgeAdjusted(dir string, found []record.FoundRecord, adjust func(*record.Expected)) ([]record.Difference, error) {
	var differences []record.Difference
	for _, f := range found {
		expected, ok, err := record.LoadExpected(dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return nil, err
		}
		if ok && adjust != nil {
			adjust(&expected)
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
// images (record.KeepsImages), a surface whose client version changes, or
// that had no expected file, gets the image of its run (replaceImage).
func acceptAll(dir string, found []record.FoundRecord) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	keep, images := record.KeepsHistory(dir), record.KeepsImages(dir)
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
		// A surface's image changes with its client version; otherwise only
		// `clienttests images` writes it.
		if images && (previous == nil || previous.Version != f.Record.Version) {
			if err := replaceImage(dir, f, previous, keep); err != nil {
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

// replaceImage writes a client surface's image from its run into the
// consumer folder's images, at one pixel to a CSS pixel (record.KeptImage).
// When earlier is the expected file of another version and the folder keeps
// a history, the image it replaces is kept beside that file in the history
// first. A run that holds no image of the surface leaves it none.
func replaceImage(dir string, f record.FoundRecord, earlier *record.Expected, keepHistory bool) error {
	current := filepath.Join(record.ImagesFolder(dir), record.ImageName(f.Record.Client, f.Record.Surface))
	old, err := os.ReadFile(current) //nolint:gosec // a file of the repository
	switch {
	case err == nil && earlier != nil && earlier.Version != f.Record.Version && keepHistory:
		kept := record.HistoryImagePath(record.HistoryFolder(dir), earlier.Client, earlier.Version, earlier.Surface)
		if err := os.MkdirAll(filepath.Dir(kept), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(kept, old, 0o644); err != nil { //nolint:gosec // a file of the repository
			return err
		}
		fmt.Println("kept " + kept)
	case err != nil && !errors.Is(err, os.ErrNotExist):
		return err
	}
	source, ok := record.RunImage(f)
	if !ok {
		if err := os.Remove(current); err == nil {
			fmt.Printf("removed %s: the run holds no image of the view whose report the host rows come from\n", current)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if err := record.WriteKeptImage(source, current); err != nil {
		return err
	}
	fmt.Println("wrote " + current)
	return nil
}

// runImages writes the image of each client surface of a run into the
// consumer folder's images (replaceImage), for a run that measured what the
// surface's expected file holds, version included, so a picture never
// stands beside results it did not come from. A surface that differs keeps
// its image, and the command fails and names it; one whose run holds no
// image of the view keeps its image too. It is how the images are
// first written, and how they are written anew without a change of client
// version, such as after a change of the probe's page.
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
		// A run whose driver took no image of the view says nothing new
		// about the picture, so the one the surface has stays.
		if _, ok := record.RunImage(f); !ok {
			if f.Record.ReportScenario != "" {
				fmt.Printf("%s (%s): %s holds no image of the view of %s, so its image stays as it is\n", f.Record.Client, f.Record.Surface, f.Dir, f.Record.ReportScenario)
			}
			continue
		}
		if err := replaceImage(*dir, f, nil, false); err != nil {
			return err
		}
	}
	if len(refused) > 0 {
		return fmt.Errorf("no image written for %s; run verify to see the differences", strings.Join(refused, "; "))
	}
	return nil
}

// runStability compares several runs of the same clients, each a folder of
// records, and names the checks that did not measure the same every time:
// those must be compared by status alone, or fixed, before they gate.
func runStability(args []string) error {
	flags := flag.NewFlagSet("stability", flag.ExitOnError)
	mark := flags.String("mark", "", "a folder of expected files: mark each check that measured differently to be compared by status alone")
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
	if len(unstable) == 0 {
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
