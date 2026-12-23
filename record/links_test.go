package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestALinkRowSaysWhetherTheClientAskedAndWhatItOpened(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	at := func(seconds int) time.Time { return start.Add(time.Duration(seconds) * time.Second) }
	const link = "https://example.com/"
	opened := []Opened{{Time: at(2), Address: link}}
	for _, test := range []struct {
		name   string
		wanted string
		press  LinkPress
		opened []Opened
		status Status
		value  string
		note   string
	}{
		{"opened without a question", LinkOpen, LinkPress{}, opened, Works, "does not ask, opens " + link, ""},
		{"opened after a question", LinkOpen, LinkPress{Asked: true, Chose: LinkOpen}, opened, Works, "asks first, opens " + link, ""},
		{"opened in the client itself", LinkOpen, LinkPress{Shown: link}, nil, Works, "does not ask, opens " + link + " in the client itself", ""},
		{"nothing opened", LinkOpen, LinkPress{}, nil, Fails, "does not ask, opens nothing", "no address reached"},
		{"nothing opened after a question", LinkOpen, LinkPress{Asked: true, Chose: LinkOpen}, nil, Fails, "asks first, opens nothing", "no address reached"},
		{"handed on unseen", LinkOpen, LinkPress{Handed: true}, nil, Untested, "does not ask, opens it where the run cannot see", "log says that it handed the link on"},
		{"handed on, and seen", LinkOpen, LinkPress{Handed: true}, opened, Works, "does not ask, opens " + link, ""},
		{"nothing to cancel, and handed on unseen", LinkCancel, LinkPress{Handed: true}, nil, NotHere, "does not ask, opens it where the run cannot see", "no question to cancel"},
		{"handed on though cancelled", LinkCancel, LinkPress{Asked: true, Chose: LinkCancel, Handed: true}, nil, Fails, "asks first, opens it where the run cannot see", "cancelled"},
		{"cancelled", LinkCancel, LinkPress{Asked: true, Chose: LinkCancel}, nil, Works, "asks first, opens nothing once cancelled", ""},
		{"opened though cancelled", LinkCancel, LinkPress{Asked: true, Chose: LinkCancel}, opened, Fails, "asks first, opens " + link, ""},
		{"nothing to cancel", LinkCancel, LinkPress{}, opened, NotHere, "does not ask, opens " + link, ""},
		{"nothing to cancel, and nothing opened", LinkCancel, LinkPress{}, nil, NotHere, "does not ask, opens nothing", ""},
		{"not chosen", LinkOpen, LinkPress{Asked: true, Why: "no button"}, nil, Untested, "", ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			test.press.Step, test.press.Time = 3, at(1)
			status, value, note := linkRow("links-chat", 3, test.wanted, map[string][]LinkPress{"links-chat": {test.press}}, test.opened)
			if status != test.status || value != test.value || !strings.Contains(note, test.note) {
				t.Errorf("got %s %q (%s), want %s %q (%s)", status, value, note, test.status, test.value, test.note)
			}
		})
	}
}

// An address belongs to the press before it, also when the next press was
// made in another scenario.
func TestAnOpenedAddressBelongsToThePressBeforeIt(t *testing.T) {
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	presses := map[string][]LinkPress{
		"first-chat":  {{Step: 2, Time: start, Asked: true, Chose: LinkCancel}},
		"second-chat": {{Step: 2, Time: start.Add(time.Minute)}},
	}
	opened := []Opened{{Time: start.Add(2 * time.Minute), Address: "https://example.com/"}}
	if status, value, _ := linkRow("first-chat", 2, LinkCancel, presses, opened); status != Works {
		t.Errorf("the cancelled press: got %s %q", status, value)
	}
	if status, value, _ := linkRow("second-chat", 2, LinkOpen, presses, opened); status != Works {
		t.Errorf("the press that opened it: got %s %q", status, value)
	}
	if status, _, _ := linkRow("second-chat", 4, LinkOpen, presses, opened); status != Untested {
		t.Errorf("a press that no driver kept: got %s, want untested", status)
	}
}

func TestReadLinksReadsWhatTheDriversKeep(t *testing.T) {
	dir := t.TempDir()
	content := `{"step": 9, "time": "2026-01-01T00:00:00Z", "asked": true, "chose": "open"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "probe_links-chat.link-9.json"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	links, err := readLinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := links["probe_links-chat"]; len(got) != 1 || got[0].Step != 9 || !got[0].Asked || got[0].Chose != LinkOpen {
		t.Errorf("got %+v", links)
	}
}
