package proxy_test

// The proxy runs here between the MCP Go SDK's own client and its own
// Streamable HTTP server, in each way the server can answer: an event
// stream, a JSON body, and with no sessions at all. What the tests assume of
// HTTP comes from the SDK, not from the harness.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/vriesdemichael/mcp-client-tests/proxy"
	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// lockedBuffer is a log that the proxy's requests write to at once.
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
		if line == "" {
			continue
		}
		var entry tap.Entry
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		entries = append(entries, entry)
	}
	return entries
}

type echoIn struct {
	Text string `json:"text"`
}

type echoOut struct {
	Echo string `json:"echo"`
}

// mcpServer is the SDK's server with one tool, echo, which reports its
// progress before it answers, so an answer's event stream carries a
// notification before the result.
func mcpServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "echo-server", Version: "1.0.0"}, nil)
	mcp.AddTool(server, &mcp.Tool{Name: "echo", Description: "says the text back"},
		func(ctx context.Context, request *mcp.CallToolRequest, in echoIn) (*mcp.CallToolResult, echoOut, error) {
			if token := request.Params.GetProgressToken(); token != nil {
				_ = request.Session.NotifyProgress(ctx, &mcp.ProgressNotificationParams{ProgressToken: token, Progress: 1, Total: 1})
			}
			return nil, echoOut{Echo: in.Text}, nil
		})
	return server
}

// reached is what reached the server: each request's path and query.
type reached struct {
	mu   sync.Mutex
	uris []string
}

func (r *reached) add(uri string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.uris = append(r.uris, uri)
}

func (r *reached) all() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.uris...)
}

// serve runs the SDK's HTTP handler at /api/mcp, behind a check that the
// proxy set the header the entry gives, and returns its MCP endpoint, with
// a query the server's URL carries, and what reached it.
func serve(t *testing.T, options *mcp.StreamableHTTPOptions, listener net.Listener) (*url.URL, *reached) {
	t.Helper()
	server := mcpServer()
	mux := http.NewServeMux()
	mux.Handle("/api/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return server }, options))
	seen := &reached{}
	checked := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen.add(r.URL.RequestURI())
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "no token", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
	if listener == nil {
		var err error
		if listener, err = net.Listen("tcp", "127.0.0.1:0"); err != nil {
			t.Fatal(err)
		}
	}
	httpServer := &http.Server{Handler: checked, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = httpServer.Serve(listener) }()
	t.Cleanup(func() { _ = httpServer.Close() })
	target, err := url.Parse("http://" + listener.Addr().String() + "/api/mcp?tenant=a")
	if err != nil {
		t.Fatal(err)
	}
	return target, seen
}

// front puts the proxy in front of target and returns its endpoint and log.
func front(t *testing.T, target *url.URL) (string, *lockedBuffer) {
	t.Helper()
	log := &lockedBuffer{}
	headers := http.Header{"Authorization": {"Bearer test-token"}}
	server := httptest.NewServer(proxy.New(target, "/mcp", headers, tap.NewLog(log), 10*time.Second))
	t.Cleanup(server.Close)
	return server.URL + "/mcp", log
}

// converse connects the SDK's client through the proxy, lists the tools and
// calls echo with a progress token, and returns the session id it got. It
// runs in goroutines of its own, so it returns its failure.
func converse(endpoint, text string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client := mcp.NewClient(&mcp.Implementation{Name: "test-client", Version: "1.0.0"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{Endpoint: endpoint, MaxRetries: -1}, nil)
	if err != nil {
		return "", fmt.Errorf("connecting through the proxy: %w", err)
	}
	defer func() { _ = session.Close() }()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "echo" {
		return "", fmt.Errorf("tools/list through the proxy, answered %+v: %w", tools, err)
	}
	params := &mcp.CallToolParams{Name: "echo", Arguments: map[string]any{"text": text}}
	params.SetProgressToken("progress-" + text)
	result, err := session.CallTool(ctx, params)
	if err != nil || result.IsError {
		return "", fmt.Errorf("tools/call through the proxy, answered %+v: %w", result, err)
	}
	if got, _ := json.Marshal(result.StructuredContent); !strings.Contains(string(got), text) {
		return "", fmt.Errorf("echo answered %s, want %q", got, text)
	}
	return session.ID(), nil
}

type logged struct {
	method string
	id     string
	entry  tap.Entry
}

func parse(t *testing.T, entries []tap.Entry) []logged {
	t.Helper()
	var out []logged
	for _, entry := range entries {
		var message struct {
			ID     json.RawMessage `json:"id"`
			Method string          `json:"method"`
		}
		if err := json.Unmarshal(entry.Message, &message); err != nil {
			t.Fatalf("a logged message is not JSON: %s", entry.Message)
		}
		if entry.Process != 0 || entry.Request == 0 {
			t.Errorf("an HTTP message was logged with process %d and request %d", entry.Process, entry.Request)
		}
		out = append(out, logged{method: message.Method, id: string(message.ID), entry: entry})
	}
	return out
}

// answeredInScope checks that every request the client sent has an answer
// from the server logged after it, with the same id in the same scope, and
// returns the scopes of the initialize requests.
func answeredInScope(t *testing.T, messages []logged) map[string]bool {
	t.Helper()
	initialized := map[string]bool{}
	for i, request := range messages {
		if request.entry.From != "client" || request.method == "" || request.id == "" {
			continue
		}
		if request.method == "initialize" {
			initialized[request.entry.Scope()] = true
		}
		found := false
		for _, answer := range messages[i+1:] {
			if answer.entry.From == "server" && answer.method == "" && answer.id == request.id && answer.entry.Scope() == request.entry.Scope() {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("%s (id %s, %s) has no answer after it in its scope", request.method, request.id, request.entry.Scope())
		}
	}
	return initialized
}

// Two clients at once, each with a session of its own: the server counts
// ids from 1 in each, so every answer is paired within its session, and the
// session of initialize, which the request itself does not name, is the
// session the server gave.
func TestTheProxyLogsEachSessionsMessagesInItsSession(t *testing.T) {
	t.Parallel()
	for name, options := range map[string]*mcp.StreamableHTTPOptions{
		"event stream": nil,
		"JSON body":    {JSONResponse: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			target, _ := serve(t, options, nil)
			endpoint, log := front(t, target)
			sessions := make([]string, 2)
			failures := make([]error, 2)
			var wg sync.WaitGroup
			for i, text := range []string{"first", "second"} {
				wg.Go(func() { sessions[i], failures[i] = converse(endpoint, text) })
			}
			wg.Wait()
			for _, err := range failures {
				if err != nil {
					t.Fatal(err)
				}
			}
			if sessions[0] == "" || sessions[0] == sessions[1] {
				t.Fatalf("the server gave the sessions %q", sessions)
			}
			messages := parse(t, log.entries(t))
			initialized := answeredInScope(t, messages)
			for _, session := range sessions {
				if !initialized["session "+session] {
					t.Errorf("no initialize was logged in session %s: %v", session, initialized)
				}
			}
			calls := map[string]string{}
			for _, m := range messages {
				// The SDK's client asks server/discover before it
				// initializes, and the server answers it outside any
				// session, so it is paired within its HTTP request.
				if m.entry.Session == "" && !strings.HasPrefix(m.entry.Scope(), "request ") {
					t.Errorf("%s from the %s was logged without a session, in scope %q", m.method, m.entry.From, m.entry.Scope())
				}
				if m.entry.Session == "" && m.method != "" && m.method != "server/discover" {
					t.Errorf("%s from the %s was logged without its session", m.method, m.entry.From)
				}
				if m.method == "tools/call" {
					var call struct {
						Params struct {
							Arguments struct {
								Text string `json:"text"`
							} `json:"arguments"`
						} `json:"params"`
					}
					_ = json.Unmarshal(m.entry.Message, &call)
					calls[m.entry.Session] = call.Params.Arguments.Text
				}
			}
			if calls[sessions[0]] != "first" || calls[sessions[1]] != "second" {
				t.Errorf("the calls were logged in the sessions %v, want first in %s and second in %s", calls, sessions[0], sessions[1])
			}
			if name == "event stream" && !hasMethod(messages, "notifications/progress") {
				t.Error("the progress notification in the call's event stream was not logged")
			}
		})
	}
}

func hasMethod(messages []logged, method string) bool {
	for _, m := range messages {
		if m.method == method && m.entry.From == "server" {
			return true
		}
	}
	return false
}

// A server without sessions tells its clients apart by nothing, so each
// answer is paired within the HTTP request that carried it.
func TestTheProxyPairsAStatelessServersAnswersByRequest(t *testing.T) {
	t.Parallel()
	target, _ := serve(t, &mcp.StreamableHTTPOptions{Stateless: true}, nil)
	endpoint, log := front(t, target)
	session, err := converse(endpoint, "alone")
	if err != nil || session != "" {
		t.Fatalf("a stateless server gave the session %q: %v", session, err)
	}
	messages := parse(t, log.entries(t))
	answeredInScope(t, messages)
	for _, m := range messages {
		if m.entry.Session != "" || m.entry.Connection() != "http" || !strings.HasPrefix(m.entry.Scope(), "request ") {
			t.Errorf("%s was logged as connection %q in scope %q", m.method, m.entry.Connection(), m.entry.Scope())
		}
	}
}

// The client is given the proxy's endpoint and no token. A request for the
// endpoint reaches the server's own path, with the query of the server's
// URL and then the client's, and with the token the entry gives; a request
// for another path, such as a client's discovery of how to sign in, reaches
// that path on the server's host.
func TestTheProxyPassesRequestsToTheServersPathWithItsHeaders(t *testing.T) {
	t.Parallel()
	target, seen := serve(t, nil, nil)
	endpoint, _ := front(t, target)
	if _, err := converse(endpoint+"?x=1", "routed"); err != nil {
		t.Fatal(err)
	}
	discovery, err := http.Get(strings.TrimSuffix(endpoint, "/mcp") + "/.well-known/oauth-protected-resource")
	if err != nil {
		t.Fatal(err)
	}
	_ = discovery.Body.Close()
	uris := seen.all()
	if len(uris) < 2 {
		t.Fatalf("the server was reached at %v", uris)
	}
	for _, uri := range uris[:len(uris)-1] {
		if uri != "/api/mcp?tenant=a&x=1" {
			t.Errorf("a request for the endpoint reached the server at %s, want /api/mcp?tenant=a&x=1", uri)
		}
	}
	if last := uris[len(uris)-1]; last != "/.well-known/oauth-protected-resource" || discovery.StatusCode == http.StatusUnauthorized {
		t.Errorf("the discovery request reached the server at %s and was answered %s", last, discovery.Status)
	}
}

// The client may start before the server listens: a request waits for it.
func TestTheProxyWaitsForTheServerToListen(t *testing.T) {
	t.Parallel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	_ = listener.Close()
	target, _ := url.Parse("http://" + address + "/api/mcp")
	endpoint, _ := front(t, target)
	answered := make(chan error, 1)
	go func() {
		_, err := converse(endpoint, "late")
		answered <- err
	}()
	// The client's first request is on its way before anything listens.
	time.Sleep(time.Second)
	later, err := net.Listen("tcp", address)
	if err != nil {
		t.Fatal(err)
	}
	serve(t, nil, later)
	if err := <-answered; err != nil {
		t.Errorf("once the server listened: %v", err)
	}
}
