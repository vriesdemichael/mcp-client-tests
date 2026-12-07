# ADR-001: Real clients, a scripted model, no account

The harness tests an MCP server's views in real AI clients, the vendors' own builds, with a scripted model in place of inference and without an account, a subscription or a secret. Each client is reached through a route its vendor documents for using a model of your own: Claude Desktop's third-party gateway mode, a custom model provider in Codex, a chat model that a VS Code extension offers, and Claude Code's base URL. A scenario names the tools the model calls and their arguments, the presses that follow, and the view calls to wait for. The model decides nothing, so a run repeats, and a difference comes from the server or the client.

A result holds for the account-free mode it ran in, which can differ from the signed-in mode most people use, so the record names the mode. A client that works only when signed in, such as the web apps, is out of reach. The harness never signs in to an account, borrows one, or works around a vendor's login, licence or launch checks to reach more clients. That includes undocumented debugging tokens and signals that open a debugger in a running app.

A check that needs an account or a paid model cannot run on every pull request of every consumer. A model that makes its own choices also leaves a difference unexplained, because the same scenario can take another path.

## Not chosen

- **Emulated hosts** (the MCP Apps reference host, inspectors that imitate a client): cheap and repeatable, but they say nothing about what the real clients do differently, which is what breaks views.
- **A real model**: every consumer's CI would need an API key, and its runs would be subject to the provider's rate limits.
- **Signed-in profiles**: an account's credentials in CI, and a run that fails when the session expires.
