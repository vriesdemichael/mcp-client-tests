# Codex in the ChatGPT desktop app for Linux (preview), with a custom model
# provider that needs no OpenAI sign-in pointing at the scripted model, driven
# over CDP. The .deb is proprietary: it is downloaded from OpenAI when the
# image is built, and the image must not be published.
#
# CHATGPT_DESKTOP_VERSION picks the .deb from OpenAI's apt repository, whose
# pool names each file by version; "latest" takes the one its index lists.
# The index lists only the newest, with its SHA256: an older pin is installed
# from the pool where it is still there, without a checksum to check, and the
# build says so. The app fetches more of itself when it starts (its primary
# runtime bundle), which the driver records in /out/runtime.json.
FROM debian:trixie-slim
ARG CHATGPT_DESKTOP_VERSION=26.1201.41126
RUN apt-get update && apt-get install -y --no-install-recommends \
      curl ca-certificates xvfb xauth dbus dbus-x11 python3 python3-pip \
 && repo=https://persistent.oaistatic.com/codex-app-prod/linux/deb \
 && curl -fsSL -o /tmp/Packages "$repo/dists/stable/main/binary-amd64/Packages" \
 && version="$CHATGPT_DESKTOP_VERSION" \
 && if [ "$version" = latest ]; then version=$(awk '$1 == "Package:" { p = ($2 == "chatgpt") } p && $1 == "Version:" { print $2; exit }' /tmp/Packages); fi \
 && sum=$(awk -v want="$version" '$1 == "Package:" { p = ($2 == "chatgpt") } p && $1 == "Version:" { v = ($2 == want) } p && v && $1 == "SHA256:" { print $2; exit }' /tmp/Packages) \
 && curl -fsSL -o /tmp/chatgpt.deb "$repo/pool/main/c/chatgpt/chatgpt_${version}_amd64.deb" \
 && if [ -n "$sum" ]; then echo "$sum  /tmp/chatgpt.deb" | sha256sum -c -; \
    else echo "chatgpt $version is not in OpenAI's index any more: no checksum to check it against" >&2; fi \
 && apt-get install -y /tmp/chatgpt.deb && rm /tmp/chatgpt.deb /tmp/Packages && rm -rf /var/lib/apt/lists/* \
 && test "$(dpkg-query -W -f='${Version}' chatgpt)" = "$version" \
 && pip3 install --break-system-packages playwright==1.55.0 websocket-client
WORKDIR /harness
COPY driver.py ./
ENTRYPOINT ["python3", "/harness/driver.py"]
