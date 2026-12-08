package record

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPicturesAreBesideTheExpectedFiles(t *testing.T) {
	t.Parallel()
	if got, want := ImagesFolder(filepath.FromSlash("probe/expected")), filepath.FromSlash("probe/images"); got != want {
		t.Errorf("ImagesFolder = %q, want %q", got, want)
	}
	if got, want := SurfacePictures("images", "codex", "chat"), filepath.FromSlash("images/codex-chat"); got != want {
		t.Errorf("SurfacePictures = %q, want %q", got, want)
	}
	if got, want := HistoryPictures("history", "codex", "1:26.1~rc1", "chat"), filepath.FromSlash("history/codex/1_26.1_rc1/codex-chat"); got != want {
		t.Errorf("HistoryPictures = %q, want %q, beside the version's expected file", got, want)
	}
	folder := t.TempDir()
	expected := filepath.Join(folder, "expected")
	if KeepsImages(expected) {
		t.Error("a folder without images/ keeps images")
	}
	if err := os.Mkdir(filepath.Join(folder, "images"), 0o755); err != nil {
		t.Fatal(err)
	}
	if !KeepsImages(expected) {
		t.Error("a folder with images/ keeps no images")
	}
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// A view's image and a press's picture have two pixels to a CSS pixel; the
// kept picture has one, each the mean of the square it stands for. A window's
// screenshot has one already, and is kept as it is.
func TestKeptImageHasOnePixelToACSSPixel(t *testing.T) {
	t.Parallel()
	// 5 by 3 at two pixels to a CSS pixel: a 3 by 2 image, whose last
	// column and row are the means of the pixels there are.
	src := image.NewNRGBA(image.Rect(0, 0, 5, 3))
	for y := range 3 {
		for x := range 5 {
			src.Set(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
		}
	}
	src.Set(0, 0, color.NRGBA{A: 255})
	src.Set(1, 1, color.NRGBA{A: 255})
	kept, err := KeptImage(encodePNG(t, src), ViewImageScale)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(kept))
	if err != nil {
		t.Fatal(err)
	}
	if got := img.Bounds().Size(); got != image.Pt(3, 2) {
		t.Fatalf("the kept image is %v, want 3x2", got)
	}
	// Two black and two white pixels make a grey one.
	if r, _, _, _ := img.At(0, 0).RGBA(); r>>8 < 126 || r>>8 > 129 {
		t.Errorf("the first pixel is %v, want the mean of two black and two white", img.At(0, 0))
	}
	if r, _, _, a := img.At(2, 1).RGBA(); r>>8 != 255 || a>>8 != 255 {
		t.Errorf("the corner pixel is %v, want white", img.At(2, 1))
	}
	window := encodePNG(t, src)
	if same, err := KeptImage(window, 1); err != nil || !bytes.Equal(same, window) {
		t.Errorf("a window's screenshot was not kept as it is (%v)", err)
	}
	if _, err := KeptImage([]byte("not a png"), ViewImageScale); err == nil {
		t.Error("a file that is no PNG was kept")
	}
}

// The pictures a run gives: the card of the scenario that reported, that
// scenario's presses' pictures with their notes, and the scenarios' view and
// window pictures. One the run's folder lacks is left out.
func TestRunPictures(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	files := map[string]string{
		"probe_links-chat.view.png":                "",
		"probe_links-chat.picture-fullscreen.png":  "",
		"probe_links-chat.picture-fullscreen.json": `{"step": 3, "button": "Full screen", "picture": "fullscreen", "said": "written"}`,
		// A press whose picture could not be taken has a note alone.
		"probe_links-chat.picture-message.json": `{"step": 9, "button": "Send a message", "picture": "message", "said": "no picture: the window did not settle"}`,
		// A press of another scenario is not the report's.
		"probe_presses-chat.picture-fullscreen.png":  "",
		"probe_presses-chat.picture-fullscreen.json": `{"step": 3, "button": "Full screen", "picture": "fullscreen", "said": "written"}`,
		"probe_showcase-chat.view.png":               "",
		"probe-chat.png":                             "",
	}
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	config := Config{Scenarios: []Scenario{
		{Name: "probe", WindowPicture: "inline"},
		{Name: "probe_showcase", ViewPicture: "showcase"},
		{Name: "app_only", ViewPicture: "app_only"},
	}}
	found := FoundRecord{Dir: dir, Record: Record{Client: "codex", Surface: "chat", ReportScenario: "probe_links"}}
	var got []string
	for _, p := range RunPictures(found, config) {
		got = append(got, fmt.Sprintf("%s %s %s %d", p.Name, filepath.Base(p.Path), filepath.Base(p.Note), p.Scale))
	}
	want := []string{
		"card probe_links-chat.view.png . 2",
		"fullscreen probe_links-chat.picture-fullscreen.png probe_links-chat.picture-fullscreen.json 2",
		"inline probe-chat.png . 1",
		"showcase probe_showcase-chat.view.png . 2",
	}
	if !slices.Equal(got, want) {
		t.Errorf("RunPictures gave\n%q\nwant\n%q", got, want)
	}
	found.Record.ReportScenario = ""
	if pictures := RunPictures(found, config); len(pictures) != 2 {
		t.Errorf("a run without a report gave %d pictures, want the scenarios' two alone", len(pictures))
	}
}

func TestKeptPictures(t *testing.T) {
	t.Parallel()
	folder := filepath.Join(t.TempDir(), "codex-chat")
	if files, err := KeptPictures(folder); err != nil || files != nil {
		t.Fatalf("a folder that does not exist holds %v, %v", files, err)
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"card.png", "message.png", "message.json"} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files, err := KeptPictures(folder)
	if err != nil {
		t.Fatal(err)
	}
	if names := PictureNames(files); !slices.Equal(names, []string{"card", "message"}) || string(files["message.json"]) != "message.json" {
		t.Errorf("the folder holds %v, %q", names, files)
	}
}
