package main

// The compatibility pages show what each client lets a view do, version by
// version, as the probe measured it (ADR-012). site/stage.mjs runs this from
// the repository's root once it has staged docs/ into site/src/:
//
//	clienttests compat [-folder probe] [-out site/src/compatibility] [-repo URL] [-ref REF]
//
// It reads the folder's expected files, the results at the pinned client
// versions, its history (record.LoadHistory), the results of the versions
// the pins moved away from, and its clienttests.json for its first scenario.
// It writes into -out:
//
//   - the table, in place of the line <!-- compatibility-table --> in
//     index.md, which is the staged docs/compatibility/README.md: each row
//     against each client surface, in three groups;
//   - a page for each row, <slug>.md: its status and value in each client
//     surface, and at each earlier version that the history holds;
//   - rows.json, the row pages as the site's sidebar lists them
//     (site/.vitepress/config.mts).
//
// Each status links to its lines in its expected file on GitHub at -ref, and
// each column's client to the whole file. Nothing here is judged: every
// label, status, value and mode on the pages is the files' own.

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"html"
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
	repo := flags.String("repo", "https://github.com/vriesdemichael/mcp-client-tests", "the repository on GitHub, which the cells link into")
	ref := flags.String("ref", "main", "the commit or branch the links name: the one the site is built from")
	_ = flags.Parse(args)
	if flags.NArg() > 0 {
		return errors.New("usage: clienttests compat [-folder F] [-out D] [-repo URL] [-ref REF]")
	}
	site, err := loadCompat(*folder, filepath.ToSlash(filepath.Clean(*folder)), *repo, *ref)
	if err != nil {
		return err
	}
	if err := site.write(*out); err != nil {
		return err
	}
	fmt.Printf("compat: %d rows against %d client surfaces, %d earlier results, in %s\n", len(site.rows), len(site.columns), len(site.history), *out)
	return nil
}

// A compatVersion is one expected file: what a client surface measured at a
// version.
type compatVersion struct {
	record.Expected
	// Name is the client as people know it.
	Name string
	// Path is the file's path in the repository.
	Path string
	// Image is a picture of the probe's view in this client surface at this
	// version, which each of its cells links to when it is set. The pictures
	// are issue #15's: no run keeps one in the repository yet.
	Image  string
	checks map[string]record.ExpectedCheck
	// lines are the first and last line of each check in the file.
	lines map[string][2]int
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
	site.groups = []compatGroup{
		{ID: "connection", Title: record.ConnectionGroup, Doc: "connection-checks"},
		{ID: "scenario", Title: first.Title, Doc: "scenario-checks"},
		{ID: "host", Title: record.HostGroup, Doc: "host-rows"},
	}

	files, err := filepath.Glob(filepath.Join(folder, "expected", "*.json"))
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
		site.columns = append(site.columns, version)
	}
	if len(site.columns) == 0 {
		return site, fmt.Errorf("%s/expected holds no expected file", repoFolder)
	}
	slices.SortStableFunc(site.columns, compareSurfaces)

	kept, err := record.LoadHistory(filepath.Join(folder, "history"))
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
	version := compatVersion{Path: repoPath, checks: map[string]record.ExpectedCheck{}, lines: checkLines(content)}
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

// external is a link that leaves the site, opened as the site opens the
// links of its Markdown.
func external(url, class, text string) string {
	attrs := ""
	if class != "" {
		attrs = ` class="` + class + `"`
	}
	return `<a` + attrs + ` href="` + html.EscapeString(url) + `" target="_blank" rel="noreferrer">` + text + `</a>`
}

// cell is the status of a row in one expected file, as a mark and a word
// that link to the check's lines, with its value when show is set. A value is
// never cut: two values can differ in their last characters alone. A check
// the file does not hold is a dash.
func (s compatSite) cell(v compatVersion, row compatRow, show bool) string {
	check, ok := v.checks[row.ID]
	if !ok {
		return `<span class="compat-none" title="no such check">–</span>`
	}
	mark, known := compatMarks[check.Status]
	if !known {
		mark = "?"
	}
	text := external(s.checkURL(v, row.ID), "compat-status", html.EscapeString(mark+" "+string(check.Status)))
	text = strings.Replace(text, "<a ", `<a data-status="`+html.EscapeString(string(check.Status))+`" `, 1)
	value := check.Value
	if check.Match == "status" {
		value = ""
	}
	if show && value != "" {
		text += ` <code class="compat-value">` + html.EscapeString(value) + `</code>`
	}
	if v.Image != "" {
		text += " " + external(v.Image, "compat-image", "picture")
	}
	return text
}

// differs reports whether the client surfaces that have a value in a row
// differ in it, which is when the table shows the values. A value that every
// such surface shares, such as the probe's title where its view drew, says
// nothing about which client does what.
func (s compatSite) differs(row compatRow) bool {
	var values []string
	for _, column := range s.columns {
		if check, ok := column.checks[row.ID]; ok && check.Match != "status" && check.Value != "" {
			values = append(values, check.Value)
		}
	}
	return slices.ContainsFunc(values, func(v string) bool { return v != values[0] })
}

// column names a client surface at a version: the client, which links to
// the expected file, the surface, the version, and the mode its driver ran
// it in.
func (s compatSite) column(v compatVersion) string {
	return external(s.fileURL(v.Path), "compat-client", html.EscapeString(v.Name)) +
		` <code>` + html.EscapeString(v.Surface) + `</code>` +
		`<span class="compat-version">` + html.EscapeString(v.Version) + `</span>` +
		`<span class="compat-mode">` + html.EscapeString(v.Mode) + `</span>`
}

// table is the Markdown that takes the marker's place: how to read the
// table, then a table for each group.
func (s compatSite) table() string {
	var b strings.Builder
	b.WriteString("Each column is a client surface at the version that the harness pins, in the mode that its driver runs it in. The client's name links to the expected file that holds the column's results. ")
	b.WriteString("Each status is a mark and a word, as the probe's view shows it: ✓ works, ~ partly, ✗ not here, ✗ fails or ? untested ([Statuses](../agents/records#statuses)). It links to its lines in the expected file. ")
	b.WriteString("A dash (–) is a check that the client surface did not make. ")
	b.WriteString("A row shows its values where the client surfaces that have one differ in it. Each row's page shows every value, and the row at the earlier versions.\n")
	for _, group := range s.groups {
		fmt.Fprintf(&b, "\n## %s {#%s}\n\n", group.Title, group.ID)
		b.WriteString(`<table class="compat-table" v-pre>` + "\n<thead><tr><th scope=\"col\">Row</th>")
		for _, column := range s.columns {
			b.WriteString(`<th scope="col">` + s.column(column) + `</th>`)
		}
		b.WriteString("</tr></thead>\n<tbody>\n")
		for _, row := range s.rows {
			if row.Group != group {
				continue
			}
			show := s.differs(row)
			b.WriteString(`<tr><th scope="row"><a href="./` + row.Slug + `">` + html.EscapeString(row.Label) + `</a></th>`)
			for _, column := range s.columns {
				b.WriteString("<td>" + s.cell(column, row, show) + "</td>")
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("</tbody>\n</table>\n")
	}
	return b.String()
}

// versionsTable is a table of a row in some expected files, one line each.
func (s compatSite) versionsTable(row compatRow, versions []compatVersion) string {
	var b strings.Builder
	b.WriteString(`<table class="compat-versions" v-pre>` + "\n")
	b.WriteString(`<thead><tr><th scope="col">Client surface</th><th scope="col">Status and value</th></tr></thead>` + "\n<tbody>\n")
	for _, v := range versions {
		b.WriteString(`<tr><th scope="row">` + s.column(v) + `</th><td>` + s.cell(v, row, true) + "</td></tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String()
}

// rowPage is the page of one row.
func (s compatSite) rowPage(row compatRow) string {
	var b strings.Builder
	title, _ := json.Marshal(row.Label)
	// The page is made here, so it has no source on GitHub to edit.
	fmt.Fprintf(&b, "---\ntitle: %s\neditLink: false\n---\n\n# %s\n\n", title, markdownText(row.Label))
	fmt.Fprintf(&b, "`%s` is a row of \"%s\" in [the table](./#%s). [Records and checks](../agents/records#%s) says what decides its status and its value.", row.ID, markdownText(row.Group.Title), row.Group.ID, row.Group.Doc)
	if row.Group.ID == "host" {
		fmt.Fprintf(&b, " [The probe's README](%s#the-view) says how the probe's view measures it.", s.fileURL(path.Join(s.folder, "README.md")))
	}
	b.WriteString("\n\n## At the pinned versions\n\n")
	b.WriteString("Each status links to its lines in the expected file, and each client to the whole file.\n\n")
	b.WriteString(s.versionsTable(row, s.columns))
	b.WriteString("\n## At earlier versions\n\n")
	var earlier []compatVersion
	for _, v := range s.history {
		pinned := slices.ContainsFunc(s.columns, func(c compatVersion) bool {
			return c.Client == v.Client && c.Surface == v.Surface && c.Version == v.Version
		})
		if !pinned {
			earlier = append(earlier, v)
		}
	}
	if len(earlier) == 0 {
		b.WriteString("The history holds no earlier version of these clients ([How the results are kept](./#how-the-results-are-kept)).\n")
		return b.String()
	}
	b.WriteString("Each client surface at the versions that the harness pinned before, newest first, as the history keeps them ([How the results are kept](./#how-the-results-are-kept)). A dash (–) is a check that the probe did not make at that version.\n\n")
	b.WriteString(s.versionsTable(row, earlier))
	return b.String()
}

// markdownText escapes what Markdown or Vue would read in a line of text.
func markdownText(text string) string {
	return strings.NewReplacer(`\`, `\\`, "*", `\*`, "_", `\_`, "`", "\\`", "[", `\[`, "]", `\]`, "<", "&lt;", "{{", "&#123;&#123;").Replace(text)
}

// A sidebarItem is a page in the site's sidebar.
type sidebarItem struct {
	Text string `json:"text"`
	Link string `json:"link"`
}

// write fills the table into out/index.md, and writes the row pages and
// rows.json beside it.
func (s compatSite) write(out string) error {
	index := filepath.Join(out, "index.md")
	content, err := os.ReadFile(index) //nolint:gosec // the staged page
	if err != nil {
		return fmt.Errorf("%w: stage docs/compatibility/README.md there first (site/stage.mjs)", err)
	}
	if n := bytes.Count(content, []byte(compatMarker+"\n")); n != 1 {
		return fmt.Errorf("%s holds the line %s %d times, want once: the table takes its place", index, compatMarker, n)
	}
	content = bytes.Replace(content, []byte(compatMarker+"\n"), []byte(s.table()), 1)
	// Without the outline beside it, the table has the room it needs, as the
	// home page's table has (stage.mjs).
	if bytes.HasPrefix(content, []byte("---\n")) {
		return fmt.Errorf("%s has front matter of its own, which would show on GitHub", index)
	}
	content = append([]byte("---\naside: false\n---\n\n"), content...)
	if err := os.WriteFile(index, content, 0o644); err != nil { //nolint:gosec // a page of the site
		return err
	}
	section := "/" + filepath.Base(filepath.Clean(out)) + "/"
	sidebar := make([]sidebarItem, 0, len(s.rows))
	for _, row := range s.rows {
		if err := os.WriteFile(filepath.Join(out, row.Slug+".md"), []byte(s.rowPage(row)), 0o644); err != nil { //nolint:gosec // a page of the site
			return err
		}
		sidebar = append(sidebar, sidebarItem{Text: row.Label, Link: section + row.Slug})
	}
	return writeJSON(filepath.Join(out, "rows.json"), sidebar)
}
