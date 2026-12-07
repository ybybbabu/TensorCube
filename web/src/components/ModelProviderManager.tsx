import { CircleHelp, Cloud, Download, LoaderCircle, Plus, RefreshCw, Save, Trash2 } from "lucide-react";
import { useEffect, useId, useState, type FormEvent } from "react";
import { getBackendURL } from "../client/backendConfig";
import {
  fromWire,
  loadModelProviders,
  readModelProviders,
  storeModelProviders,
  type ModelConfig,
  type ModelProviderConfig,
  type ModelProviderProtocol,
  type ModelProviderWire,
} from "../client/modelProviderClient";
import { ModelSelector } from "./ModelSelector";

export type { ModelConfig, ModelProviderConfig, ModelProviderProtocol } from "../client/modelProviderClient";

interface DefaultModelSettings {
  providerId: string;
  modelId: string;
  reasoningEffort: string;
  isSaving: boolean;
  status: string;
  onChange(providerId: string, modelId: string, reasoningEffort: string): void;
  onSave(event: FormEvent<HTMLFormElement>): Promise<boolean>;
}

export function ModelProviderManager({ accessToken, defaultModel }: { accessToken: string; defaultModel: DefaultModelSettings }) {
  const [providers, setProviders] = useState<ModelProviderConfig[]>(readModelProviders);
  const [selected, setSelected] = useState<string | null>(null);
  const [status, setStatus] = useState("");
  const [defaultSaveFailed, setDefaultSaveFailed] = useState(false);
  const tooltipId = useId();
  const current = providers.find((item) => item.id === selected);
  const store = (next: ModelProviderConfig[]) => { setProviders(next); storeModelProviders(next); };
  const request = async <T,>(path: string, init: RequestInit = {}): Promise<T> => {
    const response = await fetch(`${getBackendURL()}${path}`, { ...init, headers: { Authorization: `Bearer ${accessToken}`, ...(init.body ? { "Content-Type": "application/json" } : {}), ...init.headers } });
    if (!response.ok) throw new Error((await response.text()) || `HTTP ${response.status}`);
    return response.status === 204 ? undefined as T : response.json() as Promise<T>;
  };
  useEffect(() => { if (accessToken) void loadModelProviders(accessToken).then(setProviders).catch(() => undefined); }, [accessToken]);
  useEffect(() => { if (!selected && providers[0]) setSelected(providers[0].id); }, [providers, selected]);
  const update = (patch: Partial<ModelProviderConfig>) => { if (current) store(providers.map((item) => item.id === current.id ? { ...item, ...patch } : item)); };
  const saveCurrent = async () => {
    if (!current) return;
    setStatus("Saving...");
    try { const saved = await request<ModelProviderWire>(`/v1/model-providers/${encodeURIComponent(current.id)}`, { method: "PUT", body: JSON.stringify(toRequest(current)) }); const normalized = fromWire(saved); store(providers.map((item) => item.id === normalized.id ? normalized : item)); setStatus("Saved"); }
    catch (error) { setStatus(`Save failed: ${error instanceof Error ? error.message : "request failed"}`); }
  };
  const add = async () => {
    try { const created = await request<ModelProviderWire>("/v1/model-providers", { method: "POST", body: JSON.stringify(toRequest({ name: "New provider", protocol: "openai-chat", baseUrl: "https://api.openai.com/v1", apiKey: "", models: [] })) }); const normalized = fromWire(created); store([normalized, ...providers]); setSelected(normalized.id); }
    catch (error) { setStatus(`Could not create provider: ${error instanceof Error ? error.message : "request failed"}`); }
  };
  const discover = async () => {
    if (!current) return;
    setStatus("Discovering models...");
    try {
      const body = await request<{ models: ModelProviderWire["models"] }>(`/v1/model-providers/${encodeURIComponent(current.id)}/discover`, { method: "POST", body: JSON.stringify(toRequest(current)) });
      update({ models: mergeDiscoveredModels(current.models, body.models) });
      setStatus("Models discovered. Save provider to persist.");
    } catch (error) { setStatus(`Discovery failed: ${error instanceof Error ? error.message : "request failed"}`); }
  };
  const updateModel = (index: number, patch: Partial<ModelConfig>) => update({ models: current ? current.models.map((model, position) => position === index ? { ...model, ...patch } : model) : [] });
  const remove = async () => {
    if (!current) return;
    try { await request<void>(`/v1/model-providers/${encodeURIComponent(current.id)}`, { method: "DELETE" }); store(providers.filter((item) => item.id !== current.id)); setSelected(null); }
    catch (error) { setStatus(`Delete failed: ${error instanceof Error ? error.message : "request failed"}`); }
  };
  return <section className="model-provider-manager" aria-label="Model providers">
    <header className="model-provider-header">
      <div className="model-provider-heading">
        <Cloud size={18} aria-hidden="true" />
        <div><h2>Model providers</h2><p>Provider endpoints and model pricing are stored in your account profile.</p></div>
      </div>
      <div className="model-provider-header-actions">
        <form className="default-model-settings" onSubmit={async (event) => {
          event.preventDefault();
          setDefaultSaveFailed(false);
          const saved = await defaultModel.onSave(event);
          if (!saved) setDefaultSaveFailed(true);
        }}>
          <div className="default-model-heading">
            <span>默认模型</span>
            <button className="icon-button default-model-help" type="button" aria-label="默认模型说明" aria-describedby={tooltipId}>
              <CircleHelp size={14} aria-hidden="true" />
            </button>
            <span id={tooltipId} className="default-model-tooltip" role="tooltip">任务、界面指令和新对话未指定模型时使用。</span>
          </div>
          <ModelSelector
            providers={providers}
            placement="bottom"
            ariaLabel="默认模型"
            providerId={defaultModel.providerId}
            modelId={defaultModel.modelId}
            reasoningEffort={defaultModel.reasoningEffort}
            disabled={defaultModel.isSaving}
            onChange={(providerId, modelId, reasoningEffort) => {
              setDefaultSaveFailed(false);
              defaultModel.onChange(providerId, modelId, reasoningEffort);
            }}
          />
          <button
            className="icon-button default-model-save"
            type="submit"
            aria-label="保存默认模型"
            title="保存默认模型"
            disabled={defaultModel.isSaving || !defaultModel.providerId || !defaultModel.modelId}
          >
            {defaultModel.isSaving ? <LoaderCircle className="spin" size={15} aria-hidden="true" /> : <Save size={15} aria-hidden="true" />}
          </button>
        </form>
        <button className="primary-button" type="button" onClick={() => void add()}><Plus size={16} aria-hidden="true" />Add provider</button>
      </div>
    </header>
    {defaultSaveFailed ? <p className="management-error" role="alert">{defaultModel.status}</p> : null}
    <div className="model-provider-layout"><nav className="model-provider-list" aria-label="Providers">{providers.map((item) => <button key={item.id} type="button" data-active={item.id === selected} onClick={() => setSelected(item.id)}><strong>{item.name || "Unnamed provider"}</strong><span>{item.protocol}</span></button>)}{providers.length === 0 ? <p className="muted-status">No providers configured.</p> : null}</nav>
      {current ? <div className="model-provider-editor"><label><span>Name</span><input value={current.name} onChange={(event) => update({ name: event.target.value })} /></label><label><span>Protocol</span><select value={current.protocol} onChange={(event) => update({ protocol: event.target.value as ModelProviderProtocol })}><option value="openai-chat">OpenAI Chat Completions</option><option value="openai-responses">OpenAI Responses</option><option value="anthropic">Anthropic Messages</option></select></label><label><span>Base URL</span><input value={current.baseUrl} onChange={(event) => update({ baseUrl: event.target.value })} placeholder="https://api.openai.com/v1" /></label><label><span>API key</span><input type="password" value={current.apiKey} onChange={(event) => update({ apiKey: event.target.value })} /></label><div className="model-provider-actions"><button className="secondary-button" type="button" onClick={() => void discover()}><RefreshCw size={15} aria-hidden="true" />Discover models</button><button className="primary-button" type="button" onClick={() => void saveCurrent()}><Save size={15} aria-hidden="true" />Save provider</button></div>{status ? <p className="muted-status" role="status">{status}</p> : null}<div className="model-definition-list"><div className="model-definition-head"><span>Model</span><span>Reasoning</span><span>Input / M</span><span>Output / M</span><span>Context</span><span>Max output</span></div>{current.models.map((model, index) => <div className="model-definition-row" key={index}><input aria-label="Model ID" value={model.id} onChange={(event) => updateModel(index, { id: event.target.value })} placeholder="model-id" /><select aria-label="Reasoning effort" value={model.reasoningEffort ?? ""} onChange={(event) => updateModel(index, { reasoningEffort: event.target.value })}><option value="">Default</option><option value="low">Low</option><option value="medium">Medium</option><option value="high">High</option></select><input aria-label="Input price" type="number" min="0" value={model.inputPricePerMillion ?? ""} onChange={(event) => updateModel(index, { inputPricePerMillion: Number(event.target.value) || 0 })} /><input aria-label="Output price" type="number" min="0" value={model.outputPricePerMillion ?? ""} onChange={(event) => updateModel(index, { outputPricePerMillion: Number(event.target.value) || 0 })} /><input aria-label="Context window" type="number" min="0" value={model.maxContextTokens ?? ""} onChange={(event) => updateModel(index, { maxContextTokens: Number(event.target.value) || 0 })} /><input aria-label="Max output tokens" type="number" min="0" value={model.maxOutputTokens ?? ""} onChange={(event) => updateModel(index, { maxOutputTokens: Number(event.target.value) || 0 })} placeholder="32768" /><button className="icon-button danger-icon-button" type="button" onClick={() => update({ models: current.models.filter((_, position) => position !== index) })} aria-label="Delete model" title="Delete model"><Trash2 size={15} aria-hidden="true" /></button></div>)}<button className="secondary-button" type="button" onClick={() => update({ models: [...current.models, { id: "", reasoningEffort: "" }] })}><Plus size={15} aria-hidden="true" />Add model</button></div><p className="model-provider-note"><Download size={14} aria-hidden="true" />Discovery requests the Provider catalog through the backend.</p><button className="secondary-button danger-button model-provider-delete" type="button" onClick={() => void remove()}><Trash2 size={15} aria-hidden="true" />Delete provider</button></div> : <div className="model-provider-empty"><Cloud size={24} aria-hidden="true" /><strong>Add a model provider</strong></div>}
    </div>
  </section>;
}

function toRequest(provider: Omit<ModelProviderConfig, "id"> | ModelProviderConfig) {
  return { name: provider.name, protocol: provider.protocol, base_url: provider.baseUrl, api_key: provider.apiKey, models: provider.models.map((model) => ({ id: model.id, name: model.name, reasoning_effort: model.reasoningEffort, input_price_per_million: model.inputPricePerMillion, output_price_per_million: model.outputPricePerMillion, max_context_tokens: model.maxContextTokens, max_output_tokens: model.maxOutputTokens })) };
}

// Discovery replaces the catalog with what the endpoint reports, but a model
// that was already configured locally keeps its settings: prices, reasoning
// effort, and token limits are user choices the catalog cannot know. Only
// fields the existing entry leaves empty are filled from the fresh data.
function mergeDiscoveredModels(existing: ModelConfig[], discovered: ModelProviderWire["models"]): ModelConfig[] {
  const byID = new Map(existing.filter((model) => model.id.trim() !== "").map((model) => [model.id, model]));
  return discovered.map((item) => {
    const previous = byID.get(item.id);
    if (!previous) {
      return {
        id: item.id,
        name: item.name,
        reasoningEffort: item.reasoning_effort,
        inputPricePerMillion: item.input_price_per_million,
        outputPricePerMillion: item.output_price_per_million,
        maxContextTokens: item.max_context_tokens,
        maxOutputTokens: item.max_output_tokens,
      };
    }
    return {
      id: item.id,
      name: previous.name ?? item.name,
      reasoningEffort: previous.reasoningEffort ?? item.reasoning_effort,
      inputPricePerMillion: previous.inputPricePerMillion ?? item.input_price_per_million,
      outputPricePerMillion: previous.outputPricePerMillion ?? item.output_price_per_million,
      maxContextTokens: previous.maxContextTokens ?? item.max_context_tokens,
      maxOutputTokens: previous.maxOutputTokens ?? item.max_output_tokens,
    };
  });
}
