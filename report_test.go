package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReportWritesOnePageOfTheRunFolders(t *testing.T) {
	t.Parallel()
	out := filepath.Join(t.TempDir(), "report.html")
	if err := runReport([]string{"-expected", "record/testdata/report/expected", "-out", out, "record/testdata/report/runs"}); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(out) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"vscode 1.149.0 (chat)", "claude-code 2.1.337 (cli)", "1 difference", "data:image/png;base64,"} {
		if !strings.Contains(string(page), want) {
			t.Errorf("the report lacks %q", want)
		}
	}
	if err := runReport([]string{"-expected", "record/testdata/report/expected", "-out", out, t.TempDir()}); err == nil {
		t.Error("a folder without records gave a report")
	}
}
