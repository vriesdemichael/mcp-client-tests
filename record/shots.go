package record

import (
	"os"
	"path/filepath"
	"sort"
)

// ScenarioScreenshot is the path of the screenshot that a run's folder holds
// of a scenario in a client surface: <scenario>-<surface>.png, which the
// driver takes when the scenario ends, so it shows what the views drew. ok is
// false when the folder holds none, as for a driver that takes no
// screenshots or a scenario that never ran. A driver takes other screenshots
// too, such as the client as it started (00-home.png) or a composer that took
// no click (<scenario>-composer.png); none of those is a scenario's.
func ScenarioScreenshot(dir, scenario, surface string) (path string, ok bool) {
	path = filepath.Join(dir, scenario+"-"+surface+".png")
	if !fileExists(path) {
		return "", false
	}
	return path, true
}

// ViewText is the text that the views drew in a scenario in a client
// surface, as the driver read it when the scenario ended:
// <scenario>-<surface>.view.txt. ok is false when the driver wrote none.
func ViewText(dir, scenario, surface string) (text string, ok bool) {
	content, err := os.ReadFile(filepath.Join(dir, scenario+"-"+surface+".view.txt")) //nolint:gosec // the run's own folder
	if err != nil {
		return "", false
	}
	return string(content), true
}

// StopScreenshots are the screenshots that a driver took where it stopped:
// drift-*.png at a step that found no match in the layout file, and
// failure.png when the driver failed otherwise. They are sorted by name,
// which is the order the driver took them in.
func StopScreenshots(dir string) []string {
	found, _ := filepath.Glob(filepath.Join(dir, "drift-*.png"))
	if path := filepath.Join(dir, "failure.png"); fileExists(path) {
		found = append(found, path)
	}
	sort.Strings(found)
	return found
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
