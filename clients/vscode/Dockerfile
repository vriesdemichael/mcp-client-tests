# VS Code under Xvfb, driven over CDP, with the scripted model offered through
# the language-model provider API (scripted-model/). The harness and the
# server under test are mounted at /opt/clienttests; logs go to /out.
FROM mcr.microsoft.com/playwright:v1.63.0-noble
ARG VSCODE_VERSION=1.149.0
RUN apt-get update \
 && apt-get install -y --no-install-recommends libxkbfile1 libsecret-1-0 libgbm1 curl ca-certificates \
 && rm -rf /var/lib/apt/lists/*
RUN mkdir -p /opt/vscode \
 && curl -fsSL "https://update.code.visualstudio.com/${VSCODE_VERSION}/linux-x64/stable" -o /tmp/vscode.tgz \
 && tar -xzf /tmp/vscode.tgz -C /opt/vscode --strip-components=1 && rm /tmp/vscode.tgz
WORKDIR /harness
RUN npm init -y >/dev/null && npm install --no-audit --no-fund playwright-core@1.63.0
COPY scripted-model ./scripted-model
COPY driver.mjs entrypoint.sh ./
ENTRYPOINT ["sh", "/harness/entrypoint.sh"]
