package main

// The compatibility pages as compat.go reads them (compatSite): the table,
// a page for each row, and a proof page for each row in each client
// surface. The table is at /compatibility/, a row's page at
// /compatibility/<row>/, and its proof in a client surface at
// /compatibility/<row>/<client>-<surface>, so every link between them is
// relative and the site's base is never named here.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// external is a link that leaves the site, opened as the site opens the
// links of its Markdown.
func external(url, class, text string) string {
	attrs := ""
	if class != "" {
		attrs = ` class="` + class + `"`
	}
	return `<a` + attrs + ` href="` + html.EscapeString(url) + `" target="_blank" rel="noreferrer">` + text + `</a>`
}

// verdict is a check's status as a mark and a word, in the colour of its
// status, and its value when show is set and it has one. A value is never
// cut: two values can differ in their last characters alone. When plain is
// set, a value that is JSON is written out (plainValue), and the value as
// the file holds it is the title of what is shown.
func verdict(check record.ExpectedCheck, show, plain bool) string {
	mark, known := compatMarks[check.Status]
	if !known {
		mark = "?"
	}
	text := `<span class="compat-mark" data-status="` + html.EscapeString(string(check.Status)) + `">` + html.EscapeString(mark+" "+string(check.Status)) + `</span>`
	if show && check.Match != "status" && check.Value != "" {
		shown, title := check.Value, ""
		if plain {
			shown = plainValue(check.Value)
		}
		if shown != check.Value {
			title = ` title="` + html.EscapeString(check.Value) + `"`
		}
		text += ` <code class="compat-value"` + title + `>` + html.EscapeString(shown) + `</code>`
	}
	return text
}

// cell is a table cell of a row in one expected file: its verdict, the
// whole cell a link to its proof at href. A check the file does not hold is
// a dash, and links nowhere.
func cell(v compatVersion, row compatRow, show, plain bool, href string) string {
	check, ok := v.checks[row.ID]
	if !ok {
		return `<td><span class="compat-none" title="no such check">–</span></td>`
	}
	return `<td class="compat-cell"><a href="` + html.EscapeString(href) + `">` + verdict(check, show, plain) + `</a></td>`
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

// tableValueLimit is how many characters of a value a cell of the table has
// room for. A cut value could read the same as another, so a longer one is
// not cut: its cell says that the proof has it.
const tableValueLimit = 35

// tableCell is a cell of the table: the status, with a short value whole
// below it, and for a longer value the words that its proof shows it.
func tableCell(v compatVersion, row compatRow, show, plain bool, href string) string {
	check, ok := v.checks[row.ID]
	if !ok {
		return cell(v, row, show, plain, href)
	}
	value := check.Value
	if plain {
		value = plainValue(value)
	}
	if !show || check.Match == "status" || utf8.RuneCountInString(value) <= tableValueLimit {
		return cell(v, row, show, plain, href)
	}
	return `<td class="compat-cell"><a href="` + html.EscapeString(href) + `">` + verdict(check, false, plain) +
		` <span class="compat-more" title="` + html.EscapeString(value) + `">see the value</span></a></td>`
}

// alike reports whether every client surface that made a row's check has
// the same status in it, and the table shows no values of it.
func (s compatSite) alike(row compatRow) bool {
	var statuses []record.Status
	for _, column := range s.columns {
		if check, ok := column.checks[row.ID]; ok {
			statuses = append(statuses, check.Status)
		}
	}
	return !s.differs(row) && !slices.ContainsFunc(statuses, func(status record.Status) bool { return status != statuses[0] })
}

// head is the head of each table: a client with its version over its
// surfaces, each of which links to its line in the table of the surfaces.
// Each client is a column group, which the site draws a line before.
func (s compatSite) head() string {
	var groups, clients, surfaces strings.Builder
	groups.WriteString("<colgroup></colgroup>")
	for i := 0; i < len(s.columns); {
		first, span := s.columns[i], 0
		for ; i < len(s.columns) && s.columns[i].Client == first.Client && s.columns[i].Version == first.Version; i++ {
			surfaces.WriteString(`<th scope="col"><a href="#surface-` + s.columns[i].key() + `">` + html.EscapeString(s.columns[i].Surface) + `</a></th>`)
			span++
		}
		fmt.Fprintf(&groups, `<colgroup span="%d"></colgroup>`, span)
		fmt.Fprintf(&clients, `<th scope="colgroup" colspan="%d">%s<span class="compat-version">%s</span></th>`, span, html.EscapeString(first.Name), html.EscapeString(first.Version))
	}
	return groups.String() + "\n" + `<thead><tr><th scope="col" rowspan="2">Row</th>` + clients.String() + "</tr>\n<tr>" + surfaces.String() + "</tr></thead>\n"
}

// surfacesTable is a line for each column of the tables: the client, which
// links to the expected file, the surface, the version, and the mode its
// driver ran it in.
func (s compatSite) surfacesTable() string {
	var b strings.Builder
	b.WriteString(`<table class="compat-surfaces" v-pre>` + "\n" + `<thead><tr><th scope="col">Client surface</th><th scope="col">Version</th><th scope="col">Mode</th></tr></thead>` + "\n<tbody>\n")
	for _, v := range s.columns {
		b.WriteString(`<tr id="surface-` + v.key() + `"><th scope="row">` + external(s.fileURL(v.Path), "compat-client", html.EscapeString(v.Name)) +
			` <code>` + html.EscapeString(v.Surface) + `</code></th><td>` + html.EscapeString(v.Version) + `</td><td>` + html.EscapeString(v.Mode) + "</td></tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String()
}

// table is the Markdown that takes the marker's place: how to read the
// tables, a table for each group, and the client surfaces they compare.
func (s compatSite) table() string {
	var b strings.Builder
	mark := func(status record.Status) string { return verdict(record.ExpectedCheck{Status: status}, false, false) }
	b.WriteString(`<ul class="compat-legend" v-pre>` + "\n")
	for _, line := range []string{
		mark("works") + " it did what the check measures",
		mark("partly") + " it did a part of it",
		mark("not here") + " it does not offer it",
		mark("fails") + " it did not do what the check measures",
		mark("untested") + " the run could not tell",
		`<span class="compat-none">–</span> the check was not made there`,
	} {
		b.WriteString("<li>" + line + "</li>\n")
	}
	b.WriteString("</ul>\n\n")
	b.WriteString("Select a status to see its proof, and a row's name to see all its values and earlier versions. [Statuses](../agents/records#statuses) says exactly what each status means. A value stands under a status where the client surfaces differ in it, and a value too long for the table is on the proof.\n\n")
	b.WriteString("Go to:")
	for i, group := range s.groups {
		if i > 0 {
			b.WriteString(" ·")
		}
		fmt.Fprintf(&b, " [%s](#%s)", markdownText(group.Title), group.ID)
	}
	b.WriteString(" · [The client surfaces](#surfaces)\n\n")
	b.WriteString(`<label class="compat-filter" v-pre><input type="checkbox" id="compat-differing"> Show only the rows in which the client surfaces differ</label>` + "\n")
	head := s.head()
	for _, group := range s.groups {
		fmt.Fprintf(&b, "\n## %s {#%s}\n\n", group.Title, group.ID)
		b.WriteString(`<table class="compat-table" v-pre>` + "\n" + head + "<tbody>\n")
		for _, row := range s.rows {
			if row.Group != group {
				continue
			}
			show, plain, alike := s.differs(row), s.plainly(row), ""
			if s.alike(row) {
				alike = ` class="compat-alike"`
			}
			b.WriteString(`<tr` + alike + `><th scope="row"><a href="./` + row.Slug + `/">` + html.EscapeString(row.Label) + `</a></th>`)
			for _, column := range s.columns {
				b.WriteString(tableCell(column, row, show, plain, "./"+row.Slug+"/"+column.key()))
			}
			b.WriteString("</tr>\n")
		}
		b.WriteString("</tbody>\n</table>\n")
	}
	b.WriteString("\n## The client surfaces {#surfaces}\n\n")
	b.WriteString("Each column of the tables is a client surface at the version that the harness pins, in the mode that its driver runs it in. The client's name links to the expected file that holds the column's results.\n\n")
	b.WriteString(s.surfacesTable())
	return b.String()
}

// versionAnchor is the anchor of a version on a proof page.
func versionAnchor(version string) string {
	return "version-" + strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, version)
}

// versionsTable is a table of a row in some expected files, one line each,
// each status a link to its proof; anchor links to the version on the proof
// page, for the earlier versions.
func (s compatSite) versionsTable(row compatRow, versions []compatVersion, anchor bool) string {
	var b strings.Builder
	b.WriteString(`<table class="compat-versions" v-pre>` + "\n")
	b.WriteString(`<thead><tr><th scope="col">Client surface</th><th scope="col">Status and value</th></tr></thead>` + "\n<tbody>\n")
	plain := s.plainly(row)
	for _, v := range versions {
		href := "./" + v.key()
		if anchor {
			href += "#" + versionAnchor(v.Version)
		}
		b.WriteString(`<tr><th scope="row">` + s.column(v) + `</th>` + cell(v, row, true, plain, href) + "</tr>\n")
	}
	b.WriteString("</tbody>\n</table>\n")
	return b.String()
}

// earlier are the history's versions that are not pinned, newest first for
// each client surface.
func (s compatSite) earlier() []compatVersion {
	var earlier []compatVersion
	for _, v := range s.history {
		pinned := slices.ContainsFunc(s.columns, func(c compatVersion) bool {
			return c.Client == v.Client && c.Surface == v.Surface && c.Version == v.Version
		})
		if !pinned {
			earlier = append(earlier, v)
		}
	}
	return earlier
}

// about says what a row is, where the table has it, and which docs say what
// decides it, from a page one level below the table.
func (s compatSite) about(row compatRow) string {
	text := fmt.Sprintf("`%s` is a row of \"%s\" in [the table](../#%s). [Records and checks](../../agents/records#%s) says what decides its status and its value.", row.ID, markdownText(row.Group.Title), row.Group.ID, row.Group.Doc)
	if row.Group.ID == "host" {
		text += fmt.Sprintf(" [The probe's README](%s#the-view) says how the probe's view measures it.", s.fileURL(path.Join(s.folder, "README.md")))
	}
	return text
}

// frontMatter is a generated page's front matter: it has no source on
// GitHub to edit, and a proof page is left out of the search and of the
// sidebar's order.
func frontMatter(title string, proof bool) string {
	quoted, _ := json.Marshal(title)
	matter := "---\ntitle: " + string(quoted) + "\neditLink: false\n"
	if proof {
		matter += "search: false\nprev: false\nnext: false\n"
	}
	return matter + "---\n\n"
}

// rowPage is the page of one row.
func (s compatSite) rowPage(row compatRow) string {
	var b strings.Builder
	b.WriteString(frontMatter(row.Label, false))
	fmt.Fprintf(&b, "# %s\n\n%s\n\n", markdownText(row.Label), s.about(row))
	b.WriteString("## At the pinned versions\n\n")
	b.WriteString("Each status links to its proof, and each client to its expected file.\n\n")
	b.WriteString(s.versionsTable(row, s.columns, false))
	b.WriteString("\n## At earlier versions\n\n")
	earlier := s.earlier()
	if len(earlier) == 0 {
		b.WriteString("The history holds no earlier version of these clients ([How the results are kept](../#how-the-results-are-kept)).\n")
		return b.String()
	}
	b.WriteString("Each client surface at the versions that the harness pinned before, newest first, as the history keeps them ([How the results are kept](../#how-the-results-are-kept)). A dash (–) is a check that the probe did not make at that version.\n\n")
	b.WriteString(s.versionsTable(row, earlier, true))
	return b.String()
}

// surfaceName names a client surface in Markdown.
func surfaceName(v compatVersion) string {
	return markdownText(v.Name) + " `" + v.Surface + "`"
}

// figure is a picture of a client surface with its caption, in class.
func figure(class string, picture compatImage, alt, caption string) string {
	return fmt.Sprintf(`<figure class="%s"><img src="../images/%s" width="%d" height="%d" alt="%s" loading="lazy"><figcaption>%s</figcaption></figure>`+"\n\n",
		class, html.EscapeString(picture.Site), picture.Width, picture.Height, html.EscapeString(alt), html.EscapeString(caption))
}

// proof is the proof of a row at one version of a client surface: the
// verdict, where the client and mode are, the picture that proves the row
// (proofPictures) with what it is, the check as the expected file holds it,
// and the probe's card, smaller, under a heading of level, whose anchor ends
// in anchor. A row that no picture proves more plainly has the card, where
// the card shows it, above the check, as its proof.
func (s compatSite) proof(row compatRow, v compatVersion, level, anchor string) string {
	var b strings.Builder
	check, ok := v.checks[row.ID]
	if !ok {
		fmt.Fprintf(&b, "%s %s holds no such check ([its expected file](%s)).\n", surfaceName(v), markdownText(v.Version), s.fileURL(v.Path))
		return b.String()
	}
	b.WriteString(`<p class="compat-verdict" v-pre>` + verdict(check, true, s.plainly(row)) + "</p>\n\n")
	fmt.Fprintf(&b, "%s %s, in the mode \"%s\".\n\n", surfaceName(v), markdownText(v.Version), markdownText(v.Mode))
	place, onCard := s.places[row.ID]
	card, hasCard := v.pictures[record.KeptCard]
	cardAlt := fmt.Sprintf("The probe's card as %s %s %s drew it", v.Name, v.Surface, v.Version)
	source, _ := v.source(row.ID)
	lines := v.lines[row.ID]
	sourceText := fmt.Sprintf("The check as [`%s` holds it, lines %d to %d](%s):\n\n```json\n%s\n```\n", v.Path, lines[0], lines[1], s.checkURL(v, row.ID), source)
	main := proofPictures[row.ID]
	if main == "" || main == record.KeptCard {
		switch {
		case !onCard:
			b.WriteString("The probe's card does not show this row, so its proof is the check alone.\n\n")
		case !hasCard:
			b.WriteString("The repository keeps no picture of the probe's card in this client surface at this version.\n\n")
		default:
			b.WriteString(figure("compat-card", card, cardAlt, place.caption()))
		}
		b.WriteString(sourceText)
		return b.String()
	}
	if picture, ok := v.pictures[main]; ok {
		caption := s.pictureCaption(main, picture, v)
		class := "compat-card compat-proof"
		if s.ofWindow(main, picture) {
			class += " compat-window"
		}
		b.WriteString(figure(class, picture, strings.TrimSuffix(caption, "."), caption))
	} else {
		fmt.Fprintf(&b, "The repository keeps no picture %s of this client surface at this version.\n\n", main)
	}
	b.WriteString(sourceText)
	if onCard {
		fmt.Fprintf(&b, "\n%s The probe's report of itself {#card%s}\n\n", level, anchor)
		if hasCard {
			b.WriteString(figure("compat-card compat-card-small", card, cardAlt, place.caption()))
		} else {
			b.WriteString("The repository keeps no picture of the probe's card in this client surface at this version.\n")
		}
	}
	return b.String()
}

// proofPage is the page of a row in one client surface: its proof at the
// pinned version and at each earlier version that the history holds. others
// are the client surfaces that have a proof page of the row too.
func (s compatSite) proofPage(row compatRow, current *compatVersion, earlier []compatVersion, others []compatVersion) string {
	named := current
	if named == nil {
		named = &earlier[0]
	}
	var b strings.Builder
	b.WriteString(frontMatter(row.Label+" in "+named.Name+" "+named.Surface, true))
	fmt.Fprintf(&b, "# %s in %s\n\n", markdownText(row.Label), surfaceName(*named))
	fmt.Fprintf(&b, "[%s in every client surface](./) · [The table](../#%s)", markdownText(row.Label), row.Group.ID)
	if len(others) > 0 {
		b.WriteString(" · In the other client surfaces:")
		for i, other := range others {
			if i > 0 {
				b.WriteString(",")
			}
			fmt.Fprintf(&b, " [%s](./%s)", surfaceName(other), other.key())
		}
	}
	fmt.Fprintf(&b, "\n\n%s\n\n## At the pinned version {#pinned}\n\n", s.about(row))
	if current != nil {
		b.WriteString(s.proof(row, *current, "###", ""))
	} else {
		fmt.Fprintf(&b, "The harness pins no version of %s.\n", surfaceName(*named))
	}
	b.WriteString("\n## At earlier versions {#earlier}\n\n")
	if len(earlier) == 0 {
		fmt.Fprintf(&b, "The history holds no earlier version of %s ([How the results are kept](../#how-the-results-are-kept)).\n", surfaceName(*named))
		return b.String()
	}
	for _, v := range earlier {
		fmt.Fprintf(&b, "### %s {#%s}\n\n%s\n", markdownText(v.Version), versionAnchor(v.Version), s.proof(row, v, "####", "-"+versionAnchor(v.Version)))
	}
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

// writePage writes a page of the site, and its folder.
func writePage(file, content string) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	return os.WriteFile(file, []byte(content), 0o644) //nolint:gosec // a page of the site
}

// write fills the table into out/index.md, writes the row pages, the proof
// pages and rows.json beside it, and copies the images to out/images, where
// the site serves them with the pages. It returns how many pages it wrote.
func (s compatSite) write(out string) (int, error) {
	index := filepath.Join(out, "index.md")
	content, err := os.ReadFile(index) //nolint:gosec // the staged page
	if err != nil {
		return 0, fmt.Errorf("%w: stage docs/compatibility/README.md there first (site/stage.mjs)", err)
	}
	if n := bytes.Count(content, []byte(compatMarker+"\n")); n != 1 {
		return 0, fmt.Errorf("%s holds the line %s %d times, want once: the table takes its place", index, compatMarker, n)
	}
	content = bytes.Replace(content, []byte(compatMarker+"\n"), []byte(s.table()), 1)
	// Without the outline beside it, the table has the room it needs, as the
	// home page's table has (stage.mjs).
	if bytes.HasPrefix(content, []byte("---\n")) {
		return 0, fmt.Errorf("%s has front matter of its own, which would show on GitHub", index)
	}
	content = append([]byte("---\naside: false\n---\n\n"), content...)
	if err := os.WriteFile(index, content, 0o644); err != nil { //nolint:gosec // a page of the site
		return 0, err
	}
	pages := 1

	for _, v := range slices.Concat(s.columns, s.history) {
		for _, picture := range v.pictures {
			content, err := os.ReadFile(picture.File)
			if err != nil {
				return pages, err
			}
			if err := writePage(filepath.Join(out, "images", filepath.FromSlash(picture.Site)), string(content)); err != nil {
				return pages, err
			}
		}
	}

	// Every client surface that a version is kept of, in the columns' order.
	var surfaces []compatVersion
	for _, v := range slices.Concat(s.columns, s.history) {
		if !slices.ContainsFunc(surfaces, func(other compatVersion) bool { return other.key() == v.key() }) {
			surfaces = append(surfaces, v)
		}
	}
	slices.SortStableFunc(surfaces, compareSurfaces)
	earlier := s.earlier()

	section := "/" + filepath.Base(filepath.Clean(out)) + "/"
	sidebar := make([]sidebarItem, 0, len(s.rows))
	for _, row := range s.rows {
		if err := writePage(filepath.Join(out, row.Slug, "index.md"), s.rowPage(row)); err != nil {
			return pages, err
		}
		pages++
		sidebar = append(sidebar, sidebarItem{Text: row.Label, Link: section + row.Slug + "/"})
		// A proof page for each surface that holds the row at a version.
		type proofOf struct {
			surface compatVersion
			current *compatVersion
			earlier []compatVersion
		}
		var proofs []proofOf
		for _, surface := range surfaces {
			proof := proofOf{surface: surface}
			holds := false
			for i, column := range s.columns {
				if column.key() == surface.key() {
					proof.current = &s.columns[i]
					_, holds = column.checks[row.ID]
				}
			}
			for _, v := range earlier {
				if v.key() == surface.key() {
					proof.earlier = append(proof.earlier, v)
					if _, ok := v.checks[row.ID]; ok {
						holds = true
					}
				}
			}
			if holds {
				proofs = append(proofs, proof)
			}
		}
		for _, proof := range proofs {
			var others []compatVersion
			for _, other := range proofs {
				if other.surface.key() != proof.surface.key() {
					others = append(others, other.surface)
				}
			}
			page := s.proofPage(row, proof.current, proof.earlier, others)
			if err := writePage(filepath.Join(out, row.Slug, proof.surface.key()+".md"), page); err != nil {
				return pages, err
			}
			pages++
		}
	}
	return pages, writeJSON(filepath.Join(out, "rows.json"), sidebar)
}
