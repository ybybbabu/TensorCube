import { Cpu, Database, Volume2 } from "lucide-react";
import type { RealtimeEvent, TTSBoundary } from "../client/contracts";

interface DebugPanelProps {
  assistantText: string;
  ttsState: string;
  events: RealtimeEvent[];
}

export function DebugPanel({ assistantText, ttsState, events }: DebugPanelProps) {
  const latestEvent = events[0];
  const latestAudio = events.find(isAudioEvent);

  return (
    <section className="panel output-panel" aria-label="Live speech output">
      <div className="panel-heading">
        <Volume2 size={18} aria-hidden="true" />
        <h2>Live output</h2>
      </div>
      <p className="assistant-output" aria-live="polite">
        {assistantText || "Start a turn to stream text."}
      </p>
      <p className="speech-state">
        <Cpu size={14} aria-hidden="true" />
        {ttsState}
      </p>

      <dl className="event-debug-grid">
        <div>
          <dt>trace</dt>
          <dd>{latestEvent?.trace_id ?? "none"}</dd>
        </div>
        <div>
          <dt>turn</dt>
          <dd>{latestEvent?.turn_id ?? "none"}</dd>
        </div>
        <div>
          <dt>conversation</dt>
          <dd>{latestEvent?.conversation_id ?? "none"}</dd>
        </div>
        <div>
          <dt>audio</dt>
          <dd>{formatAudio(latestAudio)}</dd>
        </div>
      </dl>

      <details className="payload-details">
        <summary>
          <Database size={14} aria-hidden="true" />
          Payload JSON
        </summary>
        <pre>{formatJson(latestEvent ?? null)}</pre>
      </details>
    </section>
  );
}

function isAudioEvent(event: RealtimeEvent) {
  return Boolean(event.payload && typeof event.payload === "object" && "codec" in event.payload);
}

function formatAudio(event: RealtimeEvent | undefined) {
  if (!event?.payload || !("codec" in event.payload)) {
    return "none";
  }

  const payload = event.payload as TTSBoundary & { sample_rate?: number };
  return payload.sample_rate
    ? `${payload.codec} ${payload.sample_rate} Hz`
    : payload.codec;
}

function formatJson(value: unknown) {
  return JSON.stringify(value ?? null, null, 2);
}
