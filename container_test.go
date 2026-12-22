package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// A run that cannot go on accounts each scenario that did not run, by its
// name alone, in every surface that is left.
func TestTheRestOfARunIsAccountedByScenario(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	config, account := filepath.Join(dir, "clienttests.json"), filepath.Join(dir, "driver.json")
	if err := os.WriteFile(config, []byte(`{"server":"notes","scenarios":[
		{"name":"first","title":"t","steps":[{"call":{"tool":"show","say":"Which notes are there?","answer":"These."}}]},
		{"name":"second","title":"t","steps":[{"call":{"tool":"show","say":"Show me the notes of today"}},{"press":{"button":"Edit it"}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	const start = "2026-01-01T00:00:00Z"
	for _, args := range [][]string{
		{"init", "-client", "claude-desktop"},
		{"add", "-name", "first", "-surface", "chat", "-start", start},
		{"rest", "-config", config, "-surface", "chat,code", "-start", start, "-status", "failed", "-note", "layout drift at: composer"},
	} {
		if err := runAccount(append([]string{args[0], "-file", account}, args[1:]...)); err != nil {
			t.Fatalf("%v: %v", args, err)
		}
	}
	content, err := os.ReadFile(account) //nolint:gosec // the test's own file
	if err != nil {
		t.Fatal(err)
	}
	var got record.Account
	if err := json.Unmarshal(content, &got); err != nil {
		t.Fatal(err)
	}
	var held []string
	for _, r := range got.Scenarios {
		held = append(held, r.Name+" "+r.Surface+" "+r.Status+" "+r.Note)
	}
	want := []string{"first chat answered ", "second chat failed layout drift at: composer",
		"first code failed layout drift at: composer", "second code failed layout drift at: composer"}
	if !slices.Equal(held, want) {
		t.Errorf("the account holds %q, want %q", held, want)
	}
}
