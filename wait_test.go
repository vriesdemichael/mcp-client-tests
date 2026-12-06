package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vriesdemichael/bitbucket-data-center-cli/tools/clienttests/tap"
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
