package main

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const goodNote = `This release adds a check of what a view draws.

## Checks

- **Added**: "the view draws its text", in every client surface. Accept your
  expected files again for it.
`

const testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestCheckNoteAcceptsANoteWithChecks(t *testing.T) {
	t.Parallel()
	if err := checkNote([]byte(goodNote)); err != nil {
		t.Fatalf("a note with a Checks section with text in it: %v", err)
	}
	if err := checkNote([]byte(strings.ReplaceAll(goodNote, "\n", "\r\n"))); err != nil {
		t.Fatalf("the same note with CRLF line ends: %v", err)
	}
	none := "Fixes in Codex's driver.\n\n## Checks\n\nNo check is added, dropped or changed.\n"
	if err := checkNote([]byte(none)); err != nil {
		t.Fatalf("a note that says no check changed: %v", err)
	}
}

func TestCheckNoteRefusesANoteWithoutChecks(t *testing.T) {
	t.Parallel()
	for name, note := range map[string]string{
		"no section":     "Fixes in Codex's driver.\n",
		"empty section":  "Fixes.\n\n## Checks\n\n## Upgrading\n\nNothing to do.\n",
		"only a heading": "Fixes.\n\n## Checks\n\n### Added\n",
		"inside a fence": "Fixes.\n\n```markdown\n## Checks\n\nNone.\n```\n",
		"two sections":   goodNote + "\n## Checks\n\nMore.\n",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			err := checkNote([]byte(note))
			if err == nil {
				t.Fatalf("checkNote passed %q", note)
			}
			if !strings.Contains(err.Error(), "Checks") {
				t.Fatalf("the error does not name the Checks section: %v", err)
			}
		})
	}
}

func TestCheckNoteRefusesTheSectionsTheReleaseWrites(t *testing.T) {
	t.Parallel()
	for _, heading := range []string{clientsHeading, imageHeading} {
		err := checkNote([]byte(goodNote + "\n" + heading + "\n\nVS Code 1.0.\n"))
		if err == nil || !strings.Contains(err.Error(), heading) {
			t.Fatalf("a note with %q: got %v, want an error that names it", heading, err)
		}
	}
}

func TestCheckNotes(t *testing.T) {
	t.Parallel()
	if err := checkNotes(filepath.Join(t.TempDir(), "missing")); err != nil {
		t.Fatalf("a folder that does not exist holds no notes: %v", err)
	}
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "v1.2.3.md"), goodNote)
	if err := checkNotes(dir); err != nil {
		t.Fatalf("a folder with one good note: %v", err)
	}
	writeFile(t, filepath.Join(dir, "v1.2.4.md"), "No checks section.\n")
	writeFile(t, filepath.Join(dir, "README.md"), goodNote)
	writeFile(t, filepath.Join(dir, "v01.2.3.md"), goodNote)
	err := checkNotes(dir)
	if err == nil {
		t.Fatal("checkNotes passed a folder with a bad note and two files that are not notes")
	}
	for _, name := range []string{"v1.2.4.md", "README.md", "v01.2.3.md"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("the error does not name %s: %v", name, err)
		}
	}
	if strings.Contains(err.Error(), "v1.2.3.md") {
		t.Errorf("the error names the good note: %v", err)
	}
}

func TestReleaseText(t *testing.T) {
	t.Parallel()
	notes := t.TempDir()
	writeFile(t, filepath.Join(notes, "v1.2.3.md"), strings.ReplaceAll(goodNote, "\n", "\r\n"))
	image := "ghcr.io/vriesdemichael/mcp-client-tests:v1.2.3@" + testDigest
	var text bytes.Buffer
	if err := writeReleaseText(&text, notes, "v1.2.3", filepath.Join("testdata", "release", "tool-versions.env"), image); err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(filepath.Join("testdata", "release", "v1.2.3-text.md"))
	if err != nil {
		t.Fatal(err)
	}
	if got := text.String(); got != string(want) {
		t.Fatalf("the release's text:\n%s\nwant:\n%s", got, want)
	}
}

func TestReleaseTextRefuses(t *testing.T) {
	t.Parallel()
	notes := t.TempDir()
	writeFile(t, filepath.Join(notes, "v1.2.3.md"), goodNote)
	writeFile(t, filepath.Join(notes, "v1.2.4.md"), "No checks section.\n")
	pins := filepath.Join("testdata", "release", "tool-versions.env")
	noChecksums := filepath.Join(t.TempDir(), "tool-versions.env")
	writeFile(t, noChecksums, "VSCODE_VERSION=1.149.0\nCLAUDE_CODE_VERSION=2.1.337\nCLAUDE_CODE_CHECKSUMS=sha512-x\n")
	for name, c := range map[string]struct {
		tag, pins, image, want string
	}{
		"a tag that is not vX.Y.Z":    {"1.2.3", pins, "", "not a version tag"},
		"a pre-release tag":           {"v1.2.3-rc.1", pins, "", "not a version tag"},
		"a tag without its note":      {"v1.2.5", pins, "", "no release note for v1.2.5"},
		"a note without checks":       {"v1.2.4", pins, "", "Checks"},
		"an image without its digest": {"v1.2.3", pins, "ghcr.io/x/y:v1.2.3", "digest"},
		"a pin without checksums":     {"v1.2.3", noChecksums, "", "VSCODE_CHECKSUMS"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var text bytes.Buffer
			err := writeReleaseText(&text, notes, c.tag, c.pins, c.image)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error with %q", err, c.want)
			}
			if text.Len() != 0 {
				t.Fatalf("a refused release wrote text: %q", text.String())
			}
		})
	}
}

func TestReleaseComposePinsTheImage(t *testing.T) {
	t.Parallel()
	content, err := os.ReadFile("compose.yaml")
	if err != nil {
		t.Fatal(err)
	}
	image := "ghcr.io/vriesdemichael/mcp-client-tests:v1.2.3@" + testDigest
	released, err := releaseCompose(content, image)
	if err != nil {
		t.Fatal(err)
	}
	asked := strings.Count(string(content), "${CLIENTTESTS_IMAGE:?")
	if asked < 2 {
		t.Fatalf("compose.yaml asks for the image %d times; the clients and the server's mount both name it", asked)
	}
	if got := strings.Count(string(released), "${CLIENTTESTS_IMAGE:-"+image+"}"); got != asked {
		t.Fatalf("the released file names the pinned image %d times, want %d:\n%s", got, asked, released)
	}
	if strings.Contains(string(released), "${CLIENTTESTS_IMAGE:?") {
		t.Fatalf("the released file still requires CLIENTTESTS_IMAGE:\n%s", released)
	}
	if !strings.HasPrefix(string(released), "# ") || !strings.Contains(string(released), image) {
		t.Fatalf("the released file does not open with a comment that names the image:\n%s", released)
	}
}

func TestReleaseComposeRefuses(t *testing.T) {
	t.Parallel()
	content := []byte("services:\n  x:\n    image: ${CLIENTTESTS_IMAGE:?name it}\n")
	for _, image := range []string{
		"ghcr.io/vriesdemichael/mcp-client-tests:v1.2.3",
		"ghcr.io/vriesdemichael/mcp-client-tests@sha256:0123",
		"",
	} {
		if _, err := releaseCompose(content, image); err == nil {
			t.Errorf("releaseCompose took %q, which names no digest", image)
		}
	}
	if _, err := releaseCompose([]byte("services:\n  x:\n    image: alpine\n"), "ghcr.io/x/y@"+testDigest); err == nil {
		t.Error("releaseCompose took a file that never asks for CLIENTTESTS_IMAGE")
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The daily run of the newest release names its tag twice, because `uses:`
// takes no expression: the tag it checks out and the action's ref must be
// the same release.
func TestTheDailyRunNamesOneRelease(t *testing.T) {
	t.Parallel()
	source, err := os.ReadFile(filepath.Join(".github", "workflows", "released.yml"))
	if err != nil {
		t.Fatal(err)
	}
	checkedOut := regexp.MustCompile(`(?m)^  RELEASE: (\S+)$`).FindSubmatch(source)
	action := regexp.MustCompile(`(?m)^\s+uses: vriesdemichael/mcp-client-tests@(\S+)$`).FindSubmatch(source)
	if checkedOut == nil || action == nil {
		t.Fatal("released.yml names no env.RELEASE or no ref of the action")
	}
	readme, err := os.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}
	shown := regexp.MustCompile(`(?m)^\s+- uses: vriesdemichael/mcp-client-tests@(\S+)$`).FindSubmatch(readme)
	if shown == nil {
		t.Fatal("README.md shows no workflow that uses the action at a release")
	}
	if string(shown[1]) != string(action[1]) {
		t.Errorf("README.md shows the action at %s and released.yml runs %s; both must name the newest release", shown[1], action[1])
	}
	if string(checkedOut[1]) != string(action[1]) {
		t.Errorf("released.yml checks out %s and runs the action at %s; both must name the newest release", checkedOut[1], action[1])
	}
	if !regexp.MustCompile(`^v\d+\.\d+\.\d+$`).Match(action[1]) {
		t.Errorf("the action's ref is %s, which is not a release tag", action[1])
	}
}
