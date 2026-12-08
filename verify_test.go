package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

func TestSameStatusComparesStatusesOnly(t *testing.T) {
	t.Parallel()
	if !sameStatus([]string{"works: diagnose_check x11", "works: diagnose_check x12"}) {
		t.Error("two values of one status counted as different statuses")
	}
	if sameStatus([]string{"untested", "works: inline"}) {
		t.Error("untested and works counted as one status")
	}
}

// Accepting a run of another client version is the other way a pin moves
// into the expected files, after pins set or pins bump: in a folder that
// keeps a history, the file of the version it leaves is kept there first, as
// it was. A run of the same version keeps nothing, and a folder without a
// history gets none.
func TestAcceptKeepsTheOldVersionsResultsInTheHistory(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	expected := filepath.Join(folder, "expected")
	if err := os.MkdirAll(expected, 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"client": "vscode", "version": "1.149.0", "surface": "chat", "checks": []}` + "\n"
	sameVersion := `{"client": "vscode", "version": "1.150.0", "surface": "agents", "checks": []}` + "\n"
	write := func() {
		t.Helper()
		for name, content := range map[string]string{"vscode-chat.json": old, "vscode-agents.json": sameVersion} {
			if err := os.WriteFile(filepath.Join(expected, name), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	run := func(surface string) record.FoundRecord {
		return record.FoundRecord{Dir: "out/vscode", Record: record.Record{Client: "vscode", Version: "1.150.0", Surface: surface, Mode: "scripted model",
			Checks: []record.Check{{ID: "host.container", Label: "Room for an inline view", Status: record.Works, Value: `{"width":902}`}}}}
	}
	found := []record.FoundRecord{run("chat"), run("agents")}

	// Without a history folder, nothing is kept.
	write()
	if err := acceptAll(expected, found); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "history")); !os.IsNotExist(err) {
		t.Errorf("a folder without a history got one: %v", err)
	}

	write()
	if err := os.MkdirAll(filepath.Join(folder, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := acceptAll(expected, found); err != nil {
		t.Fatal(err)
	}
	kept, err := os.ReadFile(filepath.Join(folder, "history", "vscode", "1.149.0", "vscode-chat.json"))
	if err != nil || string(kept) != old {
		t.Errorf("the history keeps %q (%v), want the 1.149.0 file as it was", kept, err)
	}
	files, err := record.LoadHistory(filepath.Join(folder, "history"))
	if err != nil || len(files) != 1 {
		t.Errorf("the history holds %+v (%v), want the 1.149.0 file alone: the agents file was of the run's version", files, err)
	}
	accepted, ok, err := record.LoadExpected(expected, "vscode", "chat")
	if err != nil || !ok || accepted.Version != "1.150.0" || accepted.Mode != "scripted model" {
		t.Errorf("the expected file is %+v (%v), want the run's version and mode", accepted, err)
	}
	if content, _ := os.ReadFile(filepath.Join(expected, "vscode-chat.json")); !strings.Contains(string(content), `"mode": "scripted model"`) {
		t.Errorf("the expected file names no mode:\n%s", content)
	}
}
