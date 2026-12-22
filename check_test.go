package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The example's folder is ready to run, and the check says what it read.
func TestCheckTheExample(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if problems := checkFolder("example", &out); len(problems) > 0 {
		t.Fatalf("problems %q", problems)
	}
	for _, want := range []string{"clienttests.json: server example, 10 scenario(s)", "mcp.json: example, started with /usr/local/bin/example-server", "expected/: claude-code-cli, "} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("the check said %q, want %q", out.String(), want)
		}
	}
}

// A folder with a mistake in each file gets a problem for each.
func TestCheckNamesEveryFilesProblem(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("clienttests.json", `{"server": "notes", "scenarios": [{"name": "a", "title": "a", "steps": [{"cal": {"tool": "show"}}]}]}`)
	write("expected/vscode-chatt.json", `{"client": "vscode", "surface": "chat", "version": "1", "checks": []}`)
	write("expected/cursor-chat.json", `{"client": "cursor", "surface": "chat", "version": "1", "checks": []}`)
	write("expected/codex-chat.json", `not json`)
	write("expected/README.md", `not an expected file`)
	var out bytes.Buffer
	problems := strings.Join(checkFolder(folder, &out), "\n")
	for _, want := range []string{
		`clienttests.json: scenario 1 (a), step 1: unknown field "cal"`,
		"mcp.json: missing.",
		"compose.yaml: missing.",
		"expected/vscode-chatt.json: it holds vscode (chat), whose file is named vscode-chat.json",
		`expected/cursor-chat.json: the client "cursor" is not one the harness runs`,
		"expected/codex-chat.json: not an expected file",
	} {
		if !strings.Contains(problems, want) {
			t.Errorf("problems %q, want one with %q", problems, want)
		}
	}
	if strings.Contains(problems, "README") {
		t.Errorf("a file that is not JSON was read as an expected file: %q", problems)
	}
}

// A folder without expected files yet is ready: the first run makes them.
func TestCheckAFirstFolder(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	for name, content := range map[string]string{
		"clienttests.json": `{"server": "notes", "scenarios": [{"name": "a", "title": "a", "steps": [{"call": {"tool": "show"}}]}]}`,
		"mcp.json":         `{"mcpServers": {"notes": {"url": "http://server:8080/mcp"}}}`,
		"compose.yaml":     "services: {server: {image: notes}}\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(folder, "expected"), 0o755); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if problems := checkFolder(folder, &out); len(problems) > 0 {
		t.Fatalf("problems %q", problems)
	}
	if !strings.Contains(out.String(), "mcp.json: notes at http://server:8080/mcp") || !strings.Contains(out.String(), "no expected files yet") {
		t.Errorf("the check said %q", out.String())
	}
}
