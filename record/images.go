package record

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
)

// A consumer folder may keep a picture of each client surface's view, in a
// folder images/ beside expected/: images/<client>-<surface>.png, the image
// of the view of the scenario whose report the host rows come from
// (Record.ReportScenario), at one image pixel to a CSS pixel. The folder's
// presence turns it on. verify -accept and drift move write a surface's
// image when its client version changes, and keep the old one in the
// history beside its expected file; `clienttests images` writes them for a
// run of the versions the expected files hold. The probe keeps its images
// so, and the compatibility pages show them (compat.go).

// ImagesFolder is where the consumer folder whose expected files are in
// expectedDir keeps its images: images/ beside expected/.
func ImagesFolder(expectedDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(expectedDir)), "images")
}

// KeepsImages reports whether the consumer folder whose expected files are
// in expectedDir keeps images, which it does when the folder exists.
func KeepsImages(expectedDir string) bool {
	info, err := os.Stat(ImagesFolder(expectedDir))
	return err == nil && info.IsDir()
}

// ImageName is the file a client surface's image is kept in.
func ImageName(client, surface string) string {
	return client + "-" + surface + ".png"
}

// HistoryImagePath is where a history keeps the image of a client surface
// at a version: beside its expected file.
func HistoryImagePath(history, client, version, surface string) string {
	return filepath.Join(history, client, versionFolder(version), ImageName(client, surface))
}

// RunImage is the image of a record's view in its run's folder: the view of
// the scenario whose report the host rows come from. ok is false when no
// view reported or the run's folder holds no image of it.
func RunImage(found FoundRecord) (path string, ok bool) {
	if found.Record.ReportScenario == "" {
		return "", false
	}
	return ViewImage(found.Dir, found.Record.ReportScenario, found.Record.Surface)
}

// KeptImage is a view's image as a consumer folder keeps it: the PNG of a
// run, which has ViewImageScale pixels to a CSS pixel, scaled down to one
// pixel to a CSS pixel. Each pixel is the mean of the square of pixels it
// takes the place of, so text stays as smooth as the image allows.
func KeptImage(content []byte) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	scaled := downscale(decoded, ViewImageScale)
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, scaled); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// downscale is an image n times smaller in each direction, each pixel the
// mean of the n by n pixels it stands for; at the right and bottom edges,
// of those there are.
func downscale(src image.Image, n int) *image.RGBA {
	bounds := src.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), src, bounds.Min, draw.Src)
	width, height := (bounds.Dx()+n-1)/n, (bounds.Dy()+n-1)/n
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			var sum [4]int
			count := 0
			for dy := range n {
				for dx := range n {
					sx, sy := x*n+dx, y*n+dy
					if sx >= bounds.Dx() || sy >= bounds.Dy() {
						continue
					}
					at := rgba.PixOffset(sx, sy)
					for c := range 4 {
						sum[c] += int(rgba.Pix[at+c])
					}
					count++
				}
			}
			at := out.PixOffset(x, y)
			for c := range 4 {
				out.Pix[at+c] = uint8((sum[c] + count/2) / count) //nolint:gosec // the mean of bytes is a byte
			}
		}
	}
	return out
}

// WriteKeptImage writes the image of a run at path as a consumer folder
// keeps it (KeptImage), to dst.
func WriteKeptImage(src, dst string) error {
	content, err := os.ReadFile(src) //nolint:gosec // a run's own folder
	if err != nil {
		return err
	}
	kept, err := KeptImage(content)
	if err != nil {
		return fmt.Errorf("%s: %w", src, err)
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	return os.WriteFile(dst, kept, 0o644) //nolint:gosec // a file of the repository
}
