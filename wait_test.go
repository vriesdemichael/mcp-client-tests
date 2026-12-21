package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

func tapLine(t *testing.T, at time.Time, process int, from, message string) string {
	t.Helper()
	line, err := json.Marshal(tap.Entry{Time: at, Process: process, From: from, Message: json.RawMessage(message)})
	if err != nil {
		t.Fatal(err)
	}
	return string(line) + "\n"
}

// A client may start several server processes, each counting request ids
// from 1, so only the same process's answer to the same id counts.
func TestAnsweredTakesTheSameProcessesAnswer(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 12, 6, 15, 0, 0, 0, time.UTC)
	path := filepath.Join(t.TempDir(), "tap.jsonl")
	write := func(lines ...string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(strings.Join(lines, "")), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	asked := tapLine(t, start.Add(time.Second), 1, "client", `{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)
	write(asked, tapLine(t, start.Add(2*time.Second), 2, "server", `{"jsonrpc":"2.0","id":1,"result":{}}`))
	if answered(path, "tools/list", start) {
		t.Error("another process's answer to id 1 counted")
	}
	write(asked, tapLine(t, start.Add(2*time.Second), 1, "server", `{"jsonrpc":"2.0","id":1,"result":{"tools":[]}}`))
	if !answered(path, "tools/list", start) {
		t.Error("the process's own answer did not count")
	}
	if answered(path, "tools/list", start.Add(90*time.Second)) {
		t.Error("an answer before since counted")
	}
	if answered(path, "resources/list", start) {
		t.Error("an answer to another method counted")
	}
}

// The wait returns once the log stops growing, not before, and fails when it
// never stops.
func TestWaitQuietWaitsForTheLogToStopGrowing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "tap.jsonl")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	writing := time.Now().Add(600 * time.Millisecond)
	go func() {
		for time.Now().Before(writing) {
			_, _ = file.WriteString("{}\n")
			time.Sleep(50 * time.Millisecond)
		}
	}()
	if err := waitQuiet(path, 300*time.Millisecond, time.Now().Add(10*time.Second), 10*time.Second); err != nil {
		t.Fatalf("waitQuiet: %v", err)
	}
	if time.Now().Before(writing) {
		t.Error("returned while the log was still growing")
	}

	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				_, _ = file.WriteString("{}\n")
			}
		}
	}()
	err = waitQuiet(path, 300*time.Millisecond, time.Now().Add(time.Second), time.Second)
	close(stop)
	<-stopped
	if err == nil {
		t.Error("a log that kept growing past the deadline was taken as quiet")
	}
}

// A view's report is followed by the measurements it makes next; the wait
// for the report ends only once those are done, so a press made after it is
// not lost among them.
func TestWaitForAViewCallSettles(t *testing.T) {
	t.Parallel()
	start := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "tap.jsonl")
	report := tapLine(t, start, 1, "client", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"diagnose_check","arguments":{"report":{}}}}`)
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	// The view's measurements, for 600 ms after its report.
	go func() {
		for i := range 6 {
			time.Sleep(100 * time.Millisecond)
			file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				return
			}
			_, _ = file.WriteString(tapLine(t, time.Now().UTC(), 1, "client", fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/call","params":{"name":"diagnose_check","arguments":{"meta_kib":1}}}`, 8+i)))
			_ = file.Close()
		}
	}()
	began := time.Now()
	err := runWait([]string{"-tap", path, "-view-call", "diagnose_check", "-argument", "report",
		"-since", start.Add(-time.Second).Format(time.RFC3339Nano), "-settle", "300ms", "-timeout", "10s"})
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took < 800*time.Millisecond {
		t.Errorf("the wait ended after %s, before the view's measurements did", took)
	}
}

// A view whose traffic never pauses fails the wait: the step names it
// (ADR-006), and the next press is not made during the view's calls.
func TestWaitForAViewCallFailsWhenItNeverSettles(t *testing.T) {
	t.Parallel()
	start := time.Now().UTC()
	path := filepath.Join(t.TempDir(), "tap.jsonl")
	report := tapLine(t, start, 1, "client", `{"jsonrpc":"2.0","id":7,"method":"tools/call","params":{"name":"diagnose_check","arguments":{"report":{}}}}`)
	if err := os.WriteFile(path, []byte(report), 0o600); err != nil {
		t.Fatal(err)
	}
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-stop:
				return
			case <-time.After(50 * time.Millisecond):
				file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					return
				}
				_, _ = file.WriteString(tapLine(t, time.Now().UTC(), 1, "client", `{"jsonrpc":"2.0","method":"notifications/progress"}`))
				_ = file.Close()
			}
		}
	}()
	err := runWait([]string{"-tap", path, "-view-call", "diagnose_check", "-argument", "report",
		"-since", start.Add(-time.Second).Format(time.RFC3339Nano), "-settle", "300ms", "-timeout", "1s"})
	close(stop)
	<-stopped
	if err == nil || !strings.Contains(err.Error(), "diagnose_check") {
		t.Errorf("a view that never paused gave %v", err)
	}
}

// A driver asks the binary whether the model's newest request held any of
// the server's tools, offered or named as held back, before a scenario.
func TestServerToolsInTheNewestRequest(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "model.jsonl")
	lines := []string{
		`{"tools":["bash","notes-show"]}`,
		`{"tools":["bash","tool_search_tool"]}`,
	}
	write := func() {
		t.Helper()
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if n := serverToolsInNewestRequest(path, "notes"); n != 0 {
		t.Errorf("the newest request holds no tool of the server, counted %d", n)
	}
	lines = append(lines, `{"tools":["bash","tool_search_tool"],"deferred":["notes-show","notes-list","problems"]}`)
	write()
	if n := serverToolsInNewestRequest(path, "notes"); n != 2 {
		t.Errorf("two tools of the server are held back, counted %d", n)
	}
	lines = append(lines, `{"tools":["mcp__notes__show","Bash"]}`)
	write()
	if n := serverToolsInNewestRequest(path, "notes"); n != 1 {
		t.Errorf("one tool of the server is offered, counted %d", n)
	}
	if n := serverToolsInNewestRequest(filepath.Join(t.TempDir(), "none.jsonl"), "notes"); n != 0 {
		t.Errorf("a log that does not exist holds no request, counted %d", n)
	}
}

// A driver asks the binary how many requests the model has had, and waits
// for one more, rather than reading the model's log itself (ADR-009).
func TestWaitForRequestsToTheModel(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "model.jsonl")
	if err := os.WriteFile(path, []byte(`{"text":"Hello"}`+"\n"+`{"text":"Done."}`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := countRequests(path); n != 2 {
		t.Errorf("counted %d requests, want 2", n)
	}
	if err := runWait([]string{"-log", path, "-requests", "0", "-timeout", "0s"}); err != nil {
		t.Errorf("asking for the count: %v", err)
	}
	if err := runWait([]string{"-log", path, "-requests", "3", "-timeout", "300ms"}); err == nil || !strings.Contains(err.Error(), "have 2") {
		t.Errorf("a third request that never came: %v", err)
	}
	go func() {
		time.Sleep(200 * time.Millisecond)
		file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			return
		}
		_, _ = file.WriteString(`{"text":"again"}` + "\n")
		_ = file.Close()
	}()
	if err := runWait([]string{"-log", path, "-requests", "3", "-timeout", "10s"}); err != nil {
		t.Errorf("a third request that came: %v", err)
	}
}

// A script whose tool the client does not offer, such as Claude's
// read_widget_context in VS Code, ends the model's turn as the answer to a result does, so the
// driver goes on rather than waiting until its deadline.
func TestCountDoneCountsTurnsTheModelEnded(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "model.jsonl")
	lines := `{"text":"A scripted conversation"}` + "\n" + `{"text":"Here is the note.","ends_turn":true}` + "\n" +
		`{"text":"no tool offered is mcp__cowork__read_widget_context.","ends_turn":true}` + "\n"
	if err := os.WriteFile(path, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := countDone(path); n != 2 {
		t.Errorf("counted %d ended turns, want 2", n)
	}
}

// The nightly rounds compare their runs with the expected files at hand: a
// value that those already compare by status is known to vary, and a status
// that varied is not.
func TestStabilityLeavesOutWhatIsComparedByStatus(t *testing.T) {
	t.Parallel()
	column := "vscode (chat)"
	unstable := map[string]map[string][]string{column: {
		"add.offered":  {"works: example-add", "works: example-add (after tool_search_tool)"},
		"add.called":   {"fails", "works: 1 call(s)"},
		"greet.called": {"works: 1 call(s)", "works: 2 call(s)"},
	}}
	surfaces := map[string][2]string{column: {"vscode", "chat"}}
	known, err := leaveOutStatusOnly(filepath.Join("example", "expected"), unstable, surfaces, 2)
	if err != nil {
		t.Fatal(err)
	}
	if known != 1 {
		t.Errorf("left out %d checks, want 1", known)
	}
	if _, ok := unstable[column]["add.offered"]; ok {
		t.Error("add.offered is compared by status and its status was the same, yet it is still named")
	}
	for _, id := range []string{"add.called", "greet.called"} {
		if _, ok := unstable[column][id]; !ok {
			t.Errorf("%s is no longer named: its status varied, or the expected file compares its value", id)
		}
	}
}
