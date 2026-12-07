import { getBackendURL } from "./backendConfig";
import { HttpError } from "./httpClient";

export type SpeechTarget = "asr" | "tts";

export interface SpeechServiceConfig {
  provider: string;
  endpoint: string;
  enabled: boolean;
}

export interface SpeechServiceStatus extends SpeechServiceConfig {
  ready: boolean;
  error?: string;
  checked_at?: string;
}

export type SpeechSettings = Record<SpeechTarget, SpeechServiceStatus>;

export class SpeechSettingsClient {
  constructor(private readonly baseURL = getBackendURL()) {}

  get(accessToken: string, signal?: AbortSignal) {
    return this.request<SpeechSettings>(accessToken, "/v1/system/speech", { signal });
  }

  probe(accessToken: string, target: SpeechTarget) {
    return this.request<SpeechServiceStatus>(accessToken, "/v1/system/speech/probe", {
      method: "POST",
      body: JSON.stringify({ target }),
    });
  }

  save(accessToken: string, target: SpeechTarget, value: SpeechServiceConfig) {
    return this.request<SpeechServiceStatus>(accessToken, "/v1/system/speech", {
      method: "PUT",
      body: JSON.stringify({ target, ...value }),
    });
  }

  private async request<T>(accessToken: string, path: string, init: RequestInit): Promise<T> {
    const response = await fetch(`${this.baseURL}${path}`, {
      ...init,
      headers: {
        Authorization: `Bearer ${accessToken}`,
        ...(init.body ? { "Content-Type": "application/json" } : {}),
      },
    });
    if (!response.ok) {
      const message = (await response.text().catch(() => "")).trim() || "Speech settings request failed";
      throw new HttpError(message, response.status);
    }
    return response.json() as Promise<T>;
  }
}
