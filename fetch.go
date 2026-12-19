package main

// A run's client comes from its vendor (ADR-002): the image holds no client.
// fetch downloads the pinned version's files from the publisher pins.go
// reads, checks each against the checksum pinned with it (ADR-008), unpacks
// them into the cache volume and marks the folder checked, so a later run of
// the same version starts from the cache without downloading.
//
//	clienttests fetch [-cache D] [-pins F] [-version V] CLIENT  the client's folder in the cache, fetched when not there
//	clienttests fetch -drive ... CLIENT                         the same, then the client's driver
//	clienttests fetch -depends [-pins F] CLIENT                 what the pinned package needs of the system, for the image's build
//
// The image's entry point is `clienttests fetch -drive`, given the client:
// the driver, /harness/<client>/entrypoint.sh, runs with
// CLIENTTESTS_CLIENT_DIR, the client's folder, CLIENTTESTS_CLIENT_VERSION,
// the version fetched, and HOME, a home that is new for the run.

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"hash"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// The layout inside the image.
const (
	cacheDir   = "/cache"
	harnessDir = "/harness"
	imagePins  = harnessDir + "/tool-versions.env"
	// checkedMarker is written into a client's folder once every file was
	// checked and unpacked; a folder without it is a fetch that never
	// finished.
	checkedMarker = ".clienttests-checked.json"
)

// unpackers put a client's downloads, in the order its publisher lists them
// (pins.go), into a folder.
var unpackers = map[string]func(downloads []string, dir string) error{
	// VS Code's archive holds one folder, VSCode-linux-x64.
	"vscode":         func(downloads []string, dir string) error { return untarFile(downloads[0], dir) },
	"claude-desktop": unpackDebs,
	"codex":          unpackDebs,
	"claude-code":    unpackNPMGlobal,
	"goose":          unpackDebs,
}

func runFetch(args []string) error {
	usage := errors.New("usage: clienttests fetch [-drive|-depends] [-cache D] [-pins F] [-version V] CLIENT")
	flags := flag.NewFlagSet("fetch", flag.ExitOnError)
	cache := flags.String("cache", cacheDir, "the folder that keeps the clients between runs")
	pinsPath := flags.String("pins", imagePins, "the file of KEY=value pins")
	version := flags.String("version", "", "the version to fetch; the pins file's when empty")
	thenDrive := flags.Bool("drive", false, "then start the client's driver, "+harnessDir+"/<client>/entrypoint.sh")
	depends := flags.Bool("depends", false, "print what the pinned package needs of the system, as a Debian Depends field, and fetch nothing")
	timeout := flags.Duration("timeout", 30*time.Minute, "how long the fetch may take")
	_ = flags.Parse(args)
	if flags.NArg() != 1 {
		return usage
	}
	client := flags.Arg(0)
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()
	if *depends {
		pin, known := clientPinOf(client)
		if !known {
			return fmt.Errorf("unknown client %q", client)
		}
		pinned, _, err := pinnedVersion(*version, *pinsPath, pin)
		if err != nil {
			return err
		}
		if pin.Depends == nil {
			return fmt.Errorf("%s's publisher does not say what it depends on", client)
		}
		depends, err := pin.Depends(ctx, httpGet, pinned)
		if err != nil {
			return err
		}
		fmt.Println(depends)
		return nil
	}
	if *thenDrive {
		// A server that cannot start would have every scenario time out:
		// the run stops here, before the client is fetched.
		if err := mountedServerStarts(configFile, serverBin, serverEnv, startFor); err != nil {
			return err
		}
	}
	dir, fetchedVersion, err := fetchClient(ctx, client, *version, *cache, *pinsPath)
	if err != nil {
		return err
	}
	*version = fetchedVersion
	if !*thenDrive {
		fmt.Println(dir)
		return nil
	}
	// The driver runs as a child, so that the folder it wrote can be given
	// to the owner of the mounted config once it ends (owner.go).
	driven := drive(client, dir, *version)
	handOver(outDir, configFile)
	if driven != 0 {
		os.Exit(driven)
	}
	return nil
}

// fetchClient fetches client at version, or at the pins file's when version
// is empty, into cache, and says where it is and which version it is.
func fetchClient(ctx context.Context, client, version, cache, pinsPath string) (string, string, error) {
	pin, known := clientPinOf(client)
	unpack, unpackable := unpackers[client]
	if !known || !unpackable {
		return "", "", fmt.Errorf("unknown client %q", client)
	}
	version, checksums, err := pinnedVersion(version, pinsPath, pin)
	if err != nil {
		return "", "", err
	}
	fetched := fetcher{
		cache: cache,
		resolve: func(ctx context.Context, version string) ([]published, error) {
			files, fromPool, err := pinnedFiles(ctx, httpGet, pin, version, checksums)
			if fromPool {
				fmt.Fprintf(os.Stderr, "fetch: %s %s: the publisher's index no longer lists it; from its pool, against the pinned checksums\n", client, version)
			}
			return files, err
		},
		download: httpDownload,
		unpack:   unpack,
		log:      os.Stderr,
	}
	dir, err := fetched.fetch(ctx, client, version)
	return dir, version, err
}

// pinnedVersion is version, or the pins file's for the client when empty,
// and the checksums pinned with it: none for a version that is not the pin.
func pinnedVersion(version, pinsPath string, pin clientPin) (string, []string, error) {
	content, err := os.ReadFile(pinsPath)
	if err != nil && version == "" {
		return "", nil, fmt.Errorf("reading the pins: %w", err)
	}
	var checksums []string
	if err == nil {
		pins := parsePins(content)
		if version == "" {
			if version = pins[pin.Variable]; version == "" {
				return "", nil, fmt.Errorf("%s pins no %s", pinsPath, pin.Variable)
			}
		}
		if version == pins[pin.Variable] && pins[pin.checksumsVariable()] != "" {
			if err := validChecksums(pins[pin.checksumsVariable()]); err != nil {
				return "", nil, fmt.Errorf("%s: %s: %w", pinsPath, pin.checksumsVariable(), err)
			}
			checksums = strings.Fields(pins[pin.checksumsVariable()])
		}
	}
	if !validVersion.MatchString(version) {
		return "", nil, fmt.Errorf("%q is not a version", version)
	}
	return version, checksums, nil
}

// A fetcher fetches one client's versions into a cache.
type fetcher struct {
	// cache is the folder that keeps the clients, <client>/<version> each.
	cache string
	// resolve asks the publisher for the files of a version, with checksums.
	resolve func(ctx context.Context, version string) ([]published, error)
	// download writes what a URL serves.
	download func(ctx context.Context, url string, to io.Writer) error
	// unpack puts the checked downloads into a folder.
	unpack func(downloads []string, dir string) error
	// log is told what was fetched and how long it took.
	log io.Writer
}

// checkedRecord is what the marker says of a fetch.
type checkedRecord struct {
	Client  string        `json:"client"`
	Version string        `json:"version"`
	Files   []checkedFile `json:"files"`
	Fetched time.Time     `json:"fetched"`
}

type checkedFile struct {
	URL      string `json:"url"`
	Checksum string `json:"checksum"`
}

// fetch is the client's folder in the cache. When no earlier run left it
// there checked, it downloads the version's files, checks each against its
// checksum, unpacks them, and marks the folder checked; a file
// that does not match fails the fetch and leaves nothing behind.
func (f fetcher) fetch(ctx context.Context, client, version string) (string, error) {
	dir := filepath.Join(f.cache, client, version)
	if isChecked(dir) {
		fmt.Fprintf(f.log, "fetch: %s %s from the cache, checked when it was fetched\n", client, version)
		return dir, nil
	}
	started := time.Now()
	files, err := f.resolve(ctx, version)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", client, version, err)
	}
	if len(files) == 0 {
		return "", fmt.Errorf("%s %s: the publisher lists no file", client, version)
	}
	parent := filepath.Dir(dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", err
	}
	// The work folder sits beside the client's, so the finished folder moves
	// into place in one rename.
	work, err := os.MkdirTemp(parent, "."+version+".fetching-")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.RemoveAll(work) }()
	var downloads []string
	var size int64
	record := checkedRecord{Client: client, Version: version}
	for i, file := range files {
		to := filepath.Join(work, fmt.Sprintf("%d.download", i))
		n, err := f.downloadChecked(ctx, file, to)
		if err != nil {
			return "", fmt.Errorf("%s %s: %w", client, version, err)
		}
		downloads = append(downloads, to)
		size += n
		record.Files = append(record.Files, checkedFile(file))
	}
	unpacked := filepath.Join(work, "client")
	if err := os.Mkdir(unpacked, 0o755); err != nil {
		return "", err
	}
	if err := f.unpack(downloads, unpacked); err != nil {
		return "", fmt.Errorf("unpacking %s %s: %w", client, version, err)
	}
	record.Fetched = time.Now().UTC()
	marker, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(unpacked, checkedMarker), append(marker, '\n'), 0o644); err != nil {
		return "", err
	}
	moved, err := moveIntoPlace(unpacked, dir)
	if err != nil || !moved {
		return dir, err
	}
	fmt.Fprintf(f.log, "fetch: %s %s: %d MB from its publisher, checked and unpacked in %s\n",
		client, version, size>>20, time.Since(started).Round(time.Second))
	return dir, nil
}

// moveIntoPlace moves the unpacked folder, its marker in it, to dir whole,
// and reports whether it did. A folder at dir with the marker was fetched by
// a run alongside this one, which may be using it, so it stays; one without
// it is a fetch that never finished, and goes.
func moveIntoPlace(unpacked, dir string) (bool, error) {
	err := os.Rename(unpacked, dir)
	if err == nil {
		return true, nil
	}
	if isChecked(dir) {
		return false, nil
	}
	if err := os.RemoveAll(dir); err != nil {
		return false, err
	}
	if err := os.Rename(unpacked, dir); err != nil {
		if isChecked(dir) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func isChecked(dir string) bool {
	info, err := os.Stat(filepath.Join(dir, checkedMarker))
	return err == nil && info.Mode().IsRegular()
}

// downloadChecked downloads file to path, and fails unless what came hashes
// to its checksum. It returns the size downloaded.
func (f fetcher) downloadChecked(ctx context.Context, file published, path string) (int64, error) {
	sum, want, err := checksumOf(file.Checksum)
	if err != nil {
		return 0, fmt.Errorf("%s: %w", file.URL, err)
	}
	out, err := os.Create(path)
	if err != nil {
		return 0, err
	}
	counted := &countingWriter{}
	err = f.download(ctx, file.URL, io.MultiWriter(out, sum, counted))
	if err := errors.Join(err, out.Close()); err != nil {
		return 0, fmt.Errorf("downloading %s: %w", file.URL, err)
	}
	if got := sum.Sum(nil); !bytes.Equal(got, want) {
		return 0, fmt.Errorf("%s does not match its checksum: it hashes to %s, the checksum is %s",
			file.URL, formatChecksum(file.Checksum, got), file.Checksum)
	}
	return counted.n, nil
}

// checksumOf is the hash a publisher's checksum is of, and the sum it
// gives: "sha256:<hex>", or npm's "sha512-<base64>".
func checksumOf(checksum string) (hash.Hash, []byte, error) {
	if digits, ok := strings.CutPrefix(checksum, "sha256:"); ok {
		want, err := hex.DecodeString(digits)
		if err != nil || len(want) != sha256.Size {
			return nil, nil, fmt.Errorf("%q is not a SHA-256", checksum)
		}
		return sha256.New(), want, nil
	}
	if encoded, ok := strings.CutPrefix(checksum, "sha512-"); ok {
		want, err := base64.StdEncoding.DecodeString(encoded)
		if err != nil || len(want) != sha512.Size {
			return nil, nil, fmt.Errorf("%q is not a SHA-512", checksum)
		}
		return sha512.New(), want, nil
	}
	return nil, nil, fmt.Errorf("the checksum %q is of a kind fetch does not check", checksum)
}

// formatChecksum writes sum as the publisher writes the checksum like.
func formatChecksum(like string, sum []byte) string {
	if strings.HasPrefix(like, "sha512-") {
		return "sha512-" + base64.StdEncoding.EncodeToString(sum)
	}
	return "sha256:" + hex.EncodeToString(sum)
}

type countingWriter struct{ n int64 }

func (c *countingWriter) Write(p []byte) (int, error) {
	c.n += int64(len(p))
	return len(p), nil
}

// downloadHTTP has no timeout of its own: a client is hundreds of megabytes,
// and fetch's context bounds the whole fetch.
var downloadHTTP = &http.Client{}

// httpDownload writes what url serves to to, refusing anything but 200.
func httpDownload(ctx context.Context, url string, to io.Writer) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	request.Header.Set("User-Agent", "clienttests")
	response, err := downloadHTTP.Do(request)
	if err != nil {
		return err
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("%s answered %s", url, response.Status)
	}
	_, err = io.Copy(to, response.Body)
	return err
}

// Unpacking.

// unpackDebs unpacks each .deb's files into dir as dpkg-deb -x does, which
// runs none of the package's scripts: no apt source, no AppArmor profile,
// nothing outside the folder. The one thing an install would leave that the
// unpacking may not is Chromium's sandbox helper owned by root with its
// setuid bit, which the package ships that way.
func unpackDebs(downloads []string, dir string) error {
	for _, deb := range downloads {
		if out, err := exec.Command("dpkg-deb", "-x", deb, dir).CombinedOutput(); err != nil {
			return fmt.Errorf("dpkg-deb -x %s: %w: %s", filepath.Base(deb), err, bytes.TrimSpace(out))
		}
	}
	return filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil || entry.Name() != "chrome-sandbox" || !entry.Type().IsRegular() {
			return err
		}
		return os.Chmod(path, 0o755|fs.ModeSetuid)
	})
}

// unpackNPMGlobal lays Claude Code out as `npm install -g` does under the
// prefix dir: the package, the Linux package that npmFiles lists after it
// in the package's node_modules, the package's bin/claude.exe replaced by
// that package's binary, as the package's install script does, and
// bin/claude linking to it.
func unpackNPMGlobal(downloads []string, dir string) error {
	if len(downloads) != 2 {
		return fmt.Errorf("the CLI comes as its package and its Linux package, not %d files", len(downloads))
	}
	pkg := filepath.Join("lib", "node_modules", filepath.FromSlash(claudeCodePackage))
	platform := filepath.Join(pkg, "node_modules", filepath.FromSlash(claudeCodeLinuxX64))
	if err := untarFile(downloads[0], filepath.Join(dir, pkg)); err != nil {
		return err
	}
	if err := untarFile(downloads[1], filepath.Join(dir, platform)); err != nil {
		return err
	}
	// Through a root of dir, as untarFile writes: a link the package holds
	// takes nothing out of the folder.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	exe := filepath.Join(pkg, "bin", "claude.exe")
	if err := root.Remove(exe); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if err := root.MkdirAll(filepath.Dir(exe), 0o755); err != nil {
		return err
	}
	if err := root.Link(filepath.Join(platform, "claude"), exe); err != nil {
		return err
	}
	if err := root.MkdirAll("bin", 0o755); err != nil {
		return err
	}
	return root.Symlink("../lib/node_modules/"+claudeCodePackage+"/bin/claude.exe", filepath.Join("bin", "claude"))
}

// untarFile unpacks a gzipped tar into dir without the folder its names
// start with, as `tar -xzf F --strip-components 1` does: VS Code's archive
// holds VSCode-linux-x64, an npm package package. It unpacks folders, files
// with their permissions, and links. It writes through an os.Root of dir, so
// no entry lands outside it, not even through a link an earlier entry made.
func untarFile(archive, dir string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	unzipped, err := gzip.NewReader(file)
	if err != nil {
		return fmt.Errorf("%s: %w", filepath.Base(archive), err)
	}
	defer func() { _ = unzipped.Close() }()
	reader := tar.NewReader(unzipped)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(archive), err)
		}
		name, ok := stripFirst(header.Name)
		if !ok {
			continue
		}
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%s: %q leads out of the folder", filepath.Base(archive), header.Name)
		}
		if header.Typeflag != tar.TypeDir {
			if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
				return fmt.Errorf("%s: %w", filepath.Base(archive), err)
			}
		}
		switch header.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeReg:
			err = writeFrom(reader, root, name, header.Size, header.FileInfo().Mode().Perm())
		case tar.TypeSymlink:
			err = root.Symlink(header.Linkname, name)
		case tar.TypeLink:
			linked, ok := stripFirst(header.Linkname)
			if !ok || !filepath.IsLocal(linked) {
				return fmt.Errorf("%s: %q links to %q, outside the folder", filepath.Base(archive), header.Name, header.Linkname)
			}
			err = root.Link(linked, name)
		}
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(archive), err)
		}
	}
}

// stripFirst is name, a tar entry's, without its first part, in the local
// form; false when nothing is left.
func stripFirst(name string) (string, bool) {
	_, rest, ok := strings.Cut(strings.TrimPrefix(name, "./"), "/")
	rest = strings.Trim(rest, "/")
	if !ok || rest == "" {
		return "", false
	}
	return filepath.FromSlash(rest), true
}

func writeFrom(from io.Reader, root *os.Root, name string, size int64, mode fs.FileMode) error {
	out, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.CopyN(out, from, size)
	return errors.Join(err, out.Close())
}
