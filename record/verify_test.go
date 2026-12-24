package record

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func verifyRecord() Record {
	return Record{Client: "vscode", Version: "1.149.0", Surface: "chat", Checks: []Check{
		{ID: "connection.initialize", Label: "Client starts the server", Status: Works, Value: "vscode-agent-host 1.149.0"},
		{ID: "diagnose.view_drew", Label: "View draws", Status: Works, Value: "What this client can do"},
		{ID: "host.fullscreen", Label: "Offers full screen", Status: Works, Value: `["inline","fullscreen"]`},
	}}
}

func TestVerifyPassesWhatWasAccepted(t *testing.T) {
	t.Parallel()
	got := verifyRecord()
	if differences := Verify(Accept(got, nil), got, "run"); len(differences) != 0 {
		t.Errorf("a record differs from its own expectations: %v", differences)
	}
}

func TestVerifyNamesEachDifference(t *testing.T) {
	t.Parallel()
	expected := Accept(verifyRecord(), nil)
	got := verifyRecord()
	got.Version = "1.150.0"
	got.Checks[1].Value = "something else"
	got.Checks[2].Status, got.Checks[2].Note = NotHere, "only inline"
	got.Checks = append(got.Checks[:0:0], got.Checks[1:]...)
	got.Checks = append(got.Checks, Check{ID: "host.new", Label: "A new row", Status: Works})
	differences := Verify(expected, got, "the run")
	var lines []string
	for _, d := range differences {
		lines = append(lines, d.String())
		if d.Evidence != "the run" {
			t.Errorf("%s names no evidence", d)
		}
	}
	want := []string{
		"vscode (chat) [client version]: expected 1.149.0, got 1.150.0",
		"vscode (chat) connection.initialize [Client starts the server]: expected works: vscode-agent-host 1.149.0, got no such check",
		"vscode (chat) diagnose.view_drew [View draws]: expected works: What this client can do, got works: something else",
		`vscode (chat) host.fullscreen [Offers full screen]: expected works: ["inline","fullscreen"], got not here: ["inline","fullscreen"] (only inline)`,
		"vscode (chat) host.new [A new row]: expected no such check, got works",
	}
	if strings.Join(lines, "\n") != strings.Join(want, "\n") {
		t.Errorf("differences:\n%s\nwant:\n%s", strings.Join(lines, "\n"), strings.Join(want, "\n"))
	}
}

func TestVerifyComparesStatusAloneWhereAccepted(t *testing.T) {
	t.Parallel()
	earlier := Accept(verifyRecord(), nil)
	earlier.Checks[1].Match, earlier.Checks[1].Value = "status", ""
	expected := Accept(verifyRecord(), &earlier)
	if expected.Checks[1].Match != "status" || expected.Checks[1].Value != "" {
		t.Fatalf("accepting again lost the status-only match: %+v", expected.Checks[1])
	}
	got := verifyRecord()
	got.Checks[1].Value = "text that OCR read a little differently"
	if differences := Verify(expected, got, ""); len(differences) != 0 {
		t.Errorf("a status-only check differed on its value: %v", differences)
	}
	got.Checks[1].Status = Fails
	if differences := Verify(expected, got, ""); len(differences) != 1 {
		t.Errorf("a status-only check that failed passed: %v", differences)
	}
}

func TestLoadExpectedReadsWhatAcceptWrote(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if _, ok, err := LoadExpected(dir, "vscode", "chat"); ok || err != nil {
		t.Fatalf("an empty folder gave ok %v, error %v", ok, err)
	}
	if err := os.WriteFile(filepath.Join(dir, ExpectedName("vscode", "chat")), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadExpected(dir, "vscode", "chat"); err == nil {
		t.Error("a broken expected file was read without an error")
	}
}

func TestUnstableNamesWhatChangedBetweenRuns(t *testing.T) {
	t.Parallel()
	first, second := verifyRecord(), verifyRecord()
	second.Checks[1].Value = "What this client can do!"
	second.Checks = second.Checks[:2]
	unstable := Unstable([][]Record{{first}, {second}})
	column := first.Column()
	if len(unstable[column]) != 2 {
		t.Fatalf("unstable: %v", unstable)
	}
	if got := unstable[column]["diagnose.view_drew"]; len(got) != 2 {
		t.Errorf("view_drew measured %v", got)
	}
	if got := unstable[column]["host.fullscreen"]; len(got) != 1 {
		t.Errorf("a check missing from one run was not named: %v", got)
	}
	if same := Unstable([][]Record{{first}, {verifyRecord()}}); len(same) != 0 {
		t.Errorf("identical runs were unstable: %v", same)
	}
}

// A run in which a client recorded nothing does not make every check of
// that client unstable: the surface is named as absent, once.
func TestUnstableLeavesOutARunWithoutTheSurface(t *testing.T) {
	t.Parallel()
	runs := [][]Record{{verifyRecord()}, {}, {verifyRecord()}}
	if unstable := Unstable(runs); len(unstable) != 0 {
		t.Errorf("a run without the surface made its checks unstable: %v", unstable)
	}
	absent := Absent(runs)
	if column := verifyRecord().Column(); len(absent) != 1 || absent[column] != 1 {
		t.Errorf("absent: %v, want %s in 1 run", absent, column)
	}
	if absent := Absent([][]Record{{verifyRecord()}, {verifyRecord()}}); len(absent) != 0 {
		t.Errorf("runs that all hold the surface name it absent: %v", absent)
	}
}

func TestSummarySaysWhereTheDifferencesAre(t *testing.T) {
	t.Parallel()
	if got := Summary(nil, 5); got != "clienttests verify: 5 client surfaces as expected" {
		t.Errorf("summary %q", got)
	}
	got := Summary([]Difference{{Client: "codex", Surface: "chat"}, {Client: "codex", Surface: "chat"}, {Client: "vscode", Surface: "agents"}}, 5)
	if got != "clienttests verify: 3 difference(s) in codex (chat), vscode (agents)" {
		t.Errorf("summary %q", got)
	}
}

// The mode a client ran in is compared like its version, so an expected file
// never names a mode that its client surface no longer runs in. A file that
// names no mode, written before expected files held one, is not compared by
// it.
func TestVerifyComparesTheModeWhereTheFileNamesOne(t *testing.T) {
	t.Parallel()
	got := verifyRecord()
	got.Mode = "scripted model through a language-model provider extension"
	expected := Accept(got, nil)
	if expected.Mode != got.Mode {
		t.Fatalf("accept wrote the mode %q, want %q", expected.Mode, got.Mode)
	}
	if differences := Verify(expected, got, ""); len(differences) != 0 {
		t.Errorf("a record differs from its own expectations: %v", differences)
	}
	signedIn := got
	signedIn.Mode = "signed in"
	differences := Verify(expected, signedIn, "")
	if len(differences) != 1 || differences[0].String() != "vscode (chat) [client mode]: expected scripted model through a language-model provider extension, got signed in" {
		t.Errorf("another mode gave %v", differences)
	}
	expected.Mode = ""
	if differences := Verify(expected, signedIn, ""); len(differences) != 0 {
		t.Errorf("a file without a mode was compared by it: %v", differences)
	}
}

func TestAcceptKeepsTheNoteOfARowThatMeasuresTheSame(t *testing.T) {
	t.Parallel()
	run := func(status Status, value, note string) Record {
		return Record{Client: "c", Version: "1", Surface: "chat", Checks: []Check{{ID: "a.answered", Label: "l", Status: status, Value: value, Note: note}}}
	}
	first := Accept(run(Fails, "timeout", "no answer in 90.1 s"), nil)
	if got := first.Checks[0].Note; got != "no answer in 90.1 s" {
		t.Errorf("the note of a first run is %q", got)
	}
	later := run(Fails, "timeout", "no answer in 90.4 s")
	if differences := Verify(first, later, ""); len(differences) > 0 {
		t.Errorf("a note alone makes a difference: %v", differences)
	}
	bare := Accept(run(Fails, "timeout", ""), nil)
	for name, c := range map[string]struct {
		got     Record
		earlier Expected
		want    string
	}{
		"the same":               {later, first, "no answer in 90.1 s"},
		"the same, without note": {run(Fails, "timeout", ""), first, "no answer in 90.1 s"},
		"no note before":         {later, bare, "no answer in 90.4 s"},
		"other words":            {run(Fails, "timeout", "the client refused it"), first, "the client refused it"},
		"another value":          {run(Fails, "failed", "cannot press Edit"), first, "cannot press Edit"},
		"another status":         {run(Works, "", ""), first, ""},
	} {
		if got := Accept(c.got, &c.earlier).Checks[0].Note; got != c.want {
			t.Errorf("%s: the note is %q, want %q", name, got, c.want)
		}
	}
	varies := first
	varies.Checks = []ExpectedCheck{{ID: "a.answered", Label: "l", Status: Fails, Match: "status", Note: "no answer in 88.0 s"}}
	if got := Accept(later, &varies).Checks[0]; got.Note != "no answer in 88.0 s" || got.Match != "status" || got.Value != "" {
		t.Errorf("a row compared by its status became %+v", got)
	}
}

func TestStaleNotesNamesARowThatIsExplainedOtherwise(t *testing.T) {
	t.Parallel()
	row := func(status Status, note string) Record {
		return Record{Client: "c", Version: "1", Surface: "chat", Checks: []Check{{ID: "a.prompt.1", Label: "l", Status: status, Note: note}}}
	}
	expected := Accept(row(Fails, "no message holds its text, after 3 requests"), nil)
	for _, c := range []struct {
		name string
		got  Record
		want int
	}{
		{"other words", row(Fails, "the client refused it"), 1},
		{"other numbers", row(Fails, "no message holds its text, after 4 requests"), 0},
		{"no note", row(Fails, ""), 0},
		{"another status, which is a difference", row(Works, "the client refused it"), 0},
	} {
		stale := StaleNotes(expected, c.got)
		if len(stale) != c.want {
			t.Errorf("%s: got %v, want %d", c.name, stale, c.want)
		}
		if c.want == 1 && len(Verify(expected, c.got, "")) > 0 {
			t.Errorf("%s: a note makes a difference", c.name)
		}
	}
	// A file that holds no note lacks what the run says of the row.
	without := Accept(row(Fails, ""), nil)
	if stale := StaleNotes(without, row(Fails, "the client refused it")); len(stale) != 1 || stale[0].Got != "the client refused it" {
		t.Errorf("a note that the file lacks: got %v, want it named", stale)
	}
	if stale := StaleNotes(without, row(Fails, "")); len(stale) != 0 {
		t.Errorf("no note on either side: got %v", stale)
	}
}
