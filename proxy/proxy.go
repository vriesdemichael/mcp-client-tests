// Package proxy passes a client's HTTP requests on to an MCP server that
// serves over HTTP (the Streamable HTTP transport) and logs every message
// both ways in the tap's format, so the record reads an HTTP server's
// traffic as it reads a stdio server's.
//
// A request's messages are the JSON-RPC message or array in its body. An
// answer's messages are its JSON body, or the data of each event of its
// event stream, logged as each event passes. Each message is logged with
// the MCP session it belongs to (the Mcp-Session-Id header) and the
// proxy's number for the HTTP request it travelled in.
package proxy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/vriesdemichael/mcp-client-tests/tap"
)

// SessionHeader is the header in which a server names the MCP session.
const SessionHeader = "Mcp-Session-Id"

// Proxy is an http.Handler that passes each request on to Target and its
// answer back, logging the MCP messages of both.
type Proxy struct {
	// Target is the server's MCP endpoint. A request for Path goes to it,
	// with the request's query added to Target's own. A request for any
	// other path goes to that path at Target's scheme and host, as a
	// client's discovery requests do.
	Target *url.URL
	// Path is the endpoint's path on the proxy, such as /mcp.
	Path string
	// Headers are set on every request passed on, over the client's own,
	// such as the Authorization a server needs.
	Headers http.Header
	// Log receives every message; a nil Log logs nothing.
	Log *tap.Log
	// WaitFor is how long a request waits for the server to listen when
	// nothing does yet: the client can start before the server.
	WaitFor time.Duration

	requests atomic.Int64
	reverse  *httputil.ReverseProxy
}

// New is a proxy to target, served at path.
func New(target *url.URL, path string, headers http.Header, log *tap.Log, waitFor time.Duration) *Proxy {
	p := &Proxy{Target: target, Path: path, Headers: headers, Log: log, WaitFor: waitFor}
	// The proxy is the client's direct line to the server: a proxy from the
	// environment, such as one that Docker passes into containers, would
	// stand between them.
	transport := http.DefaultTransport.(*http.Transport).Clone() //nolint:errcheck,forcetypeassert // the standard library's own transport
	transport.Proxy = nil
	p.reverse = &httputil.ReverseProxy{
		Rewrite:        p.rewrite,
		Transport:      waitingTransport{next: transport, waitFor: waitFor},
		FlushInterval:  -1,
		ModifyResponse: p.answered,
		ErrorHandler:   p.failed,
	}
	return p
}

// exchange is what the proxy keeps of one HTTP request until it is answered.
type exchange struct {
	number  int
	session string
	body    []byte
	// unlogged are the request's messages when the request names no
	// session: they are logged once the answer names the session.
	unlogged [][]byte
}

type exchangeKey struct{}

// ServeHTTP passes r on and its answer back.
func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	e := &exchange{number: int(p.requests.Add(1)), session: r.Header.Get(SessionHeader)}
	if r.Body != nil && r.Body != http.NoBody {
		body, err := io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			http.Error(w, "reading the request: "+err.Error(), http.StatusBadRequest)
			return
		}
		e.body = body
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
	}
	// A request is logged before it is passed on, so it comes before its
	// answer in the log. One that names no session waits for the answer,
	// which names it, so a session's first request, initialize, is logged
	// as the session's.
	messages := split(e.body)
	if e.session == "" {
		e.unlogged = messages
	} else {
		p.logAll(e.session, e.number, "client", messages)
	}
	p.reverse.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), exchangeKey{}, e)))
}

// rewrite points the request at the server, with the headers it is given.
func (p *Proxy) rewrite(r *httputil.ProxyRequest) {
	target := *p.Target
	if r.In.URL.Path == p.Path {
		target.RawQuery = joinQuery(p.Target.RawQuery, r.In.URL.RawQuery)
	} else {
		target.Path, target.RawPath, target.RawQuery = r.In.URL.Path, r.In.URL.RawPath, r.In.URL.RawQuery
	}
	r.Out.URL = &target
	r.Out.Host = ""
	for name, values := range p.Headers {
		r.Out.Header[name] = values
	}
}

func joinQuery(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	default:
		return a + "&" + b
	}
}

// answered logs the request if it waited for its session, and has the
// answer's messages logged as they pass.
func (p *Proxy) answered(response *http.Response) error {
	e, _ := response.Request.Context().Value(exchangeKey{}).(*exchange)
	if e == nil {
		return nil
	}
	session := e.session
	if session == "" {
		session = response.Header.Get(SessionHeader)
	}
	p.logAll(session, e.number, "client", e.unlogged)
	e.unlogged = nil
	if response.Body == nil || response.Body == http.NoBody {
		return nil
	}
	seen := func(message []byte) { p.logAll(session, e.number, "server", split(message)) }
	mediaType, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if mediaType == "text/event-stream" {
		response.Body = &eventStream{body: response.Body, seen: seen}
	} else {
		response.Body = &whole{body: response.Body, seen: seen}
	}
	return nil
}

// failed answers a request the server never answered, and logs it if it
// waited for its session.
func (p *Proxy) failed(w http.ResponseWriter, r *http.Request, err error) {
	if e, _ := r.Context().Value(exchangeKey{}).(*exchange); e != nil {
		p.logAll(e.session, e.number, "client", e.unlogged)
		e.unlogged = nil
	}
	if errors.Is(err, context.Canceled) {
		return
	}
	http.Error(w, "the proxy could not reach the MCP server: "+err.Error(), http.StatusBadGateway)
}

func (p *Proxy) logAll(session string, number int, from string, messages [][]byte) {
	for _, message := range messages {
		p.Log.HTTP(session, number, from, message)
	}
}

// split is the messages a body holds: each of a JSON array's elements, the
// body itself otherwise. An empty body holds none.
func split(body []byte) [][]byte {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil
	}
	if body[0] == '[' {
		var batch []json.RawMessage
		if json.Unmarshal(body, &batch) == nil {
			out := make([][]byte, 0, len(batch))
			for _, message := range batch {
				out = append(out, message)
			}
			return out
		}
	}
	return [][]byte{body}
}

// whole passes a body on and hands it to seen once it has all passed.
type whole struct {
	body io.ReadCloser
	seen func([]byte)
	read bytes.Buffer
	done bool
}

func (w *whole) Read(p []byte) (int, error) {
	n, err := w.body.Read(p)
	w.read.Write(p[:n])
	if err == io.EOF && !w.done {
		w.done = true
		w.seen(w.read.Bytes())
	}
	return n, err
}

func (w *whole) Close() error { return w.body.Close() }

// eventStream passes an event stream on and hands the data of each event
// to seen as soon as the event has passed: a line "data: ..." adds to the
// event's data, and an empty line ends the event. An event without data,
// such as one that only gives an id to resume from, is not handed on.
type eventStream struct {
	body    io.ReadCloser
	seen    func([]byte)
	line    []byte
	data    [][]byte
	hasData bool
	lastCR  bool
}

func (s *eventStream) Read(p []byte) (int, error) {
	n, err := s.body.Read(p)
	for _, b := range p[:n] {
		// A line ends at "\n", "\r" or "\r\n".
		if b == '\n' && s.lastCR {
			s.lastCR = false
			continue
		}
		s.lastCR = b == '\r'
		if b == '\n' || b == '\r' {
			s.endLine()
			continue
		}
		s.line = append(s.line, b)
	}
	return n, err
}

func (s *eventStream) endLine() {
	line := s.line
	s.line = s.line[:0]
	if len(line) == 0 {
		if s.hasData {
			s.seen(bytes.Join(s.data, []byte("\n")))
		}
		s.data, s.hasData = nil, false
		return
	}
	field, value, _ := bytes.Cut(line, []byte(":"))
	if string(field) != "data" {
		return
	}
	value = bytes.TrimPrefix(value, []byte(" "))
	s.data = append(s.data, append([]byte(nil), value...))
	s.hasData = true
}

func (s *eventStream) Close() error { return s.body.Close() }

// waitingTransport sends a request again while nothing listens at the
// server's address, until waitFor has passed: a refused connection
// reached no server, so sending again cannot repeat a message.
type waitingTransport struct {
	next    http.RoundTripper
	waitFor time.Duration
}

func (t waitingTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if e, _ := r.Context().Value(exchangeKey{}).(*exchange); e != nil {
		body = e.body
	}
	deadline := time.Now().Add(t.waitFor)
	for {
		if body != nil {
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		response, err := t.next.RoundTrip(r)
		var dial *net.OpError
		if err == nil || !errors.As(err, &dial) || dial.Op != "dial" || time.Now().After(deadline) {
			if err != nil && errors.As(err, &dial) && dial.Op == "dial" {
				err = fmt.Errorf("nothing listened at %s within %s: %w", r.URL.Host, t.waitFor, err)
			}
			return response, err
		}
		select {
		case <-r.Context().Done():
			return nil, r.Context().Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}
