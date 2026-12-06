# Claude Code's CLI, with its documented LLM-gateway setting
# (ANTHROPIC_BASE_URL) pointing at the scripted model and a placeholder key:
# no account, no inference. The CLI draws no view, so this measures what
# Claude Code gives the model for the server's tools, in seconds. The harness
# and the server under test are mounted at /opt/clienttests; logs go to /out.
FROM node:24-bookworm-slim
ARG CLAUDE_CODE_VERSION=2.1.337
RUN npm install -g --no-audit --no-fund "@anthropic-ai/claude-code@${CLAUDE_CODE_VERSION}"
RUN useradd -m tester
WORKDIR /harness
COPY driver.mjs ./
USER tester
ENTRYPOINT ["node", "/harness/driver.mjs"]
