package main

import (
	"strings"
	"testing"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// A value that is JSON names and items is written out in the file's own
// words and order; every other value is shown as it is.
func TestPlainValue(t *testing.T) {
	t.Parallel()
	for value, want := range map[string]string{
		// What a host declares without more is an empty object.
		`{}`:                     "no options",
		`{"text":{}}`:            "text",
		`{"image":{},"text":{}}`: "image, text",
		`{"listChanged":true}`:   "listChanged: true",
		// Members with values are parted by semicolons, because a list has
		// commas of its own.
		`{"maxHeight":5000,"width":736}`:                                    "maxHeight: 5000; width: 736",
		`{"mimeTypes":["text/html;profile=mcp-app","text/html+sky"]}`:       "mimeTypes: text/html;profile=mcp-app, text/html+sky",
		`{"baseUriDomains":[],"connectDomains":["http://127.0.0.1:18090"]}`: "baseUriDomains: none; connectDomains: http://127.0.0.1:18090",
		`{"image":{},"limit":2}`:                                            "image; limit: 2",
		`["inline","fullscreen"]`:                                           "inline, fullscreen",
		`[]`:                                                                "none",
		// The order is the file's, never sorted.
		`{"width":1,"maxHeight":2}`: "width: 1; maxHeight: 2",
		// A number keeps every digit.
		`{"size":12345678901234567890.5}`: "size: 12345678901234567890.5",
		`{"on":false,"left":null}`:        "on: false; left: null",
		// A value that is not JSON names and items is shown as it is.
		"":                       "",
		"sent":                   "sent",
		"probe_echo, probe_meta": "probe_echo, probe_meta",
		"4096 KiB":               "4096 KiB",
		"[draft":                 "[draft",
		`{"a":1} and more`:       `{"a":1} and more`,
		`{"a":1}{"b":2}`:         `{"a":1}{"b":2}`,
		`{"a":{"b":1}}`:          `{"a":{"b":1}}`,
		`[["inline"]]`:           `[["inline"]]`,
		`[{"a":1}]`:              `[{"a":1}]`,
		`{"a":[{}]}`:             `{"a":[{}]}`,
		// A word that holds what parts items would read as two.
		`["a, b","c"]`:    `["a, b","c"]`,
		`{"a":"x; y"}`:    `{"a":"x; y"}`,
		`{"a: b":1}`:      `{"a: b":1}`,
		`["", "a"]`:       `["", "a"]`,
		`{"a":" padded"}`: `{"a":" padded"}`,
	} {
		if got := plainValue(value); got != want {
			t.Errorf("plainValue(%s) = %q, want %q", value, got, want)
		}
	}
}

// A site of one row, host.declares.message, with each value in a client
// surface of its own.
func siteOfValues(values ...string) (compatSite, compatRow) {
	row := compatRow{ID: "host.declares.message", Label: "Declares: send a message", Slug: "host-declares-message"}
	site := compatSite{rows: []compatRow{row}}
	for i, value := range values {
		check := record.ExpectedCheck{ID: row.ID, Label: row.Label, Status: record.Works, Value: value}
		version := compatVersion{Name: "Client", checks: map[string]record.ExpectedCheck{row.ID: check}}
		version.Client, version.Surface = "client", string(rune('a'+i))
		// The last value is one that the history holds.
		if i > 0 && i == len(values)-1 {
			site.history = append(site.history, version)
		} else {
			site.columns = append(site.columns, version)
		}
	}
	return site, row
}

// A row whose values would read the same written out, though they differ,
// shows each as its file holds it, at the pinned versions and in the history.
func TestPlainlyNeverMakesTwoValuesReadTheSame(t *testing.T) {
	t.Parallel()
	site, row := siteOfValues(`{"text":{}}`, `{"image":{},"text":{}}`, `{}`)
	if !site.plainly(row) {
		t.Error("a row whose values read apart is not written out")
	}
	if cell := cell(site.columns[0], row, true, site.plainly(row), "./x"); !strings.Contains(cell, `<code class="compat-value" title="{&#34;text&#34;:{}}">text</code>`) {
		t.Errorf("the cell does not show the value written out, with the file's text as its title: %s", cell)
	}
	for _, values := range [][]string{
		// An object of names and a list of the same names.
		{`{"text":{}}`, `["text"]`},
		// A word that is what the pages write for an empty object, in the
		// history.
		{`{}`, `{"text":{}}`, "no options"},
		{`[]`, "none"},
	} {
		site, row := siteOfValues(values...)
		if site.plainly(row) {
			t.Errorf("the row of %q is written out, so two of its values read the same", values)
		}
		cell := cell(site.columns[0], row, true, site.plainly(row), "./x")
		if want := `<code class="compat-value">` + strings.ReplaceAll(values[0], `"`, "&#34;") + `</code>`; !strings.Contains(cell, want) {
			t.Errorf("the cell lacks the value as its file holds it, %s: %s", want, cell)
		}
	}
	// The same value in two client surfaces is one value.
	if site, row := siteOfValues(`{}`, `{}`, `{}`); !site.plainly(row) {
		t.Error("a row whose surfaces share a value is not written out")
	}
}

// A value that is not written out has no title: the cell shows the file's
// own text already.
func TestVerdictOfAValueThatIsNotJSON(t *testing.T) {
	t.Parallel()
	check := record.ExpectedCheck{ID: "host.press.message", Status: record.Works, Value: "sent"}
	if got, want := verdict(check, true, true), `<span class="compat-mark" data-status="works">✓ works</span> <code class="compat-value">sent</code>`; got != want {
		t.Errorf("verdict %s, want %s", got, want)
	}
}

// In the probe's own results every row is written out, no two values of a
// row read the same, and no page shows a value as JSON.
func TestPlainValuesOfTheProbe(t *testing.T) {
	t.Parallel()
	site, err := loadCompat("probe", "probe", "https://github.com/vriesdemichael/mcp-client-tests", "main")
	if err != nil {
		t.Fatal(err)
	}
	written := 0
	for _, row := range site.rows {
		if !site.plainly(row) {
			t.Errorf("%s has two values that would read the same written out, so the pages show its JSON", row.ID)
		}
		shown := map[string]string{}
		for _, versions := range [][]compatVersion{site.columns, site.history} {
			for _, v := range versions {
				check, ok := v.checks[row.ID]
				if !ok {
					continue
				}
				text := plainValue(check.Value)
				if other, seen := shown[text]; seen && other != check.Value {
					t.Errorf("%s: %s and %s both read %q", row.ID, other, check.Value, text)
				}
				shown[text] = check.Value
				if strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
					t.Errorf("%s of %s is shown as JSON, %s: teach plainValue its shape, or have the probe report it in words", row.ID, v.Path, text)
				}
				if text != check.Value {
					written++
				}
			}
		}
	}
	if written == 0 {
		t.Error("the probe's results hold no value that is JSON: this test checks nothing")
	}
}
