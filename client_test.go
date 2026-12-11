package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// A client's container drives what the run can serve, with the variables
// filled, and finds the relay where the client looks for it.
func TestPrepareWritesWhatTheDriverReads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "clienttests.json")
	config := `{"server": "acme", "scenarios": [
		{"name": "card", "title": "a card", "messages": ["SCRIPT_show{\"id\":${PR_ID}}"]},
		{"name": "backend", "title": "needs the backend", "needs": ["backend"], "messages": ["SCRIPT_list"]}]}`
	if err := os.WriteFile(configPath, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	into := filepath.Join(dir, "opt")
	environ := []string{"PATH=/bin", "CLIENTTESTS_RELAY=server:7000", "CLIENTTESTS_VAR_PR_ID=7"}

	filled, skipped, err := prepare(configPath, nil, environ, into)
	if err != nil {
		t.Fatal(err)
	}
	if len(filled.Scenarios) != 2 || len(skipped) != 1 || skipped[0].Name != "backend" {
		t.Errorf("filled %d scenarios and skipped %v, want both filled and the backend's skipped", len(filled.Scenarios), skipped)
	}
	var driven record.Config
	content, err := os.ReadFile(filepath.Join(into, "clienttests.json"))
	if err == nil {
		err = json.Unmarshal(content, &driven)
	}
	if err != nil {
		t.Fatal(err)
	}
	if len(driven.Scenarios) != 1 || driven.Scenarios[0].Messages[0] != `SCRIPT_show{"id":7}` {
		t.Errorf("the driver reads %+v, want the card alone with its id filled", driven.Scenarios)
	}
	if relay, err := os.ReadFile(filepath.Join(into, "relay")); err != nil || string(relay) != "server:7000\n" {
		t.Errorf("relay file %q, %v", relay, err)
	}

	if _, skipped, err := prepare(configPath, []string{"backend"}, environ, into); err != nil || len(skipped) != 0 {
		t.Errorf("with the backend: skipped %v, %v", skipped, err)
	}
	if _, _, err := prepare(configPath, nil, []string{"CLIENTTESTS_VAR_PR_ID=7"}, into); err == nil || !strings.Contains(err.Error(), "CLIENTTESTS_RELAY") {
		t.Errorf("no relay: %v", err)
	}
	if _, _, err := prepare(configPath, nil, []string{"CLIENTTESTS_RELAY=server:7000"}, into); err == nil || !strings.Contains(err.Error(), "${PR_ID}") {
		t.Errorf("a variable left unfilled: %v", err)
	}
	backendOnly := filepath.Join(dir, "backend-only.json")
	if err := os.WriteFile(backendOnly, []byte(`{"server": "acme", "scenarios": [
		{"name": "backend", "title": "needs the backend", "needs": ["backend"], "messages": ["SCRIPT_show{\"id\":${PR_ID}}"]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, skipped, err := prepare(backendOnly, nil, []string{"CLIENTTESTS_RELAY=server:7000"}, into); err != nil || len(skipped) != 1 {
		t.Errorf("a skipped scenario's unfilled variable: skipped %v, %v", skipped, err)
	}
}

func TestVarsOfReadsTheirPrefix(t *testing.T) {
	t.Parallel()
	got := varsOf([]string{"CLIENTTESTS_VAR_PR_ID=7", "CLIENTTESTS_VAR_URL=http://a=b", "CLIENTTESTS_VAR_=x", "CLIENTTESTS_RELAY=s:1", "PR_ID=9"})
	if len(got) != 2 || got["PR_ID"] != "7" || got["URL"] != "http://a=b" {
		t.Errorf("varsOf: %v", got)
	}
}

// A surface the consumer expects and the driver never reached is a
// difference; another client's expected surfaces are not this run's.
func TestUnrecordedSurfacesAreDifferences(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, e := range []record.Expected{{Client: "vscode", Surface: "chat"}, {Client: "vscode", Surface: "agents"}, {Client: "codex", Surface: "chat"}} {
		content, err := json.Marshal(e)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, record.ExpectedName(e.Client, e.Surface)), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := unrecordedSurfaces(dir, "vscode", []record.Record{{Client: "vscode", Surface: "chat"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Surface != "agents" {
		t.Errorf("differences %v, want the agents surface alone", got)
	}
	if got, err := unrecordedSurfaces(filepath.Join(dir, "none"), "vscode", nil); err != nil || len(got) != 0 {
		t.Errorf("no expected folder: %v, %v", got, err)
	}
}

// The run's folder is a mount: what it holds goes, the folder stays.
func TestEmptyFolderKeepsTheFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "calibrate"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tap.jsonl"), []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := emptyFolder(dir); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Errorf("left %v, %v", entries, err)
	}
}

// A container that ran before is started again by `docker compose up`, with
// the earlier run's profile and temporary files: the driver's home is new,
// and nothing of the earlier run is beside it.
func TestNewHomeLeavesNothingOfAnEarlierRun(t *testing.T) {
	t.Parallel()
	scratch := t.TempDir()
	for range 2 {
		home, err := newHome(scratch)
		if err != nil {
			t.Fatal(err)
		}
		if home != filepath.Join(scratch, "home") {
			t.Errorf("the home is %s", home)
		}
		entries, err := os.ReadDir(scratch)
		if err != nil || len(entries) != 1 || entries[0].Name() != "home" {
			t.Errorf("the scratch folder holds %v, %v", entries, err)
		}
		if left, err := os.ReadDir(home); err != nil || len(left) != 0 {
			t.Errorf("the new home holds %v, %v", left, err)
		}
		// What a run leaves: a profile, a display's lock, a temporary folder.
		for _, file := range []string{filepath.Join(home, ".codex", "config.toml"), filepath.Join(scratch, ".X99-lock"), filepath.Join(scratch, "vscode-abc", "data", "settings.json")} {
			if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte("left\n"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
