package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// connect is a client session with the server over stdio's stand-in, an
// in-memory pipe, or over streamable HTTP.
func connect(t *testing.T, overHTTP bool) *mcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	var transport mcp.Transport
	if overHTTP {
		web := httptest.NewServer(httpHandler())
		t.Cleanup(web.Close)
		transport = &mcp.StreamableClientTransport{Endpoint: web.URL + "/mcp"}
	} else {
		serverEnd, clientEnd := mcp.NewInMemoryTransports()
		if _, err := newServer().Connect(ctx, serverEnd, nil); err != nil {
			t.Fatal(err)
		}
		transport = clientEnd
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(ctx, transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func TestServer(t *testing.T) {
	for _, overHTTP := range []bool{false, true} {
		name := "stdio"
		if overHTTP {
			name = "http"
		}
		t.Run(name, func(t *testing.T) {
			session := connect(t, overHTTP)
			t.Run("tools name the card where the scenarios expect it", func(t *testing.T) { checkTools(t, session) })
			t.Run("results carry the structuredContent the scenarios expect", func(t *testing.T) { checkResults(t, session) })
			t.Run("the card's page is an MCP Apps view", func(t *testing.T) { checkPage(t, session) })
		})
	}
}

func checkTools(t *testing.T, session *mcp.ClientSession) {
	listed, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ui := map[string]any{}
	for _, tool := range listed.Tools {
		ui[tool.Name] = tool.Meta["ui"]
	}
	want := map[string]any{
		"add":         nil,
		"greet":       map[string]any{"resourceUri": cardURI},
		"greet_again": map[string]any{"resourceUri": cardURI, "visibility": []any{"app"}},
	}
	if got, wanted := asJSON(t, ui), asJSON(t, want); got != wanted {
		t.Errorf("the tools' _meta.ui are %s, want %s", got, wanted)
	}
}

func checkResults(t *testing.T, session *mcp.ClientSession) {
	for _, c := range []struct {
		tool      string
		arguments map[string]any
		text      string
		structure string
	}{
		{"add", map[string]any{"a": 2, "b": 3}, "2 + 3 = 5", `{"sum":5}`},
		{"greet", map[string]any{"name": "Ada"}, "Hello, Ada!", `{"greeting":"Hello, Ada!","name":"Ada"}`},
		{"greet_again", map[string]any{"name": "Ada"}, "Hello again, Ada!", `{"greeting":"Hello again, Ada!","name":"Ada"}`},
	} {
		result, err := session.CallTool(context.Background(), &mcp.CallToolParams{Name: c.tool, Arguments: c.arguments})
		if err != nil {
			t.Fatal(err)
		}
		if result.IsError || len(result.Content) != 1 || result.Content[0].(*mcp.TextContent).Text != c.text {
			t.Errorf("%s answered %s, want the text %q", c.tool, asJSON(t, result), c.text)
		}
		if got := asJSON(t, result.StructuredContent); got != c.structure {
			t.Errorf("%s's structuredContent is %s, want %s", c.tool, got, c.structure)
		}
	}
}

func checkPage(t *testing.T, session *mcp.ClientSession) {
	read, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: cardURI})
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Contents) != 1 || read.Contents[0].MIMEType != viewMIMEType {
		t.Fatalf("the page reads as %s, want one %s", asJSON(t, read), viewMIMEType)
	}
	// What the scenarios read and press: the card's first line, its button,
	// and the tool the button calls.
	for _, want := range []string{"<h1>Example greeting card</h1>", `"Greet again"`, `name: "greet_again"`} {
		if !strings.Contains(read.Contents[0].Text, want) {
			t.Errorf("the page lacks %s", want)
		}
	}
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	encoded, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}
