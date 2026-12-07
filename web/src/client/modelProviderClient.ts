import { getBackendURL } from "./backendConfig";

export const MODEL_PROVIDERS_STORAGE_KEY = "models.providers";

export type ModelProviderProtocol = "openai-chat" | "openai-responses" | "anthropic";

export interface ModelConfig {
  id: string;
  name?: string;
  reasoningEffort?: string;
  inputPricePerMillion?: number;
  outputPricePerMillion?: number;
  maxContextTokens?: number;
  maxOutputTokens?: number;
}

export interface ModelProviderConfig {
  id: string;
  name: string;
  protocol: ModelProviderProtocol;
  baseUrl: string;
  apiKey: string;
  models: ModelConfig[];
}

export interface ModelProviderWire {
  id: string;
  name: string;
  protocol: ModelProviderProtocol;
  base_url: string;
  api_key: string;
  models: Array<{
    id: string;
    name?: string;
    reasoning_effort?: string;
    input_price_per_million?: number;
    output_price_per_million?: number;
    max_context_tokens?: number;
    max_output_tokens?: number;
  }>;
}

export function readModelProviders(): ModelProviderConfig[] {
  try {
    const items = JSON.parse(window.localStorage.getItem(MODEL_PROVIDERS_STORAGE_KEY) ?? "[]") as ModelProviderConfig[];
    return items.map((item) => ({
      ...item,
      models: (item.models ?? []).map((model) => typeof model === "string" ? { id: model } : model),
    }));
  } catch {
    return [];
  }
}

export function storeModelProviders(providers: ModelProviderConfig[]) {
  window.localStorage.setItem(MODEL_PROVIDERS_STORAGE_KEY, JSON.stringify(providers));
  window.dispatchEvent(new Event("models:providers-changed"));
}

export async function loadModelProviders(accessToken: string): Promise<ModelProviderConfig[]> {
  const response = await fetch(`${getBackendURL()}/v1/model-providers`, {
    headers: { Authorization: `Bearer ${accessToken}` },
    cache: "no-store",
  });
  if (!response.ok) {
    throw new Error((await response.text().catch(() => "")) || `HTTP ${response.status}`);
  }
  const body = await response.json() as { items?: ModelProviderWire[] };
  const providers = (body.items ?? []).map(fromWire);
  storeModelProviders(providers);
  return providers;
}

export function fromWire(provider: ModelProviderWire): ModelProviderConfig {
  return {
    id: provider.id,
    name: provider.name,
    protocol: provider.protocol,
    baseUrl: provider.base_url,
    apiKey: provider.api_key,
    models: (provider.models ?? []).map((model) => ({
      id: model.id,
      name: model.name,
      reasoningEffort: model.reasoning_effort,
      inputPricePerMillion: model.input_price_per_million,
      outputPricePerMillion: model.output_price_per_million,
      maxContextTokens: model.max_context_tokens,
      maxOutputTokens: model.max_output_tokens,
    })),
  };
}
