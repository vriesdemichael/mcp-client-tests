package main

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/vriesdemichael/mcp-client-tests/record"
)

// TestActionDescriptionFitsTheMarketplace reads the description from
// action.yml and fails when the GitHub Marketplace would refuse it: a
// release cannot be listed when the description has 125 characters or more.
func TestActionDescriptionFitsTheMarketplace(t *testing.T) {
	data, err := os.ReadFile("action.yml")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	var words []string
	found := false
	for i, line := range lines {
		rest, ok := strings.CutPrefix(line, "description:")
		if !ok {
			continue
		}
		found = true
		rest = strings.TrimSpace(rest)
		if rest != "" && !strings.HasPrefix(rest, ">") && !strings.HasPrefix(rest, "|") {
			words = append(words, rest)
			break
		}
		for _, next := range lines[i+1:] {
			if !strings.HasPrefix(next, " ") {
				break
			}
			words = append(words, strings.TrimSpace(next))
		}
		break
	}
	if !found {
		t.Fatal("action.yml has no description at its top level")
	}
	description := strings.Join(words, " ")
	if description == "" {
		t.Fatal("action.yml's description is empty")
	}
	if strings.ContainsAny(description, "'’") {
		t.Errorf("action.yml's description has an apostrophe, and the GitHub Marketplace shows a space in its place: %q", description)
	}
	if n := utf8.RuneCountInString(description); n >= 125 {
		t.Errorf("action.yml's description has %d characters, and the GitHub Marketplace lists an action only when it has fewer than 125: %q", n, description)
	}
}

// The action finds the stale notes in a client's log by the mark that their
// lines start with, so the two must agree.
func TestTheActionFindsTheStaleNotes(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile("action.yml")
	if err != nil {
		t.Fatal(err)
	}
	if want := "sed -n 's/^" + staleNoteMark + "//p'"; !strings.Contains(string(data), want) {
		t.Errorf("action.yml does not hold %s", want)
	}
	lacks := record.Difference{Client: "goose", Surface: "chat", Check: "host.resources_read", Label: "Reads", Got: "pdf: no\nanswer"}
	if got, want := staleNoteLine(lacks), staleNoteMark+`goose (chat) host.resources_read [Reads]: the file has none, the run says "pdf: no\nanswer"`; got != want {
		t.Errorf("got %s\nwant %s", got, want)
	}
	lacks.Expected = "2 failed"
	if got := staleNoteLine(lacks); !strings.Contains(got, `the file says "2 failed", the run says`) {
		t.Errorf("got %s", got)
	}
}
