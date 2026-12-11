package scripted

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// ModelID is the model the scripted model says it is. Clients that check the
// id against a list of their own are configured with one they know; the model
// answers to any.
const ModelID = "scripted-model"

// Request is one request a client sent the model, as the log keeps it.
type Request struct {
	Time      time.Time `json:"time"`
	Wire      string    `json:"wire"`
	Path      string    `json:"path"`
	UserAgent string    `json:"user_agent,omitempty"`
	Stream    bool      `json:"stream"`
	Tools     []string  `json:"tools"`
	// Deferred are the tools the client said it holds back behind its search
	// tool, by the names it offers them under once loaded.
	Deferred []string `json:"deferred,omitempty"`
	CodeMode bool     `json:"code_mode,omitempty"`
	Said     string   `json:"said,omitempty"`
	// Result is the tool result this request carried back to the model, as
	// the client put it: text, or the JSON of content blocks.
	Result string `json:"result,omitempty"`
	// Call is the tool the model called in its answer, empty for text.
	Call      string `json:"call,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Text      string `json:"text,omitempty"`
}

// Model serves the three wires and keeps every request.
type Model struct {
	// Server is the name the client was given for the MCP server under test.
	Server string
	// Log, when set, receives every request as one JSON line.
	Log io.Writer

	mu       sync.Mutex
	requests []Request
	ids      atomic.Int64
}

// Requests is every request so far, oldest first.
func (m *Model) Requests() []Request {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Request(nil), m.requests...)
}

func (m *Model) keep(r Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r.Time = time.Now().UTC()
	m.requests = append(m.requests, r)
	if m.Log != nil {
		line, _ := json.Marshal(r)
		_, _ = m.Log.Write(append(line, '\n'))
		if file, ok := m.Log.(*os.File); ok {
			_ = file.Sync()
		}
	}
}

func (m *Model) id(prefix string) string { return fmt.Sprintf("%s_%d", prefix, m.ids.Add(1)) }

// Handler serves every wire, with and without /v1, as clients differ on
// whether their configured address includes it.
func (m *Model) Handler() http.Handler {
	mux := http.NewServeMux()
	for _, prefix := range []string{"", "/v1"} {
		mux.HandleFunc("GET "+prefix+"/models", m.models)
		mux.HandleFunc("POST "+prefix+"/chat/completions", m.chat)
		mux.HandleFunc("POST "+prefix+"/messages", m.messages)
		mux.HandleFunc("POST "+prefix+"/messages/count_tokens", m.countTokens)
		mux.HandleFunc("POST "+prefix+"/responses", m.responses)
	}
	mux.HandleFunc("GET /_requests", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, m.Requests()) })
	return mux
}

// models answers in a shape each wire's clients accept: OpenAI's list,
// Anthropic's, and Codex's catalog.
func (m *Model) models(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{
		"object":   "list",
		"data":     []map[string]any{{"id": ModelID, "object": "model", "type": "model", "display_name": "Scripted model", "owned_by": "clienttests"}},
		"has_more": false,
		"models":   []any{},
	})
}

func (m *Model) countTokens(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	writeJSON(w, map[string]any{"input_tokens": len(body)/4 + 1})
}

// text is a message's content as text: a string, or the text of its parts.
func text(raw any) string {
	switch content := raw.(type) {
	case string:
		return content
	case []any:
		var parts []string
		for _, part := range content {
			if block, ok := part.(map[string]any); ok {
				if t, ok := block["text"].(string); ok {
					parts = append(parts, t)
				}
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func asString(raw any) string {
	if s, ok := raw.(string); ok {
		return s
	}
	encoded, _ := json.Marshal(raw)
	return string(encoded)
}

func lastScript(texts []string) string {
	for i := len(texts) - 1; i >= 0; i-- {
		if _, _, ok := Parse(texts[i]); ok {
			return texts[i]
		}
	}
	return ""
}

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

// sse writes server-sent events; named is false for OpenAI's unnamed events.
type sse struct {
	w     http.ResponseWriter
	named bool
}

func newSSE(w http.ResponseWriter, named bool) *sse {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	return &sse{w: w, named: named}
}

func (s *sse) send(event string, data any) {
	encoded, _ := json.Marshal(data)
	if s.named {
		_, _ = fmt.Fprintf(s.w, "event: %s\n", event)
	}
	_, _ = fmt.Fprintf(s.w, "data: %s\n\n", encoded)
	if flusher, ok := s.w.(http.Flusher); ok {
		flusher.Flush()
	}
}

func decode(w http.ResponseWriter, r *http.Request) (map[string]any, bool) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return nil, false
	}
	return body, true
}

func list(raw any) []map[string]any {
	items, _ := raw.([]any)
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func str(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

func jsonUnmarshal(s string, v any) error { return json.Unmarshal([]byte(s), v) }
