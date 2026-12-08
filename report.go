package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// runReport writes one HTML page of every records.json under the run
// folders: each client surface's verdict against the expected files, and
// each scenario's screenshot, the text its views drew and its checks, with
// the screenshots inside the page, so it opens from a downloaded artifact.
func runReport(args []string) error {
	flags := flag.NewFlagSet("report", flag.ExitOnError)
	dir := flags.String("expected", "tests/clients/expected", "the folder of expected files, one a client surface")
	out := flags.String("out", "report.html", "the HTML file to write")
	_ = flags.Parse(args)
	if flags.NArg() == 0 {
		return errors.New("usage: clienttests report -expected E -out report.html <run folder> [more run folders]")
	}
	found, err := record.FindRecords(flags.Args()...)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		return errors.New("no records.json under the run folders: run the clients first")
	}
	differences, err := judge(*dir, found)
	if err != nil {
		return err
	}
	file, err := os.Create(*out) //nolint:gosec // the report the caller asked for
	if err != nil {
		return err
	}
	buffered := bufio.NewWriter(file)
	if err := record.Report(buffered, found, differences, time.Now()); err != nil {
		_ = file.Close()
		return err
	}
	if err := buffered.Flush(); err != nil {
		_ = file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	info, err := os.Stat(*out)
	if err != nil {
		return err
	}
	fmt.Printf("wrote %s: %d client surfaces, %.1f MiB\n", *out, len(found), float64(info.Size())/(1<<20))
	return nil
}
