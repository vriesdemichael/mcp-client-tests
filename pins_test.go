package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The publishers' answers in testdata/pins were saved from the publishers on
// 2026-12-06: VS Code's update service, Anthropic's and OpenAI's apt indexes
// as served, Microsoft's apt index cut to three of its 375 stanzas, and npm's
// documents of Claude Code 2.1.337 cut to the fields read here (the
// registry's copy carries the maintainers' addresses). GitHub's answers for
// Goose 1.64.0 were saved on 2026-12-19, cut to the release's tag and its
// .deb assets. depends.deb is a package made for these tests with dpkg-deb,
// which stands for the start of Goose's .deb.

// fixtures answers each publisher URL with the saved answer, so the tests
// read what the publishers say without the network.
var fixtures = map[string]string{
	vscodeUpdate + "/api/releases/stable":                         "vscode-releases-stable.json",
	vscodeUpdate + "/api/versions/1.149.0/linux-x64/stable":       "vscode-1.149.0-linux-x64-stable.json",
	vscodeApt + aptAmd64Packages:                                  "vscode-Packages",
	claudeDesktopApt + aptAmd64Packages:                           "claude-desktop-Packages",
	chatgptApt + aptAmd64Packages:                                 "chatgpt-Packages",
	npmRegistry + "-/package/" + claudeCodePackage + "/dist-tags": "claude-code-dist-tags.json",
	npmRegistry + claudeCodePackage + "/2.1.337":                  "claude-code-2.1.337.json",
	npmRegistry + claudeCodeLinuxX64 + "/2.1.337":                 "claude-code-linux-x64-2.1.337.json",
	gooseReleases + "latest":                                      "goose-release-latest.json",
	gooseReleases + "tags/v1.64.0":                                "goose-release-v1.64.0.json",
	gooseDownloads + "v1.64.0/goose_1.64.0_amd64.deb":             "depends.deb",
}

func fixtureGet(_ context.Context, url string) ([]byte, error) {
	name, ok := fixtures[url]
	if !ok {
		return nil, fmt.Errorf("%s answered 404 Not Found", url)
	}
	return os.ReadFile(filepath.Join("testdata", "pins", name))
}

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", "pins", name))
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func TestParsePins(t *testing.T) {
	t.Parallel()
	pins := parsePins([]byte("# a comment\r\n\r\nGOLANGCI_LINT_VERSION=v2.14.0\r\n  VSCODE_VERSION = 1.149.0 \nnot a pin\n#CLAUDE_CODE_VERSION=1\n"))
	want := map[string]string{"GOLANGCI_LINT_VERSION": "v2.14.0", "VSCODE_VERSION": "1.149.0"}
	if len(pins) != len(want) {
		t.Fatalf("got %v, want %v", pins, want)
	}
	for name, value := range want {
		if pins[name] != value {
			t.Errorf("%s = %q, want %q", name, pins[name], value)
		}
	}
}

// The repository's own pins file names every client the harness knows, each
// at a version, so run hands every image its pin.
func TestRepositoryPinsEveryClient(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile(defaultPins)
	if err != nil {
		t.Fatal(err)
	}
	pins := parsePins(content)
	for _, pin := range clientPins {
		if !validVersion.MatchString(pins[pin.Variable]) {
			t.Errorf("%s pins %s at %q", defaultPins, pin.Variable, pins[pin.Variable])
		}
		if err := validChecksums(pins[pin.checksumsVariable()]); err != nil {
			t.Errorf("%s: %s: %v", defaultPins, pin.checksumsVariable(), err)
		}
	}
}

// The checksums of the fixtures' pinned versions, as the publishers give them.
var fixtureChecksums = map[string]string{
	"VSCODE_CHECKSUMS":          "sha256:f1ded37104f5e121d475256593bf47de8863ad404237e8c7110d8edf54e19d46",
	"CLAUDE_DESKTOP_CHECKSUMS":  "sha256:524f1235f3d5b49bcd7351569def75c5744155d81db4f1c2d05c42e94f40ea40",
	"CHATGPT_DESKTOP_CHECKSUMS": "sha256:d36ae731696996058332c2b03961c19e752e5c33015d425b8068c25f87695aa6",
	"CLAUDE_CODE_CHECKSUMS": "sha512-JuH7xI6IzMtpOGblBFQMN9kAWw9WHT5HV8qkg2ITNAjV/57NdLyGASQAfm01lNDl5tnRcP1DHnB+m+sVmQ4GCw== " +
		"sha512-Wce/AADPVSsX4txVsbtajQ8dHgqUZo5JP6DskT91BUHEMsnzlO4oodZMXpc8skllMfIdj6s3sd6ClGQ6ebnOAg==",
}

// A pinned version's files are checked against the pinned checksums: a
// publisher that gives another fails, one whose index no longer lists the
// version has them in its pool, and a version that is not the pin takes the
// publisher's.
func TestPinnedFiles(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	codex, _ := clientPinOf("codex")
	pinned := []string{fixtureChecksums["CHATGPT_DESKTOP_CHECKSUMS"]}
	files, fromPool, err := pinnedFiles(ctx, fixtureGet, codex, "26.1201.41126", pinned)
	if err != nil || fromPool || len(files) != 1 || files[0].Checksum != pinned[0] {
		t.Errorf("a listed pin: %v, %v, %v", files, fromPool, err)
	}
	if _, _, err := pinnedFiles(ctx, fixtureGet, codex, "26.1201.41126", []string{sha256Of([]byte("another build"))}); err == nil ||
		!strings.Contains(err.Error(), "changed since it was pinned") {
		t.Errorf("a publisher giving another checksum: %v", err)
	}
	older := []string{sha256Of([]byte("chatgpt 26.1127.1"))}
	files, fromPool, err = pinnedFiles(ctx, fixtureGet, codex, "26.1127.1", older)
	if err != nil || !fromPool || len(files) != 1 || files[0].Checksum != older[0] ||
		files[0].URL != chatgptApt+"pool/main/c/chatgpt/chatgpt_26.1127.1_amd64.deb" {
		t.Errorf("a pin the index no longer lists: %v, %v, %v", files, fromPool, err)
	}
	if _, _, err := pinnedFiles(ctx, fixtureGet, codex, "26.1127.1", nil); err == nil {
		t.Error("a version neither listed nor pinned was fetched without a checksum")
	}
	vscode, _ := clientPinOf("vscode")
	if files, _, err := pinnedFiles(ctx, fixtureGet, vscode, "1.149.0", nil); err != nil || files[0].Checksum != fixtureChecksums["VSCODE_CHECKSUMS"] {
		t.Errorf("a version that is not the pin: %v, %v", files, err)
	}
	if _, _, err := pinnedFiles(ctx, fixtureGet, vscode, "1.148.0", []string{fixtureChecksums["VSCODE_CHECKSUMS"]}); err == nil {
		t.Error("a publisher without a pool gave files for a version it does not list")
	}
}

func TestNewestFromThePublishers(t *testing.T) {
	t.Parallel()
	newest, err := newestPins(context.Background(), fixtureGet, map[string]string{
		"VSCODE_VERSION": "1.148.0", "CLAUDE_DESKTOP_VERSION": "1", "CHATGPT_DESKTOP_VERSION": "1", "CLAUDE_CODE_VERSION": "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"VSCODE_VERSION": "1.149.0",
		// The index lists 75 releases, not in order; this is the highest.
		"CLAUDE_DESKTOP_VERSION":  "18.35363.2",
		"CHATGPT_DESKTOP_VERSION": "26.1201.41126",
		// "latest", not "stable" (2.1.332) or "next".
		"CLAUDE_CODE_VERSION": "2.1.337",
	}
	for name, version := range want {
		if newest[name] != version {
			t.Errorf("newest %s = %q, want %q", name, newest[name], version)
		}
	}
}

func TestNewestAsksOnlyForThePinnedClients(t *testing.T) {
	t.Parallel()
	newest, err := newestPins(context.Background(), fixtureGet, map[string]string{"VSCODE_VERSION": "1.149.0", "OTHER": "x"})
	if err != nil {
		t.Fatal(err)
	}
	if len(newest) != 1 || newest["VSCODE_VERSION"] != "1.149.0" {
		t.Errorf("got %v", newest)
	}
	if _, err := newestPins(context.Background(), fixtureGet, map[string]string{"OTHER": "x"}); err == nil {
		t.Error("a file that pins no client gave no error")
	}
}

func TestCheckPrintsEachPublishersChecksum(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	pinned := map[string]string{
		"VSCODE_VERSION": "1.149.0", "CLAUDE_DESKTOP_VERSION": "18.35363.2",
		"CHATGPT_DESKTOP_VERSION": "26.1201.41126", "CLAUDE_CODE_VERSION": "2.1.337",
	}
	for name, checksums := range fixtureChecksums {
		pinned[name] = checksums
	}
	err := checkPins(context.Background(), fixtureGet, pinned, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	want := `VSCODE_VERSION=1.149.0
  sha256:f1ded37104f5e121d475256593bf47de8863ad404237e8c7110d8edf54e19d46  https://vscode.download.prss.microsoft.com/dbazure/download/stable/fd90a6deb021003d28f232fd2199a70348aa3d28/code-stable-x64-1796167592.tar.gz
CLAUDE_DESKTOP_VERSION=18.35363.2
  sha256:524f1235f3d5b49bcd7351569def75c5744155d81db4f1c2d05c42e94f40ea40  https://downloads.claude.ai/claude-desktop/apt/stable/pool/main/c/claude-desktop/claude-desktop_18.35363.2_amd64.deb
CHATGPT_DESKTOP_VERSION=26.1201.41126
  sha256:d36ae731696996058332c2b03961c19e752e5c33015d425b8068c25f87695aa6  https://persistent.oaistatic.com/codex-app-prod/linux/deb/pool/main/c/chatgpt/chatgpt_26.1201.41126_amd64.deb
CLAUDE_CODE_VERSION=2.1.337
  sha512-JuH7xI6IzMtpOGblBFQMN9kAWw9WHT5HV8qkg2ITNAjV/57NdLyGASQAfm01lNDl5tnRcP1DHnB+m+sVmQ4GCw==  https://registry.npmjs.org/@anthropic-ai/claude-code/-/claude-code-2.1.337.tgz
  sha512-Wce/AADPVSsX4txVsbtajQ8dHgqUZo5JP6DskT91BUHEMsnzlO4oodZMXpc8skllMfIdj6s3sd6ClGQ6ebnOAg==  https://registry.npmjs.org/@anthropic-ai/claude-code-linux-x64/-/claude-code-linux-x64-2.1.337.tgz
`
	if out.String() != want {
		t.Errorf("got\n%s\nwant\n%s", out.String(), want)
	}
}

// OpenAI's index lists only its newest release: an older ChatGPT pin is
// fetched from the pool against its pinned checksum, and check says so. A pin
// without checksums fails, naming it, and the others are still printed.
func TestCheckTakesAPinTheIndexNoLongerListsFromThePool(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	older := sha256Of([]byte("chatgpt 26.1127.1"))
	err := checkPins(context.Background(), fixtureGet, map[string]string{
		"VSCODE_VERSION": "1.149.0", "VSCODE_CHECKSUMS": fixtureChecksums["VSCODE_CHECKSUMS"],
		"CHATGPT_DESKTOP_VERSION": "26.1127.1", "CHATGPT_DESKTOP_CHECKSUMS": older,
	}, &out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "from the pool") || !strings.Contains(out.String(), older+"  "+chatgptApt+"pool/main/c/chatgpt/chatgpt_26.1127.1_amd64.deb") {
		t.Errorf("check did not say the pin comes from the pool:\n%s", out.String())
	}
	out.Reset()
	err = checkPins(context.Background(), fixtureGet, map[string]string{
		"VSCODE_VERSION": "1.149.0", "VSCODE_CHECKSUMS": fixtureChecksums["VSCODE_CHECKSUMS"], "CHATGPT_DESKTOP_VERSION": "26.1127.1",
	}, &out)
	if err == nil || !strings.Contains(err.Error(), "CHATGPT_DESKTOP_VERSION=26.1127.1 has no CHATGPT_DESKTOP_CHECKSUMS") {
		t.Errorf("a pin without checksums: %v", err)
	}
	if !strings.Contains(out.String(), "sha256:f1ded371") {
		t.Errorf("the pins that have checksums were not printed:\n%s", out.String())
	}
}

// Goose's newest release and its .deb come from GitHub's API, with the
// SHA-256 that GitHub gives; a pin is fetched from the release's own address
// when the API does not answer.
func TestGooseFromGitHub(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	goose, _ := clientPinOf("goose")
	if version, err := goose.Newest(ctx, fixtureGet); err != nil || version != "1.64.0" {
		t.Errorf("the newest release is %q, %v", version, err)
	}
	const deb = "https://github.com/aaif-goose/goose/releases/download/v1.64.0/goose_1.64.0_amd64.deb"
	const checksum = "sha256:86285501db3f937097ed4b2342b6d40ac325ec9701e6ddbd702e6998bf998254"
	files, err := goose.Files(ctx, fixtureGet, "1.64.0")
	if err != nil || len(files) != 1 || files[0] != (published{URL: deb, Checksum: checksum}) {
		t.Errorf("the files of 1.64.0 are %v, %v", files, err)
	}
	// The API answers nothing for this release, as when it refuses an
	// address that asked too often: the pin comes from the release's address.
	files, fromPool, err := pinnedFiles(ctx, fixtureGet, goose, "1.63.0", []string{checksum})
	if err != nil || !fromPool || len(files) != 1 || files[0].URL != gooseDownloads+"v1.63.0/goose_1.63.0_amd64.deb" || files[0].Checksum != checksum {
		t.Errorf("a pin the API does not answer for: %v, %v, %v", files, fromPool, err)
	}
	body := readFixture(t, "goose-release-v1.64.0.json")
	if _, err := parseGooseRelease(body, "1.63.0"); err == nil {
		t.Error("an answer for another release was taken")
	}
	for _, broken := range []string{
		`{"tag_name":"v1.64.0","assets":[{"name":"goose_1.64.0_amd64.deb","browser_download_url":"u"}]}`,
		`{"tag_name":"v1.64.0","assets":[{"name":"goose_1.64.0_amd64.deb","browser_download_url":"u","digest":"sha512:00"}]}`,
		`{"tag_name":"v1.64.0","assets":[{"name":"goose_1.64.0_arm64.deb","browser_download_url":"u","digest":"` + checksum + `"}]}`,
		`[]`,
	} {
		if _, err := parseGooseRelease([]byte(broken), "1.64.0"); err == nil {
			t.Errorf("%s was taken", broken)
		}
	}
	for _, tag := range []string{`{"tag_name":"1.64.0"}`, `{"tag_name":"v"}`, `{}`} {
		get := func(context.Context, string) ([]byte, error) { return []byte(tag), nil }
		if version, err := gooseNewest(ctx, get); err == nil {
			t.Errorf("%s gave the version %q", tag, version)
		}
	}
}

// What Goose's .deb depends on is read from the .deb by dpkg-deb, which the
// image's build has. A machine without dpkg-deb says that it is missing.
func TestGooseDependsComeFromItsDeb(t *testing.T) {
	t.Parallel()
	goose, _ := clientPinOf("goose")
	depends, err := goose.Depends(context.Background(), fixtureGet, "1.64.0")
	if _, missing := exec.LookPath("dpkg-deb"); missing != nil {
		if err == nil || !strings.Contains(err.Error(), "dpkg-deb") {
			t.Errorf("without dpkg-deb: %q, %v", depends, err)
		}
		return
	}
	if err != nil || depends != "libgtk-3-0, libnss3, kde-cli-tools | trash-cli" {
		t.Errorf("the .deb depends on %q, %v", depends, err)
	}
	if _, err := debDepends([]byte("not a package")); err == nil {
		t.Error("a file that is no .deb gave its Depends")
	}
}

func TestParseVSCodeBuild(t *testing.T) {
	t.Parallel()
	body := readFixture(t, "vscode-1.149.0-linux-x64-stable.json")
	if _, err := parseVSCodeBuild(body, "1.148.0"); err == nil {
		t.Error("an answer for another version was taken")
	}
	for _, broken := range []string{`{"productVersion":"1.149.0","url":"u"}`, `{"productVersion":"1.149.0","sha256hash":"f1de"}`, `[]`} {
		if _, err := parseVSCodeBuild([]byte(broken), "1.149.0"); err == nil {
			t.Errorf("%s was taken", broken)
		}
	}
}

func TestParseVSCodeReleases(t *testing.T) {
	t.Parallel()
	if _, err := parseVSCodeReleases([]byte(`[]`)); err == nil {
		t.Error("an empty list gave a version")
	}
	if _, err := parseVSCodeReleases([]byte(`{}`)); err == nil {
		t.Error("an object gave a version")
	}
}

func TestParsePackages(t *testing.T) {
	t.Parallel()
	packages := parsePackages(readFixture(t, "claude-desktop-Packages"))
	if len(packages) != 75 {
		t.Fatalf("read %d stanzas, want the index's 75", len(packages))
	}
	first := packages[0]
	if first.Package != "claude-desktop" || first.Version != "1.17180.0" || first.Architecture != "amd64" ||
		first.Filename != "pool/main/c/claude-desktop/claude-desktop_1.17180.0_amd64.deb" ||
		first.SHA256 != "798e373af6fa46edc59b1cb3229a6104fc38ccf66cb9bfeeea698437fa03f5bd" {
		t.Errorf("first stanza = %+v", first)
	}
	// OpenAI's stanza has a Depends line of 900 characters and an indented
	// continuation of its Description.
	chatgpt := parsePackages(readFixture(t, "chatgpt-Packages"))
	if len(chatgpt) != 1 || chatgpt[0].Version != "26.1201.41126" || chatgpt[0].Package != "chatgpt" {
		t.Errorf("ChatGPT's index read as %+v", chatgpt)
	}
	crlf := parsePackages([]byte("Package: a\r\nVersion: 1\r\n\r\nPackage: b\r\nVersion: 2\r\n Description continued: x\r\n"))
	if len(crlf) != 2 || crlf[0].Version != "1" || crlf[1].Package != "b" || crlf[1].Version != "2" {
		t.Errorf("CRLF index read as %+v", crlf)
	}
}

func TestPackageFile(t *testing.T) {
	t.Parallel()
	packages := []debPackage{
		{Package: "a", Version: "1.0", Filename: "pool/a_1.0.deb", SHA256: strings.Repeat("A", 64)},
		{Package: "a", Version: "2.0", Filename: "pool/a_2.0.deb"},
		{Package: "b", Version: "1.0", Filename: "pool/b_1.0.deb", SHA256: strings.Repeat("b", 64)},
	}
	file, err := packageFile(packages, "https://x/", "a", "1.0")
	if err != nil || file.URL != "https://x/pool/a_1.0.deb" || file.Checksum != "sha256:"+strings.Repeat("a", 64) {
		t.Errorf("got %+v, %v", file, err)
	}
	if _, err := packageFile(packages, "https://x/", "a", "2.0"); err == nil {
		t.Error("a stanza without a SHA256 gave a checksum")
	}
	if _, err := packageFile(packages, "https://x/", "a", "3.0"); err == nil || !strings.Contains(err.Error(), "it lists 1.0, 2.0") {
		t.Errorf("an unlisted version: %v", err)
	}
	if _, err := newestPackage(packages, "c"); err == nil {
		t.Error("a package the index does not list has a newest version")
	}
}

func TestParseNPM(t *testing.T) {
	t.Parallel()
	tags := readFixture(t, "claude-code-dist-tags.json")
	if version, err := parseDistTags(tags); err != nil || version != "2.1.337" {
		t.Errorf("got %q, %v", version, err)
	}
	if _, err := parseDistTags([]byte(`{"stable":"2.1.332"}`)); err == nil {
		t.Error("dist-tags without latest gave a version")
	}
	body := readFixture(t, "claude-code-2.1.337.json")
	if _, _, err := parseNPMVersion(body, claudeCodePackage, "2.1.336"); err == nil {
		t.Error("an answer for another version was taken")
	}
	if _, _, err := parseNPMVersion(body, claudeCodeLinuxX64, "2.1.337"); err == nil {
		t.Error("an answer for another package was taken")
	}
	if _, _, err := parseNPMVersion([]byte(`{"name":"p","version":"1","dist":{"tarball":"t","integrity":"sha1-x"}}`), "p", "1"); err == nil {
		t.Error("a sha1 integrity was taken")
	}
}

func TestCompareVersions(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.149.0", "1.149.0", 0},
		{"1.150.0", "1.149.0", 1},
		{"1.149.0", "1.149.10", -1},
		{"18.35363.2", "18.19841.1", 1},
		{"18.35363.2", "6.28899.6", 1},
		{"26.1201.41126", "26.1127.99999", 1},
		{"2.1.337", "2.1.40", 1},
		{"1.0", "1.0.0", -1},
		{"1.01", "1.1", 0},
		{"1.0~rc1", "1.0", -1},
		{"1.0", "1.0+b1", -1},
		{"1.0a", "1.0+", -1},
		{"1:0.1", "9.9", 1},
		{"1.0-2", "1.0-10", -1},
		{"1.0-1", "1.0", 1},
	} {
		if got := compareVersions(c.a, c.b); got != c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.a, c.b, got, c.want)
		}
		if got := compareVersions(c.b, c.a); got != -c.want {
			t.Errorf("compareVersions(%q, %q) = %d, want %d", c.b, c.a, got, -c.want)
		}
	}
}

func TestSetPins(t *testing.T) {
	t.Parallel()
	content := []byte("# Pins.\r\nGOLANGCI_LINT_VERSION=v2.14.0\r\n# VS Code.\r\nVSCODE_VERSION=1.149.0\r\nCLAUDE_CODE_VERSION=2.1.337\r\n")
	updated, err := setPins(content, map[string]string{"VSCODE_VERSION": "1.150.0", "CLAUDE_CODE_VERSION": "2.1.340"})
	if err != nil {
		t.Fatal(err)
	}
	want := "# Pins.\nGOLANGCI_LINT_VERSION=v2.14.0\n# VS Code.\nVSCODE_VERSION=1.150.0\nCLAUDE_CODE_VERSION=2.1.340\n"
	if string(updated) != want {
		t.Errorf("got %q, want %q", updated, want)
	}
	if _, err := setPins(content, map[string]string{"CODEX_VERSION": "1"}); err == nil {
		t.Error("a variable the file does not hold was added")
	}
	for _, bad := range []string{"", "1.0; rm -rf /", "$(id)", "-1", "1.0\nX=1"} {
		if _, err := setPins(content, map[string]string{"VSCODE_VERSION": bad}); err == nil {
			t.Errorf("%q was taken as a version", bad)
		}
	}
	withChecksums := []byte("VSCODE_VERSION=1.149.0\nVSCODE_CHECKSUMS=\n")
	sum := fixtureChecksums["VSCODE_CHECKSUMS"]
	if updated, err := setPins(withChecksums, map[string]string{"VSCODE_CHECKSUMS": sum + " " + sum}); err != nil ||
		string(updated) != "VSCODE_VERSION=1.149.0\nVSCODE_CHECKSUMS="+sum+" "+sum+"\n" {
		t.Errorf("checksums: %q, %v", updated, err)
	}
	for _, bad := range []string{"", "sha256:abc", sum + "  " + sum, sum + "; rm -rf /"} {
		if _, err := setPins(withChecksums, map[string]string{"VSCODE_CHECKSUMS": bad}); err == nil {
			t.Errorf("%q was taken as checksums", bad)
		}
	}
}

func TestNeedsHostGateway(t *testing.T) {
	t.Parallel()
	if needsHostGateway("Docker Desktop\n") {
		t.Error("Docker Desktop, which resolves host.docker.internal itself, was given a gateway")
	}
	if !needsHostGateway("Ubuntu 24.04.3 LTS\n") {
		t.Error("Docker Engine on Linux was not given a gateway")
	}
}
