import type { AudioChunkPayload } from "./contracts";

export const TARGET_SAMPLE_RATE = 16000;
const defaultGetUserMediaTimeoutMs = 10000;

export interface AudioRecorderLike {
  readonly sampleRate?: number;
  start: (onChunk: (chunk: AudioChunkPayload) => void) => Promise<{ sampleRate: number }>;
  stop: () => void;
}

type ScriptProcessor = ScriptProcessorNode & {
  onaudioprocess: ((event: AudioProcessingEvent) => void) | null;
};

export function floatToPCM16Bytes(samples: Float32Array): Uint8Array {
  const buffer = new ArrayBuffer(samples.length * 2);
  const view = new DataView(buffer);
  for (let index = 0; index < samples.length; index += 1) {
    const clamped = Math.max(-1, Math.min(1, samples[index]));
    const value = clamped < 0 ? clamped * 0x8000 : clamped * 0x7fff;
    view.setInt16(index * 2, value, true);
  }
  return new Uint8Array(buffer);
}

export function floatToPCM16Base64(samples: Float32Array) {
  const bytes = floatToPCM16Bytes(samples);
  let binary = "";
  for (let index = 0; index < bytes.byteLength; index += 1) {
    binary += String.fromCharCode(bytes[index]);
  }
  return btoa(binary);
}

export function resampleLinear(
  samples: Float32Array,
  sourceSampleRate: number,
  targetSampleRate = TARGET_SAMPLE_RATE,
) {
  if (sourceSampleRate === targetSampleRate) {
    return samples;
  }
  if (sourceSampleRate <= 0 || targetSampleRate <= 0) {
    throw new Error("Invalid audio sample rate");
  }

  const outputLength = Math.max(
    1,
    Math.round((samples.length * targetSampleRate) / sourceSampleRate),
  );
  const output = new Float32Array(outputLength);
  const ratio = sourceSampleRate / targetSampleRate;

  for (let index = 0; index < outputLength; index += 1) {
    const sourceIndex = index * ratio;
    const previousIndex = Math.floor(sourceIndex);
    const nextIndex = Math.min(previousIndex + 1, samples.length - 1);
    const weight = sourceIndex - previousIndex;
    const previousSample = samples[previousIndex] ?? 0;
    const nextSample = samples[nextIndex] ?? previousSample;
    output[index] = previousSample + (nextSample - previousSample) * weight;
  }

  return output;
}

export class AudioRecorder implements AudioRecorderLike {
  private audioContext: AudioContext | null = null;
  private source: MediaStreamAudioSourceNode | null = null;
  private processor: ScriptProcessor | null = null;
  private stream: MediaStream | null = null;
  private sequence = 1;
  sampleRate?: number;

  async start(onChunk: (chunk: AudioChunkPayload) => void) {
    const mediaDevices = navigator.mediaDevices;
    if (!mediaDevices?.getUserMedia) {
      throw new Error("Microphone is not available");
    }

    this.sequence = 1;
    this.stream = await getUserMediaWithTimeout(mediaDevices, {
      audio: {
        channelCount: 1,
        echoCancellation: true,
        noiseSuppression: true,
      },
    });

    const AudioContextConstructor = window.AudioContext ?? window.webkitAudioContext;
    this.audioContext = new AudioContextConstructor();
    const sourceSampleRate = this.audioContext.sampleRate;
    this.sampleRate = TARGET_SAMPLE_RATE;
    this.source = this.audioContext.createMediaStreamSource(this.stream);
    this.processor = this.audioContext.createScriptProcessor(4096, 1, 1);
    this.processor.onaudioprocess = (event) => {
      const samples = event.inputBuffer.getChannelData(0);
      const resampled = resampleLinear(samples, sourceSampleRate, TARGET_SAMPLE_RATE);
      onChunk({
        sequence: this.sequence,
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: TARGET_SAMPLE_RATE,
        channels: 1,
        data: floatToPCM16Bytes(resampled),
      });
      this.sequence += 1;
    };

    this.source.connect(this.processor);
    this.processor.connect(this.audioContext.destination);
    return { sampleRate: this.sampleRate };
  }

  stop() {
    this.processor?.disconnect();
    this.source?.disconnect();
    this.processor = null;
    this.source = null;

    this.stream?.getTracks().forEach((track) => track.stop());
    this.stream = null;

    void this.audioContext?.close();
    this.audioContext = null;
    this.sampleRate = undefined;
  }
}

function getUserMediaWithTimeout(
  mediaDevices: MediaDevices,
  constraints: MediaStreamConstraints,
) {
  return new Promise<MediaStream>((resolve, reject) => {
    let settled = false;
    const timeout = window.setTimeout(() => {
      settled = true;
      reject(new Error("Microphone startup timed out"));
    }, defaultGetUserMediaTimeoutMs);

    mediaDevices.getUserMedia(constraints).then(
      (stream) => {
        if (settled) {
          stream.getTracks().forEach((track) => track.stop());
          return;
        }
        settled = true;
        window.clearTimeout(timeout);
        resolve(stream);
      },
      (error: unknown) => {
        if (settled) {
          return;
        }
        settled = true;
        window.clearTimeout(timeout);
        reject(error);
      },
    );
  });
}

declare global {
  interface Window {
    webkitAudioContext?: typeof AudioContext;
  }
}
