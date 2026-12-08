package record

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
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

// ViewImage is the path of the image of a scenario's last view in a client
// surface, as the client drew it with the line of its tool call:
// <scenario>-<surface>.view.png, which the driver cuts from the window when
// the scenario ends. ok is false when the folder holds none: no view drew
// text, the driver could not find the view's area, or the driver takes no
// images.
func ViewImage(dir, scenario, surface string) (path string, ok bool) {
	path = filepath.Join(dir, scenario+"-"+surface+".view.png")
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

// ViewImageNote is what the driver said of its image of a scenario's view in
// a client surface: <scenario>-<surface>.view-image.txt, which holds
// "written", "written; " and what the image leaves out, or "no image: " and
// why there is none. ok is false when the driver wrote no such file.
func ViewImageNote(dir, scenario, surface string) (note string, ok bool) {
	content, err := os.ReadFile(filepath.Join(dir, scenario+"-"+surface+".view-image.txt")) //nolint:gosec // the run's own folder
	if err != nil {
		return "", false
	}
	return strings.TrimSpace(string(content)), true
}

// PressPicture is a picture of the client's whole window that a driver took
// after a press that asked for one: <scenario>-<surface>.picture-<name>.png,
// with <scenario>-<surface>.picture-<name>.json, which names the press.
type PressPicture struct {
	// Step is the press's step in the scenario, counted from 1.
	Step    int    `json:"step"`
	Button  string `json:"button"`
	Picture string `json:"picture"`
	// Said is what the driver said: "written", "written; " and a note, or
	// "no picture: " and why.
	Said string `json:"said"`
	// Path is the picture's file, or "" when the folder holds none.
	Path string `json:"-"`
}

// PressPictures are the pictures that the driver took after the presses of a
// scenario in a client surface, in the order of the presses.
func PressPictures(dir, scenario, surface string) []PressPicture {
	found, _ := filepath.Glob(filepath.Join(dir, scenario+"-"+surface+".picture-*.json"))
	var pictures []PressPicture
	for _, path := range found {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			continue
		}
		var picture PressPicture
		if json.Unmarshal(content, &picture) != nil || picture.Picture == "" {
			continue
		}
		if image := strings.TrimSuffix(path, ".json") + ".png"; fileExists(image) {
			picture.Path = image
		}
		pictures = append(pictures, picture)
	}
	sort.Slice(pictures, func(i, j int) bool { return pictures[i].Step < pictures[j].Step })
	return pictures
}
