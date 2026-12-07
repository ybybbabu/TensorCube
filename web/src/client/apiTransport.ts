import type {
  DraftAgentConfig,
  RealtimeEvent,
  SkillDetails,
  SkillSummary,
  SkillCreateInput,
  TurnRequest,
  VoiceInputHandle,
  VoiceInputRequest,
  VoiceAgentTransport,
} from "./contracts";
import { AgentHttpClient, HttpError } from "./httpClient";
import { RealtimeSessionClient } from "./wsSession";

interface ApiVoiceAgentTransportOptions {
  baseURL?: string;
  openTimeoutMs?: number;
}

type HttpClientLike = Pick<AgentHttpClient, "login" | "saveAgent"> & Partial<Pick<AgentHttpClient, "saveDefaultModel">> & {
	updateAgent?: AgentHttpClient["updateAgent"];
  listAgents?: AgentHttpClient["listAgents"];
  listSkills?: AgentHttpClient["listSkills"];
  readSkill?: AgentHttpClient["readSkill"];
  createSkill?: AgentHttpClient["createSkill"];
};
type RealtimeSessionLike = Pick<RealtimeSessionClient, "startTurn"> & {
  startVoiceInput?: RealtimeSessionClient["startVoiceInput"];
  connectRealtime?: RealtimeSessionClient["connectRealtime"];
  cancelConversationTurn?: RealtimeSessionClient["cancelConversationTurn"];
  close?: () => void;
};

export interface TransportCallbacks {
  onUnauthorized?: () => void;
}

export class ApiVoiceAgentTransport implements VoiceAgentTransport {
  private readonly http: HttpClientLike;
  private readonly realtime: RealtimeSessionLike;
  private accessToken = "";
  private callbacks: TransportCallbacks = {};

  constructor(http?: HttpClientLike, realtime?: RealtimeSessionLike);
  constructor(options?: ApiVoiceAgentTransportOptions);
  constructor(
    httpOrOptions: HttpClientLike | ApiVoiceAgentTransportOptions = new AgentHttpClient(),
    realtime?: RealtimeSessionLike,
  ) {
    if (isAgentHttpClient(httpOrOptions)) {
      this.http = httpOrOptions;
      this.realtime = realtime ?? new RealtimeSessionClient();
      return;
    }

    this.http = new AgentHttpClient({ baseURL: httpOrOptions.baseURL });
    this.realtime = new RealtimeSessionClient({
      baseURL: httpOrOptions.baseURL,
      openTimeoutMs: httpOrOptions.openTimeoutMs,
    });
  }

  setCallbacks(callbacks: TransportCallbacks) {
    this.callbacks = callbacks;
  }

  async login(account: string, password: string) {
    const token = await this.http.login(account, password);
    this.accessToken = token;
    return token;
  }

  useAccessToken(token: string) {
    if (token !== this.accessToken) this.realtime.close?.();
    this.accessToken = token;
  }

  async saveAgent(draft: DraftAgentConfig) {
    try {
      return await this.http.saveAgent(this.accessToken, draft);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) {
        this.callbacks.onUnauthorized?.();
      }
      throw error;
    }
  }

  async updateAgent(id: string, draft: DraftAgentConfig) {
    try {
      if (!this.http.updateAgent) return this.http.saveAgent(this.accessToken, draft);
      return await this.http.updateAgent(this.accessToken, id, draft);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) this.callbacks.onUnauthorized?.();
      throw error;
    }
  }

  async saveDefaultModel(draft: DraftAgentConfig) {
    try {
      if (!this.http.saveDefaultModel) return await this.http.saveAgent(this.accessToken, draft);
      return await this.http.saveDefaultModel(this.accessToken, draft);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) this.callbacks.onUnauthorized?.();
      throw error;
    }
  }

  async loadAgent() {
    try {
      if (!this.http.listAgents) return null;
      const agents = await this.http.listAgents(this.accessToken);
      return agents[0] ?? null;
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) {
        this.callbacks.onUnauthorized?.();
      }
      throw error;
    }
  }

  async listSkills(): Promise<SkillSummary[]> {
    try {
      if (!this.http.listSkills) throw new Error("Skill management is unavailable");
      return await this.http.listSkills(this.accessToken);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) {
        this.callbacks.onUnauthorized?.();
      }
      throw error;
    }
  }

  async readSkill(name: string): Promise<SkillDetails> {
    try {
      if (!this.http.readSkill) throw new Error("Skill management is unavailable");
      return await this.http.readSkill(this.accessToken, name);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) {
        this.callbacks.onUnauthorized?.();
      }
      throw error;
    }
  }

  async createSkill(input: SkillCreateInput): Promise<SkillSummary> {
    try {
      if (!this.http.createSkill) throw new Error("Skill management is unavailable");
      return await this.http.createSkill(this.accessToken, input);
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) this.callbacks.onUnauthorized?.();
      throw error;
    }
  }

  async startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ) {
    return this.realtime.startTurn(this.accessToken, request, onEvent);
  }

  async startVoiceInput(request: VoiceInputRequest, onEvent: (event: RealtimeEvent) => void): Promise<VoiceInputHandle> {
    if (!this.realtime.startVoiceInput) throw new Error("Voice input is unavailable");
    return this.realtime.startVoiceInput(this.accessToken, request, onEvent);
  }

  // Stop a turn this browser never started (scheduled task / interface
  // automation). No-op when the transport has no such channel.
  async cancelConversationTurn(conversationId: string) {
    if (!conversationId || !this.realtime.cancelConversationTurn) return;
    await this.realtime.cancelConversationTurn(this.accessToken, conversationId);
  }

  async connectRealtime(
    onEvent: (event: RealtimeEvent) => void,
    onDisconnect?: () => void,
  ) {
    if (!this.realtime.connectRealtime) return;
    return this.realtime.connectRealtime(this.accessToken, onEvent, onDisconnect);
  }

  disconnectRealtime() {
    this.realtime.close?.();
  }
}

function isAgentHttpClient(value: unknown): value is HttpClientLike {
  return Boolean(
    value &&
      typeof value === "object" &&
      "login" in value &&
      "saveAgent" in value,
  );
}
