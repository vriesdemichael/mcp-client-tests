# ADR-001: Real clients, a scripted model, no account

The harness tests an MCP server's views in real AI clients, the vendors' own builds, with a scripted model in place of inference and without an account, a subscription or a secret. Each client is reached through a route its vendor documents for a model of your own: Claude Desktop's third-party gateway mode, a custom model provider in Codex, a chat model a VS Code extension offers, Claude Code's base URL. A scenario names the tools the model calls and their arguments, the presses that follow and the view calls to wait for; the model decides nothing, so a run repeats, and a difference is the server's or the client's.

A result holds for the account-free mode it ran in, which can differ from the signed-in mode most people use; the record names the mode. A client that works only signed in, such as the web apps, is out of reach. Never sign in to an account, borrow one, or go around a vendor's login, licence or launch checks to reach more: no signed debugging token, no inspector opened by a signal.

A check that needs an account or a paid model cannot run on every pull request of every consumer, and a model that chooses leaves a difference unexplained.

## Not chosen

- **Emulated hosts** (the MCP Apps reference host, inspectors that imitate a client): cheap and repeatable, but they say nothing of what the real clients do differently, which is what breaks views.
- **A real model**: it costs per run, and its choices vary between runs.
- **Signed-in profiles**: an account's credentials in CI, and a run that fails when the session expires.
