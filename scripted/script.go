// Package scripted is the model the client tests give a real MCP client: an
// endpoint that answers from a script rather than by inference, so a client
// calls the server's tools exactly as a test says, at no cost and the same way
// every time. It speaks the three wires the clients use: OpenAI Chat
// Completions (VS Code, through a development extension), Anthropic Messages
// (Claude Code and Claude Desktop, through their gateway settings) and OpenAI
// Responses (Codex, through a custom model provider).
//
// The script is one line in the person's message:
//
//	SCRIPT <tool> <json arguments>      (or SCRIPT_<tool>{json}, for typing that drops spaces)
//
// The model answers it with a call of that tool, whatever the client puts
// before the tool's name. A tool's result is answered with the text Done. A
// request that does not carry a script in its last message from the person,
// such as a client asking for a title or a suggestion, is answered with text,
// so a side request never calls a tool.
//
// Each client offers tools its own way, and the script follows it:
//   - Claude Code may defer MCP tools behind ToolSearch: the model loads the
//     tool first, then calls it.
//   - VS Code groups a large server's tools behind activate_* tools: the model
//     opens the group that lists the tool, then calls it.
//   - Codex runs in code mode: the model calls the exec tool with JavaScript
//     that calls tools.mcp__<server>__<tool>.
//
// This package imports nothing of the server under test, so it serves any MCP
// server's tests.
package scripted

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// Done is the answer to a tool's result.
const Done = "Done."

// Untitled is the answer to a request that carries no script, such as a title.
const Untitled = "A scripted conversation"

// Tool is a tool a client offers its model.
type Tool struct {
	Name        string
	Description string
}

// Turn is what the model needs of a request, whatever the wire.
type Turn struct {
	// Said is the text of the person's last message, empty when the request
	// ends with something else, such as a tool's result.
	Said string
	// AfterResult is true when the request ends with a tool's result.
	AfterResult bool
	// LastCall is the name of the tool the model called last in this turn.
	LastCall string
	// Script is the last script the person sent in the conversation, which a
	// call after an intermediate step (ToolSearch, a group) carries on.
	Script string
	// Tools are the tools offered.
	Tools []Tool
	// CodeMode is true when the client offers its tools through an exec tool
	// that runs JavaScript, as Codex does.
	CodeMode bool
}

// Answer is the model's answer: text, or a call of one tool.
type Answer struct {
	Text string
	// Call is the tool's name as the client offered it; Arguments its JSON.
	Call      string
	Arguments string
}

var scriptPattern = regexp.MustCompile(`SCRIPT[ _]([\w.-]+)`)

var reminderPattern = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)

// Parse reads a script from text: the tool's bare name and its JSON
// arguments. The person's message must be the script, apart from the context
// a client wraps around it in tagged blocks (Claude Code's <system-reminder>,
// VS Code's <current_datetime>): a prompt that only quotes one, such as a
// client asking for a title, is not a script.
func Parse(text string) (tool, arguments string, ok bool) {
	text = withoutContext(text)
	at := 0
	if !strings.HasPrefix(text, "SCRIPT") {
		return "", "", false
	}
	match := scriptPattern.FindStringSubmatchIndex(text)
	if match == nil || match[0] != 0 {
		return "", "", false
	}
	tool = text[at+match[2] : at+match[3]]
	rest := strings.TrimSpace(text[at+match[1]:])
	arguments = "{}"
	if strings.HasPrefix(rest, "{") {
		// One JSON value: a client may add its own context after it.
		var value json.RawMessage
		if err := json.NewDecoder(strings.NewReader(rest)).Decode(&value); err == nil {
			arguments = string(value)
		}
	}
	return tool, arguments, true
}

// Bare is a tool's name without what a client puts before it: Claude Code's
// mcp__<server>__<tool>, Goose's <server>__<tool>, VS Code's <server>-<tool>
// and mcp_<server>_<tool>.
func Bare(server, name string) string {
	for _, prefix := range []string{"mcp__" + server + "__", server + "__", server + "-", "mcp_" + server + "_"} {
		if tool, ok := strings.CutPrefix(name, prefix); ok {
			return tool
		}
	}
	return name
}

// Decide is the script. server is the name the client was given for the MCP
// server under test.
func Decide(server string, turn Turn) Answer {
	resuming := turn.AfterResult && (turn.LastCall == "ToolSearch" || strings.HasPrefix(turn.LastCall, "activate_"))
	if turn.AfterResult && !resuming {
		return Answer{Text: Done}
	}
	text := turn.Said
	if resuming {
		text = turn.Script
	}
	wanted, arguments, ok := Parse(text)
	if !ok {
		return Answer{Text: Untitled}
	}
	if turn.CodeMode {
		js := fmt.Sprintf("const r = await tools.mcp__%s__%s(%s);\ntext(JSON.stringify(r));", server, wanted, arguments)
		return Answer{Call: "exec", Arguments: js}
	}
	for _, tool := range turn.Tools {
		if Bare(server, tool.Name) == wanted {
			return Answer{Call: tool.Name, Arguments: arguments}
		}
	}
	if !resuming {
		for _, tool := range turn.Tools {
			if tool.Name == "ToolSearch" {
				query := fmt.Sprintf(`{"query":"select:mcp__%s__%s","max_results":5}`, server, wanted)
				return Answer{Call: tool.Name, Arguments: query}
			}
		}
	}
	for _, tool := range turn.Tools {
		if strings.HasPrefix(tool.Name, "activate_") && tool.Name != turn.LastCall && groupHolds(server, tool.Description, wanted) {
			return Answer{Call: tool.Name, Arguments: "{}"}
		}
	}
	names := make([]string, len(turn.Tools))
	for i, tool := range turn.Tools {
		names[i] = tool.Name
	}
	return Answer{Text: fmt.Sprintf("no tool offered is %s; offered: %s", wanted, strings.Join(names, ", "))}
}

// groupHolds reports whether a VS Code group's description lists the tool:
// "Contains the tools: a, b, c".
func groupHolds(server, description, wanted string) bool {
	_, listed, ok := strings.Cut(description, "Contains the tools: ")
	if !ok {
		return false
	}
	for _, part := range strings.Split(listed, ",") {
		if fields := strings.Fields(part); len(fields) > 0 && Bare(server, strings.TrimRight(fields[0], ".")) == wanted {
			return true
		}
	}
	return false
}

// withoutContext is text without the <system-reminder> blocks anywhere in it
// and without the tagged blocks before the person's own words.
func withoutContext(text string) string {
	text = strings.TrimSpace(reminderPattern.ReplaceAllString(text, ""))
	for strings.HasPrefix(text, "<") {
		end := strings.IndexAny(text, "> ")
		if end < 0 {
			break
		}
		closing := "</" + text[1:end] + ">"
		at := strings.Index(text, closing)
		if at < 0 {
			break
		}
		text = strings.TrimSpace(text[at+len(closing):])
	}
	return text
}
