// Offers the scripted model as a VS Code chat model through the official
// language-model provider API (vscode.lm.registerLanguageModelChatProvider),
// as mm-mcp's tests/live/clients/vscode-model does. No GitHub sign-in and no
// Copilot subscription is involved: the model's address comes from
// SCRIPTED_MODEL_URL.
const vscode = require("vscode");

function asText(message) {
  return message.content
    .map((part) => {
      if (part instanceof vscode.LanguageModelTextPart) return part.value;
      if (part instanceof vscode.LanguageModelToolResultPart) {
        return part.content.map((c) => (typeof c.value === "string" ? c.value : JSON.stringify(c.value ?? ""))).join("\n");
      }
      return "";
    })
    .join("");
}

function activate(context) {
  const endpoint = (process.env.SCRIPTED_MODEL_URL || "http://127.0.0.1:18080") + "/v1/chat/completions";
  context.subscriptions.push(
    vscode.lm.registerLanguageModelChatProvider("scripted", {
      async provideLanguageModelChatInformation() {
        return [{
          id: "scripted-model", name: "Scripted model", family: "scripted", version: "1",
          maxInputTokens: 1000000, maxOutputTokens: 4000, capabilities: { toolCalling: 1000 },
          isUserSelectable: true, tooltip: "Scripted model", detail: "scripted",
        }];
      },
      async provideLanguageModelChatResponse(model, messages, options, progress) {
        const body = {
          model: "scripted-model",
          messages: messages.map((m) => {
            const result = m.content.find((p) => p instanceof vscode.LanguageModelToolResultPart);
            if (result) return { role: "tool", tool_call_id: result.callId, content: asText(m) };
            const message = { role: m.role === vscode.LanguageModelChatMessageRole.User ? "user" : "assistant", content: asText(m) };
            // The calls the model made, so that it knows which call a result
            // answers: after a search for a deferred tool, it goes on to the tool.
            const calls = m.content.filter((p) => p instanceof vscode.LanguageModelToolCallPart);
            if (calls.length) {
              message.tool_calls = calls.map((c) => ({ id: c.callId, type: "function", function: { name: c.name, arguments: JSON.stringify(c.input ?? {}) } }));
            }
            return message;
          }),
          tools: (options.tools || []).map((t) => ({ type: "function", function: { name: t.name, description: t.description, parameters: t.inputSchema || {} } })),
        };
        const reply = await (await fetch(endpoint, { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify(body) })).json();
        const message = reply.choices[0].message;
        for (const call of message.tool_calls || []) {
          progress.report(new vscode.LanguageModelToolCallPart(call.id, call.function.name, JSON.parse(call.function.arguments || "{}")));
        }
        if (message.content) progress.report(new vscode.LanguageModelTextPart(message.content));
      },
      async provideTokenCount(model, value) {
        return typeof value === "string" ? Math.ceil(value.length / 4) : 100;
      },
    }),
  );
}

module.exports = { activate };
