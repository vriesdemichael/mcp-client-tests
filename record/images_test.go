package record

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestImagesAreBesideTheExpectedFiles(t *testing.T) {
	t.Parallel()
	if got, want := ImagesFolder(filepath.FromSlash("probe/expected")), filepath.FromSlash("probe/images"); got != want {
		t.Errorf("ImagesFolder = %q, want %q", got, want)
	}
	if got, want := HistoryImagePath("history", "codex", "1:26.1~rc1", "chat"), filepath.FromSlash("history/codex/1_26.1_rc1/codex-chat.png"); got != want {
		t.Errorf("HistoryImagePath = %q, want %q, beside the version's expected file", got, want)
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

// A run's image has ViewImageScale pixels to a CSS pixel; the kept image has
// one, each the mean of the square it stands for.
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
	kept, err := KeptImage(encodePNG(t, src))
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
	if _, err := KeptImage([]byte("not a png")); err == nil {
		t.Error("a file that is no PNG was kept")
	}
}

func TestRunImageIsTheReportsView(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	found := FoundRecord{Dir: dir, Record: Record{Client: "codex", Surface: "chat"}}
	if _, ok := RunImage(found); ok {
		t.Error("a record without a report has an image")
	}
	found.Record.ReportScenario = "probe_links"
	if _, ok := RunImage(found); ok {
		t.Error("a run's folder without the view's image has one")
	}
	if err := os.WriteFile(filepath.Join(dir, "probe_links-chat.view.png"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if path, ok := RunImage(found); !ok || filepath.Base(path) != "probe_links-chat.view.png" {
		t.Errorf("RunImage = %q, %v, want the view of probe_links in chat", path, ok)
	}
}
