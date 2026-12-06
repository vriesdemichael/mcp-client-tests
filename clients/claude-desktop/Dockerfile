# The official Claude Desktop for Linux, in Anthropic's documented "Claude
# Desktop on 3P" gateway mode, against the scripted model: no Anthropic
# account, no inference. The app refuses a debugging port, so driver.sh
# drives it through the accessibility tree (AT-SPI), as a screen reader would.
# The .deb is proprietary: it is downloaded from Anthropic when the image is
# built, and the image must not be published.
FROM ubuntu:24.04
ARG CLAUDE_DESKTOP_VERSION=18.35363.2
ENV DEBIAN_FRONTEND=noninteractive
RUN apt-get update && apt-get install -y --no-install-recommends curl ca-certificates xvfb xdotool imagemagick dbus-x11 gnome-keyring procps openbox at-spi2-core nodejs \
 && rm -rf /var/lib/apt/lists/*
RUN echo 'CLAUDE_DESKTOP_ADD_REPO="false"' > /etc/default/claude-desktop \
 && curl -fLo /tmp/cd.deb "https://downloads.claude.ai/claude-desktop/apt/stable/pool/main/c/claude-desktop/claude-desktop_${CLAUDE_DESKTOP_VERSION}_amd64.deb" \
 && apt-get update && apt-get install -y --no-install-recommends /tmp/cd.deb && rm /tmp/cd.deb && rm -rf /var/lib/apt/lists/* \
 && echo "${CLAUDE_DESKTOP_VERSION}" > /etc/claude-desktop-version
RUN useradd -m tester && mkdir -p /home/tester/work && chown tester /home/tester/work
# The accessibility tree's client library, for ui.py.
RUN apt-get update && apt-get install -y --no-install-recommends python3 python3-gi gir1.2-atspi-2.0 \
 && rm -rf /var/lib/apt/lists/*
WORKDIR /harness
COPY entrypoint.sh driver.sh ui.py layout-*.json ./
ENTRYPOINT ["sh", "/harness/entrypoint.sh"]
