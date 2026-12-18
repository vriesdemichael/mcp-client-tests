# ADR-011: Docs for people show why, and docs for agents go in depth

The docs are written for two readers, and each reader has pages of its own.

- **People** read the site on GitHub Pages, https://vriesdemichael.github.io/mcp-client-tests/. Its home page is README.md, and its other pages for people are in `docs/`. These pages say what problem the harness solves, show what a real run measured, explain how a run works, and take a reader through a first run. They stay short, and every figure they show comes from a real run.
- **Agents** read `docs/agents/` in the repository. These pages describe every file a consumer writes, every field of the config, every check in a record, every message a failed run prints, and every command, exactly and with examples. An agent can set up a run, read its result and fix what failed from these pages, without reading the harness's code.

The site is built from the Markdown in the repository, so a page reads the same on the site, on GitHub and to an agent. The one exception is the compatibility pages, which the build makes from the probe's results (ADR-012): they are generated and never edited, so they cannot drift from the files, and an agent reads the files themselves. The site publishes the pages for agents too, as its reference, because the pages for people link into them. A link to a file that the site does not publish leads to that file on GitHub. A page links to a generated page, such as a row of the compatibility pages, by its address on the site, so the link leads there from GitHub too; the build turns it into a link within the site and fails when that page is no longer made, and a test fails when the row is no longer in the probe's expected files. The site is published from main whenever its pages or the probe's results change, and a pull request whose site does not build, or that links to a file that does not exist, fails.

A change that alters what a consumer writes, runs or reads updates the pages for agents in the same pull request. A test fails when a field of the config or a check that a record makes is missing from those pages.

AGENTS.md is for an agent that changes the harness itself, and the decision records hold the rules for that work. Work on the harness that touches several places, such as adding a check, also has a guide in `docs/` for a person, because the tests that keep those places in agreement say what is missing only after the fact. AGENTS.md gives an agent the same steps in short and links to the guide. None of these is written for a consumer.

## Not chosen

- **One set of pages for both readers**: a page that convinces a person is too thin for an agent to act on, and a page complete enough for an agent buries the reason to use the harness.
- **The repository alone, read on GitHub**: a person who arrives without context finds a home page, navigation and search on a site, and a list of files in a repository. The harness needs people to adopt it, so it meets them on a site.
- **A site with pages of its own**: two copies of a page drift apart, and agents read the repository.
