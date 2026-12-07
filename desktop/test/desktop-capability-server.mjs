import assert from "node:assert/strict";
import { DesktopCapabilityServer } from "../desktop-capability-server.cjs";

const server = new DesktopCapabilityServer({
  getWindow: () => undefined,
  createWindow: async () => { throw new Error("browser window not expected in protocol test"); },
});
await server.start();
try {
  const config = server.config();
  assert.equal(config.transport, "streamable_http");
  const initialize = await request(config.url, { jsonrpc: "2.0", id: 1, method: "initialize", params: {} });
  assert.equal(initialize.result.serverInfo.name, "desktop-workbench");
  const listed = await request(config.url, { jsonrpc: "2.0", id: 2, method: "tools/list", params: {} });
  const names = listed.result.tools.map((tool) => tool.name);
  assert(names.includes("browser_snapshot"));
  assert(names.includes("computer_click"));
} finally {
  await server.stop();
}

async function request(url, payload) {
  const response = await fetch(url, { method: "POST", headers: { "Content-Type": "application/json" }, body: JSON.stringify(payload) });
  assert.equal(response.status, 200);
  return response.json();
}
