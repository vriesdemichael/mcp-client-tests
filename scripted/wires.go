package scripted

import (
	"net/http"
	"strings"
	"time"
)

// chat serves OpenAI Chat Completions.
func (m *Model) chat(w http.ResponseWriter, r *http.Request) {
	body, ok := decode(w, r)
	if !ok {
		return
	}
	messages := list(body["messages"])
	turn := Turn{}
	var userTexts []string
	for _, message := range messages {
		if str(message, "role") == "user" {
			said := text(message["content"])
			userTexts = append(userTexts, said)
			// The newest reminder says what is deferred now.
			if names := DeferredTools(said); names != nil {
				turn.Deferred = names
			}
		}
		if str(message, "role") == "assistant" {
			for _, call := range list(message["tool_calls"]) {
				if function, ok := call["function"].(map[string]any); ok {
					turn.LastCall = str(function, "name")
				}
			}
		}
	}
	record := Request{Wire: "openai-chat", Path: r.URL.Path, UserAgent: r.UserAgent(), Deferred: turn.Deferred}
	// VS Code may end the messages with context of its own, such as its
	// reminder of deferred tools: what the turn ends with is before it.
	ending := messages
	for len(ending) > 0 && str(ending[len(ending)-1], "role") == "user" && ContextOnly(text(ending[len(ending)-1]["content"])) {
		ending = ending[:len(ending)-1]
	}
	if len(ending) > 0 {
		last := ending[len(ending)-1]
		switch str(last, "role") {
		case "user":
			turn.Said = text(last["content"])
		case "tool":
			turn.AfterResult = true
			record.Result = asString(last["content"])
		}
	}
	turn.Script = lastScript(userTexts)
	for _, tool := range list(body["tools"]) {
		if function, ok := tool["function"].(map[string]any); ok {
			turn.Tools = append(turn.Tools, Tool{Name: str(function, "name"), Description: str(function, "description")})
			record.Tools = append(record.Tools, str(function, "name"))
		}
	}
	answer := Decide(m.Server, turn)
	stream, _ := body["stream"].(bool)
	record.Stream, record.Said, record.Call, record.Arguments, record.Text = stream, turn.Said, answer.Call, answer.Arguments, answer.Text
	m.keep(record)

	id := m.id("chatcmpl")
	message := map[string]any{"role": "assistant", "content": answer.Text}
	finish := "stop"
	var calls []map[string]any
	if answer.Call != "" {
		calls = []map[string]any{{"id": m.id("call"), "type": "function", "function": map[string]any{"name": answer.Call, "arguments": answer.Arguments}}}
		message["content"], message["tool_calls"], finish = nil, calls, "tool_calls"
	}
	usage := map[string]any{"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}
	if !stream {
		writeJSON(w, map[string]any{
			"id": id, "object": "chat.completion", "created": time.Now().Unix(), "model": ModelID,
			"choices": []map[string]any{{"index": 0, "message": message, "finish_reason": finish}}, "usage": usage,
		})
		return
	}
	out := newSSE(w, false)
	chunk := func(choices []map[string]any) map[string]any {
		return map[string]any{"id": id, "object": "chat.completion.chunk", "created": time.Now().Unix(), "model": ModelID, "choices": choices}
	}
	delta := map[string]any{"role": "assistant", "content": answer.Text}
	if calls != nil {
		calls[0]["index"] = 0
		delta = map[string]any{"role": "assistant", "content": nil, "tool_calls": calls}
	}
	out.send("", chunk([]map[string]any{{"index": 0, "delta": delta, "finish_reason": nil}}))
	out.send("", chunk([]map[string]any{{"index": 0, "delta": map[string]any{}, "finish_reason": finish}}))
	final := chunk([]map[string]any{})
	final["usage"] = usage
	out.send("", final)
	_, _ = w.Write([]byte("data: [DONE]\n\n"))
}

// messages serves Anthropic Messages.
func (m *Model) messages(w http.ResponseWriter, r *http.Request) {
	body, ok := decode(w, r)
	if !ok {
		return
	}
	turn := Turn{}
	var userTexts []string
	// Claude Code puts messages of role system among the others: what the
	// turn ends with is the last message of the person or the model.
	var last map[string]any
	for _, message := range list(body["messages"]) {
		switch str(message, "role") {
		case "user":
			userTexts = append(userTexts, text(message["content"]))
			last = message
		case "assistant":
			for _, block := range list(message["content"]) {
				if str(block, "type") == "tool_use" {
					turn.LastCall = str(block, "name")
				}
			}
			last = message
		}
	}
	record := Request{Wire: "anthropic-messages", Path: r.URL.Path, UserAgent: r.UserAgent()}
	if last != nil && str(last, "role") == "user" {
		for _, block := range list(last["content"]) {
			if str(block, "type") == "tool_result" {
				turn.AfterResult = true
				record.Result = asString(block["content"])
			}
		}
		if !turn.AfterResult {
			turn.Said = text(last["content"])
		}
	}
	turn.Script = lastScript(userTexts)
	for _, tool := range list(body["tools"]) {
		turn.Tools = append(turn.Tools, Tool{Name: str(tool, "name"), Description: str(tool, "description")})
		record.Tools = append(record.Tools, str(tool, "name"))
	}
	answer := Decide(m.Server, turn)
	stream, _ := body["stream"].(bool)
	record.Stream, record.Said, record.Call, record.Arguments, record.Text = stream, turn.Said, answer.Call, answer.Arguments, answer.Text
	m.keep(record)

	model := str(body, "model")
	id := m.id("msg_scripted")
	usage := map[string]any{"input_tokens": 1, "output_tokens": 1, "cache_creation_input_tokens": 0, "cache_read_input_tokens": 0}
	block := map[string]any{"type": "text", "text": answer.Text}
	stop := "end_turn"
	var input any = map[string]any{}
	if answer.Call != "" {
		_ = jsonUnmarshal(answer.Arguments, &input)
		block = map[string]any{"type": "tool_use", "id": m.id("toolu_scripted"), "name": answer.Call, "input": input}
		stop = "tool_use"
	}
	if !stream {
		writeJSON(w, map[string]any{"id": id, "type": "message", "role": "assistant", "model": model, "content": []any{block},
			"stop_reason": stop, "stop_sequence": nil, "usage": usage})
		return
	}
	out := newSSE(w, true)
	event := func(name string, data map[string]any) {
		data["type"] = name
		out.send(name, data)
	}
	event("message_start", map[string]any{"message": map[string]any{"id": id, "type": "message", "role": "assistant", "model": model,
		"content": []any{}, "stop_reason": nil, "stop_sequence": nil, "usage": usage}})
	if answer.Call != "" {
		start := map[string]any{"type": "tool_use", "id": block["id"], "name": answer.Call, "input": map[string]any{}}
		event("content_block_start", map[string]any{"index": 0, "content_block": start})
		event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": answer.Arguments}})
	} else {
		event("content_block_start", map[string]any{"index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
		event("content_block_delta", map[string]any{"index": 0, "delta": map[string]any{"type": "text_delta", "text": answer.Text}})
	}
	event("content_block_stop", map[string]any{"index": 0})
	event("message_delta", map[string]any{"delta": map[string]any{"stop_reason": stop, "stop_sequence": nil}, "usage": map[string]any{"output_tokens": 1}})
	event("message_stop", map[string]any{})
}

// responses serves OpenAI Responses, in code mode where the client offers an
// exec tool, as Codex does.
func (m *Model) responses(w http.ResponseWriter, r *http.Request) {
	body, ok := decode(w, r)
	if !ok {
		return
	}
	turn := Turn{}
	record := Request{Wire: "openai-responses", Path: r.URL.Path, UserAgent: r.UserAgent()}
	var userTexts []string
	items := list(body["input"])
	for _, item := range items {
		kind := str(item, "type")
		switch {
		case str(item, "role") == "user":
			userTexts = append(userTexts, text(item["content"]))
		case kind == "function_call" || kind == "custom_tool_call":
			turn.LastCall = str(item, "name")
		case kind == "additional_tools":
			for _, name := range toolNames(item["tools"]) {
				turn.Tools = append(turn.Tools, Tool{Name: name})
			}
		}
	}
	for _, tool := range list(body["tools"]) {
		turn.Tools = append(turn.Tools, Tool{Name: str(tool, "name"), Description: str(tool, "description")})
	}
	for _, tool := range turn.Tools {
		record.Tools = append(record.Tools, tool.Name)
		if tool.Name == "exec" {
			turn.CodeMode = true
		}
	}
	// Codex tells the model of tools that became ready during a turn in an
	// additional_tools item after the tool's result: the request still ends
	// with the result.
	for len(items) > 0 && str(items[len(items)-1], "type") == "additional_tools" {
		items = items[:len(items)-1]
	}
	if len(items) > 0 {
		last := items[len(items)-1]
		if strings.HasSuffix(str(last, "type"), "_call_output") {
			turn.AfterResult = true
			// Codex hands back a list of text parts: keep their text.
			record.Result = asString(last["output"])
			if parts := text(last["output"]); parts != "" {
				record.Result = parts
			}
		} else if str(last, "role") == "user" {
			turn.Said = text(last["content"])
		}
	}
	turn.Script = lastScript(userTexts)
	answer := Decide(m.Server, turn)
	stream, _ := body["stream"].(bool)
	record.Stream, record.CodeMode, record.Said, record.Call, record.Arguments, record.Text = stream, turn.CodeMode, turn.Said, answer.Call, answer.Arguments, answer.Text
	m.keep(record)

	id := m.id("resp")
	item := map[string]any{"type": "message", "role": "assistant", "id": m.id("msg"), "status": "completed",
		"content": []map[string]any{{"type": "output_text", "text": answer.Text, "annotations": []any{}}}}
	switch {
	case answer.Call == "exec" && turn.CodeMode:
		item = map[string]any{"type": "custom_tool_call", "call_id": m.id("call"), "namespace": "functions", "name": "exec", "input": answer.Arguments}
	case answer.Call != "":
		item = map[string]any{"type": "function_call", "call_id": m.id("call"), "name": answer.Call, "arguments": answer.Arguments}
	}
	usage := map[string]any{"input_tokens": 0, "input_tokens_details": nil, "output_tokens": 0, "output_tokens_details": nil, "total_tokens": 0}
	if !stream {
		writeJSON(w, map[string]any{"id": id, "object": "response", "status": "completed", "model": ModelID, "output": []any{item}, "usage": usage})
		return
	}
	out := newSSE(w, true)
	out.send("response.created", map[string]any{"type": "response.created", "response": map[string]any{"id": id}})
	out.send("response.output_item.done", map[string]any{"type": "response.output_item.done", "item": item})
	out.send("response.completed", map[string]any{"type": "response.completed", "response": map[string]any{"id": id, "usage": usage}})
}

// toolNames finds every tool's name in Codex's additional_tools, where a
// namespace holds its tools.
func toolNames(raw any) []string {
	var names []string
	for _, tool := range list(raw) {
		if inner, ok := tool["tools"]; ok {
			names = append(names, toolNames(inner)...)
			continue
		}
		if name := str(tool, "name"); name != "" {
			names = append(names, name)
		}
	}
	return names
}
