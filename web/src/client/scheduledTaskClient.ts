import type { MCPServerConfig } from "./contracts";
import { getBackendURL } from "./backendConfig";
import { HttpError } from "./httpClient";

export type ScheduledRecurrence = "once" | "interval" | "cron";
export type ScheduledTargetMode = "conversation" | "project" | "new_conversation";

export interface ScheduledTask {
  id: string;
  name: string;
  description: string;
  prompt: string;
  recurrence: ScheduledRecurrence;
  interval_seconds: number;
  cron_expression: string;
  timezone?: string;
  target_mode: ScheduledTargetMode;
  conversation_id?: string;
  project_path?: string;
  agent_id?: string;
  model_provider_id?: string;
  model_id?: string;
  reasoning_effort?: string;
  primary_working_dir?: string;
  additional_working_dirs?: string[];
  primary_mode?: "direct" | "worktree";
  additional_modes?: ("direct" | "worktree")[];
  mcp_servers?: MCPServerConfig[];
  active_skills?: string[];
  status: "active" | "paused" | "completed" | "running" | "error";
  next_run_at?: string;
  last_run_at?: string;
  last_error?: string;
  run_count: number;
  created_at: string;
  updated_at: string;
}

export type ScheduledTaskInput = Omit<
  ScheduledTask,
  "id" | "status" | "next_run_at" | "last_run_at" | "last_error" | "run_count" | "created_at" | "updated_at"
> & { status?: ScheduledTask["status"] };

export class ScheduledTaskHttpClient {
  constructor(private readonly baseURL = getBackendURL()) {}

  list(token: string) {
    return this.request<{ items: ScheduledTask[] }>(token, "/v1/scheduled-tasks");
  }

  create(token: string, input: ScheduledTaskInput) {
    return this.request<ScheduledTask>(token, "/v1/scheduled-tasks", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  update(token: string, id: string, input: ScheduledTaskInput) {
    return this.request<ScheduledTask>(token, `/v1/scheduled-tasks/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify(input),
    });
  }

  pause(token: string, id: string) {
    return this.request<void>(token, `/v1/scheduled-tasks/${encodeURIComponent(id)}/pause`, { method: "POST" });
  }

  resume(token: string, id: string) {
    return this.request<void>(token, `/v1/scheduled-tasks/${encodeURIComponent(id)}/resume`, { method: "POST" });
  }

  run(token: string, id: string) {
    return this.request<void>(token, `/v1/scheduled-tasks/${encodeURIComponent(id)}/run`, { method: "POST" });
  }

  remove(token: string, id: string) {
    return this.request<void>(token, `/v1/scheduled-tasks/${encodeURIComponent(id)}`, { method: "DELETE" });
  }

  private async request<T>(token: string, path: string, init: RequestInit = {}) {
    const response = await fetch(`${this.baseURL}${path}`, {
      ...init,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(init.body ? { "Content-Type": "application/json" } : {}),
        ...init.headers,
      },
    });
    if (!response.ok) {
      throw new HttpError((await response.text().catch(() => "")) || "定时任务请求失败", response.status);
    }
    if (response.status === 204 || response.status === 202) return undefined as T;
    return response.json() as Promise<T>;
  }
}
