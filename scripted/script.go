// Package scripted is the model the client tests give a real MCP client: an
// endpoint that answers from a script rather than by inference, so a client
// calls the server's tools exactly as a test says, at no cost and the same way
// every time. It speaks the three wires the clients use: OpenAI Chat
// Completions (VS Code, through an extension of the harness), Anthropic Messages
// (Claude Code and Claude Desktop, through their gateway settings) and OpenAI
// Responses (Codex, through a custom model provider).
//
// The script is one line in the person's message:
//
//	SCRIPT <tool> <json arguments>      (or SCRIPT_<tool>{json}, for typing that drops spaces)
//
// The model answers it with a call of that tool, whatever the client puts
// before the tool's name. A scenario may give the message in a person's words
// instead: the model then finds the script by the words, in the lines it is
// given (Line). A tool's result is answered with the text Done, or with the
// answer that the scenario gives. A request whose last message from the
// person is no script, such as a client asking for a title or a suggestion,
// is answered with text, so a side request never calls a tool.
//
// Each client offers tools its own way, and the script follows it:
//   - Claude Code may defer MCP tools behind ToolSearch: the model loads the
//     tool first, then calls it.
//   - VS Code groups a large server's tools behind activate_* tools: the model
//     opens the group that lists the tool, then calls it.
//   - VS Code may defer tools behind tool_search_tool, and name them in a
//     reminder among the messages: the model searches for a tool the reminder
//     names, then calls it.
//   - Codex runs in code mode: the model calls the exec tool with JavaScript
//     that calls tools["mcp__<server>__<tool>"].
//
// This package imports nothing of the server under test, so it serves any MCP
// server's tests.
package scripted

import (
	"cmp"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// Done is the answer to a tool's result.
const Done = "Done."

// NotOffered starts the answer to a script whose tool the client does not
// offer, such as a tool of Claude's own in another client.
const NotOffered = "no tool offered is "

// SearchTool is the tool that VS Code offers its model to load a deferred
// tool's definition with.
const SearchTool = "tool_search_tool"

// Untitled is the answer to a request for the title of a conversation whose
// scenario gives none, and whose message is a script.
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
	// Answer is the text that the scenario gives to end the turn of Script
	// with, Done when empty.
	Answer string
	// Lines are the messages that the scenarios say.
	Lines []Line
	// Structured is true when the client asks for JSON in answer.
	Structured bool
	// Tools are the tools offered.
	Tools []Tool
	// Deferred are the tools that the client says it holds back until the
	// model searches for them, by the names it will offer them under.
	Deferred []string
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
	// Ends is true for a text that ends the model's turn of a script: the one
	// after the tool's result, or the one that says no tool offered is the
	// script's. It is true too for the answer to a prompt of the server's, and
	// to a message with a resource attached. A driver waits for it before the
	// next step.
	Ends bool
}

var scriptPattern = regexp.MustCompile(`SCRIPT[ _]([\w.|-]+)`)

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

// codeModeTool is the JavaScript that names a tool in code mode. The name is
// a key in brackets and not a property after a dot, because a tool's name
// may hold a hyphen, which JavaScript reads as a minus. For such a name the
// code also tries the name with an underscore in place of each character
// that an identifier cannot hold, which is how Codex names the tool.
func codeModeTool(name string) string {
	identifier := strings.Map(func(r rune) rune {
		if r == '_' || r == '$' || (r >= '0' && r <= '9') || (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
			return r
		}
		return '_'
	}, name)
	quoted, _ := json.Marshal(name)
	if identifier == name {
		return fmt.Sprintf("tools[%s]", quoted)
	}
	return fmt.Sprintf("(tools[%s] ?? tools[%q])", quoted, identifier)
}

// Decide is the script. server is the name the client was given for the MCP
// server under test.
//
// A script may name alternatives, SCRIPT_a|b{...}, for a client tool that has
// another name in each surface of a client (Claude's read_widget_context is
// mcp__ccd_session__ in the Code tab and mcp__cowork__ in Chat): the first
// one offered is called.
func Decide(server string, turn Turn) Answer {
	resuming := turn.AfterResult && (turn.LastCall == "ToolSearch" || turn.LastCall == SearchTool || strings.HasPrefix(turn.LastCall, "activate_"))
	if turn.AfterResult && !resuming {
		if turn.Answer != "" {
			return Answer{Text: turn.Answer, Ends: true}
		}
		return Answer{Text: Done, Ends: true}
	}
	if l, ok := answered(turn.Lines, turn.Said); ok && !resuming {
		return Answer{Text: cmp.Or(l.Answer, Done), Ends: true}
	}
	text := scriptOf(turn.Lines, turn.Said)
	if resuming {
		text = turn.Script
	}
	named, arguments, ok := Parse(text)
	if !ok {
		return Answer{Text: aside(turn.Lines, turn.Said, turn.Structured)}
	}
	wanted := alternatives(named)
	if turn.CodeMode {
		js := fmt.Sprintf("const r = await %s(%s);\ntext(JSON.stringify(r));", codeModeTool(qualified(server, wanted[0])), arguments)
		return Answer{Call: "exec", Arguments: js}
	}
	for _, want := range wanted {
		for _, tool := range turn.Tools {
			if Bare(server, tool.Name) == want {
				return Answer{Call: tool.Name, Arguments: arguments}
			}
		}
	}
	if !resuming {
		for _, tool := range turn.Tools {
			if tool.Name == "ToolSearch" {
				names := make([]string, len(wanted))
				for i, want := range wanted {
					names[i] = qualified(server, want)
				}
				query := fmt.Sprintf(`{"query":"select:%s","max_results":5}`, strings.Join(names, ","))
				return Answer{Call: tool.Name, Arguments: query}
			}
		}
		// A deferred tool is searched for by its exact name, and only when
		// the client named it: a search for a tool the client does not have
		// would load others in its place.
		if name := deferred(server, wanted, turn); name != "" {
			query, _ := json.Marshal(map[string]any{"query": name})
			return Answer{Call: SearchTool, Arguments: string(query)}
		}
	}
	for _, want := range wanted {
		for _, tool := range turn.Tools {
			if strings.HasPrefix(tool.Name, "activate_") && tool.Name != turn.LastCall && groupHolds(server, tool.Description, want) {
				return Answer{Call: tool.Name, Arguments: "{}"}
			}
		}
	}
	// One short line: a long answer scrolls the conversation, and VS Code
	// unloads a view that scrolls out of its chat view. The tools offered are
	// in the model's log.
	return Answer{Text: NotOffered + named + ".", Ends: true}
}

// deferred is the name of the first wanted tool that the client holds back
// behind its search tool, empty when it offers no search tool or named none
// of them.
func deferred(server string, wanted []string, turn Turn) string {
	if !slices.ContainsFunc(turn.Tools, func(tool Tool) bool { return tool.Name == SearchTool }) {
		return ""
	}
	for _, want := range wanted {
		for _, name := range turn.Deferred {
			if Bare(server, name) == want {
				return name
			}
		}
	}
	return ""
}

var (
	deferredReminder = regexp.MustCompile(`(?s)<system_reminder>(.*?)</system_reminder>`)
	deferredPrefix   = regexp.MustCompile(`^tool_name_prefix: "(.*)"$`)
	deferredID       = regexp.MustCompile(`^- "(.*)"$`)
)

// DeferredTools reads the tools that VS Code says it defers from a message:
// a <system_reminder> block about deferred tools, which lists each MCP
// server's tools as tool_ids under the server's tool_name_prefix, and the
// rest as other_tool_ids. The names are as the client offers them once loaded.
func DeferredTools(text string) []string {
	var names []string
	for _, block := range deferredReminder.FindAllStringSubmatch(text, -1) {
		if !strings.Contains(block[1], "deferred tools") {
			continue
		}
		prefix, listing := "", false
		for _, line := range strings.Split(block[1], "\n") {
			line = strings.TrimSpace(line)
			switch {
			case deferredPrefix.MatchString(line):
				prefix, listing = deferredPrefix.FindStringSubmatch(line)[1], false
			case line == "tool_ids:":
				listing = true
			case line == "other_tool_ids:":
				prefix, listing = "", true
			case listing && deferredID.MatchString(line):
				names = append(names, prefix+deferredID.FindStringSubmatch(line)[1])
			case line != "":
				listing = false
			}
		}
	}
	return names
}

// ContextOnly reports whether a message holds only context that a client
// wrote, in tagged blocks, and none of the person's words: VS Code sends its
// reminder of deferred tools as a message of the person's, after their own.
func ContextOnly(text string) bool {
	return strings.TrimSpace(text) != "" && withoutContext(text) == ""
}

// alternatives splits a script's tool into the names it may go by.
func alternatives(named string) []string {
	var out []string
	for _, name := range strings.Split(named, "|") {
		if name != "" {
			out = append(out, name)
		}
	}
	return out
}

// Matches reports whether a tool, as a client offered or called it, is one
// a script named, alternatives included.
func Matches(server, named, name string) bool {
	for _, want := range alternatives(named) {
		if Bare(server, name) == want {
			return true
		}
	}
	return false
}

// qualified is a tool's name as Claude Code and Codex call an MCP tool: the
// server's own tools under mcp__<server>__, a name that already holds a
// server's namespace as it is.
func qualified(server, name string) string {
	if strings.Contains(name, "__") {
		return name
	}
	return "mcp__" + server + "__" + name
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
