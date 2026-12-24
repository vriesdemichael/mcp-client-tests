package main

import (
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/internal/porttest"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// standIn is the test binary as a stand-in server of the kind that env
// names.
func standIn(env string) *exec.Cmd {
	cmd := exec.Command(os.Args[0]) //nolint:gosec // the test binary itself
	cmd.Env = append(os.Environ(), env+"=1")
	return cmd
}

// A server started when it answered initialize with anything. One whose
// command is not there, one that exits first and one that never answers did
// not, and each reason names what happened.
func TestStartsSaysWhyAServerCannotStart(t *testing.T) {
	t.Parallel()
	if err := tap.Starts(echoServer(), 20*time.Second); err != nil {
		t.Errorf("a server that answers did not start: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "no-such-server")
	err := tap.Starts(exec.Command(missing), 20*time.Second) //nolint:gosec // a path that is not there
	if err == nil || !strings.Contains(err.Error(), "its command cannot be started") || !strings.Contains(err.Error(), "no-such-server") {
		t.Errorf("a command that is not there: %v", err)
	}
	err = tap.Starts(standIn(exitEnv), 20*time.Second)
	if err == nil || !strings.Contains(err.Error(), "exited with 3 before it answered initialize; its error output ends with: cannot read /etc/notes.toml") {
		t.Errorf("a server that exits at once: %v", err)
	}
	// The banner on its output is not an answer.
	began := time.Now()
	err = tap.Starts(standIn(silentEnv), 500*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not answer initialize within 500ms") {
		t.Errorf("a server that never answers: %v", err)
	}
	if took := time.Since(began); took > 15*time.Second {
		t.Errorf("the limit of 500ms took %s", took)
	}
}

// The relay tries the server when a client's container asks before its
// run, and the container gets the reason in place of the transport, so the
// run stops before a client is fetched.
func TestTheRelaySaysThatAStdioServerCannotStart(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var tried atomic.Int32
	starts := startsOnce("notes", "/usr/local/bin/notes", func() error {
		tried.Add(1)
		return startsWithin(func() *exec.Cmd { return standIn(exitEnv) }, time.Second)
	})
	go func() { _ = tap.Listen(listener, func() *exec.Cmd { return standIn(exitEnv) }, nil, starts) }()
	for range 2 {
		_, err = askTransport(listener.Addr().String(), 5*time.Second)
		want := regexp.MustCompile(`^the server notes \(/usr/local/bin/notes\) of mcp\.json did not start: its command exited with 3 before it answered initialize; its error output ends with: cannot read /etc/notes\.toml; it was started \d+ times in 1s; no scenario ran$`)
		if err == nil || !want.MatchString(err.Error()) {
			t.Errorf("asked a relay whose server exits:\n got %v\nwant %s", err, want)
		}
	}
	// A later run, of a server that was repaired meanwhile, asks anew.
	if n := tried.Load(); n != 2 {
		t.Errorf("the relay tried the server %d times, want once for each question", n)
	}
	if _, err := connectServer(listener.Addr().String(), "127.0.0.1:0", t.TempDir(), filepath.Join(t.TempDir(), "tap.jsonl")); err == nil || !strings.Contains(err.Error(), "did not start") {
		t.Errorf("a client's container went on: %v", err)
	}
}

// A server that starts is asked once, behind the run's back: the question
// is answered "stdio", and a client still gets a process of its own.
func TestTheRelayTriesAServerThatStartsOnce(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	var started atomic.Int32
	start := func() *exec.Cmd { started.Add(1); return echoServer() }
	go func() {
		_ = tap.Listen(listener, start, nil, startsOnce("echo", "echo", func() error { return startsWithin(start, 20*time.Second) }))
	}()
	for range 2 {
		if got, err := askTransport(listener.Addr().String(), 5*time.Second); err != nil || got != "stdio" {
			t.Fatalf("the relay said %q: %v", got, err)
		}
	}
	if n := started.Load(); n != 1 {
		t.Errorf("two questions started %d server processes, want one", n)
	}
	var out strings.Builder
	if code := relayClient(listener.Addr().String(), strings.NewReader(`{"id":1}`+"\n"), &out, 5*time.Second, nil, 1); code != 0 || strings.TrimSpace(out.String()) != `{"id":1}` {
		t.Errorf("a client got %q (%d)", out.String(), code)
	}
}

// An HTTP server started when something listens at its address.
func TestTheRelaySaysThatAnHTTPServerIsNotThere(t *testing.T) {
	t.Parallel()
	absent := porttest.Address(t)
	relay, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = relay.Close() })
	target, _ := targetOf(mcpServer{URL: "http://" + absent + "/mcp"}, os.LookupEnv)
	go func() {
		_ = serveHostProxy(relay, target, nil, startsOnce("notes", target.url.Redacted(), func() error { return listens(target.url, 300*time.Millisecond) }))
	}()
	_, err = askTransport(relay.Addr().String(), 5*time.Second)
	want := "the server notes (http://" + absent + "/mcp) of mcp.json did not start: nothing listened at " + absent + " within 300ms"
	if err == nil || !strings.HasPrefix(err.Error(), want) || !strings.HasSuffix(err.Error(), "; no scenario ran") {
		t.Errorf("asked a relay whose HTTP server is not there:\n got %v\nwant %s...", err, want)
	}

	there, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = there.Close() })
	if err := listens(&url.URL{Scheme: "http", Host: there.Addr().String()}, 5*time.Second); err != nil {
		t.Errorf("a server that listens: %v", err)
	}
}

// A run from this source has the server in the client's container, and
// tries it there, with the environment that only the server is given.
func TestTheMountedServerIsTriedBeforeTheDriver(t *testing.T) {
	t.Setenv(relayEnv, "")
	dir := t.TempDir()
	config := filepath.Join(dir, "clienttests.json")
	if err := os.WriteFile(config, []byte(`{"server":"notes","scenarios":[{"name":"n","title":"n","steps":[{"call":{"tool":"show","arguments":{}}}]}]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	env := func(name string) string {
		path := filepath.Join(dir, name+".env")
		if err := os.WriteFile(path, []byte("export "+name+"=\"1\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	if err := mountedServerStarts(config, os.Args[0], env(echoEnv), 20*time.Second); err != nil {
		t.Errorf("a server that answers: %v", err)
	}
	err := mountedServerStarts(config, os.Args[0], env(exitEnv), time.Second)
	if err == nil || !strings.Contains(err.Error(), "the server notes did not start: its command exited with 3") || !strings.HasSuffix(err.Error(), "; no scenario ran") {
		t.Errorf("a server that exits at once: %v", err)
	}
	if os.Getenv(exitEnv) != "" {
		t.Error("the server's environment reached the driver's")
	}
	err = mountedServerStarts(config, filepath.Join(dir, "server"), filepath.Join(dir, "none.env"), 20*time.Second)
	if err == nil || !strings.Contains(err.Error(), "its command cannot be started") {
		t.Errorf("a server that is not there: %v", err)
	}
}

// A server that ends before it answers may lack what it needs when it
// starts, such as a backend that is not up yet: it is started again, and
// has started when it answers. A command that is not there, or a server
// that runs and answers nothing, is tried once.
func TestAServerThatEndedEarlyIsStartedAgain(t *testing.T) {
	t.Parallel()
	var started atomic.Int32
	late := func() *exec.Cmd {
		if started.Add(1) < 3 {
			return standIn(exitEnv)
		}
		return echoServer()
	}
	if err := startsWithin(late, 20*time.Second); err != nil {
		t.Errorf("a server that answers the third time it is started: %v", err)
	}
	if n := started.Load(); n != 3 {
		t.Errorf("it was started %d times, want 3", n)
	}

	started.Store(0)
	missing := filepath.Join(t.TempDir(), "no-such-server")
	err := startsWithin(func() *exec.Cmd { started.Add(1); return exec.Command(missing) }, 20*time.Second) //nolint:gosec // a path that is not there
	if err == nil || !strings.Contains(err.Error(), "its command cannot be started") || started.Load() != 1 {
		t.Errorf("a command that is not there, started %d times: %v", started.Load(), err)
	}

	started.Store(0)
	err = startsWithin(func() *exec.Cmd { started.Add(1); return standIn(silentEnv) }, 500*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "did not answer initialize within 500ms") || started.Load() != 1 {
		t.Errorf("a server that answers nothing, started %d times: %v", started.Load(), err)
	}
}
