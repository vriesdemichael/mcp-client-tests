package main

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// topics are the topics of the template's notes, with each topic's notes.
var topics = map[string][]string{
	"links":    {"first", "second"},
	"pictures": {"large", "small"},
}

// addNotes adds what a person can attach to a message: a note, and a template
// of notes. The record then says whether the model gets what a note holds,
// and whether the client offers the person the values of the template's
// variables.
func addNotes(server *mcp.Server) {
	server.AddResource(&mcp.Resource{
		URI:         noteURI,
		Name:        "probe-welcome",
		Title:       "The probe's note",
		Description: "A note for a person to attach to a message.",
		MIMEType:    "text/plain",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		return note(req.Params.URI, "The probe's note says that the harbour opens at seven."), nil
	})
	server.AddResourceTemplate(&mcp.ResourceTemplate{
		URITemplate: noteTemplate,
		Name:        "probe-note",
		Title:       "A note on a topic",
		Description: "A note for a person to attach to a message, by its topic and its name.",
		MIMEType:    "text/plain",
	}, func(_ context.Context, req *mcp.ReadResourceRequest) (*mcp.ReadResourceResult, error) {
		topic, name, _ := strings.Cut(strings.TrimPrefix(req.Params.URI, "probe://topics/"), "/notes/")
		if !slices.Contains(topics[topic], name) {
			return nil, mcp.ResourceNotFoundError(req.Params.URI)
		}
		return note(req.Params.URI, fmt.Sprintf("The probe's %s note on %s says that the ferry leaves at nine.", name, topic)), nil
	})
}

func note(uri, says string) *mcp.ReadResourceResult {
	return &mcp.ReadResourceResult{Contents: []*mcp.ResourceContents{{URI: uri, MIMEType: "text/plain", Text: says}}}
}

// complete gives the values of the template's variables that start as the
// person typed. A note's name depends on the topic, which a client gives with
// the values already picked.
func complete(_ context.Context, req *mcp.CompleteRequest) (*mcp.CompleteResult, error) {
	var values []string
	if req.Params.Ref != nil && req.Params.Ref.URI == noteTemplate {
		switch req.Params.Argument.Name {
		case "topic":
			for topic := range topics {
				values = append(values, topic)
			}
		case "note":
			if req.Params.Context != nil {
				values = append(values, topics[req.Params.Context.Arguments["topic"]]...)
			}
		}
	}
	values = slices.DeleteFunc(values, func(value string) bool { return !strings.HasPrefix(value, req.Params.Argument.Value) })
	slices.Sort(values)
	if values == nil {
		values = []string{}
	}
	return &mcp.CompleteResult{Completion: mcp.CompletionResultDetails{Values: values, Total: len(values)}}, nil
}
