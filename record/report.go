package record

import (
	_ "embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html/template"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

//go:embed report.html
var reportPage string

var reportTemplate = template.Must(template.New("report").Parse(reportPage))

// MaxScreenshot is the largest screenshot or view image a report holds. A
// driver's screenshot of a whole window, and its image of a view, are far
// smaller, so a larger file is not one of them, and leaving it out keeps the
// report small enough to open in a browser.
const MaxScreenshot = 4 << 20

// Report writes one HTML page of the records found in run folders: for each
// client surface its version and mode, its verdict and differences, and for
// each scenario the image of its last view as the client drew it, the
// screenshot the driver took when the scenario ended, the text the views
// drew, and the scenario's checks. The screenshots are inside
// the page as data: URIs, so the page opens from a downloaded artifact, with
// no server. differences are the verdict's, from Verify, for every record;
// a record with none of its own is as expected.
func Report(w io.Writer, found []FoundRecord, differences []Difference, made time.Time) error {
	page := reportData{Made: made.UTC().Format("2006-01-02 15:04 UTC")}
	seen := map[string]int{}
	for _, f := range found {
		surface := reportSurfaceOf(f, differences)
		// An anchor is the column's name in letters and digits, numbered
		// when two records share it, as two runs of one client would.
		surface.Anchor = anchor(f.Record.Column())
		if n := seen[surface.Anchor]; n > 0 {
			seen[surface.Anchor]++
			surface.Anchor = fmt.Sprintf("%s-%d", surface.Anchor, n+1)
		} else {
			seen[surface.Anchor] = 1
		}
		page.Surfaces = append(page.Surfaces, surface)
	}
	return reportTemplate.Execute(w, page)
}

type reportData struct {
	Made     string
	Surfaces []reportSurface
}

type reportSurface struct {
	Anchor      string
	Column      string
	Client      string
	Version     string
	Surface     string
	Mode        string
	Date        string
	Folder      string
	Verdict     string
	Pass        bool
	Differences []string
	Stops       []reportImage
	Groups      []reportGroup
}

type reportGroup struct {
	Title       string
	Scenario    string
	Ran         string
	Checks      []reportCheck
	ViewImage   *reportImage
	NoViewImage string
	// ViewImageLeavesOut is what the driver said its image of the view
	// leaves out, such as a part the conversation cuts off.
	ViewImageLeavesOut string
	// Pictures are the client's window after each press that asked for one.
	Pictures    []reportPicture
	Screenshot  *reportImage
	NoShot      string
	ViewText    string
	HasViewText bool
}

// reportPicture is a picture of the client's window after a press: the
// press's button and the picture's name for its caption, and the picture or
// why there is none.
type reportPicture struct {
	Button  string
	Name    string
	Image   *reportImage
	Note    string
	Missing string
}

type reportCheck struct {
	ID       string
	Label    string
	Status   string
	Value    string
	Note     string
	Expected string
	Differs  bool
}

type reportImage struct {
	Name string
	// Src is the img element's src attribute, whole: html/template would
	// write each + of the base64 as an entity, which makes the page larger.
	Src template.HTMLAttr
	// Width is the width to show the image at, in CSS pixels, or 0 for its
	// own width.
	Width int
}

func reportSurfaceOf(f FoundRecord, differences []Difference) reportSurface {
	r := f.Record
	surface := reportSurface{
		Column: r.Column(), Client: r.Client, Version: r.Version, Surface: r.Surface, Mode: r.Mode,
		Date: r.Date.UTC().Format("2006-01-02 15:04 UTC"), Folder: f.Dir,
	}
	differs := map[string]Difference{}
	for _, d := range differences {
		if d.Client != r.Client || d.Surface != r.Surface || (d.Evidence != "" && d.Evidence != f.Dir) {
			continue
		}
		surface.Differences = append(surface.Differences, d.String())
		if d.Check != "" {
			differs[d.Check] = d
		}
	}
	switch n := len(surface.Differences); n {
	case 0:
		surface.Verdict, surface.Pass = "as expected", true
	case 1:
		surface.Verdict = "1 difference"
	default:
		surface.Verdict = fmt.Sprintf("%d differences", n)
	}
	for _, path := range StopScreenshots(f.Dir) {
		if image, ok := embed(path); ok {
			surface.Stops = append(surface.Stops, image)
		}
	}
	ran := ranScenarios(f.Dir, r.Surface)
	at := map[string]int{}
	for _, check := range r.Checks {
		key := check.Scenario + "\x00" + check.Group
		i, ok := at[key]
		if !ok {
			i = len(surface.Groups)
			at[key] = i
			surface.Groups = append(surface.Groups, reportGroupOf(f.Dir, r.Surface, check, ran))
		}
		row := reportCheck{ID: check.ID, Label: check.Label, Status: string(check.Status), Value: check.Value, Note: check.Note}
		if d, ok := differs[check.ID]; ok {
			row.Differs, row.Expected = true, d.Expected
		}
		surface.Groups[i].Checks = append(surface.Groups[i].Checks, row)
	}
	return surface
}

func reportGroupOf(dir, surface string, check Check, ran map[string]RanScenario) reportGroup {
	group := reportGroup{Title: check.Group, Scenario: check.Scenario}
	if check.Scenario == "" {
		return group
	}
	if r, ok := ran[check.Scenario]; ok {
		group.Ran = r.Status
		if r.Note != "" {
			group.Ran += ": " + r.Note
		}
	}
	// A driver ends the text with a newline even when no view drew any.
	text, ok := ViewText(dir, check.Scenario, surface)
	group.ViewText, group.HasViewText = strings.TrimSpace(text), ok
	path, shot := ScenarioScreenshot(dir, check.Scenario, surface)
	switch {
	case !shot:
		group.NoShot = "The run's folder holds no screenshot of this scenario, because this client's driver takes none or the scenario did not run."
	default:
		if image, ok := embed(path); ok {
			group.Screenshot = &image
		} else {
			group.NoShot = tooLarge(path)
		}
	}
	// A driver that takes no screenshot takes no image of a view either, and
	// the line above says so already.
	said, hasSaid := ViewImageNote(dir, check.Scenario, surface)
	switch path, ok := ViewImage(dir, check.Scenario, surface); {
	case ok:
		if image, ok := embed(path); ok {
			image.Width = cssWidth(path)
			group.ViewImage = &image
		} else {
			group.NoViewImage = tooLarge(path)
		}
		// What the image leaves out, as the driver measured it.
		if left, cut := strings.CutPrefix(said, "written; "); cut {
			group.ViewImageLeavesOut = left
		}
	case !shot:
	case group.HasViewText && group.ViewText == "":
		group.NoViewImage = "No view drew text in this scenario, so there is no image of a view."
	case hasSaid && strings.HasPrefix(said, "no image: "):
		group.NoViewImage = "There is no image of this scenario's view, because the driver said: " + strings.TrimPrefix(said, "no image: ")
	default:
		group.NoViewImage = "The run's folder holds no image of this scenario's view: the driver could not find the view's area, and its line with \"view image:\" in the client's log says why."
	}
	for _, pressed := range PressPictures(dir, check.Scenario, surface) {
		picture := reportPicture{Button: pressed.Button, Name: pressed.Picture}
		switch {
		case pressed.Path == "":
			picture.Missing = "There is no picture, because the driver said: " + strings.TrimPrefix(pressed.Said, "no picture: ")
		default:
			if image, ok := embed(pressed.Path); ok {
				image.Width = cssWidth(pressed.Path)
				picture.Image = &image
			} else {
				picture.Missing = tooLarge(pressed.Path)
			}
			if note, ok := strings.CutPrefix(pressed.Said, "written; "); ok {
				picture.Note = note
			}
		}
		group.Pictures = append(group.Pictures, picture)
	}
	return group
}

func tooLarge(path string) string {
	return fmt.Sprintf("The image %s is larger than %d MiB, so the report leaves it out; it is in the run's folder.", filepath.Base(path), MaxScreenshot>>20)
}

// ranScenarios is the driver's account of each scenario in the surface, by
// name: the last one, should a scenario have run twice.
func ranScenarios(dir, surface string) map[string]RanScenario {
	out := map[string]RanScenario{}
	content, err := os.ReadFile(filepath.Join(dir, "driver.json")) //nolint:gosec // the run's own folder
	if err != nil {
		return out
	}
	var account Account
	if json.Unmarshal(content, &account) != nil {
		return out
	}
	for _, r := range account.Scenarios {
		if r.Surface == surface {
			out[r.Name] = r
		}
	}
	return out
}

// embed reads a PNG into a data: URI; ok is false when it cannot be read or
// is larger than MaxScreenshot.
func embed(path string) (reportImage, bool) {
	info, err := os.Stat(path)
	if err != nil || info.Size() > MaxScreenshot {
		return reportImage{}, false
	}
	content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
	if err != nil {
		return reportImage{}, false
	}
	// Base64 holds no quote, ampersand or angle bracket, so nothing in it can
	// leave the attribute.
	src := template.HTMLAttr(`src="data:image/png;base64,` + base64.StdEncoding.EncodeToString(content) + `"`) //nolint:gosec // base64 of a file, not markup
	return reportImage{Name: filepath.Base(path), Src: src}, true
}

func anchor(s string) string {
	var out strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			out.WriteRune(r)
			dash = false
		} else if !dash && out.Len() > 0 {
			out.WriteByte('-')
			dash = true
		}
	}
	return strings.TrimSuffix(out.String(), "-")
}

// ViewImageScale is how many pixels of a view's image make one CSS pixel: the
// drivers run the clients at two device pixels to a CSS pixel, so the image is
// sharp. The report shows it at its CSS size.
const ViewImageScale = 2

// cssWidth is the width of a view's image in CSS pixels, or 0 when its PNG
// header cannot be read.
func cssWidth(path string) int {
	file, err := os.Open(path) //nolint:gosec // the run's own folder
	if err != nil {
		return 0
	}
	defer file.Close() //nolint:errcheck // read only
	config, err := png.DecodeConfig(file)
	if err != nil {
		return 0
	}
	return config.Width / ViewImageScale
}
