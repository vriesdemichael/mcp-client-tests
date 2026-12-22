# mcp-client-tests for agents

These pages are for an agent that tests an MCP server's views with mcp-client-tests. Such an agent sets up the consumer folder, writes scenarios, runs clients, reads the results, and then fixes the server or accepts a change that is meant. The pages describe every file, field, check, message and command exactly, so that the agent does not have to read the harness's code.

These pages describe the harness as it is on `main`. A release may lack what a page describes: read the pages at the release's tag, `https://github.com/vriesdemichael/mcp-client-tests/tree/<tag>/docs/agents`, when you run a release.

An agent that changes the harness itself starts at [AGENTS.md](../../AGENTS.md) instead.

## Words these pages use

- **Consumer**: the repository of a server that the harness tests.
- **Consumer folder**: the folder in that repository that holds the server's tests, usually `tests/clients/`. It is the Compose project's directory.
- **Scenario**: one conversation in a client, made of steps that have the model call a tool, press buttons in a view, and wait for the view's calls.
- **Scripted model**: the model that the harness gives each client in place of a real one. It answers a message that starts with `SCRIPT <tool> <arguments>` by calling that tool with those arguments, so every run makes the same calls. A scenario's `call` step writes that message for you.
- **Driver**: the program that starts a client, types each message, presses buttons in views, and writes down when each scenario ran, a screenshot, and the text each view drew. Each client has its own driver.
- **Relay**: the connection between the client and the server. For a stdio server, the client starts the relay's client end as its MCP server. The client end reaches the relay's server end in the server's container over the Compose network, and the server end starts the server. For an HTTP server, a proxy in each container takes the relay's place. Either way, every message in both directions is logged.
- **Client surface**: a place in a client where a conversation happens. VS Code has two, its chat view (`chat`) and its Agents Window (`agents`). Claude Desktop has two, Chat (`chat`) and the Code tab (`code`). Codex has one (`chat`), Claude Code's CLI has two, `claude -p` (`cli`) and its terminal (`terminal`), and Goose's desktop app has one (`chat`).
- **Record**: what one run measured in one client surface, as a list of checks.
- **Check**: one measurement, with an id, a status and a value.
- **Expected file**: the record that the consumer accepted for a client surface, kept in `expected/`.
- **Verdict**: the comparison of each record with its expected file. A run passes when nothing differs.

## The work, step by step

1. Set up the consumer folder: [consumer-folder.md](consumer-folder.md), and [http-servers.md](http-servers.md) for a server that serves over HTTP. The folder [`example/`](../../example) is a complete one to copy.
2. Write a scenario for each thing that a person does with a view: [scenarios.md](scenarios.md).
3. Run one client and read the verdict: [running.md](running.md).
4. When a run fails, read each difference and its evidence: [records.md](records.md) explains every check, and [troubleshooting.md](troubleshooting.md) explains every message.
5. Fix the server, or accept the new results when the change is meant, and say why in the pull request: [running.md](running.md#accepting-a-change).
6. When a check's value varies from run to run, have it compared by status: [running.md](running.md#a-value-that-varies-between-runs).
7. Run the clients on every pull request with the GitHub Action: [github-action.md](github-action.md).
8. When the harness has a new release, upgrade and read which checks it changes: [releases.md](releases.md#what-a-consumer-does-when-it-upgrades).

How each client behaves, and what its driver can and cannot see, is in [clients.md](clients.md). What each vendor's terms say about a run of its client is in [terms.md](terms.md); read it before you put a client in CI.

## Rules

- **Never accept new results to make a run pass.** A difference is a change of behaviour. Fix it, or accept it because it is meant, and say in the pull request why it is meant.
- **A check whose status varies between runs needs a fix.** Only a check whose value varies, while its status stays the same, may be compared by status alone.
- **Keep the expected files in the repository.** Change them only in the pull request that changes the behaviour they describe.
- **Never sign in to a client, and never give the harness an account or a key.** The harness runs every client without one.
- **Do not change the harness's `compose.yaml`.** The consumer's own `compose.yaml` completes it.

## Pages

| Page | What it covers |
|---|---|
| [consumer-folder.md](consumer-folder.md) | every file in the consumer folder, the server's container, and what each container can see |
| [http-servers.md](http-servers.md) | an HTTP server: how `mcp.json` gives it, what the proxies do, and how its sessions are recorded |
| [scenarios.md](scenarios.md) | `clienttests.json`: every field, the steps, the script syntax, variables and needs |
| [running.md](running.md) | the commands, the run's folder and every file in it, accepting a change, and stability |
| [records.md](records.md) | every check a record makes, how its status is decided, the expected files and the verdict |
| [clients.md](clients.md) | each client: how it runs, its surfaces, what its driver can read, and how it differs |
| [terms.md](terms.md) | each vendor's terms and the documentation of its account-free route: what they allow, forbid and leave open for a run |
| [github-action.md](github-action.md) | the GitHub Action: its inputs, the client cache, the job summary and artifact, and what the runner needs |
| [releases.md](releases.md) | what a release contains, how the pins move, how a consumer upgrades, and how a release is made |
| [troubleshooting.md](troubleshooting.md) | the messages a failed run prints, what each means and what to do |
