package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

func TestReplaceVersion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ value, want string }{
		{"claude-code 2.1.337", "claude-code 2.1.340"},
		{"2.1.337", "2.1.340"},
		{"v2.1.337-linux", "v2.1.340-linux"},
		{"2.1.337 and 2.1.337", "2.1.340 and 2.1.340"},
		{"12.1.337", "12.1.337"},
		{"2.1.3370", "2.1.3370"},
		{"2.1.337.1", "2.1.337.1"},
		{"no version", "no version"},
		{"", ""},
	} {
		if got := replaceVersion(c.value, "2.1.337", "2.1.340"); got != c.want {
			t.Errorf("replaceVersion(%q) = %q, want %q", c.value, got, c.want)
		}
	}
}

// The expected files are written as verify -accept writes them, so moving a
// version in them changes nothing else in the file.
func TestExampleExpectedFilesRoundTrip(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join("example", "expected", "*.json"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no expected files in example/expected: %v", err)
	}
	for _, file := range files {
		content, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var expected record.Expected
		if err := json.Unmarshal(content, &expected); err != nil {
			t.Fatal(err)
		}
		encoded, err := json.MarshalIndent(expected, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(append(encoded, '\n'), content) {
			t.Errorf("%s is not as verify -accept writes it, so a drift move would rewrite more than its version", file)
		}
	}
}

const (
	driftVSCodeOld   = "sha256:f1ded37104f5e121d475256593bf47de8863ad404237e8c7110d8edf54e19d46"
	driftVSCodeNew   = "sha256:1111111111111111111111111111111111111111111111111111111111111111"
	driftClaudeOld   = "sha512-JuH7xI6IzMtpOGblBFQMN9kAWw9WHT5HV8qkg2ITNAjV/57NdLyGASQAfm01lNDl5tnRcP1DHnB+m+sVmQ4GCw== sha512-Wce/AADPVSsX4txVsbtajQ8dHgqUZo5JP6DskT91BUHEMsnzlO4oodZMXpc8skllMfIdj6s3sd6ClGQ6ebnOAg=="
	driftClaudeNew   = "sha512-Wce/AADPVSsX4txVsbtajQ8dHgqUZo5JP6DskT91BUHEMsnzlO4oodZMXpc8skllMfIdj6s3sd6ClGQ6ebnOAg== sha512-JuH7xI6IzMtpOGblBFQMN9kAWw9WHT5HV8qkg2ITNAjV/57NdLyGASQAfm01lNDl5tnRcP1DHnB+m+sVmQ4GCw=="
	driftLayoutAbout = `{
  "release": "1.149.0",
  "about": "the targets of 1.149.0",
  "targets": {"chat": {"role": "textbox", "name": "Chat"}}
}
`
)

// driftTree is a harness checkout in a temporary folder: the pins at VS Code
// 1.149.0 and Claude Code 2.1.337, VS Code's layout file, and a consumer
// folder whose expected files name those versions. It returns the checkout
// and the pins moved to VS Code 1.150.0 and Claude Code 2.1.340, as pins
// bump would write them into a copy.
func driftTree(t *testing.T) (root, to string) {
	t.Helper()
	root = t.TempDir()
	write := func(rel, content string) {
		t.Helper()
		path := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pins := "# The pins.\nVSCODE_VERSION=1.149.0\nVSCODE_CHECKSUMS=" + driftVSCodeOld + "\nCLAUDE_CODE_VERSION=2.1.337\nCLAUDE_CODE_CHECKSUMS=" + driftClaudeOld + "\n"
	write("pins.env", pins)
	moved := strings.NewReplacer("1.149.0", "1.150.0", driftVSCodeOld, driftVSCodeNew, "2.1.337", "2.1.340", driftClaudeOld, driftClaudeNew).Replace(pins)
	write("newest.env", moved)
	write("clients/vscode/layout-1.149.0.json", driftLayoutAbout)
	expected := func(client, version, surface, initialize string) string {
		encoded, err := json.MarshalIndent(record.Expected{Client: client, Version: version, Surface: surface, Checks: []record.ExpectedCheck{
			{ID: "connection.initialize", Label: "Client starts the server", Status: record.Works, Value: initialize},
			{ID: "view.draws", Label: "View draws", Status: record.Works, Value: "card <b>1.149.0</b>"},
		}}, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		return string(encoded) + "\n"
	}
	write("example/expected/vscode-chat.json", expected("vscode", "1.149.0", "chat", "vscode-agent-host 1.149.0"))
	write("example/expected/claude-code-cli.json", expected("claude-code", "2.1.337", "cli", "claude-code 2.1.337"))
	write("example/expected/codex-chat.json", expected("codex", "26.1201.41126", "chat", "codex-mcp-client 0.174.0"))
	return root, filepath.Join(root, "newest.env")
}

func readTree(t *testing.T, root, rel string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(content)
}

func TestDriftMoveOnlyOneClient(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	claudeCode := readTree(t, root, "example/expected/claude-code-cli.json")
	codex := readTree(t, root, "example/expected/codex-chat.json")
	var out bytes.Buffer
	pins := filepath.Join(root, "pins.env")
	if err := driftMove(&out, pins, to, filepath.Join(root, "clients"), []string{"vscode"}, []string{filepath.Join(root, "example")}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "vscode VSCODE_VERSION 1.149.0 1.150.0\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	moved := parsePins([]byte(readTree(t, root, "pins.env")))
	if moved["VSCODE_VERSION"] != "1.150.0" || moved["VSCODE_CHECKSUMS"] != driftVSCodeNew {
		t.Errorf("VS Code's pin is %s %s, want 1.150.0 with the new checksum", moved["VSCODE_VERSION"], moved["VSCODE_CHECKSUMS"])
	}
	if moved["CLAUDE_CODE_VERSION"] != "2.1.337" || moved["CLAUDE_CODE_CHECKSUMS"] != driftClaudeOld {
		t.Errorf("Claude Code's pin moved to %s, and only VS Code was to move", moved["CLAUDE_CODE_VERSION"])
	}
	if !strings.HasPrefix(readTree(t, root, "pins.env"), "# The pins.\n") {
		t.Error("the pins file lost its comment")
	}
	if _, err := os.Stat(filepath.Join(root, "clients", "vscode", "layout-1.149.0.json")); !os.IsNotExist(err) {
		t.Errorf("the old layout file is still there: %v", err)
	}
	layout := readTree(t, root, "clients/vscode/layout-1.150.0.json")
	if want := strings.Replace(driftLayoutAbout, `"release": "1.149.0"`, `"release": "1.150.0"`, 1); layout != want {
		t.Errorf("the layout file is\n%s\nwant only its release moved:\n%s", layout, want)
	}
	var vscode record.Expected
	if err := json.Unmarshal([]byte(readTree(t, root, "example/expected/vscode-chat.json")), &vscode); err != nil {
		t.Fatal(err)
	}
	if vscode.Version != "1.150.0" || vscode.Checks[0].Value != "vscode-agent-host 1.150.0" {
		t.Errorf("VS Code's expected file has version %q and initialize %q", vscode.Version, vscode.Checks[0].Value)
	}
	if vscode.Checks[1].Value != "card <b>1.150.0</b>" {
		t.Errorf("a value that names the version as a version of its own is %q", vscode.Checks[1].Value)
	}
	if readTree(t, root, "example/expected/claude-code-cli.json") != claudeCode || readTree(t, root, "example/expected/codex-chat.json") != codex {
		t.Error("the expected files of clients that did not move changed")
	}
}

func TestDriftMoveEveryClient(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	var out bytes.Buffer
	if err := driftMove(&out, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "example")}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "vscode VSCODE_VERSION 1.149.0 1.150.0\nclaude-code CLAUDE_CODE_VERSION 2.1.337 2.1.340\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	if got := readTree(t, root, "example/expected/claude-code-cli.json"); !strings.Contains(got, `"version": "2.1.340"`) || !strings.Contains(got, `"claude-code 2.1.340"`) {
		t.Errorf("Claude Code's expected file was not moved:\n%s", got)
	}
	// Claude Code's CLI has no layout file, and none is made for it.
	if _, err := os.Stat(filepath.Join(root, "clients", "claude-code")); !os.IsNotExist(err) {
		t.Errorf("a layout folder was made for Claude Code: %v", err)
	}
}

func TestDriftMoveNothingToMove(t *testing.T) {
	t.Parallel()
	root, _ := driftTree(t)
	pins := filepath.Join(root, "pins.env")
	before := readTree(t, root, "pins.env")
	var out bytes.Buffer
	if err := driftMove(&out, pins, pins, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "example")}); err != nil {
		t.Fatal(err)
	}
	if out.Len() != 0 || readTree(t, root, "pins.env") != before {
		t.Errorf("a move to the same pins printed %q or changed the file", out.String())
	}
	if _, err := os.Stat(filepath.Join(root, "clients", "vscode", "layout-1.149.0.json")); err != nil {
		t.Error(err)
	}
}

// A move whose checksums cannot be checked writes nothing at all.
func TestDriftMoveRefusesBadChecksums(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	content := strings.Replace(readTree(t, root, "newest.env"), driftVSCodeNew, "sha256:short", 1)
	if err := os.WriteFile(to, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	expected := readTree(t, root, "example/expected/vscode-chat.json")
	err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "example")})
	if err == nil || !strings.Contains(err.Error(), "VSCODE_CHECKSUMS") {
		t.Fatalf("got %v, want an error about VSCODE_CHECKSUMS", err)
	}
	if readTree(t, root, "example/expected/vscode-chat.json") != expected {
		t.Error("an expected file changed although the move failed")
	}
	if _, err := os.Stat(filepath.Join(root, "clients", "vscode", "layout-1.149.0.json")); err != nil {
		t.Errorf("the layout file moved although the move failed: %v", err)
	}
}

func TestDriftMoveRefusesAFolderWithoutExpectedFiles(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "exampel")})
	if err == nil || !strings.Contains(err.Error(), "exampel") {
		t.Fatalf("got %v, want an error naming the folder", err)
	}
	if readTree(t, root, "pins.env") == readTree(t, root, "newest.env") {
		t.Error("the pins moved although the folder was wrong")
	}
}

func TestDriftMoveRefusesAnUnknownClient(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), []string{"vs-code"}, nil)
	if err == nil || !strings.Contains(err.Error(), `"vs-code"`) {
		t.Fatalf("got %v, want an error naming vs-code", err)
	}
}

// A layout file for the new version is kept, and the old one with it.
func TestDriftMoveKeepsANewLayoutFile(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	calibrated := `{"release": "1.150.0", "targets": {}}`
	if err := os.WriteFile(filepath.Join(root, "clients", "vscode", "layout-1.150.0.json"), []byte(calibrated), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, nil); err != nil {
		t.Fatal(err)
	}
	if readTree(t, root, "clients/vscode/layout-1.150.0.json") != calibrated || readTree(t, root, "clients/vscode/layout-1.149.0.json") != driftLayoutAbout {
		t.Error("a layout file was changed although the new version had one")
	}
}

// writeRun writes what a run of a client leaves in a consumer folder: its
// records, its matrix, and the exit code and log the action keeps.
func writeRun(t *testing.T, folder, client string, records []record.Record, exit, log string) {
	t.Helper()
	out := filepath.Join(folder, "out", client)
	logs := filepath.Join(folder, "out", "logs")
	for _, dir := range []string{out, logs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := writeJSON(filepath.Join(out, "records.json"), records); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		filepath.Join(out, "matrix.md"):     "# MCP Apps views in " + client + "\n\n| Check | " + client + " |\n|---|---|\n",
		filepath.Join(logs, client+".exit"): exit + " 42\n",
		filepath.Join(logs, client+".log"):  log,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDriftReport(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	folder := filepath.Join(root, "example")
	checks := func(initialize, view string) []record.Check {
		return []record.Check{
			{ID: "connection.initialize", Label: "Client starts the server", Status: record.Works, Value: initialize},
			{ID: "view.draws", Label: "View draws", Status: record.Works, Value: view},
		}
	}
	// VS Code 1.150.0 measures what 1.149.0 did, apart from its version.
	writeRun(t, folder, "vscode", []record.Record{{Client: "vscode", Version: "1.150.0", Surface: "chat",
		Checks: checks("vscode-agent-host 1.150.0", "card <b>1.150.0</b>")}}, "0", "vscode-1  | clienttests verify: 1 client surfaces as expected\n")
	// Claude Code 2.1.340 draws no card, and its driver lost its way.
	writeRun(t, folder, "claude-code", []record.Record{{Client: "claude-code", Version: "2.1.340", Surface: "cli",
		Checks: checks("claude-code 2.1.340", "nothing")}}, "1",
		"claude-code-1  | layout drift at: new chat (button:New chat not found)\n"+
			"claude-code-1  | layout drift at: new chat (button:New chat not found)\n"+
			"claude-code-1  | clienttests verify: 1 difference(s) in claude-code (cli)\n"+
			"claude-code-1  | clienttests: the claude-code driver ended with 1; its log and screenshots are in the run's folder\n")
	if err := os.WriteFile(filepath.Join(folder, "out", "claude-code", "drift-new-chat.png"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	report := filepath.Join(root, "report")
	var out bytes.Buffer
	if err := driftReport(&out, filepath.Join(root, "pins.env"), to, report, "https://github.com/o/r/actions/runs/1", []string{folder}); err != nil {
		t.Fatal(err)
	}
	if got, want := out.String(), "vscode 1.149.0 1.150.0: passed\nclaude-code 2.1.337 2.1.340: differs\n"; got != want {
		t.Errorf("printed %q, want %q", got, want)
	}
	if got, want := readTree(t, root, "report/passed"), "vscode 1.149.0 1.150.0 drift/pins\n"; got != want {
		t.Errorf("passed is %q, want %q", got, want)
	}
	if got, want := readTree(t, root, "report/differed"), "claude-code 2.1.337 2.1.340 drift/claude-code-2.1.340\n"; got != want {
		t.Errorf("differed is %q, want %q", got, want)
	}
	if got, want := readTree(t, root, "report/pass.title"), "feat: move the pin to VS Code 1.150.0\n"; got != want {
		t.Errorf("pass.title is %q, want %q", got, want)
	}
	pass := readTree(t, root, "report/pass.md")
	for _, want := range []string{"| VS Code | 1.149.0 | 1.150.0 |", "https://github.com/o/r/actions/runs/1", "Claude Code's CLI 2.1.340 (`drift/claude-code-2.1.340`)", "close the pull request and reopen it"} {
		if !strings.Contains(pass, want) {
			t.Errorf("pass.md lacks %q:\n%s", want, pass)
		}
	}
	if got, want := readTree(t, root, "report/claude-code.title"), "feat: move the pin to Claude Code's CLI 2.1.340\n"; got != want {
		t.Errorf("claude-code.title is %q, want %q", got, want)
	}
	differed := readTree(t, root, "report/claude-code.md")
	for _, want := range []string{
		"The client's run ended with 1.",
		"layout drift",
		"`drift-new-chat.png`",
		"clienttests: the claude-code driver ended with 1",
		"claude-code (cli) view.draws [View draws]: expected works: card <b>1.149.0</b>, got works: nothing",
		"| Check | claude-code |",
		"`clients/claude-code/layout-2.1.340.json`",
	} {
		if !strings.Contains(differed, want) {
			t.Errorf("claude-code.md lacks %q:\n%s", want, differed)
		}
	}
	if strings.Count(differed, "layout drift at: new chat") != 1 {
		t.Errorf("claude-code.md gives the log's line other than once:\n%s", differed)
	}
	if strings.Contains(differed, "client version") {
		t.Errorf("claude-code.md counts the moved version as a difference:\n%s", differed)
	}
	if _, err := os.Stat(filepath.Join(report, "vscode.md")); !os.IsNotExist(err) {
		t.Errorf("a client that passed has a draft's text: %v", err)
	}
}

// A moved client that left nothing in a folder did not pass there, and one
// surface it was expected to record and did not is a difference.
func TestDriftReportNoRun(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	folder := filepath.Join(root, "example")
	writeRun(t, folder, "vscode", []record.Record{}, "0", "")
	report := filepath.Join(root, "report")
	if err := driftReport(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, report, "", []string{folder}); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, root, "report/passed"); got != "" {
		t.Errorf("passed is %q, want nothing", got)
	}
	vscode := readTree(t, root, "report/vscode.md")
	for _, want := range []string{"The run recorded no client surface.", "a record of the surface (vscode-chat.json)"} {
		if !strings.Contains(vscode, want) {
			t.Errorf("vscode.md lacks %q:\n%s", want, vscode)
		}
	}
	if !strings.Contains(readTree(t, root, "report/claude-code.md"), "The run recorded no client surface.") {
		t.Error("Claude Code, which never ran, is not reported as recording nothing")
	}
}

func TestDriftReportNothingMoved(t *testing.T) {
	t.Parallel()
	root, _ := driftTree(t)
	pins := filepath.Join(root, "pins.env")
	if err := driftReport(&bytes.Buffer{}, pins, pins, filepath.Join(root, "report"), "", []string{filepath.Join(root, "example")}); err == nil {
		t.Error("a report of no moves passed")
	}
}

func TestPassTitleNamesEveryClient(t *testing.T) {
	t.Parallel()
	vscode, _ := clientPinOf("vscode")
	codex, _ := clientPinOf("codex")
	claudeCode, _ := clientPinOf("claude-code")
	verdicts := []driftVerdict{{Move: pinMove{Pin: vscode, New: "1.150.0"}}, {Move: pinMove{Pin: codex, New: "26.1208.1"}}, {Move: pinMove{Pin: claudeCode, New: "2.1.340"}}}
	want := "feat: move the pins to VS Code 1.150.0, Codex (the ChatGPT desktop app) 26.1208.1 and Claude Code's CLI 2.1.340"
	if got := passTitle(verdicts); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestDriftBranchIsARefName(t *testing.T) {
	t.Parallel()
	pin, _ := clientPinOf("codex")
	if got, want := (pinMove{Pin: pin, New: "1:26.1~rc1"}).branch(), "drift/codex-1_26.1_rc1"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
