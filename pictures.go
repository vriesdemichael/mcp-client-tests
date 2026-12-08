package main

// The pictures a consumer folder keeps of each client surface
// (record.ImagesFolder): which files verify -accept, drift move and
// `clienttests images` write, keep in the history and remove.

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// folderConfig is the config of the consumer folder whose expected files are
// in expectedDir, for the pictures its scenarios ask a folder to keep; an
// empty one when the folder has none, which keeps the card and the presses'
// pictures alone.
func folderConfig(expectedDir string) (record.Config, error) {
	path := filepath.Join(filepath.Dir(filepath.Clean(expectedDir)), "clienttests.json")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return record.Config{}, nil
	}
	return record.LoadConfig(path)
}

// runFiles are the files that a run's pictures of a surface become in its
// folder of pictures, by their paths there.
func runFiles(folder string, found record.FoundRecord, config record.Config) (map[string][]byte, error) {
	files := map[string][]byte{}
	for _, picture := range record.RunPictures(found, config) {
		kept, err := picture.KeptFiles()
		if err != nil {
			return nil, err
		}
		for name, content := range kept {
			files[filepath.Join(folder, name)] = content
		}
	}
	return files, nil
}

// movedPictures are the changes that move a client surface's pictures from
// version old to the version of a run: each file it keeps goes, as it is, to
// the history beside the old expected file when the folder keeps one, and the
// run's pictures take their place. A kept file that the run gives no new one
// of is removed, because it shows the old version. run is nil when no run of
// the new version is at hand, as before the client has run: the surface is
// then left without pictures. old is empty for a surface that had no
// expected file.
func movedPictures(expectedDir, client, surface, old string, keepHistory bool, run *record.FoundRecord, config record.Config) ([]fileChange, error) {
	folder := record.SurfacePictures(record.ImagesFolder(expectedDir), client, surface)
	kept, err := record.KeptPictures(folder)
	if err != nil {
		return nil, err
	}
	fresh := map[string][]byte{}
	if run != nil {
		if fresh, err = runFiles(folder, *run, config); err != nil {
			return nil, err
		}
	}
	var changes []fileChange
	for _, name := range sortedKeys(kept) {
		if old != "" && keepHistory {
			history := record.HistoryPictures(record.HistoryFolder(expectedDir), client, old, surface)
			changes = append(changes, fileChange{Path: filepath.Join(history, name), Content: kept[name]})
		}
		if _, replaced := fresh[filepath.Join(folder, name)]; !replaced {
			changes = append(changes, fileChange{Removed: filepath.Join(folder, name)})
		}
	}
	for _, path := range sortedKeys(fresh) {
		changes = append(changes, fileChange{Path: path, Content: fresh[path]})
	}
	return changes, nil
}

// refreshedPictures are the changes that write a run's pictures of a client
// surface over the ones the folder keeps, at the same client version. A
// picture the run does not give stays as it is.
func refreshedPictures(expectedDir string, run record.FoundRecord, config record.Config) ([]fileChange, error) {
	folder := record.SurfacePictures(record.ImagesFolder(expectedDir), run.Record.Client, run.Record.Surface)
	fresh, err := runFiles(folder, run, config)
	if err != nil {
		return nil, err
	}
	changes := make([]fileChange, 0, len(fresh))
	for _, path := range sortedKeys(fresh) {
		changes = append(changes, fileChange{Path: path, Content: fresh[path]})
	}
	return changes, nil
}

// applyChanges writes and removes what changes say, in their order, and
// says each when out is not nil.
func applyChanges(changes []fileChange, out io.Writer) error {
	for _, change := range changes {
		if change.Path != "" {
			if err := os.MkdirAll(filepath.Dir(change.Path), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(change.Path, change.Content, 0o644); err != nil { //nolint:gosec // files of the repository
				return err
			}
			if out != nil {
				_, _ = fmt.Fprintln(out, "wrote "+change.Path)
			}
		}
		if change.Removed != "" {
			if err := os.Remove(change.Removed); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
			if out != nil {
				_, _ = fmt.Fprintln(out, "removed "+change.Removed)
			}
		}
	}
	return nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return slices.Clip(keys)
}
