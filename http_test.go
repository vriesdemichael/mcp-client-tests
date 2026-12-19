package main

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

func TestServesHTTPTellsTheTransportsApart(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		entry mcpServer
		http  bool
		err   string
	}{
		{entry: mcpServer{Command: "node"}},
		{entry: mcpServer{Type: "stdio", Command: "node"}},
		{entry: mcpServer{URL: "http://acme:3000/mcp"}, http: true},
		{entry: mcpServer{Type: "http", URL: "http://acme:3000/mcp"}, http: true},
		{entry: mcpServer{Type: "streamable-http", URL: "http://acme:3000/mcp"}, http: true},
		{entry: mcpServer{Type: "sse", URL: "http://acme:3000/sse"}, err: "HTTP+SSE"},
		{entry: mcpServer{Type: "http"}, err: "no url"},
		{entry: mcpServer{Type: "stdio", URL: "http://acme"}, err: "gives a URL"},
		{entry: mcpServer{Command: "node", URL: "http://acme"}, err: "both"},
		{entry: mcpServer{Type: "websocket", URL: "ws://acme"}, err: "not stdio or http"},
	} {
		got, err := servesHTTP(c.entry)
		if c.err != "" {
			if err == nil || !strings.Contains(err.Error(), c.err) {
				t.Errorf("%+v: got %v, want an error saying %q", c.entry, err, c.err)
			}
			continue
		}
		if err != nil || got != c.http {
			t.Errorf("%+v: got %v %v, want %v", c.entry, got, err, c.http)
		}
	}
}

func TestTargetOfFillsTheURLAndTheHeaders(t *testing.T) {
	t.Parallel()
	lookup := func(name string) (string, bool) {
		value, ok := map[string]string{"ACME_TOKEN": "secret", "ACME_HOST": "acme:3000"}[name]
		return value, ok
	}
	target, err := targetOf(mcpServer{URL: "http://${ACME_HOST}/mcp", Headers: map[string]string{"Authorization": "Bearer ${env:ACME_TOKEN}"}}, lookup)
	if err != nil {
		t.Fatal(err)
	}
	if target.url.String() != "http://acme:3000/mcp" || target.headers.Get("Authorization") != "Bearer secret" {
		t.Errorf("got %s with %v", target.url, target.headers)
	}
	if _, err := targetOf(mcpServer{URL: "http://acme/mcp", Headers: map[string]string{"Authorization": "${MISSING}"}}, lookup); err == nil || !strings.Contains(err.Error(), "MISSING is not set") {
		t.Errorf("a missing variable: %v", err)
	}
	if _, err := targetOf(mcpServer{URL: "acme/mcp"}, lookup); err == nil {
		t.Error("a URL without a scheme was taken")
	}
}

// freeAddress is a loopback address that nothing listens at.
func freeAddress(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	return address
}

// The client's container asks the relay which transport it serves before
// it configures the client. The stdio relay answers without starting the
// server, so asking leaves no server process behind.
func TestTheRelaySaysWhichTransportItServes(t *testing.T) {
	t.Parallel()
	stdio, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = stdio.Close() })
	var started atomic.Int32
	go func() {
		_ = tap.Listen(stdio, func() *exec.Cmd { started.Add(1); return echoServer() }, nil, nil)
	}()
	if got, err := askTransport(stdio.Addr().String(), 5*time.Second); err != nil || got != "stdio" {
		t.Errorf("the stdio relay said %q: %v", got, err)
	}
	if n := started.Load(); n != 0 {
		t.Errorf("asking started %d server processes", n)
	}
	// A client of the server is still passed on to a process of its own.
	var out strings.Builder
	if code := relayClient(stdio.Addr().String(), strings.NewReader(`{"id":1}`+"\n"), &out, 5*time.Second, nil, 1); code != 0 || strings.TrimSpace(out.String()) != `{"id":1}` {
		t.Errorf("after the question, a client got %q (%d)", out.String(), code)
	}

	overHTTP, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = overHTTP.Close() })
	target, _ := targetOf(mcpServer{URL: "http://" + freeAddress(t) + "/mcp"}, os.LookupEnv)
	go func() { _ = serveHostProxy(overHTTP, target, nil, nil) }()
	if got, err := askTransport(overHTTP.Addr().String(), 5*time.Second); err != nil || got != "http" {
		t.Errorf("the HTTP relay said %q: %v", got, err)
	}

	if _, err := askTransport(freeAddress(t), 300*time.Millisecond); err == nil {
		t.Error("an answer with nothing listening")
	}
}

// An HTTP server through both proxies, as a Compose run has it: the
// client's container's proxy, which logs, and the host's, which adds the
// entry's header. The SDK's client and server stand at either end.
func TestAnHTTPServerIsReachedThroughBothProxies(t *testing.T) {
	t.Parallel()
	server := mcp.NewServer(&mcp.Implementation{Name: "echo-server", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo"}, func(_ context.Context, _ *mcp.CallToolRequest, in struct {
		Text string `json:"text"`
	}) (*mcp.CallToolResult, any, error) {
		return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: in.Text}}}, nil, nil
	})
	handler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, nil)
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = (&http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer secret" {
				http.Error(w, "no token", http.StatusUnauthorized)
				return
			}
			handler.ServeHTTP(w, r)
		})}).Serve(backend)
	}()
	t.Cleanup(func() { _ = backend.Close() })

	host, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = host.Close() })
	target, err := targetOf(mcpServer{URL: "http://" + backend.Addr().String() + "/anywhere", Headers: map[string]string{"Authorization": "Bearer ${TOKEN}"}},
		func(name string) (string, bool) { return "secret", name == "TOKEN" })
	if err != nil {
		t.Fatal(err)
	}
	go func() { _ = serveHostProxy(host, target, nil, nil) }()

	dir := t.TempDir()
	logPath := filepath.Join(dir, "tap.jsonl")
	stop, err := connectServer(host.Addr().String(), "127.0.0.1:0", dir, logPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(stop)
	content, err := os.ReadFile(filepath.Join(dir, "server.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config struct{ Type, URL string }
	if err := json.Unmarshal(content, &config); err != nil || config.Type != "http" || !strings.HasSuffix(config.URL, endpointPath) {
		t.Fatalf("the driver is told %s", content)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: config.URL, MaxRetries: -1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": "through"}})
	if err != nil || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != "through" {
		t.Fatalf("the call through both proxies: %v %+v", err, result)
	}
	id := session.ID()
	_ = session.Close()

	logged, err := os.ReadFile(logPath)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	for _, line := range strings.Split(strings.TrimSpace(string(logged)), "\n") {
		var entry tap.Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		if strings.Contains(string(entry.Message), `"tools/call"`) {
			calls++
			if entry.Session != id {
				t.Errorf("the call was logged in session %q, want %q", entry.Session, id)
			}
		}
	}
	if calls != 1 {
		t.Errorf("the client's log holds %d calls, want 1:\n%s", calls, logged)
	}
}

// For a stdio server the driver keeps configuring serve.
func TestConnectServerTellsTheDriverAboutAStdioServer(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() { _ = tap.Listen(listener, echoServer, nil, nil) }()
	dir := t.TempDir()
	stop, err := connectServer(listener.Addr().String(), "127.0.0.1:0", dir, filepath.Join(dir, "tap.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	stop()
	content, err := os.ReadFile(filepath.Join(dir, "server.json"))
	if err != nil || strings.TrimSpace(string(content)) != `{"type":"stdio"}` {
		t.Errorf("the driver is told %s: %v", content, err)
	}
}
