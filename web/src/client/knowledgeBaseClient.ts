import { getBackendURL } from "./backendConfig";
import { HttpError } from "./httpClient";

export interface KnowledgeBase {
  id: string;
  name: string;
  root_path: string;
  created_at: string;
  updated_at: string;
}

export interface KnowledgeBaseFile {
  path: string;
  name: string;
  is_dir: boolean;
  size: number;
  modified_at: string;
}

interface ItemsResponse<T> { items: T[] }

export class KnowledgeBaseHttpClient {
  constructor(private readonly baseURL = getBackendURL()) {}

  list(token: string) { return this.request<ItemsResponse<KnowledgeBase>>(token, "/v1/knowledge-bases"); }

  create(token: string, input: { name: string; rootPath: string }) {
    return this.request<KnowledgeBase>(token, "/v1/knowledge-bases", {
      method: "POST",
      body: JSON.stringify({ name: input.name, root_path: input.rootPath }),
    });
  }

  update(token: string, id: string, input: { name: string; rootPath: string }) {
    return this.request<KnowledgeBase>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}`, {
      method: "PUT",
      body: JSON.stringify({ name: input.name, root_path: input.rootPath }),
    });
  }

  async remove(token: string, id: string) {
    await this.request<void>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}`, { method: "DELETE" });
  }

  tree(token: string, id: string) {
    return this.request<ItemsResponse<KnowledgeBaseFile>>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}/tree`);
  }

  readFile(token: string, id: string, path: string) {
    return this.request<{ path: string; content: string }>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}/file?path=${encodeURIComponent(path)}`);
  }

  writeFile(token: string, id: string, path: string, content: string) {
    return this.request<void>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}/file`, {
      method: "PUT",
      body: JSON.stringify({ path, content }),
    });
  }

  createFile(token: string, id: string, name: string, content: string) {
    return this.request<void>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}/file`, {
      method: "POST",
      body: JSON.stringify({ path: name, content }),
    });
  }

  async removeFile(token: string, id: string, path: string) {
    await this.request<void>(token, `/v1/knowledge-bases/${encodeURIComponent(id)}/file?path=${encodeURIComponent(path)}`, { method: "DELETE" });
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
      throw new HttpError((await response.text().catch(() => "")) || "知识库请求失败", response.status);
    }
    if (response.status === 204) return undefined as T;
    return response.json() as Promise<T>;
  }
}
