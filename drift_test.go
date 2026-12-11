package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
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
// version in them changes nothing else in the file. Each names the mode its
// client ran in, which the compatibility pages show.
func TestExampleExpectedFilesRoundTrip(t *testing.T) {
	t.Parallel()
	var files []string
	for _, folder := range []string{"example", "probe"} {
		found, err := filepath.Glob(filepath.Join(folder, "expected", "*.json"))
		if err != nil || len(found) == 0 {
			t.Fatalf("no expected files in %s/expected: %v", folder, err)
		}
		files = append(files, found...)
	}
	history, err := record.LoadHistory(filepath.Join("probe", "history"))
	if err != nil {
		t.Fatal(err)
	}
	for _, kept := range history {
		files = append(files, kept.Path)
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
		if expected.Mode == "" {
			t.Errorf("%s names no mode", file)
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

// A folder that keeps a history gets each expected file that moves, as it
// was, under the old version, before the new version is written into it. A
// folder without one gets none.
func TestDriftMoveKeepsTheOldVersionsResultsInTheHistory(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	probe := filepath.Join(root, "probe")
	for _, rel := range []string{"expected", "history"} {
		if err := os.MkdirAll(filepath.Join(probe, rel), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Not as accept writes it, so the history is seen to keep the bytes.
	vscodeOld := `{"client": "vscode", "version": "1.149.0", "surface": "agents", "mode": "scripted model", "checks": [{"id": "connection.initialize", "label": "Client starts the server", "status": "works", "value": "vscode-agent-host 1.149.0"}]}` + "\n"
	// A file that expects another version than the pin stays where it is.
	stale := `{"client": "vscode", "version": "1.148.0", "surface": "chat", "checks": []}` + "\n"
	codex := `{"client": "codex", "version": "26.1201.41126", "surface": "chat", "checks": []}` + "\n"
	for name, content := range map[string]string{"vscode-agents.json": vscodeOld, "vscode-chat.json": stale, "codex-chat.json": codex} {
		if err := os.WriteFile(filepath.Join(probe, "expected", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), []string{"vscode"}, []string{filepath.Join(root, "example"), probe}); err != nil {
		t.Fatal(err)
	}
	if got := readTree(t, root, "probe/history/vscode/1.149.0/vscode-agents.json"); got != vscodeOld {
		t.Errorf("the history keeps\n%s\nwant the file as it was:\n%s", got, vscodeOld)
	}
	if got := readTree(t, root, "probe/expected/vscode-agents.json"); !strings.Contains(got, `"version": "1.150.0"`) || !strings.Contains(got, `"mode": "scripted model"`) {
		t.Errorf("the expected file did not move to 1.150.0 with its mode:\n%s", got)
	}
	files, err := record.LoadHistory(filepath.Join(probe, "history"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Errorf("the history holds %d files, want VS Code's agents file alone: %+v", len(files), files)
	}
	if _, err := os.Stat(filepath.Join(root, "example", "history")); !os.IsNotExist(err) {
		t.Errorf("a folder without a history got one: %v", err)
	}
}

// The pull requests say where the old versions' results went.
func TestDriftPullRequestsNameTheHistory(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	probe := filepath.Join(root, "probe")
	if err := os.MkdirAll(filepath.Join(probe, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	vscode, _ := clientPinOf("vscode")
	verdict := driftVerdict{Move: pinMove{Pin: vscode, Old: "1.149.0", New: "1.150.0"}, Runs: []folderRun{{Folder: filepath.Join(root, "example")}, {Folder: probe}}}
	want := "`" + filepath.ToSlash(filepath.Join(probe, "history")) + "`"
	if body := passBody([]driftVerdict{verdict}, nil, []string{filepath.Join(root, "example"), probe}, ""); !strings.Contains(body, "It keeps the expected files of the old versions, as they were, in "+want+".") {
		t.Errorf("pass.md does not name the history %s:\n%s", want, body)
	}
	if body := differedBody(verdict, ""); !strings.Contains(body, "It keeps the old version's expected files, as they were, in "+want+".") {
		t.Errorf("the draft's text does not name the history %s:\n%s", want, body)
	}
	if body := passBody([]driftVerdict{verdict}, nil, []string{filepath.Join(root, "example")}, ""); strings.Contains(body, "It keeps") {
		t.Errorf("pass.md names a history that no folder keeps:\n%s", body)
	}
}

// testViewImage is a PNG as a driver writes a view's image, at two pixels to
// a CSS pixel: 8 by 6, so the kept image is 4 by 3.
func testViewImage(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 6))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A folder that keeps pictures gets each moved surface's pictures from the
// run of the new version, at one pixel to a CSS pixel, and the old ones go
// to the history beside the old expected file. A surface whose run left no
// picture is left without one.
func TestDriftMoveMovesThePictures(t *testing.T) {
	t.Parallel()
	root, to := driftTree(t)
	probe := filepath.Join(root, "probe")
	write := func(rel string, content []byte) {
		t.Helper()
		path := filepath.Join(probe, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, content, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("clienttests.json", []byte(`{"server": "probe", "scenarios": [{"name": "probe", "title": "probe", "messages": ["SCRIPT_probe"], "window_picture": "inline"}]}`))
	for _, surface := range []string{"chat", "agents"} {
		write("expected/vscode-"+surface+".json", []byte(`{"client": "vscode", "version": "1.149.0", "surface": "`+surface+`", "mode": "m", "checks": []}`+"\n"))
		write("images/vscode-"+surface+"/card.png", []byte("the card of 1.149.0 in "+surface))
		write("images/vscode-"+surface+"/fullscreen.png", []byte("full screen in 1.149.0"))
		write("images/vscode-"+surface+"/fullscreen.json", []byte(`{"step": 3, "button": "Full screen", "picture": "fullscreen", "said": "written"}`))
	}
	if err := os.MkdirAll(filepath.Join(probe, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	// The drift run of 1.150.0: the agents surface reported in
	// probe_presses, with its card, a press's picture and the window at the
	// end of probe; the chat surface left no picture. A record of 1.149.0
	// left over in the folder is not the new version's.
	write("out/vscode/probe_presses-agents.view.png", testViewImage(t))
	write("out/vscode/probe_presses-agents.picture-fullscreen.png", testViewImage(t))
	write("out/vscode/probe_presses-agents.picture-fullscreen.json", []byte(`{"step": 3, "button": "Full screen", "picture": "fullscreen", "said": "written"}`))
	write("out/vscode/probe-agents.png", testViewImage(t))
	write("out/vscode/old/probe_presses-chat.view.png", testViewImage(t))
	records := []record.Record{
		{Client: "vscode", Version: "1.150.0", Surface: "agents", ReportScenario: "probe_presses"},
		{Client: "vscode", Version: "1.150.0", Surface: "chat", ReportScenario: "probe_presses"},
	}
	if err := writeJSON(filepath.Join(probe, "out", "vscode", "records.json"), records); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(probe, "out", "vscode", "old", "records.json"), []record.Record{{Client: "vscode", Version: "1.149.0", Surface: "chat", ReportScenario: "probe_presses"}}); err != nil {
		t.Fatal(err)
	}
	if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), []string{"vscode"}, []string{probe}); err != nil {
		t.Fatal(err)
	}
	for _, surface := range []string{"chat", "agents"} {
		if got := readTree(t, root, "probe/history/vscode/1.149.0/vscode-"+surface+"/card.png"); got != "the card of 1.149.0 in "+surface {
			t.Errorf("the history keeps %q as the %s card, want the old one", got, surface)
		}
		if got := readTree(t, root, "probe/history/vscode/1.149.0/vscode-"+surface+"/fullscreen.json"); !strings.Contains(got, "Full screen") {
			t.Errorf("the history keeps %q as the %s press's note, want the old one", got, surface)
		}
	}
	size := func(rel string) string {
		t.Helper()
		content, err := os.ReadFile(filepath.Join(probe, filepath.FromSlash(rel)))
		if err != nil {
			return err.Error()
		}
		config, err := png.DecodeConfig(bytes.NewReader(content))
		if err != nil {
			return err.Error()
		}
		return strconv.Itoa(config.Width) + "x" + strconv.Itoa(config.Height)
	}
	// A view's image and a press's picture are halved; the window's
	// screenshot is kept as it is.
	for rel, want := range map[string]string{"images/vscode-agents/card.png": "4x3", "images/vscode-agents/fullscreen.png": "4x3", "images/vscode-agents/inline.png": "8x6"} {
		if got := size(rel); got != want {
			t.Errorf("%s is %s, want the run's picture at %s", rel, got, want)
		}
	}
	if got := readTree(t, root, "probe/images/vscode-agents/fullscreen.json"); !strings.Contains(got, `"step": 3`) {
		t.Errorf("the press's note is %q, want the run's", got)
	}
	if files, err := record.KeptPictures(filepath.Join(probe, "images", "vscode-chat")); err != nil || len(files) != 0 {
		t.Errorf("the chat surface, whose run left no picture, still has %v (%v)", record.PictureNames(files), err)
	}
	pass := passBody([]driftVerdict{{Move: pinMove{Pin: clientPins[0], Old: "1.149.0", New: "1.150.0"}}}, nil, []string{probe}, "")
	if !strings.Contains(pass, "In `"+filepath.ToSlash(filepath.Join(probe, "images"))+"` it writes each moved client surface's pictures") {
		t.Errorf("pass.md does not say where the pictures went:\n%s", pass)
	}
}

func TestSameNameOtherVersion(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"codex-mcp-client 0.174.0-alpha.17", "codex-mcp-client 0.176.0-alpha.10", true},
		{"Visual Studio Code 1.149.0", "Visual Studio Code 1.150.0", true},
		{"codex-mcp-client 0.174.0", "codex-mcp-client 0.174.0", false},
		{"codex-mcp-client 0.174.0", "codex-app 0.176.0", false},
		{"codex-mcp-client 0.174.0", "codex-mcp-client 0.176.0 beta", false},
		{"codex-mcp-client 0.174.0", "codex-mcp-client next", false},
		{"codex-mcp-client 0.174.0", "codex-mcp-client", false},
		{"0.174.0", "0.176.0", false},
		{"", "", false},
	} {
		if got := sameNameOtherVersion(c.a, c.b); got != c.want {
			t.Errorf("sameNameOtherVersion(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// partTree is driftTree with Codex pinned as well, at 26.1201.41126, and
// moved to 26.1204.51411 alone. At initialize Codex gives the version of its
// MCP client, which is not the pin's.
func partTree(t *testing.T) (root, to string) {
	t.Helper()
	root, _ = driftTree(t)
	pins := readTree(t, root, "pins.env") + "CHATGPT_DESKTOP_VERSION=26.1201.41126\nCHATGPT_DESKTOP_CHECKSUMS=" + driftVSCodeOld + "\n"
	moved := strings.NewReplacer("26.1201.41126", "26.1204.51411", driftVSCodeOld, driftVSCodeNew).Replace(pins)
	moved = strings.Replace(moved, "VSCODE_CHECKSUMS="+driftVSCodeNew, "VSCODE_CHECKSUMS="+driftVSCodeOld, 1)
	to = filepath.Join(root, "newest.env")
	for path, content := range map[string]string{filepath.Join(root, "pins.env"): pins, to: moved} {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root, to
}

// codexRun writes a run of Codex 26.1204.51411 in the tree's example folder,
// which gave initialize and drew view, and ended as its container does when
// it counted differences differences from the expected files.
func codexRun(t *testing.T, root, initialize, view string, differences int, log string) {
	t.Helper()
	exit := "0"
	if differences > 0 {
		exit = "1"
		log += "codex-1  | clienttests verify: " + strconv.Itoa(differences) + " difference(s) in codex (chat)\n" +
			"codex-1  | A difference is a change of behaviour: fix it, or, when it is meant, accept the run's records.json with clienttests verify -accept and say why in the change.\n"
	}
	writeRun(t, filepath.Join(root, "example"), "codex", []record.Record{{Client: "codex", Version: "26.1204.51411", Surface: "chat", Checks: []record.Check{
		{ID: "connection.initialize", Label: "Client starts the server", Status: record.Works, Value: initialize},
		{ID: "view.draws", Label: "View draws", Status: record.Works, Value: view},
	}}}, exit, log)
}

// partReport is the drift report of the tree, and whether Codex passed.
func partReport(t *testing.T, root, to string) (passed bool) {
	t.Helper()
	if err := driftReport(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "report"), "", []string{filepath.Join(root, "example")}); err != nil {
		t.Fatal(err)
	}
	switch {
	case readTree(t, root, "report/passed") == "codex 26.1201.41126 26.1204.51411 drift/pins\n" && readTree(t, root, "report/differed") == "":
		return true
	case readTree(t, root, "report/passed") == "" && readTree(t, root, "report/differed") == "codex 26.1201.41126 26.1204.51411 drift/codex-26.1204.51411\n":
		return false
	}
	t.Fatalf("passed is %q and differed is %q", readTree(t, root, "report/passed"), readTree(t, root, "report/differed"))
	return false
}

// A release that changes nothing but the version of a part of the client,
// which the client gives at initialize, passes, and the move writes the new
// version of the part in the expected file.
func TestDriftMovesAPartsVersionWithThePin(t *testing.T) {
	t.Parallel()
	root, to := partTree(t)
	folder := filepath.Join(root, "example")
	move := func() string {
		t.Helper()
		if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{folder}); err != nil {
			t.Fatal(err)
		}
		return readTree(t, root, "example/expected/codex-chat.json")
	}
	before := readTree(t, root, "example/expected/codex-chat.json")
	// The client's container judged against the files as move leaves them
	// before the run, so the part's version is the one difference it found.
	codexRun(t, root, "codex-mcp-client 0.176.0-alpha.10", "card <b>1.149.0</b>", 1, "")
	if !partReport(t, root, to) {
		t.Fatalf("a release that moved its part's version alone differed:\n%s", readTree(t, root, "report/codex.md"))
	}
	if pass, want := readTree(t, root, "report/pass.md"), "Codex (the ChatGPT desktop app): `codex-mcp-client 0.174.0` to `codex-mcp-client 0.176.0-alpha.10`"; !strings.Contains(pass, want) {
		t.Errorf("pass.md lacks %q:\n%s", want, pass)
	}
	moved := move()
	want := strings.NewReplacer("26.1201.41126", "26.1204.51411", "codex-mcp-client 0.174.0", "codex-mcp-client 0.176.0-alpha.10").Replace(before)
	if moved != want {
		t.Errorf("the moved expected file is\n%s\nwant\n%s", moved, want)
	}
}

// Before the new version has run, the move knows no new version of the part,
// so the value stays and the run shows it.
func TestDriftMoveKeepsAPartsVersionBeforeTheRun(t *testing.T) {
	t.Parallel()
	root, to := partTree(t)
	if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "example")}); err != nil {
		t.Fatal(err)
	}
	moved := readTree(t, root, "example/expected/codex-chat.json")
	for _, want := range []string{`"version": "26.1204.51411"`, `"value": "codex-mcp-client 0.174.0"`} {
		if !strings.Contains(moved, want) {
			t.Errorf("the moved expected file lacks %s:\n%s", want, moved)
		}
	}
}

// Only the version of the part moves with the pin. Another name, another
// check that differs as well, and a run that failed each give a draft.
func TestDriftReportDraftsMoreThanAPartsVersion(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		initialize, view string
		differences      int
		log, want        string
		// moved is the value that the move writes in the expected file.
		moved string
	}{
		"another name": {
			initialize: "codex-app 0.176.0", view: "card <b>1.149.0</b>", differences: 1,
			want:  "connection.initialize [Client starts the server]: expected works: codex-mcp-client 0.174.0, got works: codex-app 0.176.0",
			moved: "codex-mcp-client 0.174.0",
		},
		"a name alone": {
			initialize: "codex-mcp-client", view: "card <b>1.149.0</b>", differences: 1,
			want:  "connection.initialize [Client starts the server]: expected works: codex-mcp-client 0.174.0, got works: codex-mcp-client",
			moved: "codex-mcp-client 0.174.0",
		},
		"another check too": {
			initialize: "codex-mcp-client 0.176.0", view: "nothing", differences: 2,
			want:  "view.draws [View draws]: expected works: card <b>1.149.0</b>, got works: nothing",
			moved: "codex-mcp-client 0.176.0",
		},
		"a driver that failed": {
			initialize: "codex-mcp-client 0.176.0", view: "card <b>1.149.0</b>", differences: 1,
			log:   "codex-1  | clienttests: the codex driver ended with 1; its log and screenshots are in the run's folder\n",
			want:  "The client's run ended with 1.",
			moved: "codex-mcp-client 0.176.0",
		},
		"a container that counted more": {
			initialize: "codex-mcp-client 0.176.0", view: "card <b>1.149.0</b>", differences: 2,
			want:  "The client's run ended with 1.",
			moved: "codex-mcp-client 0.176.0",
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			root, to := partTree(t)
			codexRun(t, root, c.initialize, c.view, c.differences, c.log)
			if partReport(t, root, to) {
				t.Fatal("the release passed")
			}
			if draft := readTree(t, root, "report/codex.md"); !strings.Contains(draft, c.want) {
				t.Errorf("codex.md lacks %q:\n%s", c.want, draft)
			}
			if err := driftMove(&bytes.Buffer{}, filepath.Join(root, "pins.env"), to, filepath.Join(root, "clients"), nil, []string{filepath.Join(root, "example")}); err != nil {
				t.Fatal(err)
			}
			if moved, want := readTree(t, root, "example/expected/codex-chat.json"), `"value": "`+c.moved+`"`; !strings.Contains(moved, want) {
				t.Errorf("the moved expected file lacks %s:\n%s", want, moved)
			}
		})
	}
}

// A status that differs at initialize is not a version of a part, and a
// check compared by status keeps its value.
func TestMovePartVersionLeavesOtherDifferences(t *testing.T) {
	t.Parallel()
	expected := func(match string) record.Expected {
		return record.Expected{Client: "codex", Version: "2", Surface: "chat", Checks: []record.ExpectedCheck{
			{ID: "connection.initialize", Status: record.Works, Value: "part 1.0", Match: match}}}
	}
	got := func(version string, status record.Status) record.Record {
		return record.Record{Client: "codex", Version: version, Surface: "chat", Checks: []record.Check{
			{ID: "connection.initialize", Status: status, Value: "part 1.1"}}}
	}
	for name, c := range map[string]struct {
		expected record.Expected
		got      record.Record
		want     string
	}{
		"the part's version": {expected(""), got("2", record.Works), "part 1.1"},
		"another status":     {expected(""), got("2", record.Fails), "part 1.0"},
		"by status":          {expected("status"), got("2", record.Works), "part 1.0"},
		"another version":    {expected(""), got("3", record.Works), "part 1.0"},
	} {
		_, _, moved := movePartVersion(&c.expected, c.got)
		if value := c.expected.Checks[0].Value; value != c.want || moved != (c.want == "part 1.1") {
			t.Errorf("%s: the value is %q (moved %v), want %q", name, value, moved, c.want)
		}
	}
}
