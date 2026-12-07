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
}

func TestVarsOfReadsTheirPrefix(t *testing.T) {
	t.Parallel()
	got := varsOf([]string{"CLIENTTESTS_VAR_PR_ID=7", "CLIENTTESTS_VAR_URL=http://a=b", "CLIENTTESTS_VAR_=x", "CLIENTTESTS_RELAY=s:1", "PR_ID=9"})
	if len(got) != 2 || got["PR_ID"] != "7" || got["URL"] != "http://a=b" {
		t.Errorf("varsOf: %v", got)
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
