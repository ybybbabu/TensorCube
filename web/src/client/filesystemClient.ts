import { getBackendURL } from "./backendConfig";

export interface DirectoryBrowserItem {
  path: string;
  name: string;
  is_dir: boolean;
}

export interface DirectoryBrowserResponse {
  current: string;
  parent: string;
  items: DirectoryBrowserItem[];
}

export async function listDirectories(accessToken: string, path = ""): Promise<DirectoryBrowserResponse> {
  const query = path ? `?path=${encodeURIComponent(path)}` : "";
  const response = await fetch(`${getBackendURL()}/v1/filesystem/directories${query}`, {
    headers: { Authorization: `Bearer ${accessToken}` },
  });
  if (!response.ok) {
    throw new Error((await response.text().catch(() => "")) || "Unable to browse directories");
  }
  return response.json() as Promise<DirectoryBrowserResponse>;
}
