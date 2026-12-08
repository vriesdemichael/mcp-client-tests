package record

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// A consumer folder may keep pictures of each client surface, in a folder
// images/ beside expected/: images/<client>-<surface>/<name>.png, each at
// one image pixel to a CSS pixel, and a press's picture with the driver's
// <name>.json beside it. The folder's presence turns it on. Which pictures a
// run gives is RunPictures: the view whose report the host rows come from,
// as card; the pictures of that scenario's presses, by their names; and a
// scenario's view_picture and window_picture. verify -accept and drift move
// write a surface's pictures when its client version changes, and keep the
// old ones in history/ beside the old expected file; `clienttests images`
// writes them for a run of the versions the expected files hold. The probe
// keeps its pictures so, and the compatibility pages show them (compat.go).

// KeptCard is the name of the picture of the view whose report the host rows
// come from.
const KeptCard = "card"

// ImagesFolder is where the consumer folder whose expected files are in
// expectedDir keeps its pictures: images/ beside expected/.
func ImagesFolder(expectedDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(expectedDir)), "images")
}

// KeepsImages reports whether the consumer folder whose expected files are
// in expectedDir keeps pictures, which it does when the folder exists.
func KeepsImages(expectedDir string) bool {
	info, err := os.Stat(ImagesFolder(expectedDir))
	return err == nil && info.IsDir()
}

// SurfacePictures is the folder of a client surface's pictures in a folder of
// pictures: images/, or a version's folder in the history.
func SurfacePictures(images, client, surface string) string {
	return filepath.Join(images, client+"-"+surface)
}

// HistoryPictures is where a history keeps the pictures of a client surface
// at a version: beside its expected file.
func HistoryPictures(history, client, version, surface string) string {
	return SurfacePictures(filepath.Join(history, client, versionFolder(version)), client, surface)
}

// A RunPicture is a picture in a run's folder that a consumer folder keeps.
type RunPicture struct {
	// Name is the picture's name in the folder: <name>.png.
	Name string
	// Path is the picture in the run's folder.
	Path string
	// Scale is how many of its pixels make a CSS pixel: a view's image and a
	// press's picture are at the device's pixels, a window's screenshot at
	// CSS pixels already.
	Scale int
	// Note is the press's .json, which the folder keeps beside the picture;
	// empty for another picture.
	Note string
}

// RunPictures are the pictures of a record's run that a consumer folder
// keeps, by name: the view whose report the host rows come from (KeptCard),
// the pictures of that scenario's presses, and the view_picture and
// window_picture that config's scenarios ask for. A picture that the run's
// folder does not hold is left out.
func RunPictures(found FoundRecord, config Config) []RunPicture {
	var pictures []RunPicture
	surface := found.Record.Surface
	if report := found.Record.ReportScenario; report != "" {
		if path, ok := ViewImage(found.Dir, report, surface); ok {
			pictures = append(pictures, RunPicture{Name: KeptCard, Path: path, Scale: ViewImageScale})
		}
		for _, pressed := range PressPictures(found.Dir, report, surface) {
			if pressed.Path != "" {
				pictures = append(pictures, RunPicture{Name: pressed.Picture, Path: pressed.Path, Scale: ViewImageScale,
					Note: strings.TrimSuffix(pressed.Path, ".png") + ".json"})
			}
		}
	}
	for _, scenario := range config.Scenarios {
		if scenario.ViewPicture != "" {
			if path, ok := ViewImage(found.Dir, scenario.Name, surface); ok {
				pictures = append(pictures, RunPicture{Name: scenario.ViewPicture, Path: path, Scale: ViewImageScale})
			}
		}
		if scenario.WindowPicture != "" {
			if path, ok := ScenarioScreenshot(found.Dir, scenario.Name, surface); ok {
				pictures = append(pictures, RunPicture{Name: scenario.WindowPicture, Path: path, Scale: 1})
			}
		}
	}
	return pictures
}

// KeptImage is a run's PNG as a consumer folder keeps it, at one pixel to a
// CSS pixel: one with scale pixels to a CSS pixel is scaled down, each pixel
// the mean of the square of pixels it stands for, so text stays as smooth as
// the image allows. One at a CSS pixel already is kept as it is.
func KeptImage(content []byte, scale int) ([]byte, error) {
	decoded, err := png.Decode(bytes.NewReader(content))
	if err != nil {
		return nil, err
	}
	if scale <= 1 {
		return content, nil
	}
	var out bytes.Buffer
	if err := (&png.Encoder{CompressionLevel: png.BestCompression}).Encode(&out, downscale(decoded, scale)); err != nil {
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

// KeptFiles are the files a picture becomes in a folder of a surface's
// pictures: <name>.png, and <name>.json for a press's picture.
func (p RunPicture) KeptFiles() (map[string][]byte, error) {
	content, err := os.ReadFile(p.Path) //nolint:gosec // a run's own folder
	if err != nil {
		return nil, err
	}
	kept, err := KeptImage(content, p.Scale)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", p.Path, err)
	}
	files := map[string][]byte{p.Name + ".png": kept}
	if p.Note != "" {
		note, err := os.ReadFile(p.Note) //nolint:gosec // a run's own folder
		if err != nil {
			return nil, err
		}
		files[p.Name+".json"] = note
	}
	return files, nil
}

// KeptPictures are the files in a folder of a surface's pictures, by their
// names; none when the folder does not exist.
func KeptPictures(folder string) (map[string][]byte, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	files := map[string][]byte{}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		content, err := os.ReadFile(filepath.Join(folder, entry.Name())) //nolint:gosec // a folder of the repository
		if err != nil {
			return nil, err
		}
		files[entry.Name()] = content
	}
	return files, nil
}

// PictureNames are the names of the pictures among a folder's files, in
// order.
func PictureNames(files map[string][]byte) []string {
	var names []string
	for file := range files {
		if name, ok := strings.CutSuffix(file, ".png"); ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}
