import * as acp from "@agentclientprotocol/sdk";
import { createHttpStream } from "@agentclientprotocol/sdk/experimental/http-client";
import { createWebSocketStream } from "@agentclientprotocol/sdk/experimental/ws-client";
import { serializeModelProviderSelection, type MCPServerConfig, type ModelProviderSelection, type SkillCreateInput, type SkillDetails, type SkillSummary } from "./contracts";
import { browserWebSocketConstructor } from "./browserWebSocket";

export type AcpTransportKind = "http" | "websocket";

export interface AcpEndpoint {
	url: string;
	transport: AcpTransportKind;
	accessToken?: string;
}

export interface AcpClientOptions {
	ownerId?: string;
}

export interface AcpSessionOptions {
  cwd: string;
  systemPrompt?: string;
	additionalDirectories?: string[];
	mcpServers?: MCPServerConfig[];
  shellNetwork?: "none" | "all";
  sshAccess?: "none" | "agent" | "host";
  fileAccess?: import("./contracts").FileAccessPolicy;
	provider?: ModelProviderSelection;
}

export interface AcpPromptCallbacks {
  onText?: (text: string) => void;
  onThought?: (text: string) => void;
  // ACP allows product-specific sessionUpdate variants in addition to the
  // SDK's standard union, such as agent_retry_status.
  onUpdate?: (update: unknown) => void;
}

/**
 * Browser-compatible ACP client for remote Agent runtimes. Desktop stdio
 * sessions are owned by Electron Main and exposed through the preload bridge.
 */
export class AcpClient {
  /** When true, permission requests are allowed without asking the UI. */
  private autoApprove = false;
  private connection: acp.ClientConnection | null = null;
  private callbacks: AcpPromptCallbacks = {};

  async connect(endpoint: AcpEndpoint, options: AcpClientOptions = {}) {
    await this.close();
    const headers = endpoint.accessToken
      ? { Authorization: `Bearer ${endpoint.accessToken}` }
      : undefined;
    const stream = endpoint.transport === "websocket"
      ? createWebSocketStream(webSocketURL(endpoint), { WebSocket: browserWebSocketConstructor })
      : createHttpStream(httpACPURL(endpoint.url), { headers });

    const client = acp
      .client({ name: "web-workbench" })
      .onRequest(acp.methods.client.session.requestPermission, ({ params }) => {
        if (this.autoApprove) {
          const allow = params.options.find((option) => option.kind === "allow_once" || option.kind === "allow_always");
          return Promise.resolve({ outcome: { outcome: "selected" as const, optionId: allow?.optionId ?? "allow_once" } });
        }
        return requestApprovalInApp({
          id: params.toolCall.toolCallId ?? undefined,
          name: params.toolCall.name ?? undefined,
          title: params.toolCall.title ?? undefined,
          arguments: params.toolCall.rawInput,
        }, params.options);
      })
      .onNotification(acp.methods.client.session.update, ({ params }) => {
        this.callbacks.onUpdate?.(params.update);
        if (
          params.update.sessionUpdate === "agent_message_chunk"
          && params.update.content.type === "text"
        ) {
          this.callbacks.onText?.(params.update.content.text);
        }
        if (
          params.update.sessionUpdate === "agent_thought_chunk"
          && params.update.content.type === "text"
        ) {
          this.callbacks.onThought?.(params.update.content.text);
        }
      });

    this.connection = client.connect(stream);
    const initialized = await this.connection.agent.request(
      acp.methods.agent.initialize,
      {
        protocolVersion: acp.PROTOCOL_VERSION,
        clientCapabilities: {},
		clientInfo: {
			name: "web-workbench",
			title: "Web Workbench",
			version: "0.1.3",
		},
		_meta: options.ownerId ? { "ownerId": options.ownerId } : undefined,
	  },
	);
    return { initialized };
  }

  async newSession(options: AcpSessionOptions) {
    if (!this.connection) {
      throw new Error("ACP runtime is not connected");
    }
    return this.connection.agent.request(acp.methods.agent.session.new, {
      cwd: options.cwd,
			mcpServers: options.mcpServers ?? [],
      additionalDirectories: options.additionalDirectories ?? [],
      shellNetwork: options.shellNetwork ?? "none",
      sshAccess: options.sshAccess ?? "none",
      fileAccess: options.fileAccess,
      provider: serializeModelProviderSelection(options.provider),
      _meta: options.systemPrompt
        ? { "systemPrompt": options.systemPrompt }
        : undefined,
    });
  }

  async loadSession(sessionId: string, options: AcpSessionOptions) {
    if (!this.connection) {
      throw new Error("ACP runtime is not connected");
    }
    return this.connection.agent.request(acp.methods.agent.session.load, {
      sessionId,
      cwd: options.cwd,
			mcpServers: options.mcpServers ?? [],
      additionalDirectories: options.additionalDirectories ?? [],
      shellNetwork: options.shellNetwork ?? "none",
      sshAccess: options.sshAccess ?? "none",
      fileAccess: options.fileAccess,
      provider: serializeModelProviderSelection(options.provider),
    });
  }

  async prompt(sessionId: string, text: string, callbacks: AcpPromptCallbacks = {}, options: { autoApprove?: boolean } = {}) {
    if (!this.connection || !sessionId) {
      throw new Error("ACP runtime is not connected");
    }
    // full_access turns skip the approval dialog entirely: allow every
    // permission request the agent raises for the duration of this prompt.
    this.autoApprove = Boolean(options.autoApprove);
    this.callbacks = callbacks;
    try {
      return await this.connection.agent.request(acp.methods.agent.session.prompt, {
        sessionId,
        prompt: [{ type: "text", text }],
      });
    } finally {
      this.callbacks = {};
      this.autoApprove = false;
    }
  }

  async cancel(sessionId: string) {
    if (!this.connection || !sessionId) return;
    await this.connection.agent.notify(acp.methods.agent.session.cancel, {
      sessionId,
    });
  }

  async listSkills(): Promise<SkillSummary[]> {
    if (!this.connection) throw new Error("ACP runtime is not connected");
    const result = await this.connection.agent.request("skills/list" as never, {}) as { items?: SkillSummary[] };
    return Array.isArray(result.items) ? result.items : [];
  }

  async readSkill(name: string): Promise<SkillDetails> {
    if (!this.connection) throw new Error("ACP runtime is not connected");
    return await this.connection.agent.request("skills/read" as never, { name }) as SkillDetails;
  }

  async createSkill(input: SkillCreateInput): Promise<SkillSummary> {
    if (!this.connection) throw new Error("ACP runtime is not connected");
    return await this.connection.agent.request("skills/create" as never, input) as SkillSummary;
  }

  async close() {
    this.connection?.close();
    if (this.connection) {
      await this.connection.closed.catch(() => undefined);
    }
    this.connection = null;
    this.callbacks = {};
  }
}

function requestApprovalInApp(request: { id?: string; name?: string; title?: string; arguments?: unknown }, options: Array<{ optionId: string; kind: string }>): Promise<{ outcome: { outcome: "selected"; optionId: string } }> {
  if (typeof window === "undefined") return Promise.resolve({ outcome: { outcome: "selected" as const, optionId: "reject_once" } });
  const requestId = `approval_${Date.now()}_${Math.random().toString(36).slice(2)}`;
  return new Promise<{ outcome: { outcome: "selected"; optionId: string } }>((resolve) => {
    const handler = (event: Event) => {
      const detail = (event as CustomEvent<{ requestId: string; optionId: string }>).detail;
      if (detail.requestId !== requestId) return;
      window.removeEventListener("tools:approval-response", handler);
      resolve({ outcome: { outcome: "selected", optionId: detail.optionId } });
    };
    window.addEventListener("tools:approval-response", handler);
    window.dispatchEvent(new CustomEvent("tools:approval-request", { detail: { requestId, ...request, options } }));
  });
}

function webSocketURL(endpoint: AcpEndpoint) {
  const url = new URL(endpoint.url);
  if (url.protocol === "http:") url.protocol = "ws:";
  if (url.protocol === "https:") url.protocol = "wss:";
  const path = url.pathname.replace(/\/+$/, "");
  if (path === "" || path === "/acp") {
    url.pathname = "/acp/ws";
  }
  if (endpoint.accessToken) {
    url.searchParams.set("access_token", endpoint.accessToken);
  }
  return url.toString();
}

function httpACPURL(endpoint: string) {
  const url = new URL(endpoint);
  const path = url.pathname.replace(/\/+$/, "");
  if (path === "" || path === "/acp/ws") url.pathname = "/acp";
  return url.toString();
}
