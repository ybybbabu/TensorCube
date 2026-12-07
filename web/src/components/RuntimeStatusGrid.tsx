import type { RuntimeState } from "../state/runtimeReducer";

interface RuntimeStatusGridProps {
  runtime: RuntimeState;
}

export function RuntimeStatusGrid({ runtime }: RuntimeStatusGridProps) {
  return (
    <div className="status-grid" aria-live="polite">
      <div>
        <span>ASR partial</span>
        <strong>{runtime.asrPartial || "Waiting"}</strong>
      </div>
      <div>
        <span>ASR final</span>
        <strong>{runtime.asrFinal || "Waiting"}</strong>
      </div>
      <div>
        <span>Assistant</span>
        <strong>{runtime.assistantText || "Waiting"}</strong>
      </div>
      <div>
        <span>TTS</span>
        <strong>{runtime.ttsState}</strong>
      </div>
    </div>
  );
}
