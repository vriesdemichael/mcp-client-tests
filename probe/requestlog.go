package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The request log is what a hosted probe writes about every HTTP request it
// gets, one JSON object a line, so that its maintainer can see why a client
// did not connect. It holds what a client did and never what a person said:
// no session id, no credential, no argument or result of a tool, no content
// of a resource (README.md, "The request log").

const (
	// exchangeHeader carries a request's number from the HTTP handler to the
	// server's middleware, which the SDK hands the request's header. The
	// handler sets it on every request, so a client cannot choose it.
	exchangeHeader = "X-Probe-Exchange"
	// sessionHeader is where a client and the server name a session. The log
	// holds a tag of its value and never the value.
	sessionHeader = "Mcp-Session-Id"
	// mostBody is the longest request body the log reads to describe its
	// messages. It is the longest body the server takes, so a longer one is
	// refused and not described.
	mostBody = mcp.DefaultMaxRequestBodyBytes
	// mostReason is how much of a refusal's text a line holds.
	mostReason = 512
	// mostText is how much of a header or a name a line holds.
	mostText = 256
	// mostExtensions is the longest extensions object of a client's
	// capabilities that a line holds whole.
	mostExtensions = 8 << 10
	// mostAnswer is how much of an answer a line holds under -log-bodies.
	mostAnswer = 1 << 20
	// malformedPayload starts the SDK's refusal of a body that is not
	// JSON-RPC, which goes on to repeat the body.
	malformedPayload = "malformed payload"
)

// requestLog writes the request log. A nil *requestLog logs nothing, which
// is what stdio and -quiet use.
type requestLog struct {
	log *slog.Logger
	// bodies is -log-bodies: lines hold the JSON-RPC bodies in full.
	bodies bool
	// last is the number of the last request, which tells a request's lines
	// apart.
	last atomic.Uint64
	// open holds the requests that have not ended, by their number as text.
	open sync.Map
}

// newRequestLog is a request log that writes to w.
func newRequestLog(w io.Writer, bodies bool) *requestLog {
	return &requestLog{log: slog.New(slog.NewJSONHandler(w, nil)), bodies: bodies}
}

// requestLogFor is the request log the flags ask for: one that writes to w
// when the server serves HTTP and -quiet is not set, and none over stdio,
// where stdout carries the protocol and stderr stays as quiet as it was.
func requestLogFor(addr string, quiet, bodies bool, w io.Writer) *requestLog {
	if addr == "" || quiet {
		return nil
	}
	return newRequestLog(w, bodies)
}

// sessionTag is a short, stable name for a session that does not give the
// session's id away: the start of the id's SHA-256.
func sessionTag(id string) string {
	if id == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:4])
}

// short cuts a text a client chose to what a line holds.
func short(s string) string {
	if len(s) <= mostText {
		return s
	}
	return strings.ToValidUTF8(s[:mostText], "") + "…"
}

// rpcMessage is what a line holds of one JSON-RPC message of a request's
// body, and of the server's answer to it.
type rpcMessage struct {
	// Kind is request, notification or response.
	Kind   string          `json:"kind"`
	Method string          `json:"method,omitempty"`
	ID     json.RawMessage `json:"id,omitempty"`

	// What initialize asks.
	ClientName    string          `json:"client_name,omitempty"`
	ClientVersion string          `json:"client_version,omitempty"`
	AskedVersion  string          `json:"asked_version,omitempty"`
	Capabilities  []string        `json:"capabilities,omitempty"`
	Extensions    json.RawMessage `json:"extensions,omitempty"`
	// ExtensionNames stands in for Extensions when the object is too long.
	ExtensionNames []string `json:"extension_names,omitempty"`

	// Tool is the tool that tools/call names, and URI the resource that
	// resources/read names.
	Tool string `json:"tool,omitempty"`
	URI  string `json:"uri,omitempty"`

	// What the server answered, from the server's own middleware. Handled is
	// false for a message the server refused before it reached a method.
	Handled           bool    `json:"handled"`
	HandledMS         float64 `json:"handled_ms,omitempty"`
	NegotiatedVersion string  `json:"negotiated_version,omitempty"`
	IsError           *bool   `json:"is_error,omitempty"`
	ErrorCode         *int64  `json:"error_code,omitempty"`
	ErrorMessage      string  `json:"error_message,omitempty"`
}

// exchange is one HTTP request while it is open.
type exchange struct {
	n uint64

	mu      sync.Mutex
	session string
	rpc     []*rpcMessage
	// ended is set once the request's line is written, so that a method that
	// ends later gets a line of its own.
	ended bool
}

// parseRPC describes the JSON-RPC messages of a request's body. The error
// says why a body is not JSON or not JSON-RPC, and holds none of the body.
func parseRPC(body []byte) ([]*rpcMessage, error) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 {
		return nil, errors.New("the body is empty")
	}
	var raws []json.RawMessage
	if body[0] == '[' {
		if err := json.Unmarshal(body, &raws); err != nil {
			return nil, fmt.Errorf("not valid JSON: %w", err)
		}
		if len(raws) == 0 {
			return nil, errors.New("not JSON-RPC: an empty batch")
		}
	} else {
		raws = []json.RawMessage{body}
	}
	var messages []*rpcMessage
	for _, raw := range raws {
		var wire struct {
			JSONRPC string          `json:"jsonrpc"`
			Method  *string         `json:"method"`
			ID      json.RawMessage `json:"id"`
			Params  json.RawMessage `json:"params"`
			Result  json.RawMessage `json:"result"`
			Error   *struct {
				Code    int64  `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if err := json.Unmarshal(raw, &wire); err != nil {
			var syntax *json.SyntaxError
			if errors.As(err, &syntax) {
				return nil, fmt.Errorf("not valid JSON: %w", err)
			}
			return nil, fmt.Errorf("not JSON-RPC: %w", err)
		}
		if wire.JSONRPC != "2.0" {
			return nil, errors.New(`not JSON-RPC: no "jsonrpc": "2.0"`)
		}
		message := &rpcMessage{ID: rpcID(wire.ID)}
		switch {
		case wire.Method != nil && message.ID != nil:
			message.Kind = "request"
		case wire.Method != nil:
			message.Kind = "notification"
		case wire.Result != nil || wire.Error != nil:
			message.Kind = "response"
			if wire.Error != nil {
				message.ErrorCode = &wire.Error.Code
				message.ErrorMessage = short(wire.Error.Message)
			}
		default:
			return nil, errors.New("not JSON-RPC: neither a method nor a result nor an error")
		}
		if wire.Method != nil {
			message.Method = short(*wire.Method)
			describeParams(message, wire.Params)
		}
		messages = append(messages, message)
	}
	return messages, nil
}

// rpcID is a message's id as it was sent, when it is a number or a short
// string, and nil when the message has none.
func rpcID(raw json.RawMessage) json.RawMessage {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || len(raw) > 64 || string(raw) == "null" {
		return nil
	}
	if first := raw[0]; first != '"' && first != '-' && (first < '0' || first > '9') {
		return nil
	}
	return raw
}

// describeParams takes from a message's params the few facts the log
// holds: who a client is and what it can do, which tool it calls and which
// resource it reads. It takes no argument of a tool.
func describeParams(message *rpcMessage, params json.RawMessage) {
	switch message.Method {
	case "initialize":
		var asked struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
			Capabilities map[string]json.RawMessage `json:"capabilities"`
		}
		if json.Unmarshal(params, &asked) != nil {
			return
		}
		message.ClientName = short(asked.ClientInfo.Name)
		message.ClientVersion = short(asked.ClientInfo.Version)
		message.AskedVersion = short(asked.ProtocolVersion)
		message.Capabilities = names(asked.Capabilities)
		extensions, ok := asked.Capabilities["extensions"]
		if !ok {
			return
		}
		var compact bytes.Buffer
		if json.Compact(&compact, extensions) == nil && compact.Len() <= mostExtensions {
			message.Extensions = compact.Bytes()
			return
		}
		var byName map[string]json.RawMessage
		if json.Unmarshal(extensions, &byName) == nil {
			message.ExtensionNames = names(byName)
		}
	case "tools/call":
		var asked struct {
			Name string `json:"name"`
		}
		if json.Unmarshal(params, &asked) == nil {
			message.Tool = short(asked.Name)
		}
	case "resources/read":
		var asked struct {
			URI string `json:"uri"`
		}
		if json.Unmarshal(params, &asked) == nil {
			message.URI = short(asked.URI)
		}
	}
}

// names are an object's names, in order and cut to what a line holds.
func names(object map[string]json.RawMessage) []string {
	list := make([]string, 0, len(object))
	for name := range object {
		list = append(list, short(name))
	}
	sort.Strings(list)
	return list
}

// recorder is the ResponseWriter a logged request writes to. It counts what
// is written, keeps the text of a refusal, and counts an event stream's
// events. It flushes as the writer below it does, and Unwrap gives that
// writer to an http.ResponseController.
type recorder struct {
	http.ResponseWriter
	// opened is called once, when an event stream's header is written.
	opened func()
	// keep is how much of the answer to keep, for -log-bodies.
	keep int

	mu       sync.Mutex
	status   int
	bytes    int64
	stream   bool
	events   int
	comments int
	reason   []byte
	answer   []byte
	// What the event counter has seen of the block it is in.
	lineStart, sawField, sawComment bool
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

func (r *recorder) Flush() {
	_ = http.NewResponseController(r.ResponseWriter).Flush()
}

func (r *recorder) WriteHeader(status int) {
	r.header(status)
	r.ResponseWriter.WriteHeader(status)
}

// header records the status the first time a final one is written.
func (r *recorder) header(status int) {
	if status < 200 && status != http.StatusSwitchingProtocols {
		return
	}
	r.mu.Lock()
	if r.status != 0 {
		r.mu.Unlock()
		return
	}
	r.status = status
	r.lineStart = true
	r.stream = status == http.StatusOK && mediaType(r.Header().Get("Content-Type")) == "text/event-stream"
	stream := r.stream
	r.mu.Unlock()
	if stream && r.opened != nil {
		r.opened()
	}
}

func (r *recorder) Write(p []byte) (int, error) {
	r.header(http.StatusOK)
	n, err := r.ResponseWriter.Write(p)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bytes += int64(n)
	written := p[:n]
	if r.status >= 400 && len(r.reason) < mostReason {
		r.reason = append(r.reason, written[:min(len(written), mostReason-len(r.reason))]...)
	}
	if len(r.answer) < r.keep {
		r.answer = append(r.answer, written[:min(len(written), r.keep-len(r.answer))]...)
	}
	if r.stream {
		r.count(written)
	}
	return n, err
}

// count counts the events of a stream: a block of lines that an empty line
// ends is an event when it holds a field, and a comment when it holds only
// lines that start with a colon, as the server's keep-alive does.
func (r *recorder) count(p []byte) {
	for _, c := range p {
		switch {
		case c == '\r':
		case c == '\n' && r.lineStart:
			if r.sawField {
				r.events++
			} else if r.sawComment {
				r.comments++
			}
			r.sawField, r.sawComment = false, false
		case c == '\n':
			r.lineStart = true
		case r.lineStart:
			if c == ':' {
				r.sawComment = true
			} else {
				r.sawField = true
			}
			r.lineStart = false
		}
	}
}

// mediaType is a Content-Type without its parameters, in lower case.
func mediaType(value string) string {
	base, _, _ := strings.Cut(value, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// clientAddress is the address a request came from: the first one a reverse
// proxy gives in X-Forwarded-For, else the connection's own.
func clientAddress(r *http.Request) string {
	if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
		first, _, _ := strings.Cut(forwarded, ",")
		return short(strings.TrimSpace(first))
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// describesBody says whether the log reads a request's body: a POST, but
// not one to the pages' own addresses under /probe/, where a body is a
// report of the client check and not a JSON-RPC message.
func describesBody(r *http.Request) bool {
	return r.Method == http.MethodPost && !strings.HasPrefix(r.URL.Path, "/probe/")
}

// wrap logs every request that next serves.
func (l *requestLog) wrap(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ex := &exchange{n: l.last.Add(1), session: sessionTag(r.Header.Get(sessionHeader))}
		key := strconv.FormatUint(ex.n, 10)
		// Read the client's facts before the header gets the request's number.
		facts := requestFacts(r, ex)
		r.Header.Set(exchangeHeader, key)
		l.open.Store(key, ex)
		defer l.open.Delete(key)

		var body []byte
		var bodyError string
		if describesBody(r) {
			var err error
			body, err = io.ReadAll(io.LimitReader(r.Body, mostBody+1))
			r.Body = struct {
				io.Reader
				io.Closer
			}{io.MultiReader(bytes.NewReader(body), r.Body), r.Body}
			switch {
			case err != nil:
				bodyError = "reading the body: " + err.Error()
			case len(body) > mostBody:
				bodyError = fmt.Sprintf("the body is longer than %d bytes", mostBody)
			default:
				ex.rpc, err = parseRPC(body)
				if err != nil {
					bodyError = err.Error()
				}
			}
		}

		rec := &recorder{ResponseWriter: w}
		if l.bodies && r.URL.Path == "/mcp" {
			rec.keep = mostAnswer
		}
		opening := []slog.Attr{
			slog.Uint64("n", ex.n),
			slog.String("method", short(r.Method)),
			slog.String("path", short(r.URL.Path)),
			slog.String("client", clientAddress(r)),
			slog.String("user_agent", short(r.Header.Get("User-Agent"))),
		}
		rec.opened = func() {
			attrs := append(opening, l.sessionOf(ex, r, rec)...)
			if methods := ex.methods(); len(methods) > 0 {
				attrs = append(attrs, slog.Any("rpc_methods", methods))
			}
			l.log.LogAttrs(context.WithoutCancel(r.Context()), slog.LevelInfo, "stream opened", attrs...)
		}
		next.ServeHTTP(rec, r)

		rec.mu.Lock()
		status, written, stream := rec.status, rec.bytes, rec.stream
		events, comments := rec.events, rec.comments
		reason, answer := strings.TrimSpace(string(rec.reason)), string(rec.answer)
		rec.mu.Unlock()
		// The SDK ends this refusal with the body it could not read.
		if cut, _, found := strings.Cut(reason, malformedPayload+":"); found && cut == "" && !l.bodies {
			reason = malformedPayload
		}
		if status == 0 {
			// The handler wrote nothing, which net/http answers with 200.
			status = http.StatusOK
		}

		attrs := append(facts,
			slog.Int("status", status),
			slog.Float64("duration_ms", milliseconds(time.Since(start))),
			slog.Int64("bytes", written),
		)
		attrs = append(attrs, l.sessionOf(ex, r, rec)...)
		if r.Header.Get(sessionHeader) != "" && status == http.StatusNotFound && strings.HasPrefix(reason, "session not found") {
			attrs = append(attrs, slog.Bool("session_unknown", true))
		}
		if describesBody(r) {
			attrs = append(attrs, slog.Int("body_bytes", len(body)))
		}
		if bodyError != "" {
			attrs = append(attrs, slog.String("body_error", bodyError))
		}
		ex.mu.Lock()
		ex.ended = true
		attrs = append(attrs, ex.describedLocked()...)
		ex.mu.Unlock()
		if content := mediaType(rec.Header().Get("Content-Type")); content != "" {
			attrs = append(attrs, slog.String("answer", answerKind(content)))
		}
		if stream {
			ended := "server"
			if r.Context().Err() != nil {
				ended = "client"
			}
			attrs = append(attrs, slog.Group("stream",
				slog.Int("events", events), slog.Int("comments", comments), slog.String("ended_by", ended)))
		}
		if status >= 400 && reason != "" {
			attrs = append(attrs, slog.String("reason", strings.ToValidUTF8(reason, "")))
		}
		if l.bodies {
			if describesBody(r) {
				attrs = append(attrs, slog.String("request_body", string(body)))
			}
			if answer != "" {
				attrs = append(attrs, slog.String("answer_body", strings.ToValidUTF8(answer, "")))
			}
		}
		level := slog.LevelInfo
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		}
		l.log.LogAttrs(context.WithoutCancel(r.Context()), level, "request", attrs...)
	})
}

// answerKind names how an answer went out: as JSON, as an event stream, or
// as another type, which it gives as it is.
func answerKind(content string) string {
	switch content {
	case "application/json":
		return "json"
	case "text/event-stream":
		return "event-stream"
	}
	return short(content)
}

func milliseconds(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000
}

// requestFacts are what a line says of a request before it is answered. A
// query is given by the names of its parameters, because a value may be a
// session id or a credential.
func requestFacts(r *http.Request, ex *exchange) []slog.Attr {
	attrs := []slog.Attr{
		slog.Uint64("n", ex.n),
		slog.String("method", short(r.Method)),
		slog.String("path", short(r.URL.Path)),
	}
	if query := r.URL.Query(); len(query) > 0 {
		keys := make([]string, 0, len(query))
		for key := range query {
			keys = append(keys, short(key))
		}
		sort.Strings(keys)
		attrs = append(attrs, slog.Any("query_names", keys))
	}
	attrs = append(attrs, slog.String("proto", r.Proto), slog.String("client", clientAddress(r)))
	for _, header := range []struct{ key, name string }{
		{"user_agent", "User-Agent"},
		{"origin", "Origin"},
		{"accept", "Accept"},
		{"content_type", "Content-Type"},
		{"mcp_protocol_version", "Mcp-Protocol-Version"},
	} {
		if value := strings.Join(r.Header.Values(header.name), ", "); value != "" {
			attrs = append(attrs, slog.String(header.key, short(value)))
		}
	}
	if r.Header.Get("Last-Event-ID") != "" {
		attrs = append(attrs, slog.Bool("resumes", true))
	}
	return attrs
}

// sessionOf is the tag of a request's session: the one the client named,
// or the one the server gave in its answer to initialize, which a line
// marks as new.
func (l *requestLog) sessionOf(ex *exchange, r *http.Request, rec *recorder) []slog.Attr {
	if tag := sessionTag(r.Header.Get(sessionHeader)); tag != "" {
		return []slog.Attr{slog.String("session", tag)}
	}
	if tag := sessionTag(rec.Header().Get(sessionHeader)); tag != "" {
		ex.mu.Lock()
		ex.session = tag
		ex.mu.Unlock()
		return []slog.Attr{slog.String("session", tag), slog.Bool("session_new", true)}
	}
	return nil
}

// methods are the methods of a request's messages.
func (ex *exchange) methods() []string {
	ex.mu.Lock()
	defer ex.mu.Unlock()
	var methods []string
	for _, message := range ex.rpc {
		if message.Method != "" {
			methods = append(methods, message.Method)
		}
	}
	return methods
}

// describedLocked are a request's messages as a line holds them.
func (ex *exchange) describedLocked() []slog.Attr {
	if len(ex.rpc) == 0 {
		return nil
	}
	messages := make([]rpcMessage, len(ex.rpc))
	for i, message := range ex.rpc {
		messages[i] = *message
	}
	return []slog.Attr{slog.Any("rpc", messages)}
}

// observe adds the log's middleware to a server: what the server answered
// to each message it handled, and each message it sent to the client.
func (l *requestLog) observe(server *mcp.Server) {
	if l == nil {
		return
	}
	server.AddReceivingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			start := time.Now()
			result, err := next(ctx, method, req)
			l.handled(method, req, result, err, time.Since(start))
			return result, err
		}
	})
	server.AddSendingMiddleware(func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (mcp.Result, error) {
			start := time.Now()
			result, err := next(ctx, method, req)
			attrs := []slog.Attr{slog.String("method", method)}
			if session := req.GetSession(); session != nil {
				attrs = append(attrs, slog.String("session", sessionTag(session.ID())))
			}
			attrs = append(attrs, slog.Float64("duration_ms", milliseconds(time.Since(start))))
			level := slog.LevelInfo
			if err != nil {
				level = slog.LevelWarn
				attrs = append(attrs, slog.String("error", short(err.Error())))
			}
			l.log.LogAttrs(context.WithoutCancel(ctx), level, "server sent", attrs...)
			return result, err
		}
	})
}

// handled notes what the server answered to a message on the message's
// request, which the request's line then holds. A message whose request
// has ended, because the client went away or the message was a
// notification, gets a line of its own.
func (l *requestLog) handled(method string, req mcp.Request, result mcp.Result, err error, took time.Duration) {
	outcome := rpcMessage{Method: method, Handled: true, HandledMS: milliseconds(took)}
	switch result := result.(type) {
	case *mcp.InitializeResult:
		if result != nil {
			outcome.NegotiatedVersion = result.ProtocolVersion
		}
	case *mcp.CallToolResult:
		if result != nil {
			outcome.IsError = &result.IsError
		}
	}
	if err != nil {
		var code int64
		message := err.Error()
		var wire *jsonrpc.Error
		if errors.As(err, &wire) {
			code, message = wire.Code, wire.Message
		}
		outcome.ErrorCode = &code
		// An error of tools/call may repeat an argument, so its text stays out.
		if method != "tools/call" {
			outcome.ErrorMessage = short(message)
		}
	}
	id := ""
	if raw := req.GetID(); raw.IsValid() {
		encoded, _ := json.Marshal(raw.Raw()) //nolint:errchkjson // a string or a number
		id = string(encoded)
	}

	var ex *exchange
	if extra := req.GetExtra(); extra != nil && extra.Header != nil {
		if found, ok := l.open.Load(extra.Header.Get(exchangeHeader)); ok {
			ex, _ = found.(*exchange)
		}
	}
	if ex != nil {
		ex.mu.Lock()
		if !ex.ended {
			for _, message := range ex.rpc {
				if message.Handled || message.Method != method || string(message.ID) != id {
					continue
				}
				message.Handled, message.HandledMS = true, outcome.HandledMS
				message.NegotiatedVersion, message.IsError = outcome.NegotiatedVersion, outcome.IsError
				message.ErrorCode, message.ErrorMessage = outcome.ErrorCode, outcome.ErrorMessage
				ex.mu.Unlock()
				return
			}
		}
		ex.mu.Unlock()
	}

	// The request's line is written, or there is none to find.
	attrs := []slog.Attr{slog.String("method", method)}
	if id != "" {
		attrs = append(attrs, slog.Any("id", json.RawMessage(id)))
	}
	if session := req.GetSession(); session != nil && session.ID() != "" {
		attrs = append(attrs, slog.String("session", sessionTag(session.ID())))
	}
	if ex != nil {
		attrs = append(attrs, slog.Uint64("n", ex.n))
	}
	attrs = append(attrs, slog.Float64("handled_ms", outcome.HandledMS))
	if outcome.NegotiatedVersion != "" {
		attrs = append(attrs, slog.String("negotiated_version", outcome.NegotiatedVersion))
	}
	if outcome.IsError != nil {
		attrs = append(attrs, slog.Bool("is_error", *outcome.IsError))
	}
	level := slog.LevelInfo
	if outcome.ErrorCode != nil {
		level = slog.LevelWarn
		attrs = append(attrs, slog.Int64("error_code", *outcome.ErrorCode))
		if outcome.ErrorMessage != "" {
			attrs = append(attrs, slog.String("error_message", outcome.ErrorMessage))
		}
	}
	l.log.LogAttrs(context.Background(), level, "handled", attrs...)
}

// sdkLogger is the logger the SDK writes its own events to, such as a
// session that connected or closed. The SDK names a session by its id, which
// the handler below turns into the session's tag.
func (l *requestLog) sdkLogger() *slog.Logger {
	if l == nil {
		return nil
	}
	return slog.New(sdkHandler{l.log.Handler()})
}

// sdkHandler passes the SDK's records on, marked as the SDK's, with a
// session's tag in place of its id.
type sdkHandler struct{ next slog.Handler }

func (h sdkHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h sdkHandler) Handle(ctx context.Context, record slog.Record) error {
	out := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	out.AddAttrs(slog.String("from", "sdk"))
	record.Attrs(func(attr slog.Attr) bool {
		out.AddAttrs(withoutSessionID(attr))
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h sdkHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	safe := make([]slog.Attr, len(attrs))
	for i, attr := range attrs {
		safe[i] = withoutSessionID(attr)
	}
	return sdkHandler{h.next.WithAttrs(safe)}
}

func (h sdkHandler) WithGroup(name string) slog.Handler {
	return sdkHandler{h.next.WithGroup(name)}
}

// withoutSessionID is an attribute of the SDK's, with a session's tag where
// the SDK gave its id.
func withoutSessionID(attr slog.Attr) slog.Attr {
	if strings.Contains(strings.ToLower(attr.Key), "session") {
		return slog.String("session", sessionTag(attr.Value.String()))
	}
	return attr
}

// started writes the line that says what the server serves.
func (l *requestLog) started(addr, listed string, guided bool) {
	if l == nil {
		return
	}
	attrs := []slog.Attr{slog.String("addr", addr), slog.String("mcp", "/mcp"), slog.String("page_build", build())}
	// The release the image was published as, or the module's version when
	// the probe was installed as a module; a build from source has neither.
	released := version
	info, ok := debug.ReadBuildInfo()
	if released == "" && ok && info.Main.Version != "(devel)" {
		released = info.Main.Version
	}
	if released != "" {
		attrs = append(attrs, slog.String("version", released))
	}
	if ok {
		for _, setting := range info.Settings {
			if setting.Key == "vcs.revision" {
				attrs = append(attrs, slog.String("revision", setting.Value))
			}
		}
		for _, dep := range info.Deps {
			if dep.Path == "github.com/modelcontextprotocol/go-sdk" {
				attrs = append(attrs, slog.String("sdk", dep.Version))
			}
		}
		attrs = append(attrs, slog.String("go", info.GoVersion))
	}
	attrs = append(attrs,
		slog.String("listed", listed),
		slog.Bool("guided", guided),
		slog.Bool("log_bodies", l.bodies),
	)
	l.log.LogAttrs(context.Background(), slog.LevelInfo, "start", attrs...)
}
