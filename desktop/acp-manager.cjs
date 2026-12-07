const { spawn } = require("node:child_process");
const { Readable, Writable } = require("node:stream");

class AcpProcessManager {
  constructor(options = {}) {
    this.sessions = new Map();
    this.requestPermission = options.requestPermission;
  }

  async connect(id, spec, notify) {
    await this.close(id);
    const command = String(spec.command || "").trim();
    if (!command) throw new Error("ACP agent command is required");

    const child = spawn(command, normalizeArgs(spec.args), {
      cwd: spec.cwd || process.cwd(),
      env: { ...process.env, ...(spec.env || {}) },
      stdio: ["pipe", "pipe", "pipe"],
      shell: false,
    });
    const acp = await import("@agentclientprotocol/sdk");
    const stream = acp.ndJsonStream(
      Writable.toWeb(child.stdin),
      Readable.toWeb(child.stdout),
    );
    const client = acp
      .client({ name: "desktop-workbench" })
      .onRequest(acp.methods.client.session.requestPermission, async ({ params }) => {
        const optionId = this.requestPermission
          ? await this.requestPermission(params)
          : "reject_once";
        return { outcome: { outcome: "selected", optionId } };
      })
      .onNotification(acp.methods.client.session.update, ({ params }) => {
        notify("session-update", params);
      });
    const connection = client.connect(stream);
    const closed = connection.closed.catch(() => undefined);
    child.stderr.on("data", (data) => notify("stderr", String(data)));
    child.on("exit", (code, signal) => {
      notify("exit", { code, signal });
      connection.close(new Error(`ACP agent exited (${code ?? signal})`));
      this.sessions.delete(id);
    });
    this.sessions.set(id, { process: child, connection, closed, acp, sessionId: "" });
    const initialized = await connection.agent.request(acp.methods.agent.initialize, {
      protocolVersion: acp.PROTOCOL_VERSION,
      clientCapabilities: {},
      clientInfo: {
        name: "desktop-workbench",
        title: "Desktop Workbench",
        version: "0.1.3",
      },
    });
    return initialized;
  }

  async newSession(id, options) {
    const state = this.require(id);
    const result = await state.connection.agent.request(state.acp.methods.agent.session.new, {
      cwd: options.cwd,
      mcpServers: options.mcpServers || [],
      additionalDirectories: options.additionalDirectories || [],
      shellNetwork: options.shellNetwork || "none",
      sshAccess: options.sshAccess || "none",
      fileAccess: options.fileAccess,
      _meta: options.systemPrompt
        ? { "systemPrompt": options.systemPrompt }
        : undefined,
    });
    state.sessionId = result.sessionId;
    return result;
  }

  async loadSession(id, sessionId, options) {
    const state = this.require(id);
    await state.connection.agent.request(state.acp.methods.agent.session.load, {
      sessionId,
      cwd: options.cwd,
      mcpServers: options.mcpServers || [],
      additionalDirectories: options.additionalDirectories || [],
      shellNetwork: options.shellNetwork || "none",
      sshAccess: options.sshAccess || "none",
      fileAccess: options.fileAccess,
    });
    state.sessionId = sessionId;
    return { sessionId };
  }

  async prompt(id, text) {
    const state = this.require(id);
    if (!state.sessionId) throw new Error("ACP session is not initialized");
    return state.connection.agent.request(state.acp.methods.agent.session.prompt, {
      sessionId: state.sessionId,
      prompt: [{ type: "text", text }],
    });
  }

  async cancel(id) {
    const state = this.require(id);
    if (!state.sessionId) return;
    await state.connection.agent.notify(state.acp.methods.agent.session.cancel, {
      sessionId: state.sessionId,
    });
  }

  async listSkills(id) {
    const state = this.require(id);
    const result = await state.connection.agent.request("skills/list", {});
    return Array.isArray(result.items) ? result.items : [];
  }

  async readSkill(id, name) {
    const state = this.require(id);
    return state.connection.agent.request("skills/read", { name });
  }

  async close(id) {
    const state = this.sessions.get(id);
    if (!state) return;
    this.sessions.delete(id);
    state.connection.close();
    if (!state.process.killed) state.process.kill();
    await state.closed;
  }

  async closeAll() {
    await Promise.all([...this.sessions.keys()].map((id) => this.close(id)));
  }

  require(id) {
    const state = this.sessions.get(id);
    if (!state) throw new Error(`ACP connection not found: ${id}`);
    return state;
  }
}

function normalizeArgs(args) {
  if (!Array.isArray(args)) return [];
  return args.map((value) => String(value));
}

module.exports = { AcpProcessManager };
