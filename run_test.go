package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

func TestFillPutsEachValueInPlace(t *testing.T) {
	t.Parallel()
	config := record.Config{Server: "mattermost", Scenarios: []record.Scenario{{
		Name:     "thread",
		Messages: []string{`SCRIPT_show{"post_id":"${ROOT_POST_ID}"}`},
		Expect:   []record.Expectation{{Label: "root", Path: "root_id", Equals: "${ROOT_POST_ID}"}},
	}}}
	filled, err := fill(config, map[string]string{"ROOT_POST_ID": "k3x9q"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := filled.Scenarios[0].Messages[0]; got != `SCRIPT_show{"post_id":"k3x9q"}` {
		t.Errorf("message %q", got)
	}
	if got := filled.Scenarios[0].Expect[0].Equals; got != "k3x9q" {
		t.Errorf("expectation %v", got)
	}
	if _, err := fill(config, map[string]string{"ROOT_POST_ID": `abc"1`}, nil); err == nil {
		t.Error("a value with a quote was put in place")
	}
	if _, err := fill(config, nil, nil); err == nil || !strings.Contains(err.Error(), "${ROOT_POST_ID}") {
		t.Errorf("an unfilled variable gave %v", err)
	}
}

// A scenario the run will skip needs no value: what it needs, such as a
// backend's seeded ids, is not there.
func TestFillLeavesASkippedScenarioAlone(t *testing.T) {
	t.Parallel()
	config := record.Config{Server: "bb", Scenarios: []record.Scenario{
		{Name: "offline", Messages: []string{"SCRIPT diagnose {}"}},
		{Name: "pull_request", Needs: []string{"bitbucket"}, Messages: []string{`SCRIPT_show{"id":${PR_ID}}`}},
	}}
	filled, err := fill(config, nil, nil)
	if err != nil {
		t.Fatalf("a skipped scenario's variable failed the run: %v", err)
	}
	if got := filled.Scenarios[1].Messages[0]; got != `SCRIPT_show{"id":${PR_ID}}` {
		t.Errorf("the skipped scenario became %q", got)
	}
	if _, err := fill(config, nil, []string{"bitbucket"}); err == nil || !strings.Contains(err.Error(), "pull_request") {
		t.Errorf("a scenario that runs with its variable unfilled gave %v", err)
	}
}

// The image's tag is the hash of what it is built from: a driver or the
// harness's source changes it, a test or a test fixture does not.
func TestImageTagFollowsTheSources(t *testing.T) {
	t.Parallel()
	harness := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(harness, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	tag := func() string {
		t.Helper()
		got, err := imageTag(harness)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write("go.mod", "module example\n")
	write("main.go", "package main\n")
	write("image/Dockerfile", "FROM scratch\n")
	write("clients/vscode/driver.mjs", "// drives\n")
	write(".github/tool-versions.env", "VSCODE_VERSION=1.149.0\n")
	first := tag()
	if !strings.HasPrefix(first, "clienttests:") {
		t.Errorf("tag %q", first)
	}
	write("main_test.go", "package main\n")
	write("record/testdata/run.json", "{}\n")
	write("README.md", "# the harness\n")
	if again := tag(); again != first {
		t.Errorf("a test, a fixture or the README changed the tag from %s to %s", first, again)
	}
	for _, change := range []struct{ name, content string }{
		{"clients/vscode/driver.mjs", "// drives differently\n"},
		{"main.go", "package main // changed\n"},
		{".github/tool-versions.env", "VSCODE_VERSION=1.150.0\n"},
		{"record/record.go", "package record\n"},
	} {
		before := tag()
		write(change.name, change.content)
		if tag() == before {
			t.Errorf("changing %s kept the tag %s", change.name, before)
		}
	}
}

func TestClientVersion(t *testing.T) {
	t.Parallel()
	pins := filepath.Join(t.TempDir(), "tool-versions.env")
	if err := os.WriteFile(pins, []byte("# Pins.\nVSCODE_VERSION=1.149.0\nCLAUDE_CODE_VERSION=$(id)\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := clientVersion(pins, "vscode")
	if err != nil || strings.Join(got, " ") != "-version 1.149.0" {
		t.Errorf("vscode: %v, %v", got, err)
	}
	if _, err := clientVersion(pins, "claude-code"); err == nil {
		t.Error("a pin that is not a version went to the container")
	}
	if _, err := clientVersion(pins, "codex"); err == nil {
		t.Error("a client the file does not pin went without its version")
	}
	if got, err := clientVersion("", "codex"); err != nil || got != nil {
		t.Errorf("no pins file: %v, %v; want the image's own pins", got, err)
	}
}
