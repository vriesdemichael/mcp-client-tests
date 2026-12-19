package main

// The probe's bundles: the probe as a person installs it in their own client.
// A release (release.go) builds the probe's server for every platform and
// packs each one as an MCP bundle, a zip archive with a manifest.json at its
// root (https://github.com/modelcontextprotocol/mcpb):
//
//	clienttests release bundle -tag T -out D [-probe P] [-repository O/R] [-only os/arch,...]
//
// It writes into D one <name>-<os>-<arch>.mcpb for each platform, their
// checksums in <name>.sha256, and server.json, the entry of the official MCP
// registry, which names each bundle by its address on the GitHub release and
// its checksum. The manifest and the entry are probe/manifest.json and
// probe/server.json, with the release's version and the platform's own
// values written in. docs/agents/releases.md says what a release does with
// them.

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	// bundleName is the first part of every file a release's bundles are.
	bundleName = "mcp-client-tests-probe"
	// bundleServer is the server's file in a bundle, without .exe.
	bundleServer = "server/probe-server"
	// defaultRepository is where a release's assets are.
	defaultRepository = "vriesdemichael/mcp-client-tests"
)

// bundlePlatform is a platform the probe is built and packed for.
type bundlePlatform struct {
	// GOOS and GOARCH are what Go builds for.
	GOOS, GOARCH string
	// File is the platform's name in the bundle's file name, as a person
	// knows it.
	File string
	// Manifest is the platform's name in the manifest's
	// compatibility.platforms, which is Node's process.platform.
	Manifest string
}

// bundlePlatforms are the platforms a release packs the probe for. The
// manifest tells platforms apart by operating system alone
// (mcp_config.platform_overrides), so a bundle holds one server, and each
// operating system and architecture has a bundle of its own.
var bundlePlatforms = []bundlePlatform{
	{"windows", "amd64", "windows-amd64", "win32"},
	{"windows", "arm64", "windows-arm64", "win32"},
	{"darwin", "amd64", "macos-amd64", "darwin"},
	{"darwin", "arm64", "macos-arm64", "darwin"},
	{"linux", "amd64", "linux-amd64", "linux"},
	{"linux", "arm64", "linux-arm64", "linux"},
}

// bundleTime is the time of every file in a bundle, so that the same server
// packs to the same bytes whenever the release runs.
var bundleTime = time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)

// repositoryName is an owner and a repository on GitHub.
var repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)

// fileName is the bundle's file for the platform.
func (p bundlePlatform) fileName() string {
	return bundleName + "-" + p.File + ".mcpb"
}

// server is the server's path in the platform's bundle.
func (p bundlePlatform) server() string {
	if p.GOOS == "windows" {
		return bundleServer + ".exe"
	}
	return bundleServer
}

// platformsNamed are the platforms that only names, as os/arch in Go's
// words, separated by commas; all of them when only is empty.
func platformsNamed(only string) ([]bundlePlatform, error) {
	if only == "" {
		return bundlePlatforms, nil
	}
	var named []bundlePlatform
	for _, name := range strings.Split(only, ",") {
		found := false
		for _, platform := range bundlePlatforms {
			if platform.GOOS+"/"+platform.GOARCH == strings.TrimSpace(name) {
				named = append(named, platform)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("-only names %q, which is not a platform the probe is packed for, such as linux/amd64", name)
		}
	}
	return named, nil
}

// bundleVersion is the version a bundle and the registry's entry carry for
// a release's tag: the tag without its v, which is a semantic version.
func bundleVersion(tag string) (string, error) {
	if !releaseTag.MatchString(tag) {
		return "", fmt.Errorf("the tag %q is not a version tag vX.Y.Z", tag)
	}
	return strings.TrimPrefix(tag, "v"), nil
}

// bundleManifest is the probe's manifest for a release's tag and a platform:
// the template with the version, the server's file on that platform, and
// the one operating system the bundle runs on.
func bundleManifest(template []byte, tag string, platform bundlePlatform) ([]byte, error) {
	version, err := bundleVersion(tag)
	if err != nil {
		return nil, err
	}
	var manifest map[string]any
	if err := json.Unmarshal(template, &manifest); err != nil {
		return nil, fmt.Errorf("the manifest: %w", err)
	}
	server, _ := manifest["server"].(map[string]any)
	config, _ := server["mcp_config"].(map[string]any)
	command, _ := config["command"].(string)
	if entry, _ := server["entry_point"].(string); entry != bundleServer || !strings.HasSuffix(command, "/"+bundleServer) {
		return nil, fmt.Errorf("the manifest's server.entry_point is %q and its command %q; a bundle holds the server as %s", entry, command, bundleServer)
	}
	manifest["version"] = version
	server["entry_point"] = platform.server()
	config["command"] = strings.TrimSuffix(command, bundleServer) + platform.server()
	manifest["compatibility"] = map[string]any{"platforms": []string{platform.Manifest}}
	return marshalIndented(manifest)
}

// marshalIndented is the value as JSON a person can read, with a newline at
// its end, and with <, > and & as they are.
func marshalIndented(value any) ([]byte, error) {
	var out bytes.Buffer
	encoder := json.NewEncoder(&out)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// packBundle is a bundle: a zip archive with the manifest at its root and
// the server beside it, which a person on Linux or macOS may run.
func packBundle(manifest, server []byte, platform bundlePlatform) ([]byte, error) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for _, file := range []struct {
		name    string
		mode    os.FileMode
		content []byte
	}{
		{"manifest.json", 0o644, manifest},
		{platform.server(), 0o755, server},
	} {
		header := &zip.FileHeader{Name: file.name, Method: zip.Deflate, Modified: bundleTime}
		header.SetMode(file.mode)
		w, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(file.content); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// registryEntry is the official MCP registry's server.json for a release:
// the template with the release's version, and a package for each bundle,
// named by its address among the release's assets and its checksum.
func registryEntry(template []byte, tag, repository string, sums map[string]string, platforms []bundlePlatform) ([]byte, error) {
	version, err := bundleVersion(tag)
	if err != nil {
		return nil, err
	}
	if !repositoryName.MatchString(repository) {
		return nil, fmt.Errorf("the repository %q is not an owner and a name, such as %s", repository, defaultRepository)
	}
	var entry map[string]any
	if err := json.Unmarshal(template, &entry); err != nil {
		return nil, fmt.Errorf("the registry's entry: %w", err)
	}
	packages := make([]any, 0, len(platforms))
	for _, platform := range platforms {
		sum := sums[platform.fileName()]
		if sum == "" {
			return nil, fmt.Errorf("no checksum for %s", platform.fileName())
		}
		packages = append(packages, map[string]any{
			"registryType": "mcpb",
			"identifier":   "https://github.com/" + repository + "/releases/download/" + tag + "/" + platform.fileName(),
			"version":      version,
			"fileSha256":   sum,
			"transport":    map[string]any{"type": "stdio"},
		})
	}
	entry["version"] = version
	entry["packages"] = packages
	return marshalIndented(entry)
}

// checksumLines are the bundles' checksums as sha256sum writes and checks
// them, in the platforms' order.
func checksumLines(sums map[string]string, platforms []bundlePlatform) []byte {
	var out bytes.Buffer
	for _, platform := range platforms {
		fmt.Fprintf(&out, "%s  %s\n", sums[platform.fileName()], platform.fileName())
	}
	return out.Bytes()
}

// buildProbe builds the probe's server in dir for a platform, with the
// release's tag as its version, as probe/Dockerfile builds it.
func buildProbe(dir, tag string, platform bundlePlatform) ([]byte, error) {
	out, err := os.MkdirTemp("", "probe-server-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(out) }()
	binary := filepath.Join(out, "probe-server")
	build := exec.Command("go", "build", "-trimpath", "-ldflags", "-s -w -X main.version="+tag, "-o", binary, ".") //nolint:gosec // the tag is a version tag
	build.Dir = dir
	build.Env = append(os.Environ(), "CGO_ENABLED=0", "GOOS="+platform.GOOS, "GOARCH="+platform.GOARCH)
	if output, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building the probe for %s/%s: %w\n%s", platform.GOOS, platform.GOARCH, err, output)
	}
	return os.ReadFile(binary) //nolint:gosec // the file this function built
}

// writeBundles builds the probe in probeDir for each platform and writes
// its bundle, the bundles' checksums and the registry's entry into out.
func writeBundles(probeDir, out, tag, repository string, platforms []bundlePlatform, build func(dir, tag string, platform bundlePlatform) ([]byte, error)) error {
	if out == "" {
		return errors.New("release bundle needs -out, the folder the bundles go to")
	}
	if _, err := bundleVersion(tag); err != nil {
		return err
	}
	manifest, err := os.ReadFile(filepath.Join(probeDir, "manifest.json")) //nolint:gosec // the probe's own folder
	if err != nil {
		return err
	}
	entry, err := os.ReadFile(filepath.Join(probeDir, "server.json")) //nolint:gosec // the probe's own folder
	if err != nil {
		return err
	}
	if err := os.MkdirAll(out, 0o750); err != nil {
		return err
	}
	sums := map[string]string{}
	for _, platform := range platforms {
		filled, err := bundleManifest(manifest, tag, platform)
		if err != nil {
			return err
		}
		server, err := build(probeDir, tag, platform)
		if err != nil {
			return err
		}
		bundle, err := packBundle(filled, server, platform)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(bundle)
		sums[platform.fileName()] = hex.EncodeToString(sum[:])
		if err := os.WriteFile(filepath.Join(out, platform.fileName()), bundle, 0o644); err != nil { //nolint:gosec // a release's asset, for anyone to read
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(out, bundleName+".sha256"), checksumLines(sums, platforms), 0o644); err != nil { //nolint:gosec // a release's asset, for anyone to read
		return err
	}
	registry, err := registryEntry(entry, tag, repository, sums, platforms)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, "server.json"), registry, 0o644) //nolint:gosec // what the registry is told, for anyone to read
}
