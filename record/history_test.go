package record

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHistoryIsBesideTheExpectedFiles(t *testing.T) {
	t.Parallel()
	for expected, want := range map[string]string{
		"expected":                      "history",
		"probe/expected":                filepath.Join("probe", "history"),
		"probe/expected/":               filepath.Join("probe", "history"),
		"/consumer/expected":            filepath.Join("/consumer", "history"),
		"tests/clients/expected/../exp": filepath.Join("tests", "clients", "history"),
	} {
		if got := HistoryFolder(filepath.FromSlash(expected)); got != filepath.FromSlash(want) {
			t.Errorf("HistoryFolder(%q) = %q, want %q", expected, got, want)
		}
	}
}

// Each version's folder holds expected files named as expected/ names them,
// so verify reads it as a folder of expected files.
func TestHistoryPathIsAVersionsFolderOfExpectedFiles(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ version, want string }{
		{"1.149.0", "history/vscode/1.149.0/vscode-chat.json"},
		{"26.1201.41126", "history/vscode/26.1201.41126/vscode-chat.json"},
		{"1:2.0~rc1+b2", "history/vscode/1_2.0_rc1+b2/vscode-chat.json"},
		{"../..", "history/vscode/.._../vscode-chat.json"},
		{"..", "history/vscode/__/vscode-chat.json"},
		{"", "history/vscode/_/vscode-chat.json"},
	} {
		if got := HistoryPath("history", "vscode", c.version, "chat"); got != filepath.FromSlash(c.want) {
			t.Errorf("HistoryPath for version %q = %q, want %q", c.version, got, c.want)
		}
	}
}

func TestKeepInHistoryCopiesTheFileAsItIs(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	expectedDir := filepath.Join(folder, "expected")
	if KeepsHistory(expectedDir) {
		t.Fatal("a folder without history/ keeps a history")
	}
	if err := os.MkdirAll(filepath.Join(folder, "history"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !KeepsHistory(expectedDir) {
		t.Fatal("a folder with history/ keeps no history")
	}
	// Written by hand, not as accept writes it: the history keeps the bytes.
	content := []byte(`{"client": "codex", "version": "26.1201.41126", "surface": "chat", "checks": []}` + "\n")
	kept := Expected{Client: "codex", Version: "26.1201.41126", Surface: "chat"}
	path, err := KeepInHistory(expectedDir, kept, content)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(folder, "history", "codex", "26.1201.41126", "codex-chat.json"); path != want {
		t.Errorf("kept at %s, want %s", path, want)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != string(content) {
		t.Errorf("the history holds %q (%v), want the file as it was", got, err)
	}
	files, err := LoadHistory(filepath.Join(folder, "history"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0].Path != path || files[0].Expected.Version != "26.1201.41126" || string(files[0].Content) != string(content) {
		t.Errorf("LoadHistory read %+v", files)
	}
}

func TestLoadHistory(t *testing.T) {
	t.Parallel()
	history := filepath.Join(t.TempDir(), "history")
	files, err := LoadHistory(history)
	if err != nil || len(files) != 0 {
		t.Fatalf("a history that does not exist gave %v, %v", files, err)
	}
	write := func(rel string, expected Expected) {
		t.Helper()
		encoded, err := json.Marshal(expected)
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(history, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, encoded, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("vscode/1.148.0/vscode-chat.json", Expected{Client: "vscode", Version: "1.148.0", Surface: "chat"})
	write("vscode/1.148.0/vscode-agents.json", Expected{Client: "vscode", Version: "1.148.0", Surface: "agents"})
	if err := os.WriteFile(filepath.Join(history, "README.md"), []byte("# The history\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A picture's account, in the folder of a surface's pictures.
	pictures := HistoryPictures(history, "vscode", "1.148.0", "chat")
	if err := os.MkdirAll(pictures, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(pictures, "fullscreen.json"), []byte(`{"step":3,"button":"Full screen"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	files, err = LoadHistory(history)
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 2 || files[0].Expected.Surface != "agents" || files[1].Expected.Surface != "chat" {
		t.Errorf("read %+v, want the two files in the order of their paths", files)
	}
	// A file under another version's folder would show its results as that
	// version's.
	write("vscode/1.147.0/vscode-chat.json", Expected{Client: "vscode", Version: "1.146.0", Surface: "chat"})
	if _, err := LoadHistory(history); err == nil || !strings.Contains(err.Error(), "1.146.0") {
		t.Errorf("a file in the wrong version's folder gave %v", err)
	}
}
