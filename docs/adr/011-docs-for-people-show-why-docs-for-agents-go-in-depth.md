# ADR-011: Docs for people show why, and docs for agents go in depth

The docs are written for two readers, and each reader has pages of its own.

- **People** read README.md and the pages it links in `docs/`. These pages say what problem the harness solves, show what a real run measured, explain how a run works, and take a reader through a first run. They stay short, and every figure they show comes from a real run.
- **Agents** read `docs/agents/`. These pages describe every file a consumer writes, every field of the config, every check in a record, every message a failed run prints, and every command, exactly and with examples. An agent can set up a run, read its result and fix what failed from these pages, without reading the harness's code.

A change that alters what a consumer writes, runs or reads updates the pages for agents in the same pull request. A test fails when a field of the config or a check that a record makes is missing from those pages.

AGENTS.md is for an agent that changes the harness itself, and the decision records hold the rules for that work. Neither is written for a consumer.

## Not chosen

- **One set of pages for both readers**: a page that convinces a person is too thin for an agent to act on, and a page complete enough for an agent buries the reason to use the harness.
- **A documentation site**: the Markdown pages in the repository are read on GitHub and by agents directly, and a site adds a build to keep working before it adds a reader.
