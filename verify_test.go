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

// imageFolder is a consumer folder that keeps a history and pictures, whose
// config keeps the showcase's view as showcase, with VS Code's chat accepted
// at 1.149.0 and its card and message pictures, and a run's folder of VS
// Code's chat at version, whose view reported in probe_presses, with its
// card and the showcase's view.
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
	config := `{"server": "probe", "scenarios": [{"name": "probe_showcase", "title": "showcase", "messages": ["SCRIPT_probe_showcase"], "view_picture": "showcase"}]}`
	if err := os.WriteFile(filepath.Join(folder, "clienttests.json"), []byte(config), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(folder, "images", "vscode-chat"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"card.png": "the card of 1.149.0", "message.png": "the message of 1.149.0"} {
		if err := os.WriteFile(filepath.Join(folder, "images", "vscode-chat", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	run = filepath.Join(folder, "out", "vscode")
	if err := os.MkdirAll(run, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writeJSON(filepath.Join(run, "records.json"), []record.Record{got}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"probe_presses-chat.view.png", "probe_showcase-chat.view.png"} {
		if err := os.WriteFile(filepath.Join(run, name), testViewImage(t), 0o644); err != nil {
			t.Fatal(err)
		}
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

// Accepting a run of another client version moves the surface's pictures
// with its expected file: the old ones to the history, the run's in their
// place, and one the run does not give is gone. A run of the same version
// leaves the pictures as they are.
func TestAcceptMovesThePicturesWithTheVersion(t *testing.T) {
	t.Parallel()
	expected, run, same := imageFolder(t, "1.149.0")
	same.Checks[0].Status = record.NotHere
	if err := acceptAll(expected, []record.FoundRecord{{Record: same, Dir: run}}); err != nil {
		t.Fatal(err)
	}
	images := filepath.Join(record.ImagesFolder(expected), "vscode-chat")
	if got := readImage(t, filepath.Join(images, "card.png")); got != "the card of 1.149.0" {
		t.Errorf("accepting the same version changed the card to %s", got)
	}

	expected, run, moved := imageFolder(t, "1.150.0")
	if err := acceptAll(expected, []record.FoundRecord{{Record: moved, Dir: run}}); err != nil {
		t.Fatal(err)
	}
	images = filepath.Join(record.ImagesFolder(expected), "vscode-chat")
	for _, name := range []string{"card.png", "showcase.png"} {
		if got := readImage(t, filepath.Join(images, name)); got != "png 4x3" {
			t.Errorf("%s is %s, want the run's at one pixel to a CSS pixel", name, got)
		}
	}
	if _, err := os.Stat(filepath.Join(images, "message.png")); !os.IsNotExist(err) {
		t.Errorf("the 1.149.0 message picture, which the run does not give, stays: %v", err)
	}
	old := filepath.Join(record.HistoryFolder(expected), "vscode", "1.149.0", "vscode-chat")
	if got := readImage(t, filepath.Join(old, "card.png")) + ", " + readImage(t, filepath.Join(old, "message.png")); got != "the card of 1.149.0, the message of 1.149.0" {
		t.Errorf("the history keeps %s, want the 1.149.0 pictures beside its expected file", got)
	}
}

// images writes a surface's pictures only from a run that is as its
// expected file holds, version included, and keeps a picture the run does
// not give.
func TestImagesWritesOnlyForARunAsExpected(t *testing.T) {
	t.Parallel()
	expected, run, _ := imageFolder(t, "1.149.0")
	if err := runImages([]string{"-expected", expected, run}); err != nil {
		t.Fatal(err)
	}
	images := filepath.Join(record.ImagesFolder(expected), "vscode-chat")
	if got := readImage(t, filepath.Join(images, "card.png")) + ", " + readImage(t, filepath.Join(images, "showcase.png")) + ", " + readImage(t, filepath.Join(images, "message.png")); got != "png 4x3, png 4x3, the message of 1.149.0" {
		t.Errorf("the pictures are %s, want the run's two and the message kept", got)
	}
	// A run whose driver took no image of the view leaves the card as it is.
	if err := os.Remove(filepath.Join(run, "probe_presses-chat.view.png")); err != nil {
		t.Fatal(err)
	}
	if err := runImages([]string{"-expected", expected, run}); err != nil {
		t.Fatal(err)
	}
	if got := readImage(t, filepath.Join(images, "card.png")); got != "png 4x3" {
		t.Errorf("a run without a card changed the card to %s", got)
	}

	expected, run, _ = imageFolder(t, "1.150.0")
	err := runImages([]string{"-expected", expected, run})
	if err == nil || !strings.Contains(err.Error(), "vscode (chat): 1 difference(s)") {
		t.Errorf("a run of another version gave %v, want the surface refused", err)
	}
	if got := readImage(t, filepath.Join(record.ImagesFolder(expected), "vscode-chat", "card.png")); got != "the card of 1.149.0" {
		t.Errorf("a refused run changed the card to %s", got)
	}
	if err := os.RemoveAll(record.ImagesFolder(expected)); err != nil {
		t.Fatal(err)
	}
	if err := runImages([]string{"-expected", expected, run}); err == nil || !strings.Contains(err.Error(), "images") {
		t.Errorf("a folder without images/ gave %v", err)
	}
}
