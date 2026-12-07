import type { TTSBoundary } from "./contracts";

interface AudioWindow extends Window {
  webkitAudioContext?: typeof AudioContext;
}

export interface StreamingAudioPlayerLike {
  prepare(): void;
  enqueue(boundary: TTSBoundary, audio: Uint8Array): void;
  reset(): void;
  dispose(): void;
}

export class StreamingAudioPlayer implements StreamingAudioPlayerLike {
  private context: AudioContext | null = null;
  private nextStartTime = 0;
  private readonly sources = new Set<AudioBufferSourceNode>();

  prepare() {
    if (!this.context) {
      const AudioContextConstructor = window.AudioContext
        ?? (window as AudioWindow).webkitAudioContext;
      if (!AudioContextConstructor) return;
      this.context = new AudioContextConstructor();
    }
    if (this.context.state === "suspended") {
      void this.context.resume().catch(() => undefined);
    }
  }

  enqueue(boundary: TTSBoundary, audio: Uint8Array) {
    if (boundary.codec !== "pcm" || audio.byteLength === 0) return;
    this.prepare();
    const context = this.context;
    if (!context) return;

    const channels = Math.max(1, boundary.channels ?? 1);
    const sampleRate = boundary.sample_rate ?? 22050;
    const samples = decodePCM16Bytes(audio, channels);
    if (samples.length === 0 || samples[0].length === 0) return;

    const buffer = context.createBuffer(channels, samples[0].length, sampleRate);
    samples.forEach((channel, index) => buffer.copyToChannel(channel, index));

    const source = context.createBufferSource();
    source.buffer = buffer;
    source.connect(context.destination);
    const startTime = Math.max(context.currentTime + 0.025, this.nextStartTime);
    this.nextStartTime = startTime + buffer.duration;
    this.sources.add(source);
    source.onended = () => this.sources.delete(source);
    source.start(startTime);
  }

  reset() {
    this.sources.forEach((source) => {
      try {
        source.stop();
      } catch {
        // A source that already ended cannot be stopped again.
      }
    });
    this.sources.clear();
    this.nextStartTime = 0;
  }

  dispose() {
    this.reset();
    if (this.context) {
      void this.context.close().catch(() => undefined);
      this.context = null;
    }
  }
}

export function decodePCM16Bytes(bytes: Uint8Array, channels = 1) {
  const channelCount = Math.max(1, channels);
  const frameCount = Math.floor(bytes.byteLength / 2 / channelCount);
  const output = Array.from({ length: channelCount }, () => new Float32Array(frameCount));
  const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);

  for (let frame = 0; frame < frameCount; frame += 1) {
    for (let channel = 0; channel < channelCount; channel += 1) {
      const offset = (frame * channelCount + channel) * 2;
      const signed = view.getInt16(offset, true);
      output[channel][frame] = signed / 32768;
    }
  }

  return output;
}
