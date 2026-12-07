import { AudioRecorder, type AudioRecorderLike } from "../client/audioRecorder";

export function useAudioRecorder(
  recorderFactory: () => AudioRecorderLike = () => new AudioRecorder(),
) {
  return recorderFactory;
}
