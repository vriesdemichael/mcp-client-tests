package main

// The compatibility pages show what each client lets a view do, version by
// version, as the probe measured it (ADR-012). site/stage.mjs runs this from
// the repository's root once it has staged docs/ into site/src/:
//
//	clienttests compat [-folder probe] [-out site/src/compatibility] [-repo URL] [-ref REF]
//
// It reads the folder's expected files, the results at the pinned client
// versions; its history (record.LoadHistory), the results of the versions
// the pins moved away from; its images (record.ImagesFolder), the card of
// the probe's view as each client surface drew it; its clienttests.json for
// its first scenario; and its page.html for where the card shows each row
// (compat_card.go). It writes into -out (compat_pages.go):
//
//   - the table, in place of the line <!-- compatibility-table --> in
//     index.md, which is the staged docs/compatibility/README.md: each row
//     against each client surface, in three groups;
//   - a page for each row, <row>/index.md: its status and value in each
//     client surface, and at each earlier version that the history holds;
//   - a proof page for each row in each client surface,
//     <row>/<client>-<surface>.md: the verdict, the card as the client drew
//     it with where the row is on it, and the check as its expected file
//     holds it, at the pinned version and at each earlier one;
//   - rows.json, the row pages as the site's sidebar lists them
//     (site/.vitepress/config.mts);
//
// and the images into the site's public folder, beside -out. Each status
// links to its proof page, and each proof to its lines in the expected file
// on GitHub at -ref. Nothing here is judged: every label, status, value and
// mode on the pages is the files' own. A value that a file holds as JSON is
// written out as its names and items (compat_value.go).

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"image/png"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// compatMarker is the line of docs/compatibility/README.md that the table
// takes the place of.
const compatMarker = "<!-- compatibility-table -->"

// compatMarks are the marks of the statuses, as the probe's view shows them
// (probe/page.html), so a status is a mark and a word and never a colour
// alone.
var compatMarks = map[record.Status]string{
	record.Works:    "✓",
	record.Partly:   "~",
	record.NotHere:  "✗",
	record.Fails:    "✗",
	record.Untested: "?",
}

func runCompat(args []string) error {
	flags := flag.NewFlagSet("compat", flag.ExitOnError)
	folder := flags.String("folder", "probe", "the consumer folder whose results the pages show, from the repository's root")
	out := flags.String("out", filepath.Join("site", "src", "compatibility"), "the staged folder of docs/compatibility, whose index.md holds the table's marker")
	repo := flags.String("repo", "https://github.com/vriesdemichael/mcp-client-tests", "the repository on GitHub, which the proofs link into")
	ref := flags.String("ref", "main", "the commit or branch the links name: the one the site is built from")
	_ = flags.Parse(args)
	if flags.NArg() > 0 {
		return errors.New("usage: clienttests compat [-folder F] [-out D] [-repo URL] [-ref REF]")
	}
	site, err := loadCompat(*folder, filepath.ToSlash(filepath.Clean(*folder)), *repo, *ref)
	if err != nil {
		return err
	}
	pages, err := site.write(*out)
	if err != nil {
		return err
	}
	fmt.Printf("compat: %d rows against %d client surfaces, %d earlier results, %d pages, in %s\n", len(site.rows), len(site.columns), len(site.history), pages, *out)
	return nil
}

// A compatVersion is one expected file: what a client surface measured at a
// version.
type compatVersion struct {
	record.Expected
	// Name is the client as people know it.
	Name string
	// Path is the file's path in the repository.
	Path    string
	content []byte
	checks  map[string]record.ExpectedCheck
	// lines are the first and last line of each check in the file.
	lines map[string][2]int
	// pictures are the pictures the folder keeps of the surface at this
	// version, by name (record.RunPictures).
	pictures map[string]compatImage
}

// A compatImage is a picture that the folder keeps of a client surface at a
// version.
type compatImage struct {
	// File is where the folder keeps it.
	File string
	// Site is its path under the site's images folder.
	Site string
	// Width and Height are its size in CSS pixels, because a kept picture has
	// one pixel to a CSS pixel.
	Width, Height int
	// Press is what the driver wrote of a press's picture in its .json: the
	// press and what it said. Empty for another picture.
	Press record.PressPicture
}

// key names a client surface, as a proof page's file does.
func (v compatVersion) key() string {
	return v.Client + "-" + v.Surface
}

// order sorts client surfaces as the harness lists its clients (clientPins),
// then by surface.
func (v compatVersion) order() (int, string) {
	at := slices.IndexFunc(clientPins, func(pin clientPin) bool { return pin.Client == v.Client })
	if at < 0 {
		at = len(clientPins)
	}
	return at, v.Client + " " + v.Surface
}

func compareSurfaces(a, b compatVersion) int {
	atA, nameA := a.order()
	atB, nameB := b.order()
	if atA != atB {
		return atA - atB
	}
	return strings.Compare(nameA, nameB)
}

// A compatRow is a check, as a row of the table and a page of its own.
type compatRow struct {
	ID, Label, Slug string
	Group           compatGroup
}

// A compatGroup is a part of the table, with the docs that say what decides
// its checks.
type compatGroup struct {
	ID, Title string
	// Doc is the section of docs/agents/records.md on its checks.
	Doc string
}

// compatSite is what the pages are made from.
type compatSite struct {
	repo, ref, folder string
	columns           []compatVersion
	history           []compatVersion
	groups            []compatGroup
	rows              []compatRow
	// places are where the probe's card shows each host row, by id.
	places map[string]cardPlace
	// kinds are what each picture name of the folder is (pictureKinds).
	kinds map[string]pictureKind
}

func loadCompat(folder, repoFolder, repo, ref string) (compatSite, error) {
	site := compatSite{repo: strings.TrimSuffix(repo, "/"), ref: ref, folder: repoFolder}
	config, err := record.LoadConfig(filepath.Join(folder, "clienttests.json"))
	if err != nil {
		return site, err
	}
	if len(config.Scenarios) == 0 {
		return site, fmt.Errorf("%s/clienttests.json has no scenario", repoFolder)
	}
	first := config.Scenarios[0]
	site.kinds = pictureKinds(config)
	site.groups = []compatGroup{
		{ID: "connection", Title: record.ConnectionGroup, Doc: "connection-checks"},
		{ID: "scenario", Title: first.Title, Doc: "scenario-checks"},
		{ID: "host", Title: record.HostGroup, Doc: "host-rows"},
	}
	page, err := os.ReadFile(filepath.Join(folder, "page.html")) //nolint:gosec // a file of the repository
	if err != nil {
		return site, err
	}
	if site.places, err = cardPlaces(page); err != nil {
		return site, err
	}

	expectedDir := filepath.Join(folder, "expected")
	files, err := filepath.Glob(filepath.Join(expectedDir, "*.json"))
	if err != nil {
		return site, err
	}
	for _, file := range files {
		content, err := os.ReadFile(file) //nolint:gosec // a file of the repository
		if err != nil {
			return site, err
		}
		version, err := compatFile(content, path.Join(repoFolder, "expected", filepath.Base(file)))
		if err != nil {
			return site, err
		}
		if want := record.ExpectedName(version.Client, version.Surface); filepath.Base(file) != want {
			return site, fmt.Errorf("%s holds %s (%s), whose file is %s", version.Path, version.Client, version.Surface, want)
		}
		pictures := record.SurfacePictures(record.ImagesFolder(expectedDir), version.Client, version.Surface)
		if version.pictures, err = compatPictures(pictures, version.key()); err != nil {
			return site, err
		}
		site.columns = append(site.columns, version)
	}
	if len(site.columns) == 0 {
		return site, fmt.Errorf("%s/expected holds no expected file", repoFolder)
	}
	slices.SortStableFunc(site.columns, compareSurfaces)

	history := record.HistoryFolder(expectedDir)
	kept, err := record.LoadHistory(history)
	if err != nil {
		return site, err
	}
	for _, file := range kept {
		rel, err := filepath.Rel(folder, file.Path)
		if err != nil {
			return site, err
		}
		version, err := compatFile(file.Content, path.Join(repoFolder, filepath.ToSlash(rel)))
		if err != nil {
			return site, err
		}
		pictures := record.HistoryPictures(history, version.Client, version.Version, version.Surface)
		pictureRel, err := filepath.Rel(history, pictures)
		if err != nil {
			return site, err
		}
		if version.pictures, err = compatPictures(pictures, filepath.ToSlash(pictureRel)); err != nil {
			return site, err
		}
		site.history = append(site.history, version)
	}
	// Each client surface in the columns' order, then its newest version
	// first.
	slices.SortStableFunc(site.history, func(a, b compatVersion) int {
		if c := compareSurfaces(a, b); c != 0 {
			return c
		}
		return compareVersions(b.Version, a.Version)
	})

	slugs := map[string]string{}
	for _, column := range site.columns {
		for _, check := range column.Checks {
			group, ok := site.groupOf(check.ID, first.Name)
			if !ok || slices.ContainsFunc(site.rows, func(r compatRow) bool { return r.ID == check.ID }) {
				continue
			}
			slug := strings.NewReplacer(".", "-", "_", "-").Replace(strings.ToLower(check.ID))
			if other, taken := slugs[slug]; taken {
				return site, fmt.Errorf("the rows %s and %s would have the same page, %s", other, check.ID, slug)
			}
			slugs[slug] = check.ID
			site.rows = append(site.rows, compatRow{ID: check.ID, Label: check.Label, Slug: slug, Group: group})
		}
	}
	// A row that only a later column has joins its group's other rows.
	slices.SortStableFunc(site.rows, func(a, b compatRow) int {
		return slices.Index(site.groups, a.Group) - slices.Index(site.groups, b.Group)
	})
	return site, nil
}

// compatPictures are the pictures in a folder of a surface's pictures, by
// name, which the site serves under site in its images folder; none when the
// folder does not exist.
func compatPictures(folder, site string) (map[string]compatImage, error) {
	files, err := record.KeptPictures(folder)
	if err != nil {
		return nil, err
	}
	pictures := map[string]compatImage{}
	for _, name := range record.PictureNames(files) {
		config, err := png.DecodeConfig(bytes.NewReader(files[name+".png"]))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Join(folder, name+".png"), err)
		}
		picture := compatImage{File: filepath.Join(folder, name+".png"), Site: path.Join(site, name+".png"), Width: config.Width, Height: config.Height}
		if note, ok := files[name+".json"]; ok {
			if err := json.Unmarshal(note, &picture.Press); err != nil {
				return nil, fmt.Errorf("%s: %w", filepath.Join(folder, name+".json"), err)
			}
		}
		pictures[name] = picture
	}
	return pictures, nil
}

// groupOf is the group of the table that a check is a row of, and false for
// a check the table leaves out. The table holds the connection checks, which
// say how the client meets a server; the host rows; and the checks of the
// folder's first scenario, which opens the view and presses nothing, so they
// say whether the model reaches the tool and whether the view draws at all.
// That scenario's expect checks are left out, because they check the
// server's answer, not the client. The later scenarios are left out: they
// repeat those checks in conversations with presses, whose findings are host
// rows, or measure a setup of their own, such as a tool the model should not
// be offered, where "not here" is the outcome wanted.
func (s compatSite) groupOf(id, firstScenario string) (compatGroup, bool) {
	switch {
	case strings.HasPrefix(id, "connection."):
		return s.groups[0], true
	case strings.HasPrefix(id, firstScenario+".") && !strings.HasPrefix(id, firstScenario+".expect."):
		return s.groups[1], true
	case strings.HasPrefix(id, "host."):
		return s.groups[2], true
	}
	return compatGroup{}, false
}

// compatFile reads an expected file at its path in the repository.
func compatFile(content []byte, repoPath string) (compatVersion, error) {
	version := compatVersion{Path: repoPath, content: content, checks: map[string]record.ExpectedCheck{}, lines: checkLines(content)}
	if err := json.Unmarshal(content, &version.Expected); err != nil {
		return version, fmt.Errorf("%s: %w", repoPath, err)
	}
	if version.Mode == "" {
		return version, fmt.Errorf("%s names no mode, which the pages show with each column: accept a run of it again", repoPath)
	}
	version.Name = version.Client
	if pin, ok := clientPinOf(version.Client); ok {
		version.Name = pin.Name
	}
	for _, check := range version.Checks {
		version.checks[check.ID] = check
	}
	return version, nil
}

// checkLines finds each check's lines in an expected file as verify -accept
// writes it: from the line that opens its object to the line that closes it.
func checkLines(content []byte) map[string][2]int {
	lines := strings.Split(string(content), "\n")
	found := map[string][2]int{}
	for i, line := range lines {
		rest, ok := strings.CutPrefix(strings.TrimSpace(line), `"id": `)
		var id string
		if !ok || json.Unmarshal([]byte(strings.TrimSuffix(rest, ",")), &id) != nil {
			continue
		}
		first := i + 1
		if i > 0 && strings.TrimSpace(lines[i-1]) == "{" {
			first = i
		}
		last := first
		for j := i + 1; j < len(lines); j++ {
			if strings.HasPrefix(strings.TrimSpace(lines[j]), "}") {
				last = j + 1
				break
			}
		}
		found[id] = [2]int{first, last}
	}
	return found
}

// source is a check's lines as its expected file holds them, without the
// indent they share and the comma that ends the object.
func (v compatVersion) source(id string) (string, bool) {
	at, ok := v.lines[id]
	if !ok {
		return "", false
	}
	lines := slices.Clone(strings.Split(string(v.content), "\n")[at[0]-1 : at[1]])
	indent := len(lines[0]) - len(strings.TrimLeft(lines[0], " "))
	for i, line := range lines {
		if len(line) >= indent && strings.TrimSpace(line[:indent]) == "" {
			lines[i] = line[indent:]
		}
	}
	last := len(lines) - 1
	lines[last] = strings.TrimSuffix(lines[last], ",")
	return strings.Join(lines, "\n"), true
}

// fileURL is a file of the repository on GitHub, at the pages' ref.
func (s compatSite) fileURL(repoPath string) string {
	return s.repo + "/blob/" + s.ref + "/" + repoPath
}

// checkURL is a check's lines in its expected file, or the file when the
// lines are not found.
func (s compatSite) checkURL(v compatVersion, id string) string {
	lines, ok := v.lines[id]
	if !ok {
		return s.fileURL(v.Path)
	}
	return fmt.Sprintf("%s#L%d-L%d", s.fileURL(v.Path), lines[0], lines[1])
}
