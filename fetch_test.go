package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
)

// The publishers are httptest servers here, serving an archive the test
// builds: what fetch does with a download, never what a vendor serves.

type tarEntry struct {
	name, content, link string
	mode                int64
	dir                 bool
}

// archiveOf is a gzipped tar of the entries.
func archiveOf(t *testing.T, entries ...tarEntry) []byte {
	t.Helper()
	var buf bytes.Buffer
	zipped := gzip.NewWriter(&buf)
	archive := tar.NewWriter(zipped)
	for _, e := range entries {
		header := &tar.Header{Name: e.name, Mode: e.mode, Typeflag: tar.TypeReg, Size: int64(len(e.content))}
		switch {
		case e.dir:
			header.Typeflag, header.Size = tar.TypeDir, 0
		case e.link != "":
			header.Typeflag, header.Linkname, header.Size = tar.TypeSymlink, e.link, 0
		}
		if err := archive.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if _, err := archive.Write([]byte(e.content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(archive.Close(), zipped.Close()); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// vscodeArchive is laid out as VS Code's: one folder, VSCode-linux-x64.
func vscodeArchive(t *testing.T) []byte {
	t.Helper()
	return archiveOf(t,
		tarEntry{name: "VSCode-linux-x64/", dir: true, mode: 0o755},
		tarEntry{name: "VSCode-linux-x64/code", content: "#!/bin/sh\n", mode: 0o755},
		tarEntry{name: "VSCode-linux-x64/resources/app/package.json", content: `{"version":"1.149.0"}`, mode: 0o644})
}

// serve answers every request with body and counts the requests.
func serve(t *testing.T, body []byte) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var asked atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		_, _ = w.Write(body)
	}))
	t.Cleanup(server.Close)
	return server, &asked
}

func publishing(files ...published) func(context.Context, string) ([]published, error) {
	return func(context.Context, string) ([]published, error) { return files, nil }
}

func sha256Of(content []byte) string {
	sum := sha256.Sum256(content)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// A download that does not hash to the publisher's checksum fails the fetch
// and leaves nothing in the cache, not even the work folder.
func TestFetchRefusesAFileThatDoesNotMatchItsChecksum(t *testing.T) {
	t.Parallel()
	server, _ := serve(t, vscodeArchive(t))
	cache := t.TempDir()
	f := fetcher{cache: cache, download: httpDownload, unpack: unpackers["vscode"], log: io.Discard,
		resolve: publishing(published{URL: server.URL + "/code.tar.gz", Checksum: sha256Of([]byte("another build"))})}
	dir, err := f.fetch(context.Background(), "vscode", "1.149.0")
	if err == nil || !strings.Contains(err.Error(), "does not match the checksum its publisher gives") {
		t.Fatalf("fetch gave %q, %v; want a checksum mismatch", dir, err)
	}
	left, err := os.ReadDir(filepath.Join(cache, "vscode"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range left {
		t.Errorf("the failed fetch left %s in the cache", entry.Name())
	}
}

// A checked fetch unpacks the client and marks it; a later run takes it from
// the cache without asking the publisher or downloading, and a folder left
// without the mark, by a fetch that stopped, is fetched anew.
func TestFetchUnpacksAndThenReusesACheckedClient(t *testing.T) {
	t.Parallel()
	archive := vscodeArchive(t)
	server, asked := serve(t, archive)
	cache := t.TempDir()
	f := fetcher{cache: cache, download: httpDownload, unpack: unpackers["vscode"], log: io.Discard,
		resolve: publishing(published{URL: server.URL + "/code.tar.gz", Checksum: sha256Of(archive)})}
	dir, err := f.fetch(context.Background(), "vscode", "1.149.0")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(cache, "vscode", "1.149.0"); dir != want {
		t.Errorf("fetched into %s, want %s", dir, want)
	}
	content, err := os.ReadFile(filepath.Join(dir, "resources", "app", "package.json"))
	if err != nil || string(content) != `{"version":"1.149.0"}` {
		t.Errorf("package.json is %q, %v", content, err)
	}
	if info, err := os.Stat(filepath.Join(dir, "code")); err != nil {
		t.Error(err)
	} else if runtime.GOOS != "windows" && info.Mode().Perm()&0o100 == 0 {
		t.Errorf("code lost its execute bit: %v", info.Mode())
	}
	if !isChecked(dir) {
		t.Error("the fetched folder is not marked checked")
	}

	offline := fetcher{cache: cache, unpack: unpackers["vscode"], log: io.Discard,
		resolve: func(context.Context, string) ([]published, error) {
			t.Error("a checked client's publisher was asked again")
			return nil, errors.New("offline")
		},
		download: func(context.Context, string, io.Writer) error {
			t.Error("a checked client was downloaded again")
			return errors.New("offline")
		}}
	if reused, err := offline.fetch(context.Background(), "vscode", "1.149.0"); err != nil || reused != dir {
		t.Errorf("the second fetch gave %q, %v; want %s from the cache", reused, err, dir)
	}

	if err := os.Remove(filepath.Join(dir, checkedMarker)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "half-written"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.fetch(context.Background(), "vscode", "1.149.0"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "half-written")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an unmarked folder was kept: %v", err)
	}
	if !isChecked(dir) || asked.Load() != 2 {
		t.Errorf("an unmarked folder was not fetched anew: checked %v, %d downloads", isChecked(dir), asked.Load())
	}
}

func TestChecksumOf(t *testing.T) {
	t.Parallel()
	content := []byte("claude-code-linux-x64-2.1.337.tgz")
	sum512 := sha512.Sum512(content)
	for _, checksum := range []string{sha256Of(content), "sha512-" + base64.StdEncoding.EncodeToString(sum512[:])} {
		hashed, want, err := checksumOf(checksum)
		if err != nil {
			t.Fatalf("%s: %v", checksum, err)
		}
		hashed.Write(content)
		if got := hashed.Sum(nil); !bytes.Equal(got, want) {
			t.Errorf("%s: the content hashes to %x", checksum, got)
		}
		if formatChecksum(checksum, want) != checksum {
			t.Errorf("%s is written back as %s", checksum, formatChecksum(checksum, want))
		}
	}
	for _, bad := range []string{"", "md5:d41d8cd98f00b204e9800998ecf8427e", "sha256:abc", "sha512-notbase64!", "sha1-2jmj7l5rSw0yVb/vlWAYkK/YBwk="} {
		if _, _, err := checksumOf(bad); err == nil {
			t.Errorf("%q was taken as a checksum", bad)
		}
	}
}

func TestUntarRefusesANameOutsideTheFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for _, name := range []string{"package/../../escaped", "/package/../../escaped"} {
		path := filepath.Join(dir, "archive.tgz")
		if err := os.WriteFile(path, archiveOf(t, tarEntry{name: name, content: "x", mode: 0o644}), 0o600); err != nil {
			t.Fatal(err)
		}
		into := filepath.Join(dir, "into")
		if err := untarFile(path, into); err == nil {
			t.Errorf("%s was unpacked", name)
		}
		if _, err := os.Stat(filepath.Join(dir, "escaped")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s was written outside the folder", name)
		}
	}
}

// A client another run put in place while this one fetched stays, since
// that run may be using it; a folder without the marker is replaced.
func TestMoveIntoPlaceKeepsACheckedFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	unpacked := func(name string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(path, 0o755); err != nil {
			t.Fatal(err)
		}
		for _, file := range []string{checkedMarker, name} {
			if err := os.WriteFile(filepath.Join(path, file), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return path
	}
	place := filepath.Join(dir, "vscode-1.149.0")
	if moved, err := moveIntoPlace(unpacked("first"), place); err != nil || !moved {
		t.Fatalf("into an empty place: %v, %v", moved, err)
	}
	if moved, err := moveIntoPlace(unpacked("second"), place); err != nil || moved {
		t.Errorf("over a checked folder: %v, %v", moved, err)
	}
	if _, err := os.Stat(filepath.Join(place, "first")); err != nil {
		t.Errorf("the checked folder in use was replaced: %v", err)
	}
	if err := os.Remove(filepath.Join(place, checkedMarker)); err != nil {
		t.Fatal(err)
	}
	if moved, err := moveIntoPlace(unpacked("third"), place); err != nil || !moved {
		t.Errorf("over an unmarked folder: %v, %v", moved, err)
	}
	if _, err := os.Stat(filepath.Join(place, "third")); err != nil {
		t.Errorf("the unmarked folder was kept: %v", err)
	}
}

// A link the archive makes to a folder outside, and a file written through
// it, leave the outside folder as it was.
func TestUntarWritesNothingThroughALinkOutOfTheFolder(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	outside := filepath.Join(dir, "outside")
	if err := os.Mkdir(outside, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "archive.tgz")
	archive := archiveOf(t, tarEntry{name: "package/escape", link: outside}, tarEntry{name: "package/escape/written", content: "x", mode: 0o644})
	if err := os.WriteFile(path, archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := untarFile(path, filepath.Join(dir, "into")); err == nil {
		t.Error("a file written through a link out of the folder was unpacked")
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
		t.Errorf("the folder outside holds %v, %v", entries, err)
	}
}

// The image installs what the pinned clients' .debs depend on, read from
// their apt indexes: the pinned stanza's Depends, or the newest's when the
// index no longer lists the pin.
func TestAptDepends(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	desktop, _ := clientPinOf("claude-desktop")
	depends, err := desktop.Depends(ctx, fixtureGet, "18.35363.2")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(depends, "libgtk-3-0, libnotify4, libnss3") || !strings.Contains(depends, "kde-cli-tools | kde-runtime") {
		t.Errorf("Claude Desktop 18.35363.2 depends on %q", depends)
	}
	codex, _ := clientPinOf("codex")
	newest, err := codex.Depends(ctx, fixtureGet, "26.1201.41126")
	if err != nil {
		t.Fatal(err)
	}
	gone, err := codex.Depends(ctx, fixtureGet, "26.1101.1")
	if err != nil || gone != newest || !strings.Contains(gone, "libgtk-3-0") {
		t.Errorf("a ChatGPT pin the index no longer lists depends on %q, %v; want the newest's", gone, err)
	}
	// VS Code's .deb version adds a build to the release's.
	vscode, _ := clientPinOf("vscode")
	depends, err = vscode.Depends(ctx, fixtureGet, "1.149.0")
	if err != nil || !strings.Contains(depends, "libxkbfile1 (>= 1:1.1.0)") || !strings.Contains(depends, "libgtk-3-0 (>= 3.9.10) | libgtk-4-1") {
		t.Errorf("VS Code 1.149.0 depends on %q, %v", depends, err)
	}
	if pin, _ := clientPinOf("claude-code"); pin.Depends != nil {
		t.Error("npm is read for package dependencies it does not give")
	}
}

// Every pinned client can be fetched, driven and run: it unpacks, its folder
// has the entry point fetch -drive starts, and run knows it.
func TestEveryPinnedClientIsFetchedAndDriven(t *testing.T) {
	t.Parallel()
	for _, pin := range clientPins {
		if _, ok := unpackers[pin.Client]; !ok {
			t.Errorf("fetch does not know how %s unpacks", pin.Client)
		}
		if _, err := os.Stat(filepath.Join("clients", pin.Client, "entrypoint.sh")); err != nil {
			t.Errorf("clients/%s has no entry point: %v", pin.Client, err)
		}
		if _, ok := clients[pin.Client]; !ok {
			t.Errorf("run does not know %s", pin.Client)
		}
	}
	if len(unpackers) != len(clientPins) || len(clients) != len(clientPins) {
		t.Errorf("%d pins, %d unpackers, %d clients run knows", len(clientPins), len(unpackers), len(clients))
	}
}
