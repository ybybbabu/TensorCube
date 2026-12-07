import { getBackendURL } from "./backendConfig";

export interface UserPreferences {
  theme: string;
  language: string;
}

export class UserPreferencesClient {
  constructor(private readonly baseURL = getBackendURL()) {}

  async get(accessToken: string): Promise<UserPreferences> {
    const response = await fetch(`${this.baseURL}/v1/preferences`, {
      headers: { Authorization: `Bearer ${accessToken}` },
    });
    if (!response.ok) throw new Error(`load preferences failed: ${response.status}`);
    return response.json() as Promise<UserPreferences>;
  }

  async update(accessToken: string, preferences: { theme?: string; language?: string }): Promise<UserPreferences> {
    const response = await fetch(`${this.baseURL}/v1/preferences`, {
      method: "PATCH",
      headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
      body: JSON.stringify(preferences),
    });
    if (!response.ok) throw new Error(`save preferences failed: ${response.status}`);
    return response.json() as Promise<UserPreferences>;
  }
}
