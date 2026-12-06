# Codex in the ChatGPT desktop app for Linux (preview), with a custom model
# provider that needs no OpenAI sign-in pointing at the scripted model, driven
# over CDP. The .deb is proprietary: it is downloaded from OpenAI when the
# image is built, and the image must not be published. OpenAI serves it only
# as "latest", so the run records the version it got.
FROM debian:trixie-slim
RUN apt-get update && apt-get install -y --no-install-recommends \
      curl ca-certificates xvfb xauth dbus dbus-x11 python3 python3-pip \
 && curl -fsSL -o /tmp/chatgpt.deb https://persistent.oaistatic.com/codex-app-prod/linux/deb/latest/chatgpt_amd64.deb \
 && apt-get install -y /tmp/chatgpt.deb && rm /tmp/chatgpt.deb && rm -rf /var/lib/apt/lists/* \
 && pip3 install --break-system-packages playwright==1.55.0 websocket-client
WORKDIR /harness
COPY driver.py ./
ENTRYPOINT ["python3", "/harness/driver.py"]
