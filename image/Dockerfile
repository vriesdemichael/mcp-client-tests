# The harness's one image (ADR-002): its binary, every client's driver and
# the system the clients need, with no client inside. A run names its client;
# `clienttests fetch -drive <client>` downloads it from its vendor at the
# pinned version into the /cache volume, checks it against the publisher's
# checksum, and starts the client's driver, /harness/<client>/entrypoint.sh.
# The server under test and its config are mounted at /opt/clienttests; the
# run's logs go to /out.
#
# Built from the repository's root, which run does when the hash of what it
# is built from has no image yet: docker build -f image/Dockerfile .

FROM golang:1.27 AS harness
WORKDIR /src
COPY go.* ./
COPY *.go ./
COPY record ./record
COPY scripted ./scripted
COPY tap ./tap
COPY proxy ./proxy
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o /clienttests .

# What the clients need of the system: the Depends of each pinned client's
# .deb, read from its publisher's apt index, as installing the .deb would
# pull them in. Goose has no apt index, so its Depends are read from the
# start of its .deb, which this stage downloads for that and does not keep. A
# stage of its own, so a change to the harness that leaves them as they were
# reuses the layer that installs them.
FROM ubuntu:24.04 AS depends
# apt.sh tries an apt-get step again when a mirror is out of step.
COPY image/apt.sh /usr/local/bin/apt.sh
RUN sh /usr/local/bin/apt.sh install -y --no-install-recommends ca-certificates
COPY --from=harness /clienttests /usr/local/bin/clienttests
COPY .github/tool-versions.env /harness/tool-versions.env
# Each read on its own: a command's failure inside printf's arguments would
# not fail the build.
RUN vscode=$(clienttests fetch -depends vscode) \
 && desktop=$(clienttests fetch -depends claude-desktop) \
 && codex=$(clienttests fetch -depends codex) \
 && goose=$(clienttests fetch -depends goose) \
 && printf '%s, %s, %s, %s\n' "$vscode" "$desktop" "$codex" "$goose" > /depends

# Node for the drivers written in it, and Playwright's library for VS Code's.
# No browser: every driver attaches to its client's own window.
FROM node:24.23.0-bookworm-slim AS node
WORKDIR /harness
RUN npm init -y >/dev/null && npm install --no-audit --no-fund playwright-core@1.63.0

FROM ubuntu:24.04
ENV DEBIAN_FRONTEND=noninteractive
# A display, a session bus, a keyring, a window manager, the accessibility
# bus and its Python binding, input and screenshots; Python for the drivers
# written in it. DejaVu, which Ubuntu's and Debian's desktops draw sans-serif
# in, and without which ImageMagick's URW fonts would take its place; the
# fonts Playwright's image carries, for what DejaVu lacks. And git, which the
# ChatGPT package recommends and VS Code looks for: without it, VS Code's
# Agents Window opens a Files panel beside the chat, and a view has less room.
COPY image/apt.sh /usr/local/bin/apt.sh
RUN sh /usr/local/bin/apt.sh install -y --no-install-recommends \
      ca-certificates xvfb xauth xdotool x11-utils imagemagick dbus dbus-x11 gnome-keyring procps openbox at-spi2-core git tmux \
      python3 python3-pip python3-gi gir1.2-atspi-2.0 fonts-dejavu-core \
      fonts-freefont-ttf fonts-ipafont-gothic fonts-liberation fonts-noto-color-emoji fonts-tlwg-loma-otf \
      fonts-unifont fonts-wqy-zenhei xfonts-cyrillic xfonts-scalable
# The libraries the clients load. The clients themselves are unpacked into
# /cache when a run starts.
COPY --from=depends /depends /harness/depends
RUN echo "the clients depend on: $(cat /harness/depends)" \
 && sh /usr/local/bin/apt.sh satisfy -y --no-install-recommends "$(cat /harness/depends)"
RUN pip3 install --break-system-packages --no-cache-dir playwright==1.55.0 websocket-client==1.9.2
COPY --from=node /usr/local/bin/node /usr/local/bin/node
COPY --from=node /harness/node_modules /harness/node_modules
RUN useradd -m tester && mkdir -p /home/tester/work && chown tester /home/tester/work
COPY .github/tool-versions.env /harness/tool-versions.env
COPY --from=harness /clienttests /usr/local/bin/clienttests
COPY clients /harness
# The system's browser, which keeps the address a client hands it (clients/open):
# by xdg-open, and as the default application for clients that ask the desktop.
RUN install -m 755 /harness/open/xdg-open /usr/local/bin/xdg-open \
 && install -m 755 /harness/open/xdg-open /usr/bin/xdg-open \
 && install -m 644 /harness/open/clienttests-open.desktop /harness/open/mimeapps.list /usr/share/applications/
WORKDIR /harness
VOLUME /cache
ENTRYPOINT ["clienttests", "fetch", "-drive"]
