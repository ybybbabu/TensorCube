import { getBackendURL } from "./backendConfig";
import { HttpError } from "./httpClient";

export interface CustomInterfaceSchema {
  version: 1;
  layout?: string;
  columns?: number;
  elements: InterfaceElement[];
}

export interface InterfaceElement {
  id?: string;
  type: string;
  span?: number;
  props?: Record<string, unknown>;
  children?: InterfaceElement[];
  elements?: InterfaceElement[];
}

export interface InterfaceSettings {
  embed_allow_hosts: string[];
  updated_at?: string;
}

export interface CustomInterface {
  id: string;
  name: string;
  description: string;
  schema: CustomInterfaceSchema;
  version: number;
  created_at: string;
  updated_at: string;
}

export interface InterfaceAutomation {
  task_id?: string;
  prompt: string;
  recurrence: "once" | "interval" | "cron";
  interval_seconds: number;
  cron_expression?: string;
  enabled: boolean;
  /** 模型选择（空表示继承用户默认模型）。 */
  model_provider_id?: string;
  model_id?: string;
  reasoning_effort?: string;
  status: "inactive" | "active" | "paused" | "running" | "completed" | "error" | string;
  next_run_at?: string;
  last_run_at?: string;
  last_error?: string;
  run_count: number;
}

interface ItemsResponse<T> { items: T[] }

export class InterfaceHttpClient {
  constructor(private readonly baseURL = getBackendURL()) {}

  list(token: string) {
    return this.request<ItemsResponse<CustomInterface>>(token, "/v1/interfaces");
  }

  getSettings(token: string) {
    return this.request<InterfaceSettings>(token, "/v1/interfaces/settings");
  }

  updateSettings(token: string, embedAllowHosts: string[]) {
    return this.request<InterfaceSettings>(token, "/v1/interfaces/settings", {
      method: "PUT",
      body: JSON.stringify({ embed_allow_hosts: embedAllowHosts }),
    });
  }

  get(token: string, id: string) {
    return this.request<CustomInterface>(token, `/v1/interfaces/${encodeURIComponent(id)}`);
  }

  create(token: string, input: { name: string; description: string; schema: CustomInterfaceSchema }) {
    return this.request<CustomInterface>(token, "/v1/interfaces", {
      method: "POST",
      body: JSON.stringify(input),
    });
  }

  patch(token: string, id: string, input: { name?: string; description?: string; schema?: CustomInterfaceSchema; version?: number }) {
    return this.request<CustomInterface>(token, `/v1/interfaces/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
  }

  async remove(token: string, id: string) {
    await this.request<void>(token, `/v1/interfaces/${encodeURIComponent(id)}`, { method: "DELETE" });
  }

  getAutomation(token: string, id: string) {
    return this.request<InterfaceAutomation>(token, `/v1/interfaces/${encodeURIComponent(id)}/automation`);
  }

  saveAutomation(token: string, id: string, input: Omit<InterfaceAutomation, "task_id" | "status" | "next_run_at" | "last_run_at" | "last_error" | "run_count">) {
    return this.request<InterfaceAutomation>(token, `/v1/interfaces/${encodeURIComponent(id)}/automation`, {
      method: "PUT",
      body: JSON.stringify(input),
    });
  }

  runAutomation(token: string, id: string) {
    return this.request<void>(token, `/v1/interfaces/${encodeURIComponent(id)}/automation/run`, { method: "POST" });
  }

  pauseAutomation(token: string, id: string) {
    return this.request<void>(token, `/v1/interfaces/${encodeURIComponent(id)}/automation/pause`, { method: "POST" });
  }

  resumeAutomation(token: string, id: string) {
    return this.request<void>(token, `/v1/interfaces/${encodeURIComponent(id)}/automation/resume`, { method: "POST" });
  }

  private async request<T>(token: string, path: string, init: RequestInit = {}): Promise<T> {
    const response = await fetch(`${this.baseURL}${path}`, {
      ...init,
      headers: {
        Authorization: `Bearer ${token}`,
        ...(init.body ? { "Content-Type": "application/json" } : {}),
        ...init.headers,
      },
    });
    if (!response.ok) {
      throw new HttpError((await response.text().catch(() => "")) || "界面请求失败", response.status);
    }
    // Run/pause/resume endpoints intentionally return an empty 202/204
    // response. Do not try to parse an empty body as JSON.
    if (response.status === 202 || response.status === 204) return undefined as T;
    return response.json() as Promise<T>;
  }
}
