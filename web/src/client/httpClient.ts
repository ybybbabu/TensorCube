import type {
  AgentConfig,
  DraftAgentConfig,
  MCPServerStatus,
  SkillDetails,
  SkillSummary,
  SkillCreateInput,
} from "./contracts";
import { getBackendURL } from "./backendConfig";

export class HttpError extends Error {
  constructor(
    message: string,
    public status: number,
  ) {
    super(message);
    this.name = "HttpError";
  }
}

export interface HttpClientOptions {
  baseURL?: string;
}

export interface AuthConfig {
  enabled: boolean;
  debugTools: boolean;
}

interface AgentResponse {
  id: string;
  name?: string;
  system_prompt?: string;
  system_prompt_mode?: "code" | "work";
	custom_instructions?: string;
	shell_network?: "none" | "all";
	ssh_access?: "none" | "agent" | "host";
	file_access?: import("./contracts").FileAccessPolicy;
  voice?: string;
  temperature?: number;
  primary_working_dir?: string;
	additional_working_dirs?: string[];
	mcp_servers?: AgentConfig["mcpServers"];
  default_provider_id?: string;
  default_model_id?: string;
  reasoning_effort?: string;
}

interface AgentListResponse {
  items: AgentResponse[];
}

interface SkillListResponse {
  items: SkillSummary[];
}

export class AgentHttpClient {
  private readonly baseURL: string;

  constructor(options: HttpClientOptions = {}) {
    this.baseURL = options.baseURL ?? getBackendURL();
  }

  async listMCPStatus(accessToken: string, signal: AbortSignal): Promise<MCPServerStatus[]> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/v1/mcp/status`, {
      headers: { Authorization: `Bearer ${accessToken}` },
      signal,
    });
    if (!response.ok) throw new HttpError("Could not load MCP status", response.status);
    const body = await response.json() as { items: MCPServerStatus[] };
    return body.items;
  }

  async login(account: string, password: string): Promise<string> {
    const response = await fetch(`${this.baseURL}/auth/login`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
      },
      body: JSON.stringify({ account, password }),
    });

    if (!response.ok) {
      await response.text().catch(() => "");
      throw new HttpError("Login failed", response.status);
    }

    return parseAccessToken(await response.json());
  }

  async getAuthConfig(): Promise<AuthConfig> {
    const response = await fetch(`${this.baseURL}/auth/config`);
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "Could not load authentication configuration";
      throw new HttpError(message, response.status);
    }
    const body = await response.json() as { enabled?: boolean; debug_tools?: boolean };
    return { enabled: body.enabled !== false, debugTools: body.debug_tools === true };
  }

  async saveAgent(
    accessToken: string,
    draft: DraftAgentConfig,
  ): Promise<AgentConfig> {
    assertAccessToken(accessToken);

    return this.saveAgentRequest(accessToken, "/agents", "POST", draft, "Could not save agent");
  }

  async updateAgent(accessToken: string, id: string, draft: DraftAgentConfig): Promise<AgentConfig> {
    return this.saveAgentRequest(accessToken, `/agents/${encodeURIComponent(id)}`, "PUT", draft, "Could not update agent");
  }

  async saveDefaultModel(accessToken: string, draft: DraftAgentConfig): Promise<AgentConfig> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/v1/runtime-config/default-model`, {
      method: "PATCH",
      headers: {
        Authorization: `Bearer ${accessToken}`,
        "Content-Type": "application/json",
      },
      body: JSON.stringify({
        default_provider_id: draft.defaultProviderId ?? "",
        default_model_id: draft.defaultModelId ?? "",
        reasoning_effort: draft.reasoningEffort ?? "",
      }),
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "Could not save default model";
      throw new HttpError(message, response.status);
    }
    return agentResponseToConfig(await response.json() as AgentResponse);
  }

  private async saveAgentRequest(
    accessToken: string,
    path: string,
    method: "POST" | "PUT",
    draft: DraftAgentConfig,
    failureMessage: string,
  ): Promise<AgentConfig> {
    assertAccessToken(accessToken);
    const requestBody: Record<string, unknown> = {
      name: draft.name,
      primary_working_dir: draft.primaryWorkingDir ?? "",
      additional_working_dirs: draft.additionalWorkingDirs ?? [],
      mcp_servers: draft.mcpServers ?? [],
      system_prompt_mode: draft.systemPromptMode ?? "code",
    };
    if (draft.customInstructions !== undefined) requestBody.custom_instructions = draft.customInstructions;
    if (draft.shellNetwork !== undefined) requestBody.shell_network = draft.shellNetwork;
    if (draft.sshAccess !== undefined) requestBody.ssh_access = draft.sshAccess;
    if (draft.fileAccess !== undefined) requestBody.file_access = draft.fileAccess;
    if (draft.defaultProviderId !== undefined) requestBody.default_provider_id = draft.defaultProviderId;
    if (draft.defaultModelId !== undefined) requestBody.default_model_id = draft.defaultModelId;
    if (draft.reasoningEffort !== undefined) requestBody.reasoning_effort = draft.reasoningEffort;
    const response = await fetch(`${this.baseURL}${path}`, {
      method,
      headers: {
        Authorization: `Bearer ${accessToken}`,
        "Content-Type": "application/json",
      },
      body: JSON.stringify(requestBody),
    });

    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || failureMessage;
      throw new HttpError(message, response.status);
    }

    const body = (await response.json()) as AgentResponse;
    const result: AgentConfig = {
      id: body.id,
      fileAccess: body.file_access ?? draft.fileAccess,
      name: body.name ?? draft.name,
      systemPrompt: body.system_prompt ?? "",
      systemPromptMode: body.system_prompt_mode ?? draft.systemPromptMode ?? "code",
      voice: body.voice ?? draft.voice,
      temperature:
        typeof body.temperature === "number" ? body.temperature : draft.temperature,
    };
    if (body.shell_network !== undefined || draft.shellNetwork !== undefined) {
      result.shellNetwork = body.shell_network === "all" ? "all" : draft.shellNetwork ?? "none";
    }
    if (body.ssh_access !== undefined || draft.sshAccess !== undefined) {
      result.sshAccess = body.ssh_access === "agent" || body.ssh_access === "host" ? body.ssh_access : draft.sshAccess ?? "none";
    }
    if (body.mcp_servers !== undefined || draft.mcpServers !== undefined) {
      result.mcpServers = body.mcp_servers ?? draft.mcpServers ?? [];
    }
    if (body.default_provider_id !== undefined || draft.defaultProviderId !== undefined) {
      result.defaultProviderId = body.default_provider_id ?? draft.defaultProviderId ?? "";
    }
    if (body.default_model_id !== undefined || draft.defaultModelId !== undefined) {
      result.defaultModelId = body.default_model_id ?? draft.defaultModelId ?? "";
    }
    if (body.reasoning_effort !== undefined || draft.reasoningEffort !== undefined) {
      result.reasoningEffort = body.reasoning_effort ?? draft.reasoningEffort ?? "";
    }
    if (body.primary_working_dir !== undefined || draft.primaryWorkingDir !== undefined) {
      result.primaryWorkingDir = body.primary_working_dir ?? draft.primaryWorkingDir ?? "";
    }
    if (body.additional_working_dirs !== undefined || draft.additionalWorkingDirs !== undefined) {
      result.additionalWorkingDirs = body.additional_working_dirs ?? draft.additionalWorkingDirs ?? [];
    }
    return result;
  }

  async listAgents(accessToken: string): Promise<AgentConfig[]> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/agents`, {
      headers: { Authorization: `Bearer ${accessToken}` },
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "Could not load agents";
      throw new HttpError(message, response.status);
    }
    const body = await response.json() as AgentListResponse;
    return (body.items ?? []).map((item) => agentResponseToConfig(item));
  }

  async listSkills(accessToken: string): Promise<SkillSummary[]> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/v1/skills`, {
      headers: { Authorization: `Bearer ${accessToken}` },
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "无法读取 Skill 列表";
      throw new HttpError(message, response.status);
    }
    const body = await response.json() as SkillListResponse;
    return body.items ?? [];
  }

  async readSkill(accessToken: string, name: string): Promise<SkillDetails> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/v1/skills/${encodeURIComponent(name)}`, {
      headers: { Authorization: `Bearer ${accessToken}` },
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "无法读取 Skill 内容";
      throw new HttpError(message, response.status);
    }
    return await response.json() as SkillDetails;
  }

  async createSkill(accessToken: string, input: SkillCreateInput): Promise<SkillSummary> {
    assertAccessToken(accessToken);
    const response = await fetch(`${this.baseURL}/v1/skills`, {
      method: "POST",
      headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
      body: JSON.stringify(input),
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")) || "无法创建 Skill";
      throw new HttpError(message, response.status);
    }
    return await response.json() as SkillSummary;
  }
}

function agentResponseToConfig(body: AgentResponse): AgentConfig {
  const result: AgentConfig = {
    id: body.id,
    name: body.name ?? "Agent",
    systemPrompt: body.system_prompt ?? "",
    systemPromptMode: body.system_prompt_mode ?? "code",
    customInstructions: body.custom_instructions ?? "",
    voice: body.voice ?? "Warm studio",
    temperature: typeof body.temperature === "number" ? body.temperature : 0.4,
    mcpServers: body.mcp_servers ?? [],
    primaryWorkingDir: body.primary_working_dir ?? "",
    additionalWorkingDirs: body.additional_working_dirs ?? [],
  };
  if (body.default_provider_id !== undefined) result.defaultProviderId = body.default_provider_id;
  if (body.default_model_id !== undefined) result.defaultModelId = body.default_model_id;
  if (body.reasoning_effort !== undefined) result.reasoningEffort = body.reasoning_effort;
  if (body.shell_network !== undefined) result.shellNetwork = body.shell_network === "all" ? "all" : "none";
  if (body.ssh_access !== undefined) result.sshAccess = body.ssh_access === "agent" || body.ssh_access === "host" ? body.ssh_access : "none";
  if (body.file_access !== undefined) result.fileAccess = body.file_access;
  return result;
}

function parseAccessToken(body: unknown) {
  if (
    body &&
    typeof body === "object" &&
    "access_token" in body &&
    typeof body.access_token === "string"
  ) {
    return body.access_token;
  }
  throw new Error("Login response did not include an access token");
}

function assertAccessToken(accessToken: string) {
  if (!accessToken) {
    throw new Error("Not logged in");
  }
}
