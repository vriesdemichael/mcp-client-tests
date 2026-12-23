package main

import (
	"context"
	"encoding/json"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// SignInput is what sign takes.
type SignInput struct {
	Ask string `json:"ask,omitempty" jsonschema:"how to ask the person: form (the default), one (a form with one field), confirm (a form without fields) or url (open a page)"`
}

// SignOutput is sign's structuredContent: what the person answered.
type SignOutput struct {
	Action string `json:"action"`
	Name   string `json:"name,omitempty"`
	Agree  bool   `json:"agree"`
}

// questionID names sign's question in the call's result and in the call that
// the client repeats with the person's answer.
const questionID = "guest_book"

// sign asks the person before it does anything (an elicitation), and says
// what they answered. The SDK asks a client that speaks an older protocol
// with a request of its own.
func sign(_ context.Context, req *mcp.CallToolRequest, in SignInput) (*mcp.CallToolResult, SignOutput, error) {
	if answer, ok := req.Params.InputResponses[questionID].(*mcp.ElicitResult); ok {
		out := SignOutput{Action: answer.Action}
		out.Name, _ = answer.Content["name"].(string)
		out.Agree, _ = answer.Content["agree"].(bool)
		return text("The person's answer: " + answer.Action + "."), out, nil
	}
	question := &mcp.ElicitParams{Mode: "form", Message: "May the example write your name in its guest book?", RequestedSchema: json.RawMessage(`{
		"type": "object",
		"properties": {
			"name": {"type": "string", "title": "Your name"},
			"agree": {"type": "boolean", "title": "Write it down"}
		},
		"required": ["name", "agree"]
	}`)}
	switch in.Ask {
	case "one":
		question.RequestedSchema = json.RawMessage(`{
			"type": "object",
			"properties": {"agree": {"type": "boolean", "title": "Write it down: the date and :eyes: too"}},
			"required": ["agree"]
		}`)
	case "confirm":
		question.RequestedSchema = json.RawMessage(`{"type": "object", "properties": {}}`)
	case "url":
		question = &mcp.ElicitParams{Mode: "url", Message: "The example asks you to open its guest book.", URL: "https://example.com/?guest-book", ElicitationID: questionID}
	}
	return &mcp.CallToolResult{InputRequests: mcp.InputRequestMap{questionID: question}}, SignOutput{}, nil
}
