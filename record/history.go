package record

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// A consumer folder may keep the expected files of the client versions that
// its expected files moved away from, in a folder history/ beside
// expected/. The folder's presence turns it on: drift move and verify
// -accept copy an expected file there, as it was, before they write another
// client version into it. The probe keeps its history so, and the
// compatibility pages are made from it (compat.go).
//
// The layout is history/<client>/<version>/<client>-<surface>.json, so each
// version's folder is a folder of expected files that verify can read.

// HistoryFolder is where the consumer folder whose expected files are in
// expectedDir keeps its history: history/ beside expected/.
func HistoryFolder(expectedDir string) string {
	return filepath.Join(filepath.Dir(filepath.Clean(expectedDir)), "history")
}

// KeepsHistory reports whether the consumer folder whose expected files are
// in expectedDir keeps a history, which it does when the folder exists.
func KeepsHistory(expectedDir string) bool {
	info, err := os.Stat(HistoryFolder(expectedDir))
	return err == nil && info.IsDir()
}

// HistoryPath is where a history keeps the expected file of a client
// surface at a version.
func HistoryPath(history, client, version, surface string) string {
	return filepath.Join(history, client, versionFolder(version), ExpectedName(client, surface))
}

// versionFolder is a version as a folder's name: a character that a file
// system may refuse, such as the colon of a Debian epoch, becomes "_".
func versionFolder(version string) string {
	name := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '-', r == '+':
			return r
		}
		return '_'
	}, version)
	if strings.Trim(name, ".") == "" {
		return strings.Repeat("_", max(len(name), 1))
	}
	return name
}

// KeepInHistory copies the expected file of a client surface, as it is in
// expectedDir, to the history of its own version, and returns where it put
// it. A file the history already holds for that version is replaced, because
// the expected file is the newer result of the same version.
func KeepInHistory(expectedDir string, kept Expected, content []byte) (string, error) {
	path := HistoryPath(HistoryFolder(expectedDir), kept.Client, kept.Version, kept.Surface)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	return path, os.WriteFile(path, content, 0o644) //nolint:gosec // a file of the repository
}

// A HistoryFile is an expected file that a history keeps.
type HistoryFile struct {
	// Path is the file's path, under the history folder.
	Path     string
	Expected Expected
	// Content is the file as it is kept.
	Content []byte
}

// LoadHistory reads every expected file under a history folder, in the
// order of their paths. A history that does not exist holds none. A file
// that is not where its client, version and surface put it is an error,
// because a reader of the history finds a version by its folder. A folder
// inside a version's folder holds a surface's pictures (HistoryPictures),
// and the JSON files in it say what each picture shows: it is not read.
func LoadHistory(history string) ([]HistoryFile, error) {
	var files []HistoryFile
	err := filepath.WalkDir(history, func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && path == history {
			return fs.SkipAll
		}
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if rel, relErr := filepath.Rel(history, path); relErr == nil && len(strings.Split(filepath.ToSlash(rel), "/")) > 2 {
				return fs.SkipDir
			}
			return nil
		}
		if filepath.Ext(path) != ".json" {
			return nil
		}
		content, err := os.ReadFile(path) //nolint:gosec // a file of the repository
		if err != nil {
			return err
		}
		var expected Expected
		if err := json.Unmarshal(content, &expected); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		if want := HistoryPath(history, expected.Client, expected.Version, expected.Surface); filepath.Clean(path) != filepath.Clean(want) {
			return fmt.Errorf("%s holds %s %s (%s), which the history keeps at %s", path, expected.Client, expected.Version, expected.Surface, want)
		}
		files = append(files, HistoryFile{Path: path, Expected: expected, Content: content})
		return nil
	})
	return files, err
}
