package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// logText is where a test's request log goes. A test waits on it for a
// line, since a line is written after the client has its answer.
type logText struct {
	mu      sync.Mutex
	text    bytes.Buffer
	written chan struct{}
}

func newLogText() *logText { return &logText{written: make(chan struct{}, 1)} }

func (l *logText) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	n, err := l.text.Write(p)
	select {
	case l.written <- struct{}{}:
	default:
	}
	return n, err
}

// raw is the log as it was written.
func (l *logText) raw() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

// lines are the log's lines, each of which must be a JSON object.
func (l *logText) lines(t *testing.T) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, text := range strings.Split(strings.TrimSpace(l.raw()), "\n") {
		if text == "" {
			continue
		}
		var line map[string]any
		if err := json.Unmarshal([]byte(text), &line); err != nil {
			t.Fatalf("a line of the log is not a JSON object: %v\n%s", err, text)
		}
		lines = append(lines, line)
	}
	return lines
}

// line waits for the first line that match accepts.
func (l *logText) line(t *testing.T, what string, match func(map[string]any) bool) map[string]any {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		for _, line := range l.lines(t) {
			if match(line) {
				return line
			}
		}
		select {
		case <-l.written:
		case <-deadline:
			t.Fatalf("the log has no line for %s:\n%s", what, l.raw())
		}
	}
}

// request is the line of the finished request that match accepts.
func (l *logText) request(t *testing.T, what string, match func(map[string]any) bool) map[string]any {
	t.Helper()
	return l.line(t, what, func(line map[string]any) bool { return line["msg"] == "request" && match(line) })
}

// loggedServer is the probe over HTTP with a request log.
func loggedServer(t *testing.T, bodies bool) (string, *logText) {
	t.Helper()
	text := newLogText()
	web := httptest.NewServer(httpHandlerLogged(listed, nil, newRequestLog(text, bodies), true))
	t.Cleanup(web.Close)
	return web.URL, text
}

const (
	bothTypes      = "application/json, text/event-stream"
	initializeBody = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18",` +
		`"clientInfo":{"name":"a-test-client","version":"4.5.6"},"capabilities":{"roots":{},"extensions":` +
		`{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}}}}`
)

// send makes one request and reads its answer to the end.
func send(t *testing.T, method, url, body string, header map[string]string) (int, http.Header) {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for name, value := range header {
		req.Header.Set(name, value)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp.StatusCode, resp.Header
}

// post posts a JSON-RPC body to /mcp as a client that takes both types.
func post(t *testing.T, url, session, body string) http.Header {
	t.Helper()
	header := map[string]string{"Content-Type": "application/json", "Accept": bothTypes}
	if session != "" {
		header["Mcp-Session-Id"] = session
	}
	_, answered := send(t, http.MethodPost, url+"/mcp", body, header)
	return answered
}

// initialized is a session that a raw client opened, by its id.
func initialized(t *testing.T, url string) string {
	t.Helper()
	session := post(t, url, "", initializeBody).Get("Mcp-Session-Id")
	if session == "" {
		t.Fatal("initialize gave no session id")
	}
	post(t, url, session, `{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	return session
}

// message is the first JSON-RPC message a line describes.
func message(t *testing.T, line map[string]any) map[string]any {
	t.Helper()
	list, _ := line["rpc"].([]any)
	if len(list) == 0 {
		t.Fatalf("the line describes no message: %v", line)
	}
	first, _ := list[0].(map[string]any)
	return first
}

func methodIs(method string) func(map[string]any) bool {
	return func(line map[string]any) bool {
		list, _ := line["rpc"].([]any)
		if len(list) == 0 {
			return false
		}
		first, _ := list[0].(map[string]any)
		return first["method"] == method
	}
}

func pathIs(method, path string) func(map[string]any) bool {
	return func(line map[string]any) bool { return line["method"] == method && line["path"] == path }
}

func TestTheLogSaysWhoInitialized(t *testing.T) {
	url, text := loggedServer(t, false)
	send(t, http.MethodPost, url+"/mcp", initializeBody, map[string]string{
		"Content-Type": "application/json", "Accept": bothTypes,
		"User-Agent": "a-test-agent/1", "Origin": "https://client.example", "X-Forwarded-For": "203.0.113.7, 10.0.0.1",
	})
	line := text.request(t, "initialize", methodIs("initialize"))
	for name, want := range map[string]any{
		"method": "POST", "path": "/mcp", "status": float64(200), "proto": "HTTP/1.1",
		"user_agent": "a-test-agent/1", "origin": "https://client.example", "client": "203.0.113.7",
		"accept": bothTypes, "content_type": "application/json", "session_new": true, "answer": "event-stream",
	} {
		if line[name] != want {
			t.Errorf("the line's %s is %v, want %v", name, line[name], want)
		}
	}
	if tag, _ := line["session"].(string); len(tag) != 8 {
		t.Errorf("the line's session is %q, want a tag of 8 characters", tag)
	}
	asked := message(t, line)
	for name, want := range map[string]any{
		"kind": "request", "id": float64(1), "client_name": "a-test-client", "client_version": "4.5.6",
		"asked_version": "2025-06-18", "negotiated_version": "2025-06-18", "handled": true,
	} {
		if asked[name] != want {
			t.Errorf("the message's %s is %v, want %v", name, asked[name], want)
		}
	}
	if got := asJSON(t, asked["capabilities"]); got != `["extensions","roots"]` {
		t.Errorf("the capabilities are %s", got)
	}
	if got := asJSON(t, asked["extensions"]); got != `{"io.modelcontextprotocol/ui":{"mimeTypes":["text/html;profile=mcp-app"]}}` {
		t.Errorf("the extensions are %s", got)
	}
}

func TestTheLogNamesAToolAndNoArgument(t *testing.T) {
	url, text := loggedServer(t, false)
	session := initialized(t, url)
	post(t, url, session, `{"jsonrpc":"2.0","id":"call-1","method":"tools/call","params":{"name":"probe_echo","arguments":{"token":"an-argument-to-keep-out"}}}`)
	called := message(t, text.request(t, "tools/call", methodIs("tools/call")))
	if called["tool"] != "probe_echo" || called["id"] != "call-1" || called["is_error"] != false || called["handled"] != true {
		t.Errorf("the call's line holds %v", called)
	}
	post(t, url, session, `{"jsonrpc":"2.0","id":3,"method":"resources/read","params":{"uri":"ui://probe/fixture.txt"}}`)
	read := message(t, text.request(t, "resources/read", methodIs("resources/read")))
	if read["uri"] != textURI {
		t.Errorf("the read's line holds %v", read)
	}
	// A tool's error may repeat an argument, so only its code is logged.
	post(t, url, session, `{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"no_such_tool","arguments":{"x":"an-argument-to-keep-out"}}}`)
	text.request(t, "a call of an unknown tool", func(line map[string]any) bool {
		return methodIs("tools/call")(line) && message(t, line)["error_code"] == float64(-32602)
	})
	// The initialized notification is handled after its request ended.
	text.line(t, "the handled notification", func(line map[string]any) bool {
		return line["msg"] == "handled" && line["method"] == "notifications/initialized"
	})
	raw := text.raw()
	for _, kept := range []string{"an-argument-to-keep-out", fixtureText[:10], "error_message"} {
		if strings.Contains(raw, kept) {
			t.Errorf("the log holds %q:\n%s", kept, raw)
		}
	}
}

func TestTheLogGivesTheReasonOfARefusal(t *testing.T) {
	url, text := loggedServer(t, false)
	session := initialized(t, url)

	send(t, http.MethodPost, url+"/mcp", initializeBody, map[string]string{"Content-Type": "application/json", "Accept": "application/json"})
	line := text.request(t, "a POST that takes JSON alone", func(line map[string]any) bool { return line["accept"] == "application/json" })
	if reason, _ := line["reason"].(string); line["status"] != float64(400) || !strings.Contains(reason, "Accept must contain both") {
		t.Errorf("the refusal's line holds %v", line)
	}
	if asked := message(t, line); asked["client_name"] != "a-test-client" || asked["handled"] != false {
		t.Errorf("the refused initialize is described as %v", asked)
	}

	post(t, url, "not-a-session-of-this-server", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`)
	line = text.request(t, "an unknown session", func(line map[string]any) bool { return line["session_unknown"] == true })
	if line["status"] != float64(404) || line["reason"] != "session not found" {
		t.Errorf("the unknown session's line holds %v", line)
	}

	post(t, url, session, `this is not JSON, and a-body-to-keep-out`)
	line = text.request(t, "a body that is not JSON", func(line map[string]any) bool { return line["body_error"] != nil })
	if problem, _ := line["body_error"].(string); !strings.HasPrefix(problem, "not valid JSON") || line["body_bytes"] != float64(40) || line["reason"] != "malformed payload" {
		t.Errorf("the line of a body that is not JSON holds %v", line)
	}
	post(t, url, session, `{"hello":"a-body-to-keep-out"}`)
	text.request(t, "a body that is not JSON-RPC", func(line map[string]any) bool {
		problem, _ := line["body_error"].(string)
		return strings.HasPrefix(problem, "not JSON-RPC")
	})
	post(t, url, session, `{"jsonrpc":"2.0","id":5,"method":"no/such/method"}`)
	line = text.request(t, "an unknown method", methodIs("no/such/method"))
	if reason, _ := line["reason"].(string); line["status"] != float64(400) || !strings.Contains(reason, "no/such/method") {
		t.Errorf("the unknown method's line holds %v", line)
	}

	// What a client asks for beside /mcp says which transport or sign-in it
	// expected.
	for _, asked := range []struct {
		method, path string
		status       float64
	}{
		{http.MethodGet, "/sse", 404},
		{http.MethodGet, "/.well-known/oauth-protected-resource", 404},
		{http.MethodGet, "/.well-known/oauth-authorization-server", 404},
		{http.MethodGet, "/", 404},
		{http.MethodGet, "/favicon.ico", 404},
		{http.MethodOptions, "/mcp", 405},
	} {
		send(t, asked.method, url+asked.path+"?token=a-query-to-keep-out", "", nil)
		line := text.request(t, asked.method+" "+asked.path, pathIs(asked.method, asked.path))
		if line["status"] != asked.status || line["reason"] == nil || asJSON(t, line["query_names"]) != `["token"]` {
			t.Errorf("%s %s: the line holds %v", asked.method, asked.path, line)
		}
	}
	raw := text.raw()
	for _, kept := range []string{"a-body-to-keep-out", "a-query-to-keep-out", "not-a-session-of-this-server"} {
		if strings.Contains(raw, kept) {
			t.Errorf("the log holds %q:\n%s", kept, raw)
		}
	}
}

func TestTheLogFollowsAStream(t *testing.T) {
	url, text := loggedServer(t, false)
	stream := func(session string) context.CancelFunc {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url+"/mcp", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Accept", "text/event-stream")
		req.Header.Set("Mcp-Session-Id", session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = resp.Body.Close() })
		// The server's first comment arrives only if the log's writer flushes.
		if first, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || !strings.HasPrefix(first, ":") {
			t.Fatalf("the stream began with %q, %v", first, err)
		}
		return cancel
	}
	ended := func(by string) map[string]any {
		return text.request(t, "a stream that the "+by+" ended", func(line map[string]any) bool {
			stream, _ := line["stream"].(map[string]any)
			return line["method"] == "GET" && stream["ended_by"] == by
		})
	}

	// A client that goes away.
	cancel := stream(initialized(t, url))
	opened := text.line(t, "a stream that opened", func(line map[string]any) bool {
		return line["msg"] == "stream opened" && line["method"] == "GET"
	})
	cancel()
	line := ended("client")
	if line["n"] != opened["n"] || line["session"] != opened["session"] || line["answer"] != "event-stream" {
		t.Errorf("the stream opened as %v and ended as %v", opened, line)
	}
	if counted := asJSON(t, line["stream"]); counted != `{"comments":1,"ended_by":"client","events":0}` {
		t.Errorf("the stream's line counts %s", counted)
	}

	// A session that the client ends, which ends its stream from the server.
	session := initialized(t, url)
	stream(session)
	if status, _ := send(t, http.MethodDelete, url+"/mcp", "", map[string]string{"Mcp-Session-Id": session}); status != http.StatusNoContent {
		t.Fatalf("DELETE gave %d", status)
	}
	ended("server")
	text.line(t, "the SDK's line of a session that closed", func(line map[string]any) bool {
		return line["from"] == "sdk" && line["msg"] == "server session disconnected" && line["session"] == sessionTag(session)
	})

	// A POST that is answered as a stream opens and ends one too.
	text.line(t, "a POST's stream that opened", func(line map[string]any) bool {
		return line["msg"] == "stream opened" && asJSON(t, line["rpc_methods"]) == `["initialize"]`
	})
	if counted := asJSON(t, text.request(t, "initialize", methodIs("initialize"))["stream"]); counted != `{"comments":0,"ended_by":"server","events":1}` {
		t.Errorf("the stream of initialize counts %s", counted)
	}
}

func TestTheLogHoldsNoSessionIDAndNoCredential(t *testing.T) {
	url, text := loggedServer(t, false)
	ctx := context.Background()
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).
		Connect(ctx, &mcp.StreamableClientTransport{Endpoint: url + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := session.ID()
	if id == "" {
		t.Fatal("the session has no id")
	}
	call(t, session, "probe_echo", map[string]any{"token": "an-argument-to-keep-out"})
	if _, err := session.ReadResource(ctx, &mcp.ReadResourceParams{URI: textURI}); err != nil {
		t.Fatal(err)
	}
	raw := initialized(t, url)
	send(t, http.MethodPost, url+"/mcp", `{"jsonrpc":"2.0","id":2,"method":"tools/list"}`, map[string]string{
		"Content-Type": "application/json", "Accept": bothTypes, "Mcp-Session-Id": raw,
		"Authorization": "Bearer a-token-to-keep-out", "Cookie": "sid=a-cookie-to-keep-out",
		"X-Api-Key": "a-key-to-keep-out", "X-Probe-Exchange": "a-number-to-keep-out",
	})
	text.request(t, "the request with credentials", func(line map[string]any) bool {
		return methodIs("tools/list")(line) && line["session"] == sessionTag(raw)
	})
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	text.request(t, "the end of the session", func(line map[string]any) bool {
		return line["method"] == "DELETE" && line["session"] == sessionTag(id)
	})
	text.line(t, "the SDK's line of the session that closed", func(line map[string]any) bool {
		return line["msg"] == "server session disconnected" && line["session"] == sessionTag(id)
	})
	whole := text.raw()
	for _, kept := range []string{id, raw, "to-keep-out", "Bearer", "session_id", fixtureText[:10]} {
		if strings.Contains(whole, kept) {
			t.Errorf("the log holds %q:\n%s", kept, whole)
		}
	}
	if !strings.Contains(whole, sessionTag(id)) {
		t.Errorf("the log does not hold the session's tag %s", sessionTag(id))
	}
}

func TestLogBodiesLogsWhatTheLogElseKeepsOut(t *testing.T) {
	url, text := loggedServer(t, true)
	session := initialized(t, url)
	post(t, url, session, `{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_echo","arguments":{"token":"an-argument-in-full"}}}`)
	line := text.request(t, "tools/call", methodIs("tools/call"))
	asked, _ := line["request_body"].(string)
	answered, _ := line["answer_body"].(string)
	if !strings.Contains(asked, "an-argument-in-full") || !strings.Contains(answered, "an-argument-in-full") {
		t.Errorf("with -log-bodies the line holds %v", line)
	}
	if strings.Contains(text.raw(), session) {
		t.Error("with -log-bodies the log holds a session id")
	}
}

func TestTheLogSaysWhatTheServerSent(t *testing.T) {
	text := newLogText()
	ctx := context.Background()
	serverEnd, clientEnd := mcp.NewInMemoryTransports()
	server, err := newServerLogged(listed, nil, newRequestLog(text, false)).Connect(ctx, serverEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	client, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, clientEnd, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	if err := server.Ping(ctx, nil); err != nil {
		t.Fatal(err)
	}
	text.line(t, "the server's ping", func(line map[string]any) bool {
		return line["msg"] == "server sent" && line["method"] == "ping"
	})
}

// TestStdioLogsNoRequest runs the server over stdio as the harness does,
// with the flags of a server that logs all it can, and reads what it writes:
// answers on stdout, and on stderr the line that says it started and no
// request.
func TestStdioLogsNoRequest(t *testing.T) {
	if requestLogFor("", false, true, io.Discard) != nil {
		t.Error("stdio has a request log")
	}
	if requestLogFor(":8080", true, false, io.Discard) != nil {
		t.Error("-quiet has a request log")
	}
	if requestLogFor(":8080", false, false, io.Discard) == nil {
		t.Error("HTTP has no request log")
	}

	stdinRead, stdinWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdoutRead, stdoutWrite, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stderrPath := filepath.Join(t.TempDir(), "stderr")
	stderr, err := os.Create(stderrPath)
	if err != nil {
		t.Fatal(err)
	}
	stdin, stdout, stderrWas := os.Stdin, os.Stdout, os.Stderr
	os.Stdin, os.Stdout, os.Stderr = stdinRead, stdoutWrite, stderr
	restore := func() { os.Stdin, os.Stdout, os.Stderr = stdin, stdout, stderrWas }
	t.Cleanup(restore)

	done := make(chan error, 1)
	go func() { done <- serve("", listed, false, "", requestLogFor("", false, true, os.Stderr), true) }()
	answers := bufio.NewReader(stdoutRead)
	ask := func(body string, wantID float64) {
		t.Helper()
		if _, err := io.WriteString(stdinWrite, body+"\n"); err != nil {
			t.Fatal(err)
		}
		if wantID == 0 {
			return
		}
		text, err := answers.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		var answer struct {
			ID     float64         `json:"id"`
			Result json.RawMessage `json:"result"`
		}
		if err := json.Unmarshal([]byte(text), &answer); err != nil || answer.ID != wantID || answer.Result == nil {
			t.Fatalf("stdout gave %q, want the answer to %v", text, wantID)
		}
	}
	ask(initializeBody, 1)
	ask(`{"jsonrpc":"2.0","method":"notifications/initialized"}`, 0)
	ask(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"probe_echo","arguments":{"token":"x"}}}`, 2)
	_ = stdinWrite.Close()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the server did not end when stdin closed")
	}
	restore()
	_ = stdoutWrite.Close()
	if rest, _ := io.ReadAll(answers); len(rest) != 0 {
		t.Errorf("stdout holds more than the answers: %q", rest)
	}
	_ = stderr.Close()
	if written, err := os.ReadFile(stderrPath); err != nil || string(written) != startLine("")+"\n" {
		t.Errorf("stderr holds %q, %v", written, err)
	}
}
