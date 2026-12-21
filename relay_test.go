package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// echoEnv makes the test binary a stand-in MCP server: it answers each line
// with itself until its input ends, as a server ends when its client goes.
// floodEnv makes it write a large answer first, more than a pipe holds.
// exitEnv makes it a server that says why on its error output and exits,
// and silentEnv one that writes a banner and never answers.
const (
	echoEnv   = "CLIENTTESTS_TEST_ECHO"
	floodEnv  = "CLIENTTESTS_TEST_FLOOD"
	exitEnv   = "CLIENTTESTS_TEST_EXIT"
	silentEnv = "CLIENTTESTS_TEST_SILENT"
)

func TestMain(m *testing.M) {
	if os.Getenv(floodEnv) == "1" {
		line := strings.Repeat("x", 1023) + "\n"
		for range 2048 {
			_, _ = os.Stdout.WriteString(line)
		}
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if os.Getenv(exitEnv) == "1" {
		fmt.Fprintln(os.Stderr, "cannot read /etc/notes.toml")
		os.Exit(3)
	}
	if os.Getenv(silentEnv) == "1" {
		fmt.Println("notes server 1.0, reading from stdin")
		_, _ = io.Copy(io.Discard, os.Stdin)
		os.Exit(0)
	}
	if os.Getenv(echoEnv) == "1" {
		scanner := bufio.NewScanner(os.Stdin)
		for scanner.Scan() {
			fmt.Println(scanner.Text())
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// lockedBuffer is a log several sessions write to.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) entries(t *testing.T) []tap.Entry {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var entries []tap.Entry
	for _, line := range strings.Split(strings.TrimSpace(b.buf.String()), "\n") {
		var entry tap.Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

func echoServer() *exec.Cmd {
	cmd := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), echoEnv+"=1")
	return cmd
}

// relay listens on listener with the stand-in server behind it.
func relay(t *testing.T, listener net.Listener) *lockedBuffer {
	t.Helper()
	t.Cleanup(func() { _ = listener.Close() })
	log := &lockedBuffer{}
	go func() { _ = tap.Listen(listener, echoServer, tap.NewLog(log), nil) }()
	return log
}

// A client starts a server per conversation, so each connection gets a
// process of its own, and each end's log tells them apart: the client's end,
// which the record reads, by the serve process that made the connection.
func TestTheRelayGivesEachConnectionAServerOfItsOwn(t *testing.T) {
	t.Parallel()
	// The relay keeps the listener that found the free port: one closed and
	// opened again can be taken by another test in between.
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	hostLog := relay(t, listener)
	clientLog := &lockedBuffer{}
	for i := 1; i <= 2; i++ {
		line := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"method":"tools/list"}`, i)
		var out bytes.Buffer
		if code := relayClient(address, strings.NewReader(line+"\n"), &out, 10*time.Second, tap.NewLog(clientLog), 100+i); code != 0 {
			t.Fatalf("connection %d ended with %d", i, code)
		}
		if strings.TrimSpace(out.String()) != line {
			t.Errorf("connection %d got %q back", i, out.String())
		}
	}
	for end, log := range map[string]*lockedBuffer{"host": hostLog, "client": clientLog} {
		processes := map[int][]string{}
		for _, entry := range log.entries(t) {
			processes[entry.Process] = append(processes[entry.Process], entry.From)
		}
		if len(processes) != 2 {
			t.Fatalf("the %s's end logged %d processes, want one per connection: %v", end, len(processes), processes)
		}
		for process, froms := range processes {
			if strings.Join(froms, ",") != "client,server" {
				t.Errorf("the %s's end logged %v for process %d, want the request and then the answer", end, froms, process)
			}
		}
	}
	if first := clientLog.entries(t)[0].Process; first != 101 {
		t.Errorf("the client's end logged process %d first, want the serve process it was given, 101", first)
	}
}

// failingWriter is a client that has gone.
type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("connection reset") }

// A client that goes while the server writes a large answer ends the
// session: the server's output is read to its end, so the server gets to
// the end of its input and exits.
func TestASessionEndsWhenTheClientGoesMidAnswer(t *testing.T) {
	t.Parallel()
	server := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
	server.Env = append(os.Environ(), floodEnv+"=1")
	ended := make(chan int, 1)
	go func() { ended <- tap.Session(server, strings.NewReader(""), failingWriter{}, tap.NewLog(io.Discard)) }()
	select {
	case code := <-ended:
		if code != 0 {
			t.Errorf("the server ended with %d", code)
		}
	case <-time.After(20 * time.Second):
		_ = server.Process.Kill()
		t.Fatal("the session never ended: the server was left blocked on its output")
	}
}

// The client may start its server before the server's container listens.
func TestServeWaitsForTheRelayToListen(t *testing.T) {
	t.Parallel()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := probe.Addr().String()
	_ = probe.Close()
	got := make(chan string, 1)
	go func() {
		var out bytes.Buffer
		relayClient(address, strings.NewReader(`{"id":1}`+"\n"), &out, 10*time.Second, nil, 1)
		got <- strings.TrimSpace(out.String())
	}()
	time.Sleep(600 * time.Millisecond)
	listener, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	relay(t, listener)
	if answer := <-got; answer != `{"id":1}` {
		t.Errorf("got %q once the relay listened", answer)
	}

	var out bytes.Buffer
	if code := relayClient(address+"1", strings.NewReader(""), &out, 300*time.Millisecond, nil, 1); code == 0 {
		t.Error("serve succeeded with nothing listening")
	}
}

func TestLoadMCPServerReadsEitherShape(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	write := func(name, content string) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	name, server, err := loadMCPServer(write("claude.json", `{"mcpServers":{"acme":{"command":"node","args":["dist/index.js"],"env":{"ACME_URL":"http://backend"}}}}`))
	if err != nil || name != "acme" || server.Command != "node" || server.Args[0] != "dist/index.js" || server.Env["ACME_URL"] != "http://backend" {
		t.Errorf("mcpServers: %q %+v %v", name, server, err)
	}
	name, server, err = loadMCPServer(write("vscode.json", `{"servers":{"acme":{"type":"http","url":"http://acme:3000/mcp"}}}`))
	if err != nil || name != "acme" || server.URL != "http://acme:3000/mcp" {
		t.Errorf("servers: %q %+v %v", name, server, err)
	}
	if _, _, err := loadMCPServer(write("two.json", `{"mcpServers":{"a":{"command":"a"},"b":{"command":"b"}}}`)); err == nil || !strings.Contains(err.Error(), "[a b]") {
		t.Errorf("two servers: %v", err)
	}
	if _, _, err := loadMCPServer(write("none.json", `{}`)); err == nil {
		t.Error("an mcp.json with no server was taken")
	}
}

func TestServerCommandFillsTheEnvironment(t *testing.T) {
	t.Parallel()
	lookup := func(name string) (string, bool) {
		value, ok := map[string]string{"ACME_TOKEN": "secret", "PORT": "8080"}[name]
		return value, ok
	}
	start, err := serverCommand(mcpServer{Command: "acme", Args: []string{"--port", "${PORT}"},
		Env: map[string]string{"TOKEN": "${env:ACME_TOKEN}", "MODE": "test"}}, []string{"PATH=/bin"}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	cmd := start()
	if strings.Join(cmd.Args, " ") != "acme --port 8080" {
		t.Errorf("args %v", cmd.Args)
	}
	if env := strings.Join(cmd.Env, " "); env != "PATH=/bin MODE=test TOKEN=secret" {
		t.Errorf("env %s", env)
	}
	if _, err := serverCommand(mcpServer{Command: "acme", Env: map[string]string{"TOKEN": "${MISSING}"}}, nil, lookup); err == nil || !strings.Contains(err.Error(), "MISSING is not set") {
		t.Errorf("a missing variable: %v", err)
	}
	if _, err := serverCommand(mcpServer{}, nil, lookup); err == nil {
		t.Error("an entry without a command was taken")
	}
}
