import { Activity, AudioLines, Mic, RotateCw, Save } from "lucide-react";
import { useEffect, useState } from "react";
import {
  SpeechSettingsClient,
  type SpeechServiceStatus,
  type SpeechSettings as SpeechSettingsValue,
  type SpeechTarget,
} from "../client/speechSettingsClient";

const services = {
  asr: { label: "ASR", name: "FunASR", id: "funasr", placeholder: "ws://127.0.0.1:10095", Icon: Mic },
  tts: { label: "TTS", name: "CosyVoice", id: "cosyvoice", placeholder: "http://127.0.0.1:9233", Icon: AudioLines },
} as const;

interface SpeechSettingsProps {
  accessToken: string;
  enabled: boolean;
}

export function SpeechSettings({ accessToken, enabled }: SpeechSettingsProps) {
  const [settings, setSettings] = useState<SpeechSettingsValue | null>(null);
  const [loadError, setLoadError] = useState("");

  useEffect(() => {
    if (!enabled || !accessToken) return;
    const controller = new AbortController();
    queueMicrotask(() => {
      if (controller.signal.aborted) return;
      void new SpeechSettingsClient().get(accessToken, controller.signal).then(
        (value) => {
          if (!controller.signal.aborted) {
            setSettings(value);
            setLoadError("");
          }
        },
        (error) => {
          if (!controller.signal.aborted) {
            setLoadError(error instanceof Error ? error.message : "Speech settings request failed");
          }
        },
      );
    });
    return () => controller.abort();
  }, [accessToken, enabled]);

  return (
    <section className="speech-settings" aria-label="Speech settings">
      <div className="panel-heading"><Activity size={18} aria-hidden="true" /><h2>Speech services</h2></div>
      {loadError ? <p role="alert">{loadError}</p> : null}
      {enabled && !settings && !loadError ? <p role="status">Loading speech settings</p> : null}
      {settings ? (Object.keys(services) as SpeechTarget[]).map((target) => (
        <SpeechServiceCard
          key={target}
          target={target}
          accessToken={accessToken}
          saved={settings[target]}
          onStatusChange={(status) => {
            setSettings((current) => current && { ...current, [target]: status });
          }}
        />
      )) : null}
    </section>
  );
}

function SpeechServiceCard({ target, accessToken, saved, onStatusChange }: {
  target: SpeechTarget;
  accessToken: string;
  saved: SpeechServiceStatus;
  onStatusChange(status: SpeechServiceStatus): void;
}) {
  const { Icon, name, label, id, placeholder } = services[target];
  const [draft, setDraft] = useState<{ endpoint: string; enabled: boolean } | null>(null);
  const { endpoint, enabled } = draft ?? saved;
  const [operation, setOperation] = useState<"save" | "check" | null>(null);
  const [error, setError] = useState("");
  const changed = endpoint.trim() !== saved.endpoint || enabled !== saved.enabled;

  const apply = async (action: "save" | "check") => {
    setOperation(action);
    setError("");
    try {
      const client = new SpeechSettingsClient();
      const status = action === "save"
        ? await client.save(accessToken, target, { provider: id, endpoint, enabled })
        : await client.probe(accessToken, target);
      setDraft(null);
      onStatusChange(status);
    } catch (error) {
      setError(error instanceof Error ? error.message : "Speech settings request failed");
    } finally {
      setOperation(null);
    }
  };

  const availability = !saved.enabled ? "Disabled" : saved.ready ? "Available" : saved.error ? "Unavailable" : "Not checked";
  return (
    <form className="speech-service-card" aria-label={label} onSubmit={(event) => {
      event.preventDefault();
      if (changed && !operation) void apply("save");
    }}>
      <header><Icon size={18} aria-hidden="true" /><strong>{label} · {name}</strong></header>
      <label>
        <span>Endpoint</span>
        <input aria-label={`${label} endpoint`} value={endpoint} placeholder={placeholder} required={enabled}
          disabled={operation !== null} onChange={(event) => setDraft({ endpoint: event.target.value, enabled })} />
      </label>
      <label className="speech-service-enabled">
        <input type="checkbox" aria-label={`${label} enabled`} checked={enabled} disabled={operation !== null}
          onChange={(event) => setDraft({ endpoint, enabled: event.target.checked })} />
        <span>Enabled</span>
      </label>
      <div className="speech-service-footer">
        <span className="probe-status" role="status" data-ok={saved.enabled && Boolean(saved.checked_at) ? saved.ready : undefined}>{availability}</span>
        <div className="speech-service-actions">
          <button className="secondary-button" type="button"
            onClick={() => void apply("check")} disabled={operation !== null || changed || !saved.enabled}>
            <RotateCw size={15} aria-hidden="true" />{operation === "check" ? "Checking" : "Check"}
          </button>
          <button className="secondary-button" type="submit" disabled={operation !== null || !changed}>
            <Save size={15} aria-hidden="true" />{operation === "save" ? "Saving..." : "Save"}
          </button>
        </div>
      </div>
      {error || saved.error ? <span className="probe-status" data-ok="false" role="alert">{error || saved.error}</span> : null}
      {saved.checked_at ? <small><span>Last checked</span>{" "}<time dateTime={saved.checked_at}>{new Date(saved.checked_at).toLocaleString()}</time></small> : null}
    </form>
  );
}
