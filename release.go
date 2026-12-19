package main

// A release (ADR-008) is made from a version tag vX.Y.Z by
// .github/workflows/release.yml, which calls these commands from the tagged
// checkout:
//
//	clienttests release check [-notes D]                              every release note in D has the form a note needs
//	clienttests release notes -tag T [-notes D] [-pins F] [-image R]   the release's text: its note, the client versions and the image
//	clienttests release compose -image R [-in F]                      compose.yaml with the image R as its default
//	clienttests release bundle -tag T -out D [-probe P]               the probe's bundles, their checksums and the registry's entry (bundle.go)
//
// A release note is written by hand for each tag, as D/<tag>.md, and says in
// a "## Checks" section which checks the release adds, drops or changes,
// because a consumer accepts its expected files again for those checks. The
// release adds the client versions from the pins and the image's digest
// itself, so a note does not hold them.

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// defaultNotes is where the release notes are kept, relative to the checkout.
const defaultNotes = "docs/releases"

// The headings of a release's text. A note must have checksHeading, and must
// not have the headings the release writes itself.
const (
	checksHeading  = "## Checks"
	clientsHeading = "## Client versions"
	imageHeading   = "## The image"
)

var (
	// releaseTag is a version tag: vX.Y.Z, each number without leading zeros.
	releaseTag = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	// pinnedImage is an image reference that names a digest, with or
	// without a tag before it.
	pinnedImage = regexp.MustCompile(`^[a-z0-9][a-z0-9._/:-]*@sha256:[0-9a-f]{64}$`)
	// composeImage is the variable that names the image in compose.yaml,
	// which a run must set.
	composeImage = regexp.MustCompile(`\$\{CLIENTTESTS_IMAGE:\?[^}]*\}`)
)

func runRelease(args []string) error {
	usage := errors.New("usage: clienttests release check|notes|compose|bundle [flags]")
	if len(args) == 0 {
		return usage
	}
	flags := flag.NewFlagSet("release "+args[0], flag.ExitOnError)
	notes := flags.String("notes", defaultNotes, "the folder of release notes, one <tag>.md for each release")
	tag := flags.String("tag", "", "the release's tag, vX.Y.Z")
	pins := flags.String("pins", defaultPins, "the file of KEY=value pins")
	image := flags.String("image", "", "the released image, by digest: name[:tag]@sha256:<hex>")
	in := flags.String("in", "compose.yaml", "the Compose file to release")
	out := flags.String("out", "", "with bundle, the folder the bundles, their checksums and server.json go to")
	probe := flags.String("probe", "probe", "with bundle, the probe's folder, with its manifest.json and server.json")
	repository := flags.String("repository", defaultRepository, "with bundle, the repository on GitHub whose release holds the bundles")
	only := flags.String("only", "", "with bundle, the platforms to pack, as os/arch separated by commas; every platform when empty")
	_ = flags.Parse(args[1:])
	switch args[0] {
	case "check":
		return checkNotes(*notes)
	case "notes":
		return writeReleaseText(os.Stdout, *notes, *tag, *pins, *image)
	case "compose":
		content, err := os.ReadFile(*in)
		if err != nil {
			return err
		}
		released, err := releaseCompose(content, *image)
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(released)
		return err
	case "bundle":
		platforms, err := platformsNamed(*only)
		if err != nil {
			return err
		}
		if err := writeBundles(*probe, *out, *tag, *repository, platforms, buildProbe); err != nil {
			return err
		}
		for _, platform := range platforms {
			fmt.Println(filepath.Join(*out, platform.fileName()))
		}
		return nil
	}
	return usage
}

// checkNotes checks every file in dir: each must be a release note, named for
// its tag, in the form checkNote asks for. A folder that does not exist
// holds no notes, which is no error.
func checkNotes(dir string) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var failed []error
	for _, entry := range entries {
		name := entry.Name()
		tag, isMarkdown := strings.CutSuffix(name, ".md")
		if entry.IsDir() || !isMarkdown || !releaseTag.MatchString(tag) {
			failed = append(failed, fmt.Errorf("%s: the folder holds release notes only, each named vX.Y.Z.md", filepath.Join(dir, name)))
			continue
		}
		content, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			failed = append(failed, err)
			continue
		}
		if err := checkNote(content); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", filepath.Join(dir, name), err))
		}
	}
	return errors.Join(failed...)
}

// checkNote checks a note's form: one "## Checks" section with text in it,
// and none of the sections the release writes itself. Headings inside fenced
// code blocks are text.
func checkNote(content []byte) error {
	sections := noteSections(content)
	var failed []error
	checks := sections[checksHeading]
	switch {
	case checks.n == 0:
		failed = append(failed, fmt.Errorf("no %q section, which says which checks the release adds, drops or changes, or that it changes none", checksHeading))
	case checks.n > 1:
		failed = append(failed, fmt.Errorf("%d %q sections; a note has one", checks.n, checksHeading))
	case !checks.text:
		failed = append(failed, fmt.Errorf("the %q section is empty; say which checks the release adds, drops or changes, or that it changes none", checksHeading))
	}
	for _, heading := range []string{clientsHeading, imageHeading} {
		if sections[heading].n > 0 {
			failed = append(failed, fmt.Errorf("a %q section, which the release writes itself", heading))
		}
	}
	return errors.Join(failed...)
}

// sectionCount is how often a level-2 heading occurs, and whether any of
// its sections has text in it.
type sectionCount struct {
	n    int
	text bool
}

// noteSections reads the level-2 headings of a note outside fenced code, and
// whether text follows each before the next heading of level 1 or 2.
func noteSections(content []byte) map[string]sectionCount {
	sections := map[string]sectionCount{}
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	current := ""
	fenced := false
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			fenced = !fenced
		} else if !fenced && (strings.HasPrefix(trimmed, "# ") || strings.HasPrefix(trimmed, "## ")) {
			current = ""
			if strings.HasPrefix(trimmed, "## ") {
				current = "## " + strings.TrimSpace(strings.TrimPrefix(trimmed, "## "))
				section := sections[current]
				section.n++
				sections[current] = section
			}
			continue
		}
		if current != "" && trimmed != "" && !strings.HasPrefix(trimmed, "#") {
			section := sections[current]
			section.text = true
			sections[current] = section
		}
	}
	return sections
}

// writeReleaseText writes a release's text: the note for tag from notesDir,
// then the client versions the pins file holds, then the image when one is
// given. It fails for a tag that is not vX.Y.Z and for a note that is missing
// or not in the form checkNote asks for, so a release is never published
// without its note.
func writeReleaseText(w io.Writer, notesDir, tag, pinsPath, image string) error {
	if !releaseTag.MatchString(tag) {
		return fmt.Errorf("the tag %q is not a version tag vX.Y.Z", tag)
	}
	if image != "" && !pinnedImage.MatchString(image) {
		return fmt.Errorf("the image %q is not named by its digest, name[:tag]@sha256:<hex>", image)
	}
	path := filepath.Join(notesDir, tag+".md")
	note, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("no release note for %s: write %s, which says what the release changes for the person who upgrades and which checks it adds, drops or changes", tag, path)
	}
	if err != nil {
		return err
	}
	if err := checkNote(note); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	content, err := os.ReadFile(pinsPath)
	if err != nil {
		return err
	}
	versions, err := clientVersions(parsePins(content))
	if err != nil {
		return err
	}
	var text bytes.Buffer
	text.WriteString(strings.TrimSpace(strings.ReplaceAll(string(note), "\r\n", "\n")))
	text.WriteString("\n\n" + clientsHeading + "\n\n")
	text.WriteString("A run downloads its client from the vendor at the version below and checks it against the checksums pinned with that version, in the `tool-versions.env` attached to this release.\n\n")
	text.WriteString("| Client | Version |\n|---|---|\n")
	for _, version := range versions {
		fmt.Fprintf(&text, "| %s | %s |\n", version[0], version[1])
	}
	if image != "" {
		text.WriteString("\n" + imageHeading + "\n\n")
		fmt.Fprintf(&text, "`%s`\n\nThe `compose.yaml` attached to this release names the image by this digest.\n", image)
	}
	_, err = w.Write(text.Bytes())
	return err
}

// clientVersions are the client pins' names and versions, in clientPins'
// order. A pin without its checksums fails, as a run of it would.
func clientVersions(pinned map[string]string) ([][2]string, error) {
	pins, err := knownPins(pinned)
	if err != nil {
		return nil, err
	}
	var missing []string
	versions := make([][2]string, 0, len(pins))
	for _, pin := range pins {
		if strings.TrimSpace(pinned[pin.checksumsVariable()]) == "" {
			missing = append(missing, pin.checksumsVariable())
		}
		versions = append(versions, [2]string{pin.Name, pinned[pin.Variable]})
	}
	if len(missing) > 0 {
		sort.Strings(missing)
		return nil, fmt.Errorf("the pins have no %s; pins set writes them", strings.Join(missing, ", "))
	}
	return versions, nil
}

// releaseCompose is the Compose file with image, named by its digest, as the
// default of CLIENTTESTS_IMAGE wherever the file asks for that variable. A
// consumer then runs the release's image without setting the variable, and
// can still set it to run another image.
func releaseCompose(content []byte, image string) ([]byte, error) {
	if !pinnedImage.MatchString(image) {
		return nil, fmt.Errorf("the image %q is not named by its digest, name[:tag]@sha256:<hex>", image)
	}
	if !composeImage.Match(content) {
		return nil, errors.New("the Compose file never asks for ${CLIENTTESTS_IMAGE:?...}, so the image cannot be pinned in it")
	}
	pinned := composeImage.ReplaceAllLiteral(content, []byte("${CLIENTTESTS_IMAGE:-"+image+"}"))
	header := "# The Compose file of a release of mcp-client-tests. Its image is\n" +
		"# " + image + ",\n" +
		"# named by its digest. Set CLIENTTESTS_IMAGE to run another image.\n\n"
	return append([]byte(header), pinned...), nil
}
