package main

// The relay between a client's container and the server's (ADR-003). A client
// is given `clienttests serve` as its MCP server. With a relay address, serve
// connects to `clienttests host` in the server's container, which starts the
// server from its mcp.json entry once per connection, as a client starts one
// per conversation. Serve logs every message both ways in the client's
// container, beside the rest of the run's logs, so the server's container
// shares no folder with it. An entry with a URL is an HTTP server, which host
// reaches through the proxy instead (http.go).

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

const (
	// relayFile holds the relay's address in a client's container, for a
	// client that starts its MCP servers without the container's environment.
	relayFile = mounted + "/relay"
	// relayEnv holds it where the environment does reach serve.
	relayEnv = "CLIENTTESTS_RELAY"
	// mcpFile is the server's mcp.json in the server's container.
	mcpFile = mounted + "/mcp.json"
	// relayDialFor is how long serve waits for the relay to listen: the
	// client may start its server before the server's container is up.
	relayDialFor = 60 * time.Second
	// startFor is how long the relay gives the server to start before a
	// run: a stdio server to answer initialize, an HTTP server to listen.
	startFor = 60 * time.Second
)

// mcpServer is one server entry of an mcp.json file: a command for a stdio
// server, or a URL for an HTTP one.
type mcpServer struct {
	Type    string            `json:"type,omitempty"`
	Command string            `json:"command,omitempty"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
	URL     string            `json:"url,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
}

// loadMCPServer reads the one server an mcp.json names, under mcpServers
// (Claude, Cursor and most clients) or servers (VS Code).
func loadMCPServer(path string) (string, mcpServer, error) {
	content, err := os.ReadFile(path)
	if err != nil {
		return "", mcpServer{}, err
	}
	var file struct {
		MCPServers map[string]mcpServer `json:"mcpServers"`
		Servers    map[string]mcpServer `json:"servers"`
	}
	if err := json.Unmarshal(content, &file); err != nil {
		return "", mcpServer{}, fmt.Errorf("%s: %w", path, err)
	}
	entries := file.MCPServers
	if len(entries) == 0 {
		entries = file.Servers
	}
	if len(entries) != 1 {
		names := make([]string, 0, len(entries))
		for name := range entries {
			names = append(names, name)
		}
		sort.Strings(names)
		return "", mcpServer{}, fmt.Errorf("%s names %d servers %v under mcpServers or servers; the harness tests one", path, len(entries), names)
	}
	for name, server := range entries {
		return name, server, nil
	}
	return "", mcpServer{}, nil
}

var envReference = regexp.MustCompile(`\$\{(?:env:)?([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandEnv fills ${NAME} and ${env:NAME} (VS Code's form) from lookup, so
// an mcp.json can name a secret that the run's environment holds. A name
// that is not set is an error, not an empty value.
func expandEnv(value string, lookup func(string) (string, bool)) (string, error) {
	var missing []string
	expanded := envReference.ReplaceAllStringFunc(value, func(reference string) string {
		name := envReference.FindStringSubmatch(reference)[1]
		got, ok := lookup(name)
		if !ok {
			missing = append(missing, name)
		}
		return got
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("%s is not set", strings.Join(missing, ", "))
	}
	return expanded, nil
}

// serverCommand is how host starts the server for each connection: the
// entry's command, arguments and environment over the container's own.
func serverCommand(server mcpServer, environ []string, lookup func(string) (string, bool)) (func() *exec.Cmd, error) {
	if server.Command == "" {
		return nil, errors.New("the entry has no command")
	}
	env := append([]string(nil), environ...)
	names := make([]string, 0, len(server.Env))
	for name := range server.Env {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		value, err := expandEnv(server.Env[name], lookup)
		if err != nil {
			return nil, fmt.Errorf("env %s: %w", name, err)
		}
		env = append(env, name+"="+value)
	}
	args := make([]string, len(server.Args))
	for i, arg := range server.Args {
		value, err := expandEnv(arg, lookup)
		if err != nil {
			return nil, fmt.Errorf("args: %w", err)
		}
		args[i] = value
	}
	return func() *exec.Cmd {
		cmd := exec.Command(server.Command, args...) //nolint:gosec // the consumer's own server
		cmd.Env = env
		cmd.Stderr = os.Stderr
		return cmd
	}, nil
}

// runHost is the relay's end in the server's container.
func runHost(args []string) int {
	flags := flag.NewFlagSet("host", flag.ExitOnError)
	config := flags.String("mcp", mcpFile, "the mcp.json naming the server")
	listen := flags.String("listen", ":7000", "the address the client's container connects to")
	logPath := flags.String("log", "", "file to append the server's traffic to as well; the client's end logs it in any case")
	_ = flags.Parse(args)
	name, server, err := loadMCPServer(*config)
	if err != nil {
		fmt.Fprintln(os.Stderr, "host:", err)
		return 1
	}
	overHTTP, err := servesHTTP(server)
	if err != nil {
		fmt.Fprintf(os.Stderr, "host: %s: %v\n", name, err)
		return 1
	}
	var start func() *exec.Cmd
	var target *httpTarget
	if overHTTP {
		target, err = targetOf(server, os.LookupEnv)
	} else {
		start, err = serverCommand(server, os.Environ(), os.LookupEnv)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "host: %s: %v\n", name, err)
		return 1
	}
	var log *tap.Log
	if *logPath != "" {
		file, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // the run's own log
		if err != nil {
			fmt.Fprintln(os.Stderr, "host:", err)
			return 1
		}
		defer func() { _ = file.Close() }()
		log = tap.NewLog(file)
	}
	listener, err := net.Listen("tcp", *listen)
	if err != nil {
		fmt.Fprintln(os.Stderr, "host:", err)
		return 1
	}
	if overHTTP {
		fmt.Fprintf(os.Stderr, "host: %s at %s, through the proxy on %s\n", name, target.url.Redacted(), listener.Addr())
		err = serveHostProxy(listener, target, log, startsOnce(name, target.url.Redacted(), func() error { return listens(target.url, startFor) }))
	} else {
		fmt.Fprintf(os.Stderr, "host: %s listens on %s\n", name, listener.Addr())
		err = tap.Listen(listener, start, log, startsOnce(name, server.Command, func() error { return startsWithin(start, startFor) }))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "host:", err)
		return 1
	}
	return 0
}

// startAgainAfter is how long a server that ended before it answered is
// left before it is started again.
const startAgainAfter = 500 * time.Millisecond

// startsWithin starts the server once, as start gives it, and reports why
// it did not start (tap.Starts). A server that ends before it answers is
// started again until limit has passed, because what it needs when it
// starts may not be there yet, such as a backend in a container that
// Compose started beside it. A command that cannot be run at all, or one
// that runs and answers nothing, is not started again.
func startsWithin(start func() *exec.Cmd, limit time.Duration) error {
	deadline := time.Now().Add(limit)
	for started := 1; ; started++ {
		server := start()
		if started > 1 {
			// Its error output is in the server container's log once.
			server.Stderr = nil
		}
		err := tap.Starts(server, limit)
		var noFile *fs.PathError
		var noCommand *exec.Error
		if err == nil || errors.Is(err, tap.ErrNoAnswer) || errors.As(err, &noFile) || errors.As(err, &noCommand) {
			return err
		}
		if time.Now().Add(startAgainAfter).After(deadline) {
			if started > 1 {
				err = fmt.Errorf("%w; it was started %d times in %s", err, started, limit)
			}
			return err
		}
		time.Sleep(startAgainAfter)
	}
}

// startsOnce is what the relay answers a client's container that asks
// before its run whether the server can serve it: starts, with the server's
// name and what it is in front of the reason, which goes to the server
// container's log too. A server that started is not tried again for the
// relay's life; one that did not is tried again by the next run that asks.
func startsOnce(name, what string, starts func() error) func() error {
	var mu sync.Mutex
	started := false
	return func() error {
		mu.Lock()
		defer mu.Unlock()
		if started {
			return nil
		}
		if err := starts(); err != nil {
			err = fmt.Errorf("the server %s (%s) of mcp.json did not start: %w", name, what, err)
			fmt.Fprintln(os.Stderr, "host:", err)
			return err
		}
		started = true
		return nil
	}
}

// relayAddress is where serve finds the relay: the environment, or the file
// in the client's container; empty when the server runs in the client's
// container itself.
func relayAddress() string {
	if address := os.Getenv(relayEnv); address != "" {
		return address
	}
	content, err := os.ReadFile(relayFile)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(content))
}

// relayClient is serve's end of the relay: it passes in to the relay and the
// relay's answers to out until the server's end closes, logging both ways as
// process, one serve process for each server process.
func relayClient(address string, in io.Reader, out io.Writer, waitFor time.Duration, log *tap.Log, process int) int {
	conn, err := dialWhenListening(address, waitFor)
	if err != nil {
		fmt.Fprintln(os.Stderr, "serve:", err)
		return 1
	}
	defer func() { _ = conn.Close() }()
	go func() {
		log.Pass(process, "client", in, conn)
		// The end of the client's input ends the server's, which ends it.
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	}()
	log.Pass(process, "server", conn, out)
	return 0
}

// dialWhenListening connects to address once something listens there, or
// fails at the deadline naming what it waited for.
func dialWhenListening(address string, waitFor time.Duration) (net.Conn, error) {
	deadline := time.Now().Add(waitFor)
	for {
		conn, err := net.DialTimeout("tcp", address, 5*time.Second)
		if err == nil {
			return conn, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("nothing listened at the relay's address %s within %s: %w", address, waitFor, err)
		}
		time.Sleep(200 * time.Millisecond)
	}
}
