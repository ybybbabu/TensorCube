import { getBackendURL } from "./backendConfig";
import { HttpError } from "./httpClient";
import type { InputAttachment } from "./contracts";

const conversationRequestTimeoutMs = 30_000;

export interface StoredConversation {
  id: string;
  agent_id?: string;
  runtime_type?: string;
	type?: "conversation" | "team" | "side_chat" | string;
	parent_conversation_id?: string;
	side_chat_context?: string;
  title: string;
  status: "active" | "archived";
  pinned: boolean;
  version: number;
  created_at: string;
  updated_at: string;
  last_message_at: string;
	primary_project_path?: string;
  description?: string;
  custom_instructions?: string;
  primary_working_dir?: string;
  additional_working_dirs?: string[];
  members?: ConversationMemberRecord[];
  primary_mode?: "direct" | "worktree";
  additional_modes?: ("direct" | "worktree")[];
  primary_worktree_path?: string;
  additional_worktree_paths?: string[];
  width_mode?: "normal" | "wide" | "full";
  model_provider_id?: string;
  model_id?: string;
  reasoning_effort?: string;
  tool_permission_mode?: "approval" | "full_access";
  active_turn_id?: string;
  turn_status?: "started" | "streaming" | "processing" | "completed" | "failed" | "canceled";
}

export interface PersonRecord { id: string; name: string; description: string }
export interface ConversationMemberRecord extends PersonRecord {
  id: string;
  person_id?: string;
  role_description: string;
  position: number;
  is_leader: boolean;
  schedule_enabled: boolean;
  schedule_interval_seconds: number;
  status: string;
  last_scheduled_at?: string;
  next_scheduled_at?: string;
}
export interface MemberDispatchLogRecord { id: string; member_id: string; trigger: string; status: string; summary: string; started_at: string; completed_at?: string }
export interface PeopleRecommendation { person_id: string; reason: string }

export interface StoredMessage {
  id: string;
  conversation_id: string;
  turn_id: string;
  kind?: "user" | "assistant_step" | "tool_call" | string;
  step_id?: string;
  step_index?: number;
  role: "user" | "assistant";
  text: string;
  status: "completed" | "partial";
  turn_status?: "started" | "streaming" | "processing" | "completed" | "failed" | "canceled";
  created_at: string;
  metadata?: string;
  /** Durable row order inside the conversation; the backward paging cursor. */
  sequence?: number;
}

export interface UploadedConversationAttachment {
  name: string;
  path: string;
  mime_type: string;
  size: number;
}

interface ListResponse<T> {
  items: T[];
}

export interface StoredMessagePage {
  items: StoredMessage[];
  has_more: boolean;
}

export interface ConversationClientLike {
  list(accessToken: string): Promise<StoredConversation[]>;
  create(accessToken: string, input?: {
    title?: string;
    description?: string;
    agentId?: string;
    primaryWorkingDir?: string;
    additionalWorkingDirs?: string[];
    primaryMode?: "direct" | "worktree";
    additionalModes?: ("direct" | "worktree")[];
    members?: { personId?: string; name?: string; description?: string; roleDescription?: string; isLeader?: boolean; scheduleEnabled?: boolean; scheduleIntervalSeconds?: number }[];
    modelProviderId?: string;
    modelId?: string;
    reasoningEffort?: string;
    toolPermissionMode?: "approval" | "full_access";
  }): Promise<StoredConversation>;
  messages(accessToken: string, conversationId: string): Promise<StoredMessage[]>;
  messagesPage?(accessToken: string, conversationId: string, options: { limit?: number; before?: number }): Promise<StoredMessagePage>;
  listSideChats?(accessToken: string, conversationId: string): Promise<StoredConversation[]>;
  createSideChat?(accessToken: string, conversationId: string, input: { title?: string; contextItems: { source: "conversation" | "file" | "diff"; text: string; path?: string }[] }): Promise<StoredConversation>;
  uploadAttachments?(accessToken: string, conversationId: string, attachments: InputAttachment[]): Promise<UploadedConversationAttachment[]>;
  update(
    accessToken: string,
    conversationId: string,
    patch: { title?: string; pinned?: boolean; status?: "active" | "archived"; widthMode?: "normal" | "wide" | "full"; modelProviderId?: string; modelId?: string; reasoningEffort?: string; toolPermissionMode?: "approval" | "full_access"; primaryWorkingDir?: string; additionalWorkingDirs?: string[]; customInstructions?: string; version?: number },
  ): Promise<StoredConversation>;
  projectInstructions?(accessToken: string, path: string): Promise<string>;
  updateProjectInstructions?(accessToken: string, path: string, instructions: string): Promise<string>;
  remove(accessToken: string, conversationId: string, version?: number, options?: { hard?: boolean }): Promise<void>;
  fork?(accessToken: string, conversationId: string, messageId: string): Promise<StoredConversation>;
  revise?(accessToken: string, conversationId: string, messageId: string): Promise<StoredConversation>;
  people(accessToken: string): Promise<PersonRecord[]>;
  memberDispatches?(accessToken: string, conversationId: string): Promise<MemberDispatchLogRecord[]>;
  createPerson(accessToken: string, input: { name: string; description: string }): Promise<PersonRecord>;
  updatePerson(accessToken: string, personId: string, input: { name: string; description: string }): Promise<PersonRecord>;
  removePerson(accessToken: string, personId: string): Promise<void>;
  recommendPeople(accessToken: string, input: { title: string; description: string }): Promise<PeopleRecommendation[]>;
}

export class ConversationHttpClient implements ConversationClientLike {
  constructor(private readonly baseURL = getBackendURL()) {}

  async list(accessToken: string) {
    const body = await this.request<ListResponse<StoredConversation>>(accessToken, "/v1/conversations");
    return body.items;
  }

  async projectInstructions(accessToken: string, path: string) {
    const body = await this.request<{ instructions?: string }>(accessToken, `/v1/project-instructions?path=${encodeURIComponent(path)}`);
    return body.instructions ?? "";
  }

  async updateProjectInstructions(accessToken: string, path: string, instructions: string) {
    const body = await this.request<{ instructions?: string }>(accessToken, "/v1/project-instructions", {
      method: "PUT",
      body: JSON.stringify({ path, instructions }),
    });
    return body.instructions ?? "";
  }

  create(accessToken: string, input: {
    title?: string;
    description?: string;
    agentId?: string;
    primaryWorkingDir?: string;
    additionalWorkingDirs?: string[];
    primaryMode?: "direct" | "worktree";
    additionalModes?: ("direct" | "worktree")[];
    members?: { personId?: string; name?: string; description?: string; roleDescription?: string; isLeader?: boolean; scheduleEnabled?: boolean; scheduleIntervalSeconds?: number }[];
    modelProviderId?: string;
    modelId?: string;
    reasoningEffort?: string;
    toolPermissionMode?: "approval" | "full_access";
  } = {}) {
    return this.request<StoredConversation>(accessToken, "/v1/conversations", {
      method: "POST",
      body: JSON.stringify({
        title: input.title,
        description: input.description,
        agent_id: input.agentId,
        primary_working_dir: input.primaryWorkingDir,
        additional_working_dirs: input.additionalWorkingDirs,
        primary_mode: input.primaryMode,
        additional_modes: input.additionalModes,
        members: input.members?.map((member) => ({
          person_id: member.personId,
          name: member.name,
          description: member.description,
          role_description: member.roleDescription,
          is_leader: member.isLeader,
          schedule_enabled: member.scheduleEnabled,
          schedule_interval_seconds: member.scheduleIntervalSeconds,
        })),
        model_provider_id: input.modelProviderId,
        model_id: input.modelId,
        reasoning_effort: input.reasoningEffort,
        tool_permission_mode: input.toolPermissionMode,
      }),
    });
  }

  async messages(accessToken: string, conversationId: string) {
    const body = await this.request<ListResponse<StoredMessage>>(
      accessToken,
      `/v1/conversations/${encodeURIComponent(conversationId)}/messages`,
    );
    return body.items;
  }

  // Backward paging: before is the exclusive sequence cursor (0 = newest row).
  async messagesPage(accessToken: string, conversationId: string, options: { limit?: number; before?: number } = {}) {
    const params = new URLSearchParams();
    if (options.limit) params.set("limit", String(options.limit));
    if (options.before) params.set("before", String(options.before));
    const query = params.toString();
    const path = `/v1/conversations/${encodeURIComponent(conversationId)}/messages${query ? `?${query}` : ""}`;
    const body = await this.request<StoredMessagePage>(accessToken, path);
    return body;
  }

  async listSideChats(accessToken: string, conversationId: string) {
    const body = await this.request<ListResponse<StoredConversation>>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}/side-chats`);
    return body.items;
  }

  createSideChat(accessToken: string, conversationId: string, input: { title?: string; contextItems: { source: "conversation" | "file" | "diff"; text: string; path?: string }[] }) {
    return this.request<StoredConversation>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}/side-chats`, {
      method: "POST",
      body: JSON.stringify({
        title: input.title,
        context_items: input.contextItems.map((item) => ({ source: item.source, text: item.text, path: item.path })),
      }),
    });
  }

  async uploadAttachments(accessToken: string, conversationId: string, attachments: InputAttachment[]) {
    const form = new FormData();
    for (const attachment of attachments) {
      const bytes = Uint8Array.from(window.atob(attachment.data_base64), (char) => char.charCodeAt(0));
      form.append("files", new Blob([bytes], { type: attachment.mime_type }), attachment.name);
    }
    const response = await fetch(`${this.baseURL}/v1/conversations/${encodeURIComponent(conversationId)}/attachments`, {
      method: "POST",
      headers: { Authorization: `Bearer ${accessToken}` },
      body: form,
    });
    if (!response.ok) throw new HttpError((await response.text().catch(() => "")) || "附件上传失败", response.status);
    const body = await response.json() as { items: UploadedConversationAttachment[] };
    return body.items;
  }

  async memberDispatches(accessToken: string, conversationId: string) {
    const body = await this.request<ListResponse<MemberDispatchLogRecord>>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}/member-dispatches`);
    return body.items;
  }

  update(
    accessToken: string,
    conversationId: string,
    patch: { title?: string; pinned?: boolean; status?: "active" | "archived"; widthMode?: "normal" | "wide" | "full"; modelProviderId?: string; modelId?: string; reasoningEffort?: string; toolPermissionMode?: "approval" | "full_access"; primaryWorkingDir?: string; additionalWorkingDirs?: string[]; customInstructions?: string; version?: number },
  ) {
    const body: Record<string, unknown> = {};
    if (patch.title !== undefined) body.title = patch.title;
    if (patch.pinned !== undefined) body.pinned = patch.pinned;
    if (patch.status !== undefined) body.status = patch.status;
    if (patch.widthMode !== undefined) body.width_mode = patch.widthMode;
    if (patch.modelProviderId !== undefined) body.model_provider_id = patch.modelProviderId;
    if (patch.modelId !== undefined) body.model_id = patch.modelId;
    if (patch.reasoningEffort !== undefined) body.reasoning_effort = patch.reasoningEffort;
    if (patch.toolPermissionMode !== undefined) body.tool_permission_mode = patch.toolPermissionMode;
    if (patch.primaryWorkingDir !== undefined) body.primary_working_dir = patch.primaryWorkingDir;
    if (patch.additionalWorkingDirs !== undefined) body.additional_working_dirs = patch.additionalWorkingDirs;
    if (patch.customInstructions !== undefined) body.custom_instructions = patch.customInstructions;
    if (patch.version !== undefined) body.version = patch.version;
    return this.request<StoredConversation>(
      accessToken,
      `/v1/conversations/${encodeURIComponent(conversationId)}`,
      { method: "PATCH", body: JSON.stringify(body) },
    );
  }

  async remove(accessToken: string, conversationId: string, version?: number, options: { hard?: boolean } = {}) {
    const params = new URLSearchParams();
    if (version !== undefined) params.set("version", String(version));
    if (options.hard) params.set("hard", "true");
    const suffix = params.toString() ? `?${params.toString()}` : "";
    await this.request<void>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}${suffix}`, { method: "DELETE" });
  }

  fork(accessToken: string, conversationId: string, messageId: string) {
    return this.request<StoredConversation>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}/fork`, {
      method: "POST",
      body: JSON.stringify({ message_id: messageId }),
    });
  }

  revise(accessToken: string, conversationId: string, messageId: string) {
    return this.request<StoredConversation>(accessToken, `/v1/conversations/${encodeURIComponent(conversationId)}/revise`, {
      method: "POST",
      body: JSON.stringify({ message_id: messageId }),
    });
  }

  async people(accessToken: string) { const body = await this.request<ListResponse<PersonRecord>>(accessToken, "/v1/people"); return body.items; }
  createPerson(accessToken: string, input: { name: string; description: string }) { return this.request<PersonRecord>(accessToken, "/v1/people", { method: "POST", body: JSON.stringify(input) }); }
  updatePerson(accessToken: string, personId: string, input: { name: string; description: string }) { return this.request<PersonRecord>(accessToken, `/v1/people/${encodeURIComponent(personId)}`, { method: "PUT", body: JSON.stringify(input) }); }
  async removePerson(accessToken: string, personId: string) { await this.request<void>(accessToken, `/v1/people/${encodeURIComponent(personId)}`, { method: "DELETE" }); }
  async recommendPeople(accessToken: string, input: { title: string; description: string }) {
    const body = await this.request<ListResponse<PeopleRecommendation>>(accessToken, "/v1/people/recommend", {
      method: "POST",
      body: JSON.stringify(input),
    });
    return body.items;
  }

  private async request<T>(accessToken: string, path: string, init: RequestInit = {}): Promise<T> {
    if (!accessToken) throw new Error("Not logged in");
    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), conversationRequestTimeoutMs);
    let response: Response;
    try {
      response = await fetch(`${this.baseURL}${path}`, {
        ...init,
        signal: init.signal ?? controller.signal,
        headers: {
          Authorization: `Bearer ${accessToken}`,
          ...(init.body ? { "Content-Type": "application/json" } : {}),
          ...init.headers,
        },
      });
    } catch (error) {
      if (error instanceof DOMException && error.name === "AbortError") {
        throw new Error("Conversation service request timed out");
      }
      throw error;
    } finally {
      window.clearTimeout(timeout);
    }
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "Conversation request failed";
		throw new HttpError(message, response.status);
		}
		if (response.status === 204) {
			return undefined as T;
		}
		return response.json() as Promise<T>;
  }
}
