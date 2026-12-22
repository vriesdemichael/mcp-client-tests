package record

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The harness's own folders, the probe and the example, run in every client
// on every pull request (.github/workflows/clients.yml). Every check the
// record can make has a value in at least one of their expected files, so a
// change to how the record makes a check is measured in a real client. A
// check that no client run can make is listed here instead, with the reason.
var notInAnyExpectedFile = map[string]string{
	"<scenario>.ran":                "made only when a scenario has a need that the run does not have, and no scenario of the two folders has one",
	"<scenario>.client_tool.called": "made only when the model is offered the client's tool and does not call it, and the scripted model always calls it",
	"host.press.window_open":        "only a person sees whether a page opened: window.open gives back a window where nothing opened, and a window that opens takes the focus from the client the driver drives",
	"host.press.plain_link":         "only a person sees whether a plain link opened a page",
	"host.sees.buttons":             "what a person sees, which only a person says",
	"host.sees.pictures":            "what a person sees, which only a person says",
	"host.sees.links":               "what a person sees, which only a person says",
	"host.sees.fullscreen":          "what a person sees, which only a person says",
}

// expectedIDs are the ids of the checks in the expected files of the
// probe's and the example's folders.
func expectedIDs(t *testing.T) []string {
	t.Helper()
	var ids []string
	for _, folder := range []string{"../probe/expected", "../example/expected"} {
		files, err := filepath.Glob(filepath.Join(folder, "*.json"))
		if err != nil || len(files) < 6 {
			t.Fatalf("%s holds %d expected files, want one for each of the six client surfaces (%v)", folder, len(files), err)
		}
		for _, path := range files {
			content, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var expected struct {
				Checks []struct {
					ID string `json:"id"`
				} `json:"checks"`
			}
			if err := json.Unmarshal(content, &expected); err != nil {
				t.Fatalf("%s: %v", path, err)
			}
			for _, check := range expected.Checks {
				ids = append(ids, check.ID)
			}
		}
	}
	return ids
}

// holds is whether an expected check's id is the documented id: for a
// scenario's check, <scenario>.<name>, any scenario's name, which holds no
// dot, in front of the name, any path for <path>, and any number for <n>.
func holds(documented, id string) bool {
	rest, inScenario := strings.CutPrefix(documented, "<scenario>.")
	if !inScenario {
		return id == documented
	}
	scenario, name, ok := strings.Cut(id, ".")
	if !ok || scenario == "host" || scenario == "connection" {
		return false
	}
	if prefix, ok := strings.CutSuffix(rest, "<path>"); ok {
		return strings.HasPrefix(name, prefix) && len(name) > len(prefix)
	}
	if prefix, ok := strings.CutSuffix(rest, "<n>"); ok {
		number, ok := strings.CutPrefix(name, prefix)
		_, err := strconv.Atoi(number)
		return ok && err == nil
	}
	return name == rest
}

func TestEveryCheckHasAValueInAHarnessFolder(t *testing.T) {
	ids := expectedIDs(t)
	made := madeChecks(t)
	for _, documented := range made {
		held := slices.ContainsFunc(ids, func(id string) bool { return holds(documented, id) })
		_, excepted := notInAnyExpectedFile[documented]
		switch {
		case !held && !excepted:
			t.Errorf("no expected file in probe/expected or example/expected holds %s: add a scenario that measures it, or list it in notInAnyExpectedFile with the reason", documented)
		case held && excepted:
			t.Errorf("an expected file holds %s, which notInAnyExpectedFile still lists", documented)
		}
	}
	for documented := range notInAnyExpectedFile {
		if !slices.Contains(made, documented) {
			t.Errorf("notInAnyExpectedFile lists %s, which no record makes", documented)
		}
	}
}

func TestHoldsMatchesAScenariosCheckByItsName(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		documented, id string
		want           bool
	}{
		{"<scenario>.offered", "add.offered", true},
		{"<scenario>.offered", "widget_context.client_tool.offered", false},
		{"<scenario>.client_tool.offered", "widget_context.client_tool.offered", true},
		{"<scenario>.client_tool.offered", "add.offered", false},
		{"<scenario>.expect.<path>", "add.expect.sum", true},
		{"<scenario>.expect.<path>", "add.offered", false},
		{"<scenario>.link.<n>", "probe_links.link.2", true},
		{"<scenario>.link.<n>", "probe_links.link.two", false},
		{"<scenario>.report", "host.report", false},
		{"host.report", "host.report", true},
		{"host.press.message", "host.press.message_draft", false},
	} {
		if got := holds(c.documented, c.id); got != c.want {
			t.Errorf("holds(%s, %s) is %v, want %v", c.documented, c.id, got, c.want)
		}
	}
}
