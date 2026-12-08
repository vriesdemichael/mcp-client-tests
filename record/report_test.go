package record

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const reportRuns = "testdata/report/runs"

// A scenario's screenshot is the one its driver took when it ended, not
// one the driver took on the way, such as the client as it started.
func TestScenarioScreenshotIsTheOneTakenAtTheEnd(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(reportRuns, "vscode")
	path, ok := ScenarioScreenshot(dir, "greet", "chat")
	if !ok || filepath.Base(path) != "greet-chat.png" {
		t.Errorf("greet in chat gave %q, %v", path, ok)
	}
	for _, missing := range [][2]string{{"greet", "agents"}, {"greet_press", "chat"}} {
		if path, ok := ScenarioScreenshot(dir, missing[0], missing[1]); ok {
			t.Errorf("%s in %s, which has no screenshot, gave %q", missing[0], missing[1], path)
		}
	}
	if path, ok := ScenarioScreenshot(filepath.Join(reportRuns, "claude-code"), "greet", "cli"); ok {
		t.Errorf("a client that takes no screenshots gave %q", path)
	}
	stops := StopScreenshots(dir)
	if len(stops) != 1 || filepath.Base(stops[0]) != "drift-01-send-a-message.png" {
		t.Errorf("the screenshots where the driver stopped are %v", stops)
	}
}

// A scenario's view image is <scenario>-<surface>.view.png, and a scenario
// without one has none, not its screenshot instead.
func TestViewImageIsTheScenariosOwn(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(reportRuns, "vscode")
	if path, ok := ViewImage(dir, "greet", "chat"); !ok || filepath.Base(path) != "greet-chat.view.png" {
		t.Errorf("greet in chat gave %q, %v", path, ok)
	}
	if path, ok := ViewImage(dir, "add", "chat"); ok {
		t.Errorf("add, which drew no view, gave %q", path)
	}
	if path, ok := ViewImage(filepath.Join(reportRuns, "claude-code"), "greet", "cli"); ok {
		t.Errorf("a client that draws no views gave %q", path)
	}
}

func TestViewTextTellsNoneFromEmpty(t *testing.T) {
	t.Parallel()
	dir := filepath.Join(reportRuns, "vscode")
	if text, ok := ViewText(dir, "add", "chat"); !ok || strings.TrimSpace(text) != "" {
		t.Errorf("an empty view text gave %q, %v", text, ok)
	}
	if text, ok := ViewText(dir, "greet", "chat"); !ok || !strings.HasPrefix(text, "Example greeting card") {
		t.Errorf("greet's view text gave %q, %v", text, ok)
	}
	if _, ok := ViewText(dir, "greet_press", "chat"); ok {
		t.Error("a scenario with no view text gave some")
	}
}

// report makes the fixture's report, judged against its expected files.
func report(t *testing.T) string {
	t.Helper()
	found, err := FindRecords(reportRuns)
	if err != nil {
		t.Fatal(err)
	}
	if len(found) != 2 {
		t.Fatalf("found %d records, want 2", len(found))
	}
	var differences []Difference
	for _, f := range found {
		expected, ok, err := LoadExpected("testdata/report/expected", f.Record.Client, f.Record.Surface)
		if err != nil || !ok {
			t.Fatalf("expected file of %s: %v, %v", f.Record.Column(), ok, err)
		}
		differences = append(differences, Verify(expected, f.Record, f.Dir)...)
	}
	var out bytes.Buffer
	if err := Report(&out, found, differences, time.Date(2026, 12, 8, 11, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func dataURI(t *testing.T, name string) string {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(reportRuns, "vscode", name))
	if err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(content)
}

// Each scenario's screenshot is in the page, under that scenario's heading
// and before the next one's; screenshots that are no scenario's are not.
func TestReportPutsEachScreenshotUnderItsScenario(t *testing.T) {
	t.Parallel()
	page := report(t)
	// The vscode surface's section, from its heading on: the claude-code
	// surface before it has scenarios of the same titles.
	page = page[strings.Index(page, `<h2 id="vscode-1-149-0-chat">`):]
	sections := map[string][2]string{
		"add-chat.png":   {"<h3>add: a tool without a view</h3>", "<h3>greet: the greeting card</h3>"},
		"greet-chat.png": {"<h3>greet: the greeting card</h3>", "<h3>greet, then Greet again pressed on the card</h3>"},
	}
	for name, bounds := range sections {
		start, end := strings.Index(page, bounds[0]), strings.Index(page, bounds[1])
		at := strings.Index(page, dataURI(t, name))
		if start < 0 || end < 0 || at < start || at > end {
			t.Errorf("%s is at %d, not between %q (%d) and %q (%d)", name, at, bounds[0], start, bounds[1], end)
		}
	}
	if strings.Contains(page, dataURI(t, "00-home.png")) {
		t.Error("the screenshot of the client as it started is in the page")
	}
	stops := strings.Index(page, "<h3>Where the driver stopped</h3>")
	if at := strings.Index(page, dataURI(t, "drift-01-send-a-message.png")); stops < 0 || at < stops {
		t.Errorf("the drift screenshot is at %d, the section where the driver stopped at %d", at, stops)
	}
	if !strings.Contains(page, "holds no screenshot of this scenario") {
		t.Error("a scenario without a screenshot does not say so")
	}
}

// The view's image comes first in its scenario, at half its pixel width,
// and the whole window second. A scenario whose views drew nothing says why
// it has no image; one without a screenshot says that once, not again for
// the view.
func TestReportShowsTheViewImageFirstAndTheWindowSecond(t *testing.T) {
	t.Parallel()
	whole := report(t)
	page := whole[strings.Index(whole, `<h2 id="vscode-1-149-0-chat">`):]
	greet := page[strings.Index(page, "<h3>greet: the greeting card</h3>"):strings.Index(page, "<h3>greet, then Greet again pressed on the card</h3>")]
	view, window := strings.Index(greet, dataURI(t, "greet-chat.view.png")), strings.Index(greet, dataURI(t, "greet-chat.png"))
	if view < 0 || window < 0 || view > window {
		t.Errorf("in greet, the view image is at %d and the window at %d", view, window)
	}
	// The fixture's image is 4 pixels wide: 2 CSS pixels.
	if !strings.Contains(greet, dataURI(t, "greet-chat.view.png")+`" width="2"`) {
		t.Error("the view image is not shown at its CSS width")
	}
	add := page[strings.Index(page, "<h3>add: a tool without a view</h3>"):strings.Index(page, "<h3>greet: the greeting card</h3>")]
	if !strings.Contains(add, "No view drew text in this scenario, so there is no image of a view.") {
		t.Error("a scenario whose views drew nothing does not say why it has no view image")
	}
	if strings.Contains(whole, "no image of this scenario's view") {
		t.Error("a scenario without a screenshot also says that it has no view image")
	}
}

// A scenario whose view drew text but has no image says that the driver
// could not find the view's area, and where it said why.
func TestReportSaysWhyAViewThatDrewHasNoImage(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"greet-chat.png", "greet-chat.view.txt"} {
		content, err := os.ReadFile(filepath.Join(reportRuns, "vscode", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	group := reportGroupOf(dir, "chat", Check{Group: "greet", Scenario: "greet"}, nil)
	if group.ViewImage != nil || !strings.Contains(group.NoViewImage, `"view image:"`) {
		t.Errorf("a view that drew text without an image gave %+v, %q", group.ViewImage, group.NoViewImage)
	}
	// With the driver's note, the report gives the driver's reason.
	if err := os.WriteFile(filepath.Join(dir, "greet-chat.view-image.txt"), []byte("no image: the view is outside the conversation\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	group = reportGroupOf(dir, "chat", Check{Group: "greet", Scenario: "greet"}, nil)
	if !strings.HasSuffix(group.NoViewImage, "the driver said: the view is outside the conversation") {
		t.Errorf("the driver's reason gave %q", group.NoViewImage)
	}
}

// An image that leaves part of the view out says so beside it, in the
// driver's words.
func TestReportSaysWhatAViewImageLeavesOut(t *testing.T) {
	t.Parallel()
	page := report(t)
	if !strings.Contains(page, "The image does not show the whole view: cut: the conversation shows 300 of the view&#39;s 900 px.") {
		t.Error("the image's cut is not in the page")
	}
}

// A scenario's press pictures are in the order of the presses, under the
// view's image and above the whole window at the scenario's end, each named
// by its button and its picture's name; a picture the driver could not take
// says why.
func TestReportShowsThePressPictures(t *testing.T) {
	t.Parallel()
	pictures := PressPictures(filepath.Join(reportRuns, "vscode"), "greet", "chat")
	if len(pictures) != 2 || pictures[0].Picture != "after" || pictures[1].Picture != "closed" ||
		filepath.Base(pictures[0].Path) != "greet-chat.picture-after.png" || pictures[1].Path != "" {
		t.Fatalf("the press pictures are %+v", pictures)
	}
	whole := report(t)
	page := whole[strings.Index(whole, `<h2 id="vscode-1-149-0-chat">`):]
	greet := page[strings.Index(page, "<h3>greet: the greeting card</h3>"):strings.Index(page, "<h3>greet, then Greet again pressed on the card</h3>")]
	view, picture, window := strings.Index(greet, dataURI(t, "greet-chat.view.png")), strings.Index(greet, dataURI(t, "greet-chat.picture-after.png")), strings.Index(greet, dataURI(t, "greet-chat.png"))
	if view < 0 || picture < view || window < picture {
		t.Errorf("in greet, the view image is at %d, the press picture at %d and the window at %d", view, picture, window)
	}
	// The fixture's picture is 6 pixels wide: 3 CSS pixels.
	if !strings.Contains(greet, dataURI(t, "greet-chat.picture-after.png")+`" width="3"`) {
		t.Error("the press picture is not shown at its CSS width")
	}
	for _, want := range []string{
		"window after pressing &quot;Greet again&quot; (picture after).",
		"window after pressing &quot;Close&quot; (picture closed).",
		"There is no picture, because the driver said: the app has no window",
	} {
		if !strings.Contains(greet, want) {
			t.Errorf("greet does not say %q", want)
		}
	}
}

func TestReportGivesEachVerdictAndDifference(t *testing.T) {
	t.Parallel()
	page := report(t)
	for _, want := range []string{
		`<a href="#vscode-1-149-0-chat">vscode (chat)</a>`,
		`<h2 id="vscode-1-149-0-chat">vscode 1.149.0 (chat)</h2>`,
		`<h2 id="claude-code-2-1-337-cli">claude-code 2.1.337 (cli)</h2>`,
		"1 difference",
		"as expected",
		"expected: works: Example greeting card",
		"timeout: the views never showed Hello, Ada!",
		"scripted model through ANTHROPIC_BASE_URL",
		"None: no view drew text in this scenario.",
		"Made by <code>clienttests report</code> on 2026-12-08 11:00 UTC",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if got := strings.Count(page, `<tr class="differs">`); got != 1 {
		t.Errorf("%d rows are marked as differing, want 1", got)
	}
}

// The page stands alone: it loads nothing, runs nothing, and what the views
// drew is text in it, not markup.
func TestReportLoadsNothingAndEscapesTheViewsText(t *testing.T) {
	t.Parallel()
	page := report(t)
	if strings.Contains(page, "<script>") {
		t.Error("the page holds a script: the view's text was not escaped")
	}
	if !strings.Contains(page, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Error("the view's text is not in the page")
	}
	for _, loads := range []string{"<link", "http://", "https://", "@import", "url("} {
		if strings.Contains(page, loads) {
			t.Errorf("the page holds %q, so it would load something", loads)
		}
	}
}

func TestReportOfNoRecordsSaysSo(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := Report(&out, nil, nil, time.Now()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "nothing to report") {
		t.Error("an empty report does not say there is nothing to report")
	}
}

func TestAnchorKeepsLettersAndDigits(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{
		"vscode 1.149.0 (chat)":            "vscode-1-149-0-chat",
		"claude-desktop 18.35363.2 (code)": "claude-desktop-18-35363-2-code",
		"  Codex 26.1201.41126 (chat)  ":   "codex-26-1201-41126-chat",
	} {
		if got := anchor(in); got != want {
			t.Errorf("anchor(%q) = %q, want %q", in, got, want)
		}
	}
}

// A file larger than any window's screenshot is left out, so one stray file
// cannot make the page too large to open.
func TestEmbedLeavesOutAFileTooLargeForAScreenshot(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "huge-chat.png")
	if err := os.WriteFile(path, make([]byte, MaxScreenshot+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := embed(path); ok {
		t.Error("a file larger than MaxScreenshot was put in the page")
	}
	if _, ok := embed(filepath.Join(reportRuns, "vscode", "greet-chat.png")); !ok {
		t.Error("a screenshot was left out")
	}
}
