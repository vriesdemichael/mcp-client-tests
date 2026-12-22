# The vendors' terms

A run drives each client with a script, in a container, without an account, against a scripted model, often in CI. This page says what each vendor's terms and documentation say about such a run, so that a consumer can decide whether to run a client. It is a reading of public pages and not legal advice.

Every page was read on 2026-12-11, on the vendor's own site, and Goose's on 2026-12-19. A vendor changes its terms without telling the harness, so read the linked page itself before you rely on a line here. OpenAI's Terms of Use were read in the version its site serves to a reader in Europe.

| Client | The terms that cover the app | The account-free route is documented | What the texts say of a run |
|---|---|---|---|
| VS Code | Microsoft's licence of the product build | yes | allow it |
| Codex (the ChatGPT desktop app) | OpenAI's Terms of Use and Usage Policies | yes, for Codex's config; the Linux app's own page tells a reader to sign in | leave it open |
| Claude Desktop | Anthropic's Commercial Terms and Usage Policy | yes | forbid nothing a run does, by the harness's reading; Anthropic has not confirmed it |
| Claude Code's CLI | Anthropic's Commercial or Consumer Terms, by plan, and its Usage Policy | yes | allow a scripted run through a gateway; a model that is not Claude is not supported |
| Goose's desktop app | the Apache License 2.0 | yes | allow it |

What stays open is in [What the harness assumes](../assumptions.md#the-clients).

## What a run does

These are the facts to hold against a vendor's terms. [clients.md](clients.md) describes them in full.

- The harness downloads each client from its vendor, at a pinned version, when a run starts. No client is in the harness's image, so the harness passes no vendor's software on.
- No client is signed in, and no run holds an account, a subscription or a key of a vendor's. The harness goes around no login, licence or launch check.
- Each client talks to the scripted model through a setting that its vendor documents. No request for inference reaches a vendor's model.
- A driver types, presses and reads in the client's window: through the DevTools Protocol in VS Code, Codex and Goose, and through the accessibility tree in Claude Desktop. Claude Code's CLI runs with `claude -p`, and in a terminal in which the driver types.
- A client still reaches its vendor for some things: the frames that Codex and Claude Desktop serve views from, and the parts they download at run time.
- The harness changes no client's files and takes no client apart.

## VS Code

- **The terms.** The [Microsoft Software License Terms for Visual Studio Code](https://code.visualstudio.com/license), which cover the build that Microsoft publishes. Using the software is what accepts them.
- **The route.** The [Language Model Chat Provider API](https://code.visualstudio.com/api/extension-guides/ai/language-model-chat-provider), by which an extension offers VS Code's chat a model of its own. The page carries no preview label. [Testing Extensions](https://code.visualstudio.com/api/working-with-extensions/testing-extension) documents starting VS Code from a script to test an extension, in CI too.
- **The sentence that matters.** The licence grants the use of any number of copies "to develop and test your applications" ([licence](https://code.visualstudio.com/license), section 1).
- **Allows.** A run tests the consumer's own server in VS Code, which is the use the licence grants, and it does so on as many copies as it starts. The licence asks for no account.
- **Forbids.** Sharing or publishing the software, or offering it to others as a product of its own; taking it apart; and going around a technical limit in it. A run does none of these: it downloads VS Code from Microsoft each time and uses a documented API.
- **Leaves open.** The licence names neither containers, CI nor a script that drives the window. Nothing in it speaks against them.
- **To know.** By the licence, using the software is consent to the data it sends to Microsoft. The driver sets VS Code's telemetry level to off.

## Codex

- **The terms.** OpenAI's [Terms of Use](https://openai.com/policies/terms-of-use/), which cover ChatGPT and OpenAI's other services for individuals with their software, and its [Usage Policies](https://openai.com/policies/usage-policies/). The [Service Terms](https://openai.com/policies/service-terms/), for OpenAI's business customers, add that a preview is offered as it is, without warranty.
- **The route.** [Advanced configuration](https://learn.chatgpt.com/docs/config-file/config-advanced) documents a model provider of your own in Codex's config, and the same page holds options for the ChatGPT desktop app. [Authentication](https://learn.chatgpt.com/docs/auth) documents a provider with no authentication, for a local model, with `requires_openai_auth` left unset or `false`. Neither carries a preview label for this.
- **The sentence that matters.** Among what the terms forbid is "Automatically or programmatically extracting data or Output" ([Terms of Use](https://openai.com/policies/terms-of-use/), "What you cannot do").
- **Allows.** Nothing in the terms names a run. The documentation gives the route a run takes.
- **Forbids.** Changing or passing on the software, taking it apart, taking data or output out of the services by a program, and going around a restriction or a protective measure. The Usage Policies forbid going around safeguards. A run changes nothing, passes nothing on, and uses the documented setting rather than going around the sign-in.
- **Leaves open.** Three things.
  - The page of the [ChatGPT desktop app for Linux](https://learn.chatgpt.com/docs/linux/linux-app) tells a reader to sign in with a ChatGPT account, and the Terms of Use ask for an account to use the services. The documentation of model providers is written for Codex. No page says that the desktop app may be used signed out with a provider of your own.
  - The driver reads the app's window by a program. What it reads is the consumer's own view and the scripted model's answers, and no output of an OpenAI model. Whether the clause on extraction reaches that is not stated.
  - The Linux app is a preview, which OpenAI may change or withdraw.
- **To know.** Codex serves a view's frame from OpenAI's domain, so a run does reach OpenAI's services, signed out.

## Claude Desktop

- **The terms.** [Legal and compliance](https://claude.com/docs/third-party/claude-desktop/legal.md) for Claude Desktop on third-party platforms says that the app, in this mode too, is under Anthropic's [Commercial Terms of Service](https://www.anthropic.com/legal/commercial-terms), and that the use of Claude models through it is under the [Usage Policy](https://www.anthropic.com/legal/aup). The [Consumer Terms of Service](https://www.anthropic.com/legal/consumer-terms) cover Anthropic's products for individuals and their software.
- **The route.** [Claude Desktop on third-party platforms](https://claude.com/docs/third-party/claude-desktop/overview.md) is a documented deployment mode, in which the app's identity is a random device identifier and no Anthropic account. [Deploy with an LLM gateway](https://claude.com/docs/third-party/claude-desktop/gateway.md) documents a gateway that you run yourself, and the managed settings file on Linux. [Claude Desktop on Linux](https://code.claude.com/docs/en/desktop-linux) is a beta.
- **The sentence that matters.** The Consumer Terms forbid a user "to access the Services through automated or non-human means" ([Consumer Terms](https://www.anthropic.com/legal/consumer-terms), section 3), except with an Anthropic API key or where Anthropic explicitly permits it.
- **Allows.** The mode a run uses is documented, with a gateway of your own and without an Anthropic account. The Commercial Terms hold no clause on automated access.
- **Forbids.** The Commercial Terms forbid using the services to build a competing product, and reverse engineering or duplicating them. The Usage Policy forbids going around the sign-up or log-in process without Anthropic's authorization. A run does none of these: it uses the mode that Anthropic documents for use without signing in.
- **The harness's reading of the Consumer Terms.** The harness reads the clause on automated access as being about an account or a subscription used for automation. A run uses neither: the app runs in the documented mode for a gateway of your own, never signs in, and is driven only to test that a server's views work in it. So the harness runs Claude Desktop. Anthropic has not confirmed this reading, and the clause itself names no such limit, so judge it for yourself.
- **Leaves open.** Two things.
  - The gateway's documentation is written for Claude models behind the gateway. A run puts a scripted model there. No page says that this is allowed or forbidden for the desktop app.
  - No text names a script that drives the app's window through the accessibility tree.
- **To know.** The driver's managed settings turn the app's telemetry off. The app's view frames still come from Anthropic's domain.

## Claude Code's CLI

- **The terms.** [Legal and compliance](https://code.claude.com/docs/en/legal-and-compliance) for Claude Code puts its use under the [Commercial Terms of Service](https://www.anthropic.com/legal/commercial-terms) for Team, Enterprise and API users and under the [Consumer Terms of Service](https://www.anthropic.com/legal/consumer-terms) for users of the other plans, and under the [Usage Policy](https://www.anthropic.com/legal/aup).
- **The route.** [Connect Claude Code to an LLM gateway](https://code.claude.com/docs/en/llm-gateway-connect) documents `ANTHROPIC_BASE_URL` with a credential of the gateway's own, and [Environment variables](https://code.claude.com/docs/en/env-vars) lists both. [Run Claude Code programmatically](https://code.claude.com/docs/en/headless) documents `claude -p` for scripts and CI.
- **The sentence that matters.** Anthropic "doesn't support routing Claude Code to non-Claude models through any gateway" ([Other LLM gateways](https://code.claude.com/docs/en/llm-gateway)).
- **Allows.** A script that runs `claude -p` is a documented use, and so is a gateway of your own in place of Anthropic's API. With a gateway's credential set, Claude Code sends no Anthropic login. The Consumer Terms' clause on automated access excepts what Anthropic explicitly permits, and `claude -p` is documented for scripts.
- **Forbids.** The page's rules on authentication are about Claude accounts and their credentials: no product may offer the Claude login, pass a subscription's credentials on, or change the binary. A run uses no login and no credential of Anthropic's, and runs the binary as published.
- **Leaves open.** Two things.
  - The scripted model is not a Claude model, and Anthropic does not support it behind a gateway. Not supported is not the same as forbidden, and no page says which it is here.
  - The page names the terms by plan. A run has no plan and no API key, and no page says which terms then cover the binary.

## Goose's desktop app

- **The terms.** The [Apache License 2.0](https://github.com/aaif-goose/goose/blob/main/LICENSE), under which the project publishes the app and its source. Goose has no account of its own.
- **The route.** [Configure a custom provider](https://goose-docs.ai/docs/getting-started/providers) documents a provider of your own that speaks OpenAI's API, with its address and whether it needs authentication. [Configuration files](https://goose-docs.ai/docs/guides/config-files) documents `config.yaml`, with the active provider and the extensions, and [Environment variables](https://goose-docs.ai/docs/guides/environment-variables) the variables that the driver sets.
- **Allows.** The licence grants the use of the app for any purpose and sets no limit on how it is run. A model of your own is one of the uses that the documentation describes.
- **Leaves open.** Nothing that a run does. The licence names no script that drives the app's window, and forbids none.
- **To know.** The driver's config turns Goose's telemetry off. When it starts, Goose still downloads a catalog of models from models.dev and asks GitHub for its newest release.
