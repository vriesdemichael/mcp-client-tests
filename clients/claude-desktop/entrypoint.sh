#!/bin/sh
# As root: the managed settings, which must be a root-owned file in a
# root-owned folder, naming the gateway and the server under test. Then, as
# tester: the scripted model, a display, a keyring, the app and the driver.
# The app is in $CLIENTTESTS_CLIENT_DIR, where clienttests fetch unpacked its
# .deb; su keeps the environment.
set -e
install -d -o root -g root -m 755 /etc/claude-desktop
node -e '
const config = require("/opt/clienttests/clienttests.json");
const tools = [...new Set(config.scenarios.flatMap((s) => s.messages.map((m) => (/SCRIPT[ _]([\w.-]+)/.exec(m) || [])[1]).filter(Boolean)))];
// The server under test: `clienttests serve` for a stdio server, or the
// harness proxy for an HTTP one, as /opt/clienttests/server.json says.
const served = require("fs").existsSync("/opt/clienttests/server.json") ? require("/opt/clienttests/server.json") : { type: "stdio" };
const server = served.type === "http" ? { transport: "http", url: served.url }
  : { transport: "stdio", command: "/usr/local/bin/clienttests", args: ["serve"] };
console.log(JSON.stringify({
  inferenceProvider: "gateway",
  inferenceGatewayBaseUrl: "http://127.0.0.1:18080",
  inferenceGatewayApiKey: "placeholder-not-a-secret",
  inferenceModels: ["claude-sonnet-4-6"],
  deploymentMode: "3p",
  disableNonessentialTelemetry: true,
  disableEssentialTelemetry: true,
  managedMcpServers: [{ name: config.server, ...server,
    toolPolicy: Object.fromEntries(tools.map((t) => [t, "allow"])) }],
}, null, 2));' > /etc/claude-desktop/managed-settings.json
chmod 644 /etc/claude-desktop/managed-settings.json
# The run's folder is tester's for the run, so that the driver can write
# there and no one else. clienttests gives it to the consumer's user when the
# run ends.
chown tester /out
exec su tester -s /bin/sh -c "sh /harness/claude-desktop/driver.sh"
