import { spawn } from "node:child_process";
import { Readable, Writable } from "node:stream";
import * as acp from "@agentclientprotocol/sdk";

const child = spawn(
  "/usr/local/go/bin/go",
  ["run", "./cmd/runtime", "acp", "--stdio"],
  {
    cwd: new URL("../../", import.meta.url).pathname,
    env: {
      ...process.env,
      LLM_ALIYUN_API_KEY: process.env.LLM_ALIYUN_API_KEY || "smoke-test-key",
      GOCACHE: new URL("../../.cache/go-build", import.meta.url).pathname,
    },
    stdio: ["pipe", "pipe", "pipe"],
  },
);
child.stdin.on("error", (error) => {
  if (error.code !== "EPIPE") throw error;
});

let stderr = "";
child.stderr.on("data", (chunk) => {
  stderr += String(chunk);
});

const stream = acp.ndJsonStream(
  Writable.toWeb(child.stdin),
  Readable.toWeb(child.stdout),
);
const client = acp.client({ name: "stdio-smoke" });

try {
  const connection = client.connect(stream);
  const closed = connection.closed.catch(() => undefined);
  const initialized = await connection.agent.request(acp.methods.agent.initialize, {
    protocolVersion: acp.PROTOCOL_VERSION,
    clientCapabilities: {},
    clientInfo: { name: "stdio-smoke", version: "0.1.0" },
  });
  if (initialized.agentInfo?.name !== "agent-runtime") {
    throw new Error(`unexpected agent: ${initialized.agentInfo?.name}`);
  }
  const session = await connection.agent.request(acp.methods.agent.session.new, {
    cwd: process.cwd(),
    mcpServers: [],
  });
  if (!session.sessionId) {
    throw new Error("ACP session/new returned no session id");
  }
  connection.close();
  await closed;
} finally {
  child.kill();
}

const exitCode = await new Promise((resolve) => child.once("exit", resolve));
if (exitCode && exitCode !== 143) {
  throw new Error(`runtime exited with ${exitCode}: ${stderr}`);
}
