package record

import (
	"cmp"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// OpenedFile is the file in a run's folder that holds each address a client
// handed the system to open, as JSON lines.
const OpenedFile = "opened.jsonl"

// Opened is an address that a client handed the system to open.
type Opened struct {
	Time    time.Time `json:"time"`
	Address string    `json:"address"`
}

// What a press's link gives: what the driver chooses when the client asks.
const (
	LinkOpen   = "open"
	LinkCancel = "cancel"
)

// LinkPress is what a driver saw when it pressed a button that opens a link,
// as it keeps it in <scenario>-<surface>.link-<step>.json.
type LinkPress struct {
	// Step is the press's place among the scenario's steps, from 1.
	Step int `json:"step"`
	// Time is when the driver made the press.
	Time time.Time `json:"time"`
	// Asked is whether the client asked the person before it opened the link.
	Asked bool `json:"asked"`
	// Chose is what the driver chose when the client asked: open or cancel.
	Chose string `json:"chose,omitempty"`
	// Shown is the address of the page that the client opened in a window or
	// a panel of its own, instead of handing the address to the system.
	Shown string `json:"shown,omitempty"`
	// Handed is whether the client's own log says that it handed the link on
	// to be opened, and neither the stand-in browser nor a page of the client's
	// got it.
	Handed bool `json:"handed,omitempty"`
	// Why is why the driver could not choose.
	Why string `json:"why,omitempty"`
}

// readLinks reads the presses of links that a run's folder holds, by
// <scenario>-<surface>.
func readLinks(dir string) (map[string][]LinkPress, error) {
	presses := map[string][]LinkPress{}
	paths, err := filepath.Glob(filepath.Join(dir, "*.link-*.json"))
	if err != nil {
		return nil, err
	}
	for _, path := range paths {
		content, err := os.ReadFile(path) //nolint:gosec // the run's own folder
		if err != nil {
			return nil, err
		}
		var press LinkPress
		if err := json.Unmarshal(content, &press); err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		name, _, _ := strings.Cut(filepath.Base(path), ".link-")
		presses[name] = append(presses[name], press)
	}
	return presses, nil
}

// linkRow says what came of the press of a link that is the step of the
// scenario and surface that name gives: whether the client asked the person
// first, and which address it opened. An address that the client handed the
// system belongs to the last press of a link before it, whichever scenario
// made that press.
func linkRow(name string, step int, wanted string, presses map[string][]LinkPress, opened []Opened) (Status, string, string) {
	at := slices.IndexFunc(presses[name], func(p LinkPress) bool { return p.Step == step })
	if at < 0 {
		return Untested, "", "the driver kept nothing of this press"
	}
	press := presses[name][at]
	if press.Why != "" {
		return Untested, "", press.Why
	}
	var next time.Time
	for _, made := range presses {
		for _, other := range made {
			if other.Time.After(press.Time) && (next.IsZero() || other.Time.Before(next)) {
				next = other.Time
			}
		}
	}
	var addresses []string
	for _, one := range opened {
		if !one.Time.Before(press.Time) && (next.IsZero() || one.Time.Before(next)) && !slices.Contains(addresses, one.Address) {
			addresses = append(addresses, one.Address)
		}
	}
	address := strings.Join(addresses, ", ")
	if press.Shown != "" {
		address = joinNotes(address, press.Shown+" in the client itself")
	}
	unseen := press.Handed && address == ""
	if unseen {
		address = "it where the run cannot see"
	}
	asks := "does not ask"
	if press.Asked {
		asks = "asks first"
	}
	switch {
	case press.Asked && press.Chose == LinkCancel && address == "":
		return Works, "asks first, opens nothing once cancelled", ""
	case press.Asked && press.Chose == LinkCancel:
		return Fails, "asks first, opens " + address, "the driver cancelled"
	case !press.Asked && wanted == LinkCancel:
		return NotHere, asks + ", opens " + cmp.Or(address, "nothing"), "there was no question to cancel"
	case unseen:
		return Untested, asks + ", opens " + address, "the client's log says that it handed the link on, and no address reached the container's browser"
	case address == "":
		return Fails, asks + ", opens nothing", "no address reached the container's browser, and the driver saw no page of the client's own"
	}
	return Works, asks + ", opens " + address, ""
}
