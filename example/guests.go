package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// The guest book's pages, as three templates of which one extends another, in
// the way of a REST API: a client completes a variable against any of them
// that fits what the person has typed so far.
const (
	guestTemplate  = "example://books/{book}/guests/{guest}"
	letterTemplate = "example://books/{book}/guests/{guest}/letter"
	pageTemplate   = "example://books/{book}/pages/{+path}"
)

// values are what the server completes each variable with.
var values = map[string][]string{
	"book":  {"harbour", "museum"},
	"guest": {"ada", "grace"},
	"path":  {"first", "last"},
}

// addGuestBook adds what a person can bring into a conversation: the guest
// book's pages, and a prompt of two messages.
func addGuestBook(server *mcp.Server) {
	for template, name := range map[string]string{guestTemplate: "guest", letterTemplate: "letter", pageTemplate: "page"} {
		server.AddResourceTemplate(&mcp.ResourceTemplate{
			URITemplate: template,
			Name:        name,
			Description: "A " + name + " of a guest book.",
			MIMEType:    "text/plain",
		}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
			return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{
				URI: req.Params.URI, MIMEType: "text/plain", Text: "The " + name + " at " + req.Params.URI + ".",
			}}}, nil
		})
	}
	// MCP allows a prompt two messages of one role in a row, such as an
	// instruction and what it is about.
	server.AddPrompt(&mcp.Prompt{
		Name:        "welcome",
		Description: "Welcome a guest, in two messages of the person's.",
		Arguments:   []*mcp.PromptArgument{{Name: "name", Required: true, Description: "the guest's name"}},
	}, func(_ context.Context, req *mcp.GetPromptRequest) (*mcp.GetPromptResult, error) {
		said := func(text string) *mcp.PromptMessage {
			return &mcp.PromptMessage{Role: "user", Content: &mcp.TextContent{Text: text}}
		}
		return &mcp.GetPromptResult{Messages: []*mcp.PromptMessage{
			said("Write a welcome for the guest book."),
			said(fmt.Sprintf("The guest is %s.", req.Params.Arguments["name"])),
		}}, nil
	})
}

// complete gives the values of a variable that start with what is typed.
func complete(_ context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	fitting := slices.DeleteFunc(slices.Clone(values[req.Params.Argument.Name]), func(value string) bool {
		return !strings.HasPrefix(value, req.Params.Argument.Value)
	})
	if fitting == nil {
		fitting = []string{}
	}
	return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: fitting, Total: len(fitting)}}, nil
}
