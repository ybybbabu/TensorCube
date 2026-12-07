import { Mic, Square } from "lucide-react";

interface RecorderControlsProps {
  disabled: boolean;
  isRecording: boolean;
  isTurnActive: boolean;
  hasTurnHandle: boolean;
  onStart(): void;
  onStop(): void;
  onCancel(): void;
}

export function RecorderControls({
  disabled,
  isRecording,
  isTurnActive,
  hasTurnHandle,
  onStart,
  onStop,
  onCancel,
}: RecorderControlsProps) {
  return (
    <>
      <div className="recording-state" data-recording={isRecording}>
        <span>{isRecording ? "Recording" : "Ready"}</span>
      </div>

      <div className="turn-actions">
        <button
          className="primary-button start-button"
          type="button"
          onClick={onStart}
          disabled={disabled || isTurnActive}
        >
          <Mic size={16} aria-hidden="true" />
          {isRecording ? "Recording" : "Start recording"}
        </button>
        <button
          className="secondary-button"
          type="button"
          onClick={onStop}
          disabled={!isRecording || !hasTurnHandle}
        >
          <Square size={15} aria-hidden="true" />
          Stop recording
        </button>
        <button
          className="secondary-button"
          type="button"
          onClick={onCancel}
          disabled={!isTurnActive}
        >
          Cancel turn
        </button>
      </div>
    </>
  );
}
