package main

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// fakeFiles is a file system whose files are root's but those named in
// owners, and which records what giveTo changes.
type fakeFiles struct {
	owners  map[string][2]int
	chowned []string
	modes   map[string]fs.FileMode
	refuse  string
}

func (f *fakeFiles) files(t *testing.T, dir string) files {
	t.Helper()
	// giveTo asks for a file's owner by its info alone, so the test finds
	// the file's name by the info's own.
	return files{
		owner: func(info fs.FileInfo) (int, int, bool) {
			owner := f.owners[info.Name()]
			return owner[0], owner[1], true
		},
		lchown: func(path string, uid, gid int) error {
			if filepath.Base(path) == f.refuse {
				return errors.New("refused " + f.refuse)
			}
			rel, err := filepath.Rel(dir, path)
			if err != nil {
				t.Fatal(err)
			}
			f.chowned = append(f.chowned, filepath.ToSlash(rel))
			if uid != 1001 || gid != 118 {
				t.Errorf("%s given to %d:%d, want 1001:118", rel, uid, gid)
			}
			return nil
		},
		chmod: func(path string, mode fs.FileMode) error {
			f.modes[filepath.Base(path)] = mode
			return nil
		},
	}
}

// runFolder is a run's folder with a file, a folder that holds a file, and
// a file that is the consumer's already.
func runFolder(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "calibrate"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"records.json", "calibrate/window.png", "theirs.txt"} {
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestGiveToChangesTheOwnerOfTheFolderAndAllItHolds(t *testing.T) {
	dir := runFolder(t)
	fake := &fakeFiles{owners: map[string][2]int{"theirs.txt": {1001, 118}}, modes: map[string]fs.FileMode{}}
	if err := giveTo(dir, 1001, 118, fake.files(t, dir)); err != nil {
		t.Fatal(err)
	}
	slices.Sort(fake.chowned)
	// The folder itself, which is a mount, and everything in it but the
	// file that had that owner already.
	want := []string{".", "calibrate", "calibrate/window.png", "records.json"}
	if !slices.Equal(fake.chowned, want) {
		t.Errorf("giveTo changed the owner of %v, want %v", fake.chowned, want)
	}
}

func TestGiveToTakesAwayTheRightOfOthersToWrite(t *testing.T) {
	dir := runFolder(t)
	// What a file system that keeps modes says of each file, and what one
	// that keeps none says of all: the test asks what giveTo must change of
	// the modes that this file system reports.
	if err := os.Chmod(filepath.Join(dir, "records.json"), 0o666); err != nil {
		t.Fatal(err)
	}
	writable := map[string]fs.FileMode{}
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o002 != 0 {
			writable[filepath.Base(path)] = info.Mode().Perm()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, reported := writable["records.json"]; !reported {
		t.Fatalf("this file system does not report records.json as writable by others after chmod 666: %v", writable)
	}
	fake := &fakeFiles{modes: map[string]fs.FileMode{}}
	if err := giveTo(dir, 0, 0, fake.files(t, dir)); err != nil {
		t.Fatal(err)
	}
	if len(fake.chowned) != 0 {
		t.Errorf("giveTo changed the owner of %v, which had that owner already", fake.chowned)
	}
	if len(fake.modes) != len(writable) {
		t.Errorf("giveTo changed the mode of %v, want exactly those writable by others: %v", fake.modes, writable)
	}
	for name, had := range writable {
		if got, want := fake.modes[name], had&^0o002; got != want {
			t.Errorf("%s: mode set to %v, want %v", name, got, want)
		}
	}
}

func TestGiveToGoesOnPastAFileItCannotChange(t *testing.T) {
	dir := runFolder(t)
	fake := &fakeFiles{refuse: "records.json", modes: map[string]fs.FileMode{}}
	err := giveTo(dir, 1001, 118, fake.files(t, dir))
	if err == nil || !strings.Contains(err.Error(), "refused records.json") {
		t.Fatalf("giveTo returned %v, want the refusal of records.json", err)
	}
	if !slices.Contains(fake.chowned, "theirs.txt") || !slices.Contains(fake.chowned, "calibrate/window.png") {
		t.Errorf("giveTo stopped at the file it could not change: it changed %v", fake.chowned)
	}
}

// On a system whose files have owners, a folder that is this user's already
// keeps its owner and loses the right of others to write. On a system
// without, giveToOwnerOf leaves the folder as it is. Either way it succeeds,
// and it fails when the config is not there to ask.
func TestGiveToOwnerOfTheConfig(t *testing.T) {
	dir := runFolder(t)
	config := filepath.Join(t.TempDir(), "clienttests.json")
	if err := giveToOwnerOf(dir, config); err == nil {
		t.Error("giveToOwnerOf succeeded without a config whose owner it could ask")
	}
	if err := os.WriteFile(config, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "records.json")
	if err := os.Chmod(file, 0o666); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := giveToOwnerOf(dir, config); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	want := before.Mode()
	if _, _, owned := ownerOf(before); owned {
		want = before.Mode() &^ 0o002
		uid, gid, _ := ownerOf(after)
		wasUID, wasGID, _ := ownerOf(before)
		if uid != wasUID || gid != wasGID {
			t.Errorf("records.json went from %d:%d to %d:%d, and the config has the first", wasUID, wasGID, uid, gid)
		}
	}
	if after.Mode() != want {
		t.Errorf("records.json has mode %v, want %v", after.Mode(), want)
	}
}
