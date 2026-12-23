// Command example-server is the harness's own test server. It is the server
// that the harness's CI runs in every client, and the worked example that the
// docs point to, so it stays small.
//
// It has no backend and answers the same in every run. It offers three tools
// to the model and one to its view:
//
//   - add, a tool without a view, which adds two numbers;
//   - greet, a tool with a view, whose result a greeting card draws;
//   - greet_again, a tool that only the greeting card calls, when the person
//     presses its "Greet again" button.
//
// For a person it offers the pages of a guest book and a prompt (guests.go).
//
// It serves MCP over stdio, or over streamable HTTP with -http.
//
//	example-server                (stdio)
//	example-server -http :8080    (streamable HTTP at http://<host>:8080/mcp)
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	// cardURI is the greeting card's page, which greet names in its _meta.
	cardURI = "ui://example/greeting"
	// viewMIMEType marks a page as an MCP Apps view.
	viewMIMEType = "text/html;profile=mcp-app"
)

// cardPage is the greeting card: a page that draws a greet result and calls
// greet_again when its button is pressed.
//
//go:embed card.html
var cardPage string

// AddInput is what add takes.
type AddInput struct {
	A int `json:"a" jsonschema:"the first number"`
	B int `json:"b" jsonschema:"the second number"`
}

// AddOutput is add's structuredContent.
type AddOutput struct {
	Sum int `json:"sum"`
}

// GreetInput is what greet and greet_again take.
type GreetInput struct {
	Name string `json:"name" jsonschema:"the name of the person to greet"`
}

// GreetOutput is greet's and greet_again's structuredContent. The card reads
// the name from it, to greet the same person again.
type GreetOutput struct {
	Name     string `json:"name"`
	Greeting string `json:"greeting"`
}

func main() {
	addr := flag.String("http", "", "serve streamable HTTP on this address, such as :8080, instead of stdio")
	flag.Parse()
	if err := run(*addr); err != nil {
		log.Fatal(err)
	}
}

func run(addr string) error {
	if addr == "" {
		return newServer().Run(context.Background(), &mcp.StdioTransport{})
	}
	fmt.Fprintf(os.Stderr, "example-server: streamable HTTP on %s/mcp\n", addr)
	server := &http.Server{Addr: addr, Handler: httpHandler(), ReadHeaderTimeout: 10 * time.Second}
	if err := server.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// httpHandler serves the server over streamable HTTP at /mcp.
func httpHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return newServer() }, nil))
	return mux
}

// newServer is the server with its tools and the greeting card's page.
func newServer() *mcp.Server {
	server := mcp.NewServer(&mcp.Implementation{Name: "example", Version: "1.0.0"}, &mcp.ServerOptions{CompletionHandler: complete})

	mcp.AddTool(server, &mcp.Tool{
		Name:        "add",
		Description: "Add two whole numbers.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in AddInput) (*mcp.CallToolResult, AddOutput, error) {
		out := AddOutput{Sum: in.A + in.B}
		return text(fmt.Sprintf("%d + %d = %d", in.A, in.B, out.Sum)), out, nil
	})

	// greet names the card's page in _meta.ui.resourceUri, so a client that
	// draws views shows its result in the card.
	mcp.AddTool(server, &mcp.Tool{
		Name:        "greet",
		Description: "Greet a person, and show the greeting on a card.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": cardURI}},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in GreetInput) (*mcp.CallToolResult, GreetOutput, error) {
		out := GreetOutput{Name: in.Name, Greeting: "Hello, " + in.Name + "!"}
		return text(out.Greeting), out, nil
	})

	// greet_again is for the card alone: visibility "app" tells a client to
	// offer it to the card's page and not to the model.
	mcp.AddTool(server, &mcp.Tool{
		Name:        "greet_again",
		Description: "Greet a person once more. The greeting card calls it when its button is pressed.",
		Meta:        mcp.Meta{"ui": map[string]any{"resourceUri": cardURI, "visibility": []string{"app"}}},
	}, func(_ context.Context, _ *mcp.CallToolRequest, in GreetInput) (*mcp.CallToolResult, GreetOutput, error) {
		out := GreetOutput{Name: in.Name, Greeting: "Hello again, " + in.Name + "!"}
		return text(out.Greeting), out, nil
	})

	// sign asks the person first (sign.go).
	mcp.AddTool(server, &mcp.Tool{
		Name:        "sign",
		Description: "Sign the guest book, once the person has said that they want to.",
	}, sign)
	addGuestBook(server) // guests.go

	server.AddResource(&mcp.Resource{
		URI:         cardURI,
		Name:        "greeting-card",
		Title:       "Greeting card",
		Description: "The page that greet's result is drawn in.",
		MIMEType:    viewMIMEType,
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
			URI:      req.Params.URI,
			MIMEType: viewMIMEType,
			Text:     cardPage,
		}}}, nil
	})
	return server
}

// text is a result whose content is one text block. The SDK adds the
// handler's output as structuredContent.
func text(s string) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: s}}}
}
