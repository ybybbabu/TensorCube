import { Activity, Bot, Cloud, Gauge, Languages, MessageCircle, Palette, Radio, Settings2, X } from "lucide-react";
import { useEffect, useState } from "react";
import type { ComponentProps, FormEvent } from "react";
import type { ThemeId } from "../theme";
import type { LanguageId } from "../language";
import type { RuntimeConfig } from "../client/runtimeConfig";
import { AgentEditor } from "./AgentEditor";
import { RuntimePicker } from "./RuntimePicker";
import { fetchUsageConsent, persistUsageConsent, USAGE_STATS_ENABLED, type UsageConsent } from "./UsageStatsConsentDialog";
import { ThemePicker } from "./ThemePicker";
import { SpeechSettings } from "./SpeechSettings";
import { ModelProviderManager } from "./ModelProviderManager";
import { WeChatSettings } from "./WeChatSettings";
import { LanguagePicker } from "./LanguagePicker";

interface SettingsDrawerProps extends Omit<ComponentProps<typeof AgentEditor>, "onSave"> {
  isOpen: boolean;
  theme: ThemeId;
  language: LanguageId;
  runtimeConfig: RuntimeConfig;
  desktop: boolean;
  accessToken: string;
  speechSettingsEnabled: boolean;
  messageCacheLimit: number;
  onMessageCacheLimitChange(value: number): void;
  onClose(): void;
  onThemeChange(theme: ThemeId): void;
  onLanguageChange(language: LanguageId): void;
  onRuntimeChange(config: RuntimeConfig): void;
  onSave(event: FormEvent<HTMLFormElement>): Promise<boolean>;
  saveDefaultModel(): Promise<boolean>;
}

export function SettingsDrawer({ isOpen, theme, language, runtimeConfig, desktop, accessToken, speechSettingsEnabled, messageCacheLimit, onMessageCacheLimitChange, onClose, onThemeChange, onLanguageChange, onRuntimeChange, saveDefaultModel, ...editorProps }: SettingsDrawerProps) {
  const [activeTab, setActiveTab] = useState<"agent" | "models" | "runtime" | "speech" | "channels" | "performance" | "appearance" | "language">("agent");
  if (!isOpen) return null;

  return (
    <aside className="settings-drawer" data-open="true" role="dialog" aria-modal="true" aria-label="Settings">
      <header>
        <div><Settings2 size={18} aria-hidden="true" /><strong>Settings</strong></div>
        <button className="icon-button" type="button" onClick={onClose} aria-label="Close settings" title="Close settings">
          <X size={18} aria-hidden="true" />
        </button>
      </header>
      <div className="settings-body">
        <div className="settings-tabs" role="tablist" aria-label="Settings sections">
          {([['agent', 'Agent', Bot], ['models', 'Models', Cloud], ['runtime', 'Runtime', Radio], ['speech', 'Speech', Activity], ['channels', 'Conversation channels', MessageCircle], ['performance', 'Performance', Gauge], ['appearance', 'Appearance', Palette], ['language', 'Language', Languages]] as const).map(([id, label, Icon]) => (
            <button
              key={id}
              type="button"
              role="tab"
              aria-selected={activeTab === id}
              data-active={activeTab === id}
              onClick={() => setActiveTab(id)}
            >
              <Icon size={16} aria-hidden="true" />
              {label}
            </button>
          ))}
        </div>
        <div className="settings-content">
          {activeTab === "agent" ? <AgentEditor {...editorProps} accessToken={accessToken} /> : null}
          {activeTab === "models" ? (
            <ModelProviderManager
              accessToken={accessToken}
              defaultModel={{
                providerId: editorProps.draft.defaultProviderId ?? "",
                modelId: editorProps.draft.defaultModelId ?? "",
                reasoningEffort: editorProps.draft.reasoningEffort ?? "",
                isSaving: editorProps.isSaving,
                status: editorProps.status,
                onChange: (defaultProviderId, defaultModelId, reasoningEffort) => editorProps.onDraftChange({
                  ...editorProps.draft, defaultProviderId, defaultModelId, reasoningEffort,
                }),
                onSave: saveDefaultModel,
              }}
            />
          ) : null}
          {activeTab === "runtime" ? <RuntimePicker value={runtimeConfig} desktop={desktop} onChange={onRuntimeChange} /> : null}
          {activeTab === "speech" ? <SpeechSettings key={accessToken} accessToken={accessToken} enabled={speechSettingsEnabled} /> : null}
          {activeTab === "channels" ? <div className="channel-settings"><div className="channel-subtabs" role="tablist" aria-label="Conversation channels"><button type="button" role="tab" aria-selected="true" data-active="true">WeChat</button></div><WeChatSettings accessToken={accessToken} defaultAgentId={editorProps.agent?.id} defaultWorkingDir={editorProps.draft.primaryWorkingDir} /></div> : null}
          {activeTab === "performance" ? <PerformanceSettings accessToken={accessToken} messageCacheLimit={messageCacheLimit} onMessageCacheLimitChange={onMessageCacheLimitChange} /> : null}
          {activeTab === "appearance" ? <ThemePicker value={theme} onChange={onThemeChange} /> : null}
          {activeTab === "language" ? <LanguagePicker value={language} onChange={onLanguageChange} /> : null}
        </div>
      </div>
    </aside>
  );
}

function PerformanceSettings({ accessToken, messageCacheLimit, onMessageCacheLimitChange, onUsageConsentChange }: { accessToken: string; messageCacheLimit: number; onMessageCacheLimitChange(value: number): void; onUsageConsentChange?(value: UsageConsent): void }) {
  // The choice is persisted server-side (usage_consent), defaulting to
  // declined until the fetch resolves.
  const [usageEnabled, setUsageEnabled] = useState(false);
  useEffect(() => {
    if (!USAGE_STATS_ENABLED || !accessToken) return;
    let canceled = false;
    void fetchUsageConsent(accessToken).then((state) => {
      if (!canceled) setUsageEnabled(state.usage_consent === "granted");
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken]);
  const toggleUsage = () => {
    const next: UsageConsent = usageEnabled ? "declined" : "granted";
    setUsageEnabled(next === "granted");
    onUsageConsentChange?.(next);
    void persistUsageConsent(accessToken, next);
  };
  return (
    <section className="panel config-panel performance-settings">
      <div className="panel-heading"><Gauge size={18} aria-hidden="true" /><h2>Performance</h2></div>
      <label>
        <span>Message cache conversations</span>
        <input type="number" min={1} max={100} step={1} value={messageCacheLimit} onChange={(event) => onMessageCacheLimitChange(Number(event.target.value))} />
      </label>
      <p className="muted-status">Only limits the number of loaded conversations kept in frontend memory. Evicted conversations are loaded from the database when opened again.</p>
      {USAGE_STATS_ENABLED ? <>
      <label className="switch-control performance-usage-toggle">
        <input type="checkbox" checked={usageEnabled} onChange={toggleUsage} />
        <span>匿名使用统计{usageEnabled ? "（已开启）" : "（已关闭）"}</span>
      </label>
      <p className="muted-status">仅上报结构化功能埋点，不包含消息正文、密钥或文件内容。初始弹窗的选择也保存在这里。</p>
      </> : null}
    </section>
  );
}
