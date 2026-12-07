import { Activity } from "lucide-react";
import type {
  RealtimeEvent,
  TTSBoundary,
  TranscriptPayload,
} from "../client/contracts";

interface EventTimelineProps {
  events: RealtimeEvent[];
}

export function EventTimeline({ events }: EventTimelineProps) {
  return (
    <section className="panel event-panel" aria-label="Conversation events">
      <div className="panel-heading">
        <Activity size={18} aria-hidden="true" />
        <h2>Event debug stream</h2>
      </div>

      <div className="debug-legend" aria-label="Debug fields">
        <span>Trace</span>
        <span>Correlation</span>
        <span>Raw payload</span>
      </div>

      <div className="event-list" aria-live="polite">
        {events.length === 0 ? (
          <p className="empty-state">No events yet.</p>
        ) : (
          events.map((event) => (
            <article className="event-row" key={event.id}>
              <div className="event-row-header">
                <span className="event-type">{event.type}</span>
                <span className="event-meta">
                  {event.turn_id} · {new Date(event.created_at).toLocaleTimeString()}
                </span>
              </div>
              <p>{formatPayload(event)}</p>
              <dl className="event-debug-grid">
                <div>
                  <dt>trace</dt>
                  <dd>{event.trace_id ?? "none"}</dd>
                </div>
                <div>
                  <dt>correlation</dt>
                  <dd>{event.correlation_id ?? "none"}</dd>
                </div>
                <div>
                  <dt>conversation</dt>
                  <dd>{event.conversation_id ?? "none"}</dd>
                </div>
                <div>
                  <dt>event</dt>
                  <dd>{event.id}</dd>
                </div>
              </dl>
              <details className="payload-details">
                <summary>Payload JSON</summary>
                <pre>{formatJson(event.payload ?? null)}</pre>
              </details>
            </article>
          ))
        )}
      </div>
    </section>
  );
}

function isTranscriptPayload(payload: unknown): payload is TranscriptPayload {
  return Boolean(payload && typeof payload === "object" && "text" in payload);
}

function isTTSChunkPayload(payload: unknown): payload is TTSBoundary {
  return Boolean(payload && typeof payload === "object" && "sequence" in payload && "codec" in payload);
}

function formatPayload(event: RealtimeEvent) {
  if (!event.payload) {
    return "No payload";
  }

  if (isTranscriptPayload(event.payload)) {
    return event.payload.text;
  }

  if (isTTSChunkPayload(event.payload)) {
    return `Speaking chunk ${event.payload.sequence} (${event.payload.codec})`;
  }

  if ("text" in event.payload && typeof event.payload.text === "string") {
    return event.payload.text;
  }

  return JSON.stringify(event.payload);
}

function formatJson(value: unknown) {
  return JSON.stringify(value ?? null, null, 2);
}
