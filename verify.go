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

	"github.com/vriesdemichael/bitbucket-data-center-cli/tools/clienttests/record"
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
	var differences []record.Difference
	for _, f := range found {
		expected, ok, err := record.LoadExpected(*dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return err
		}
		if !ok {
			differences = append(differences, record.Difference{Client: f.Record.Client, Surface: f.Record.Surface,
				Expected: "an expected file " + filepath.Join(*dir, record.ExpectedName(f.Record.Client, f.Record.Surface)),
				Got:      "none", Evidence: f.Dir})
			continue
		}
		differences = append(differences, record.Verify(expected, f.Record, f.Dir)...)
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
			fmt.Printf("A difference is a change of behaviour: fix it, or, when it is meant, accept it with\n  go run ./tools/clienttests verify -accept -expected %s %s\nand say why in the change.\n", *dir, strings.Join(roots, " "))
		}
	}
	if len(differences) > 0 {
		return errDiffers
	}
	return nil
}

func acceptAll(dir string, found []record.FoundRecord) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, f := range found {
		earlier, ok, err := record.LoadExpected(dir, f.Record.Client, f.Record.Surface)
		if err != nil {
			return err
		}
		var previous *record.Expected
		if ok {
			previous = &earlier
		}
		encoded, err := json.MarshalIndent(record.Accept(f.Record, previous), "", "  ")
		if err != nil {
			return err
		}
		path := filepath.Join(dir, record.ExpectedName(f.Record.Client, f.Record.Surface))
		if err := os.WriteFile(path, append(encoded, '\n'), 0o644); err != nil { //nolint:gosec // a file of the repository
			return err
		}
		fmt.Println("wrote " + path)
	}
	return nil
}

// runStability compares several runs of the same clients, each a folder of
// records, and names the checks that did not measure the same every time:
// those must be compared by status alone, or fixed, before they gate.
func runStability(args []string) error {
	flags := flag.NewFlagSet("stability", flag.ExitOnError)
	_ = flags.Parse(args)
	if flags.NArg() < 2 {
		return errors.New("usage: clienttests stability <run folder> <run folder> [more run folders]")
	}
	var runs [][]record.Record
	for _, root := range flags.Args() {
		found, err := record.FindRecords(root)
		if err != nil {
			return err
		}
		var records []record.Record
		for _, f := range found {
			records = append(records, f.Record)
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
	return fmt.Errorf("%d client surface(s) measured differently from run to run", len(unstable))
}
