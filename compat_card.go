package main

// Where the probe's card shows each host row, read from the card's own page
// (probe/page.html), so a proof page can tell a reader where on the card's
// picture to look. The card shows a row as a labelled line in one of its
// sections (VIEW_ROWS, POLICY_ROWS, PRESS_LABELS), as a chip (DECLARED, and
// the display modes), or in the line under its title (the host and the room
// it gives the view).

import (
	"fmt"
	"regexp"
	"strings"
)

// A cardPlace is where the card shows a row.
type cardPlace struct {
	// Label is the line's label or the chip's name; empty for the line under
	// the title.
	Label string
	// Chip is set when the row is a chip rather than a line.
	Chip bool
	// Section is the heading of the card's section, or "the line under the
	// title".
	Section string
}

// caption says where the card shows the row, in a sentence.
func (p cardPlace) caption() string {
	switch {
	case p.Label == "":
		return "On the card: " + p.Section + "."
	case p.Chip:
		return fmt.Sprintf("On the card: the chip %q under %q.", p.Label, p.Section)
	}
	return fmt.Sprintf("On the card: %q under %q.", p.Label, p.Section)
}

// underTheTitle is the place of the rows the card shows in the line under
// its title.
const underTheTitle = "the line under the title"

// notOnCard are the host rows that the card does not show, with the reason;
// a test fails for a host row that is neither here nor on the card.
var notOnCard = map[string]string{
	"host.report": "the record makes it from the report itself, after the card has drawn",
}

var (
	cardTable    = regexp.MustCompile(`(?s)const (VIEW_ROWS|POLICY_ROWS) = \[(.*?)\n\];`)
	cardPair     = regexp.MustCompile(`\["(\w+)", "([^"]*)"\]`)
	cardPresses  = regexp.MustCompile(`(?s)const PRESS_LABELS = \{(.*?)\n\};`)
	cardPress    = regexp.MustCompile(`(\w+): "([^"]*)"`)
	cardDeclared = regexp.MustCompile(`const DECLARED = \[(.*?)\];`)
	cardName     = regexp.MustCompile(`"(\w+)"`)
	cardGroup    = regexp.MustCompile(`groups\.push\(group\("([^"]+)",`)
	cardModeChip = regexp.MustCompile(`chip\("(\w+)", modes\.includes`)
	cardHostLine = regexp.MustCompile(`getElementById\("host"\)\.textContent = ([^\n]*)`)
)

// cardPlaces reads where the probe's page shows each host row, by the row's
// id, such as host.size. It fails when the page does not have the shape it
// reads, so a change to the page is seen in the build and not as missing
// captions.
func cardPlaces(page []byte) (map[string]cardPlace, error) {
	text := string(page)
	// Each section's heading, by what it draws: the text from one
	// groups.push(group("...", to the next.
	sections := map[string]string{}
	starts := cardGroup.FindAllStringSubmatchIndex(text, -1)
	for i, at := range starts {
		end := len(text)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		body := text[at[1]:end]
		title := text[at[2]:at[3]]
		for _, source := range []string{"VIEW_ROWS", "POLICY_ROWS", "PRESS_LABELS", "DECLARED"} {
			if strings.Contains(body, source) {
				sections[source] = title
			}
		}
		for _, chip := range cardModeChip.FindAllStringSubmatch(body, -1) {
			sections["mode "+chip[1]] = title
		}
	}
	places := map[string]cardPlace{}
	section := func(source string) (string, error) {
		title, ok := sections[source]
		if !ok {
			return "", fmt.Errorf("probe/page.html draws %s in no section of the card", source)
		}
		return title, nil
	}
	tables := cardTable.FindAllStringSubmatch(text, -1)
	if len(tables) != 2 {
		return nil, fmt.Errorf("probe/page.html has %d of the tables VIEW_ROWS and POLICY_ROWS, want both", len(tables))
	}
	for _, table := range tables {
		title, err := section(table[1])
		if err != nil {
			return nil, err
		}
		for _, pair := range cardPair.FindAllStringSubmatch(table[2], -1) {
			places["host."+pair[1]] = cardPlace{Label: pair[2], Section: title}
		}
	}
	presses := cardPresses.FindStringSubmatch(text)
	if presses == nil {
		return nil, fmt.Errorf("probe/page.html has no PRESS_LABELS")
	}
	title, err := section("PRESS_LABELS")
	if err != nil {
		return nil, err
	}
	for _, press := range cardPress.FindAllStringSubmatch(presses[1], -1) {
		places["host.press."+press[1]] = cardPlace{Label: press[2], Section: title}
	}
	declared := cardDeclared.FindStringSubmatch(text)
	if declared == nil {
		return nil, fmt.Errorf("probe/page.html has no DECLARED")
	}
	if title, err = section("DECLARED"); err != nil {
		return nil, err
	}
	for _, name := range cardName.FindAllStringSubmatch(declared[1], -1) {
		places["host.declares."+name[1]] = cardPlace{Label: name[1], Chip: true, Section: title}
	}
	for source, title := range sections {
		if mode, ok := strings.CutPrefix(source, "mode "); ok {
			places["host."+mode] = cardPlace{Label: mode, Chip: true, Section: title}
		}
	}
	// The line under the title names the host and the room it gives.
	line := cardHostLine.FindStringSubmatch(text)
	if line == nil {
		return nil, fmt.Errorf("probe/page.html sets no line under the card's title")
	}
	if strings.Contains(line[1], "info.name") {
		places["host.info"] = cardPlace{Section: underTheTitle}
	}
	if strings.Contains(line[1], "containerDimensions") {
		places["host.container"] = cardPlace{Section: underTheTitle}
	}
	return places, nil
}
