package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// readJSONFile reads a JSON file of the repository.
func readJSONFile(t *testing.T, path string) (raw []byte, value map[string]any) {
	t.Helper()
	raw, err := os.ReadFile(path) //nolint:gosec // the repository's own file
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &value); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return raw, value
}

// schemaErrors are the ways value does not keep to schema, a JSON Schema of
// draft 7, as far as the two schemas in testdata/release use it: type,
// properties, required, additionalProperties, items, enum, const, pattern,
// minLength, maxLength, anyOf, not and $ref within the document. A format is
// not checked.
func schemaErrors(root, schema map[string]any, value any, at string) []string {
	if ref, ok := schema["$ref"].(string); ok {
		target := any(root)
		for _, part := range strings.Split(strings.TrimPrefix(ref, "#/"), "/") {
			next, _ := target.(map[string]any)
			target = next[part]
		}
		resolved, ok := target.(map[string]any)
		if !ok {
			return []string{at + ": the schema's $ref " + ref + " leads nowhere"}
		}
		return schemaErrors(root, resolved, value, at)
	}
	var failed []string
	fail := func(format string, args ...any) {
		failed = append(failed, at+": "+fmt.Sprintf(format, args...))
	}
	if options, ok := schema["anyOf"].([]any); ok {
		matched := false
		for _, option := range options {
			if len(schemaErrors(root, option.(map[string]any), value, at)) == 0 {
				matched = true
			}
		}
		if !matched {
			fail("matches none of anyOf")
		}
	}
	if not, ok := schema["not"].(map[string]any); ok && len(schemaErrors(root, not, value, at)) == 0 {
		fail("matches what the schema forbids")
	}
	if wanted, ok := schema["const"]; ok && wanted != value {
		fail("is %v, want %v", value, wanted)
	}
	if allowed, ok := schema["enum"].([]any); ok {
		found := false
		for _, one := range allowed {
			found = found || one == value
		}
		if !found {
			fail("is %v, want one of %v", value, allowed)
		}
	}
	kind, _ := schema["type"].(string)
	switch typed := value.(type) {
	case map[string]any:
		if kind != "" && kind != "object" {
			fail("is an object, want %s", kind)
		}
		properties, _ := schema["properties"].(map[string]any)
		for _, name := range anyStrings(schema["required"]) {
			if _, ok := typed[name]; !ok {
				fail("has no %s", name)
			}
		}
		for name, child := range typed {
			if property, ok := properties[name].(map[string]any); ok {
				failed = append(failed, schemaErrors(root, property, child, at+"."+name)...)
				continue
			}
			switch additional := schema["additionalProperties"].(type) {
			case bool:
				if !additional {
					fail("has %s, which the schema does not know", name)
				}
			case map[string]any:
				failed = append(failed, schemaErrors(root, additional, child, at+"."+name)...)
			}
		}
	case []any:
		if kind != "" && kind != "array" {
			fail("is an array, want %s", kind)
		}
		if items, ok := schema["items"].(map[string]any); ok {
			for i, child := range typed {
				failed = append(failed, schemaErrors(root, items, child, fmt.Sprintf("%s[%d]", at, i))...)
			}
		}
	case string:
		if kind != "" && kind != "string" {
			fail("is a string, want %s", kind)
		}
		if pattern, ok := schema["pattern"].(string); ok && !regexp.MustCompile(pattern).MatchString(typed) {
			fail("%q does not match %s", typed, pattern)
		}
		if most, ok := schema["maxLength"].(float64); ok && len([]rune(typed)) > int(most) {
			fail("has %d characters, at most %d", len([]rune(typed)), int(most))
		}
		if least, ok := schema["minLength"].(float64); ok && len([]rune(typed)) < int(least) {
			fail("has %d characters, at least %d", len([]rune(typed)), int(least))
		}
	case bool:
		if kind != "" && kind != "boolean" {
			fail("is a boolean, want %s", kind)
		}
	case float64:
		if kind != "" && kind != "number" && kind != "integer" {
			fail("is a number, want %s", kind)
		}
	}
	return failed
}

func anyStrings(value any) []string {
	list, _ := value.([]any)
	var out []string
	for _, one := range list {
		if s, ok := one.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// The checker itself refuses what a schema forbids, so that a manifest that
// passes below was checked.
func TestSchemaErrorsRefuseWhatASchemaForbids(t *testing.T) {
	t.Parallel()
	_, schema := readJSONFile(t, "testdata/release/mcpb-manifest-v0.3.schema.json")
	_, manifest := readJSONFile(t, "probe/manifest.json")
	for name, change := range map[string]func(map[string]any){
		"a field the schema does not know": func(m map[string]any) { m["platforms"] = []any{"win32"} },
		"no server":                        func(m map[string]any) { delete(m, "server") },
		"another manifest version":         func(m map[string]any) { m["manifest_version"] = "9.9" },
		"a server type that is not one":    func(m map[string]any) { m["server"].(map[string]any)["type"] = "go" },
		"a setting without a title":        func(m map[string]any) { delete(m["user_config"].(map[string]any)["reports"].(map[string]any), "title") },
		"a tool that is a string":          func(m map[string]any) { m["tools"] = []any{"probe"} },
	} {
		_, changed := readJSONFile(t, "probe/manifest.json")
		change(changed)
		if len(schemaErrors(schema, schema, changed, "manifest")) == 0 {
			t.Errorf("%s: the checker passed it", name)
		}
	}
	if failed := schemaErrors(schema, schema, manifest, "manifest"); len(failed) > 0 {
		t.Errorf("probe/manifest.json does not keep to the manifest's schema:\n%s", strings.Join(failed, "\n"))
	}
}

// Every platform's manifest keeps to the bundle format's schema, carries the
// release's version, starts the server that the bundle holds for that
// platform, and names the one operating system it runs on.
func TestBundleManifestForEveryPlatform(t *testing.T) {
	t.Parallel()
	_, schema := readJSONFile(t, "testdata/release/mcpb-manifest-v0.3.schema.json")
	template, _ := readJSONFile(t, "probe/manifest.json")
	if len(bundlePlatforms) != 6 {
		t.Fatalf("%d platforms, want Windows, macOS and Linux on amd64 and arm64", len(bundlePlatforms))
	}
	files := map[string]bool{}
	for _, platform := range bundlePlatforms {
		filled, err := bundleManifest(template, "v1.2.3", platform)
		if err != nil {
			t.Fatal(err)
		}
		var manifest map[string]any
		if err := json.Unmarshal(filled, &manifest); err != nil {
			t.Fatal(err)
		}
		if failed := schemaErrors(schema, schema, manifest, platform.File); len(failed) > 0 {
			t.Errorf("the manifest does not keep to the schema:\n%s", strings.Join(failed, "\n"))
		}
		server := manifest["server"].(map[string]any)
		config := server["mcp_config"].(map[string]any)
		wantServer := "server/probe-server"
		if platform.GOOS == "windows" {
			wantServer += ".exe"
		}
		if manifest["version"] != "1.2.3" {
			t.Errorf("%s: the version is %v, want the tag without its v", platform.File, manifest["version"])
		}
		if server["type"] != "binary" || server["entry_point"] != wantServer || config["command"] != "${__dirname}/"+wantServer {
			t.Errorf("%s: the server is %v", platform.File, server)
		}
		if got := fmt.Sprint(manifest["compatibility"].(map[string]any)["platforms"]); got != "["+platform.Manifest+"]" {
			t.Errorf("%s: the platforms are %s, want %s alone", platform.File, got, platform.Manifest)
		}
		if got := fmt.Sprint(config["args"]); got != "[-guided -reports ${user_config.reports}]" {
			t.Errorf("%s: the arguments are %s", platform.File, got)
		}
		files[platform.fileName()] = true
	}
	if len(files) != len(bundlePlatforms) {
		t.Errorf("two platforms share a file name: %v", files)
	}
	if _, err := bundleManifest(template, "v1.2.3-rc.1", bundlePlatforms[0]); err == nil {
		t.Error("a tag that is not vX.Y.Z made a manifest")
	}
	moved := bytes.Replace(template, []byte(`"entry_point": "server/probe-server"`), []byte(`"entry_point": "bin/probe"`), 1)
	if _, err := bundleManifest(moved, "v1.2.3", bundlePlatforms[0]); err == nil {
		t.Error("a manifest whose entry point is not where the bundle holds the server passed")
	}
}

// A bundle is a zip archive with the manifest at its root and the server
// beside it, which its owner may run; the same server packs to the same
// bytes.
func TestPackBundle(t *testing.T) {
	t.Parallel()
	for _, platform := range []bundlePlatform{bundlePlatforms[0], bundlePlatforms[4]} {
		bundle, err := packBundle([]byte(`{"name":"x"}`), []byte("the server"), platform)
		if err != nil {
			t.Fatal(err)
		}
		again, _ := packBundle([]byte(`{"name":"x"}`), []byte("the server"), platform)
		if !bytes.Equal(bundle, again) {
			t.Errorf("%s: the same server packed to other bytes", platform.File)
		}
		archive, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, file := range archive.File {
			r, err := file.Open()
			if err != nil {
				t.Fatal(err)
			}
			content, _ := io.ReadAll(r)
			_ = r.Close()
			got[file.Name] = fmt.Sprintf("%s %s", file.Mode().Perm(), content)
		}
		want := map[string]string{"manifest.json": `-rw-r--r-- {"name":"x"}`, platform.server(): "-rwxr-xr-x the server"}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: the bundle holds %v, want %v", platform.File, got, want)
		}
	}
}

// githubReleaseAsset is the form the official registry asks of an MCPB
// package's address on GitHub (its internal/validators/registries/mcpb.go).
var githubReleaseAsset = regexp.MustCompile(`^https://github\.com/([a-zA-Z0-9]([a-zA-Z0-9\-]{0,37}[a-zA-Z0-9])?)/([a-zA-Z0-9._\-]+)/releases/download/([^/]+)/([^/]+)$`)

// release bundle writes a bundle for each platform, their checksums, and the
// registry's entry, which keeps to the registry's schema and names each
// bundle as the registry asks: a release asset on GitHub whose address holds
// "mcp", with the checksum of the file.
func TestWriteBundles(t *testing.T) {
	t.Parallel()
	out := t.TempDir()
	build := func(_, tag string, platform bundlePlatform) ([]byte, error) {
		return []byte("server " + tag + " " + platform.GOOS + "/" + platform.GOARCH), nil
	}
	if err := writeBundles("probe", out, "v1.2.3", defaultRepository, bundlePlatforms, build); err != nil {
		t.Fatal(err)
	}
	var lines []string
	sums := map[string]string{}
	for _, platform := range bundlePlatforms {
		bundle, err := os.ReadFile(filepath.Join(out, platform.fileName()))
		if err != nil {
			t.Fatal(err)
		}
		sum := sha256.Sum256(bundle)
		sums[platform.fileName()] = hex.EncodeToString(sum[:])
		lines = append(lines, sums[platform.fileName()]+"  "+platform.fileName()+"\n")
	}
	checksums, err := os.ReadFile(filepath.Join(out, bundleName+".sha256"))
	if err != nil {
		t.Fatal(err)
	}
	if string(checksums) != strings.Join(lines, "") {
		t.Errorf("the checksums are\n%swant\n%s", checksums, strings.Join(lines, ""))
	}

	_, entry := readJSONFile(t, filepath.Join(out, "server.json"))
	_, schema := readJSONFile(t, "testdata/release/server-2025-12-11.schema.json")
	if failed := schemaErrors(schema, schema, entry, "server.json"); len(failed) > 0 {
		t.Errorf("server.json does not keep to the registry's schema:\n%s", strings.Join(failed, "\n"))
	}
	if entry["$schema"] != schema["$id"] {
		t.Errorf("server.json names the schema %v, and the test checks it against %v", entry["$schema"], schema["$id"])
	}
	if entry["name"] != "io.github.vriesdemichael/mcp-client-tests-probe" || entry["version"] != "1.2.3" {
		t.Errorf("server.json is %v at %v", entry["name"], entry["version"])
	}
	packages, _ := entry["packages"].([]any)
	if len(packages) != len(bundlePlatforms) {
		t.Fatalf("server.json has %d packages, want one for each of the %d bundles", len(packages), len(bundlePlatforms))
	}
	for i, platform := range bundlePlatforms {
		pkg := packages[i].(map[string]any)
		address, _ := pkg["identifier"].(string)
		if want := "https://github.com/" + defaultRepository + "/releases/download/v1.2.3/" + platform.fileName(); address != want {
			t.Errorf("the package's address is %s, want %s", address, want)
		}
		if !githubReleaseAsset.MatchString(address) || !strings.Contains(strings.ToLower(address), "mcp") {
			t.Errorf("%s is not an address the registry takes for a bundle", address)
		}
		if pkg["registryType"] != "mcpb" || pkg["fileSha256"] != sums[platform.fileName()] || pkg["version"] != "1.2.3" {
			t.Errorf("the package of %s is %v", platform.fileName(), pkg)
		}
		if _, has := pkg["registryBaseUrl"]; has {
			t.Errorf("the package of %s has a registryBaseUrl, which the registry refuses for a bundle", platform.fileName())
		}
	}

	for name, call := range map[string]func() error{
		"a tag that is not vX.Y.Z": func() error {
			return writeBundles("probe", t.TempDir(), "1.2.3", defaultRepository, bundlePlatforms, build)
		},
		"no folder to write to": func() error { return writeBundles("probe", "", "v1.2.3", defaultRepository, bundlePlatforms, build) },
		"a repository without name": func() error {
			return writeBundles("probe", t.TempDir(), "v1.2.3", "vriesdemichael", bundlePlatforms, build)
		},
	} {
		if call() == nil {
			t.Errorf("%s: release bundle passed", name)
		}
	}
}

func TestPlatformsNamed(t *testing.T) {
	t.Parallel()
	all, err := platformsNamed("")
	if err != nil || len(all) != len(bundlePlatforms) {
		t.Errorf("no -only gives %d platforms, %v", len(all), err)
	}
	two, err := platformsNamed("linux/amd64, windows/arm64")
	if err != nil || len(two) != 2 || two[0].File != "linux-amd64" || two[1].File != "windows-arm64" {
		t.Errorf("-only linux/amd64, windows/arm64 gives %v, %v", two, err)
	}
	if _, err := platformsNamed("plan9/amd64"); err == nil {
		t.Error("a platform the probe is not packed for passed")
	}
}
