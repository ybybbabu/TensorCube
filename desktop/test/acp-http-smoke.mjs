import { spawn } from "node:child_process";
import * as acp from "@agentclientprotocol/sdk";
import { createHttpStream } from "@agentclientprotocol/sdk/experimental/http-client";

const root = new URL("../../", import.meta.url).pathname;
const address = "127.0.0.1:17331";
const endpoint = `http://${address}`;
const child = spawn(
  "/usr/local/go/bin/go",
  ["run", "./cmd/runtime", "acp", "--http", address],
  {
    cwd: root,
    env: {
      ...process.env,
      LLM_ALIYUN_API_KEY: process.env.LLM_ALIYUN_API_KEY || "smoke-test-key",
      GOCACHE: `${root}.cache/go-build`,
    },
    stdio: ["ignore", "ignore", "pipe"],
  },
);
let stderr = "";
child.stderr.on("data", (chunk) => {
  stderr += String(chunk);
});

try {
  await waitForServer(endpoint);
  const stream = createHttpStream(endpoint);
  const connection = acp.client({ name: "http-smoke" }).connect(stream);
  const closed = connection.closed.catch(() => undefined);
  const initialized = await connection.agent.request(acp.methods.agent.initialize, {
    protocolVersion: acp.PROTOCOL_VERSION,
    clientCapabilities: {},
    clientInfo: { name: "http-smoke", version: "0.1.0" },
  });
  if (initialized.agentInfo?.name !== "agent-runtime") {
    throw new Error(`unexpected agent: ${initialized.agentInfo?.name}`);
  }
  const session = await connection.agent.request(acp.methods.agent.session.new, {
    cwd: root,
    mcpServers: [],
  });
  if (!session.sessionId) throw new Error("missing HTTP ACP session id");
  connection.close();
  await waitForClose(closed);
} finally {
  child.kill();
}

async function waitForServer(url) {
  for (let attempt = 0; attempt < 50; attempt += 1) {
    try {
      const response = await fetch(url, { method: "OPTIONS" });
      if (response.ok) return;
    } catch {
      // Runtime is still compiling or binding its listener.
    }
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`runtime did not start: ${stderr}`);
}

async function waitForClose(closed) {
  await Promise.race([
    closed,
    new Promise((resolve) => setTimeout(resolve, 500)),
  ]);
}
