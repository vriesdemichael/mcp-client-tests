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
	return connectWith(t, overHTTP, nil)
}

// connectWith is connect for a client with options, such as one that
// answers questions.
func connectWith(t *testing.T, overHTTP bool, options *mcp.ClientOptions) *mcp.ClientSession {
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
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, options).Connect(ctx, transport, nil)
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
		"sign":        nil,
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

func TestSignAsksThePersonAndGivesTheirAnswer(t *testing.T) {
	for _, overHTTP := range []bool{false, true} {
		for _, action := range []string{"accept", "decline"} {
			asked := ""
			answers := &mcp.ClientOptions{ElicitationHandler: func(_ context.Context, req *mcp.ElicitRequest) (*mcp.ElicitResult, error) {
				asked = req.Params.Message
				answer := &mcp.ElicitResult{Action: action}
				if action == "accept" {
					answer.Content = map[string]any{"name": "Ada", "agree": true}
				}
				return answer, nil
			}}
			result, err := connectWith(t, overHTTP, answers).CallTool(context.Background(), &mcp.CallToolParams{Name: "sign", Arguments: map[string]any{}})
			if err != nil {
				t.Fatal(err)
			}
			want := `{"action":"decline","agree":false}`
			if action == "accept" {
				want = `{"action":"accept","agree":true,"name":"Ada"}`
			}
			if got := asJSON(t, result.StructuredContent); got != want || asked == "" {
				t.Errorf("over HTTP %v: sign asked %q and gave %s, want %s", overHTTP, asked, got, want)
			}
		}
	}
}

// A prompt of two messages in a row by the user is what Goose refuses, and a
// template that extends another is where Claude Code's terminal goes astray.
func TestTheGuestBookIsForAPerson(t *testing.T) {
	t.Parallel()
	client, server := mcp.NewInMemoryTransports()
	if _, err := newServer().Connect(context.Background(), server, nil); err != nil {
		t.Fatal(err)
	}
	session, err := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "1"}, nil).Connect(context.Background(), client, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = session.Close() }()
	prompt, err := session.GetPrompt(context.Background(), &mcp.GetPromptParams{Name: "welcome", Arguments: map[string]string{"name": "Ada"}})
	if err != nil || len(prompt.Messages) != 2 || prompt.Messages[0].Role != "user" || prompt.Messages[1].Role != "user" {
		t.Errorf("the prompt is %+v, %v", prompt, err)
	}
	letter, err := session.ReadResource(context.Background(), &mcp.ReadResourceParams{URI: "example://books/harbour/guests/ada/letter"})
	if err != nil || letter.Contents[0].Text != "The letter at example://books/harbour/guests/ada/letter." {
		t.Errorf("the letter is %+v, %v", letter, err)
	}
	completed, err := session.Complete(context.Background(), &mcp.CompleteParams{Ref: &mcp.CompleteReference{Type: "ref/resource", URI: guestTemplate},
		Argument: mcp.CompleteParamsArgument{Name: "guest", Value: "a"}})
	if err != nil || len(completed.Completion.Values) != 1 || completed.Completion.Values[0] != "ada" {
		t.Errorf("the values are %+v, %v", completed, err)
	}
}
