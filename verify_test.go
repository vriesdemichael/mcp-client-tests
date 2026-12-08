package main

import (
	"bytes"
	"fmt"
	"image/png"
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

// imageFolder is a consumer folder that keeps a history and images, with
// VS Code's chat accepted at 1.149.0 and its image, and a run's folder of
// VS Code's chat at version, whose view reported in probe_presses and drew
// an image.
func imageFolder(t *testing.T, version string) (expected, run string, got record.Record) {
	t.Helper()
	folder := t.TempDir()
	expected = filepath.Join(folder, "expected")
	for _, dir := range []string{expected, filepath.Join(folder, "history"), filepath.Join(folder, "images")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got = record.Record{Client: "vscode", Version: version, Surface: "chat", Mode: "m", ReportScenario: "probe_presses",
		Checks: []record.Check{{ID: "host.fullscreen", Label: "Offers full screen", Status: record.Works}}}
	accepted := got
	accepted.Version = "1.149.0"
	if err := writeJSON(filepath.Join(expected, "vscode-chat.json"), record.Accept(accepted, nil)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "images", "vscode-chat.png"), []byte("the image of 1.149.0"), 0o644); err != nil {
		t.Fatal(err)
	}
	run = filepath.Join(folder, "out", "vscode")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(run, "records.json"), []record.Record{got}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(run, "probe_presses-chat.view.png"), testViewImage(t), 0o644); err != nil {
		t.Fatal(err)
	}
	return expected, run, got
}

func readImage(t *testing.T, path string) string {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if config, err := png.DecodeConfig(bytes.NewReader(content)); err == nil {
		return fmt.Sprintf("png %dx%d", config.Width, config.Height)
	}
	return string(content)
}

// Accepting a run of another client version moves the surface's image with
// its expected file: the old one to the history, the run's in its place. A
// run of the same version leaves the image as it is.
func TestAcceptMovesTheImageWithTheVersion(t *testing.T) {
	t.Parallel()
	expected, run, same := imageFolder(t, "1.149.0")
	same.Checks[0].Status = record.NotHere
	if err := acceptAll(expected, []record.FoundRecord{{Record: same, Dir: run}}); err != nil {
		t.Fatal(err)
	}
	images := record.ImagesFolder(expected)
	if got := readImage(t, filepath.Join(images, "vscode-chat.png")); got != "the image of 1.149.0" {
		t.Errorf("accepting the same version changed the image to %s", got)
	}

	expected, run, moved := imageFolder(t, "1.150.0")
	if err := acceptAll(expected, []record.FoundRecord{{Record: moved, Dir: run}}); err != nil {
		t.Fatal(err)
	}
	images = record.ImagesFolder(expected)
	if got := readImage(t, filepath.Join(images, "vscode-chat.png")); got != "png 4x3" {
		t.Errorf("the image is %s, want the run's at one pixel to a CSS pixel", got)
	}
	if got := readImage(t, filepath.Join(record.HistoryFolder(expected), "vscode", "1.149.0", "vscode-chat.png")); got != "the image of 1.149.0" {
		t.Errorf("the history keeps %s, want the 1.149.0 image beside its expected file", got)
	}
}

// images writes a surface's image only from a run that is as its expected
// file holds, version included.
func TestImagesWritesOnlyForARunAsExpected(t *testing.T) {
	t.Parallel()
	expected, run, _ := imageFolder(t, "1.149.0")
	if err := runImages([]string{"-expected", expected, run}); err != nil {
		t.Fatal(err)
	}
	if got := readImage(t, filepath.Join(record.ImagesFolder(expected), "vscode-chat.png")); got != "png 4x3" {
		t.Errorf("the image is %s, want the run's", got)
	}
	// A run whose driver took no image of the view leaves the image as it is.
	if err := os.Remove(filepath.Join(run, "probe_presses-chat.view.png")); err != nil {
		t.Fatal(err)
	}
	if err := runImages([]string{"-expected", expected, run}); err != nil {
		t.Fatal(err)
	}
	if got := readImage(t, filepath.Join(record.ImagesFolder(expected), "vscode-chat.png")); got != "png 4x3" {
		t.Errorf("a run without an image changed the image to %s", got)
	}

	expected, run, _ = imageFolder(t, "1.150.0")
	err := runImages([]string{"-expected", expected, run})
	if err == nil || !strings.Contains(err.Error(), "vscode (chat): 1 difference(s)") {
		t.Errorf("a run of another version gave %v, want the surface refused", err)
	}
	if got := readImage(t, filepath.Join(record.ImagesFolder(expected), "vscode-chat.png")); got != "the image of 1.149.0" {
		t.Errorf("a refused run changed the image to %s", got)
	}
	if err := os.RemoveAll(record.ImagesFolder(expected)); err != nil {
		t.Fatal(err)
	}
	if err := runImages([]string{"-expected", expected, run}); err == nil || !strings.Contains(err.Error(), "images") {
		t.Errorf("a folder without images/ gave %v", err)
	}
}
