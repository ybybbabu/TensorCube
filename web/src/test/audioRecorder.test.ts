import { afterEach, expect, test, vi } from "vitest";
import { AudioRecorder, floatToPCM16Base64, resampleLinear } from "../client/audioRecorder";

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("resamples browser microphone input to 16 kHz boundary", () => {
  const samples = new Float32Array(480);

  const resampled = resampleLinear(samples, 48000, 16000);

  expect(resampled).toHaveLength(160);
});

test("encodes float samples as little-endian PCM S16LE base64", () => {
  const encoded = floatToPCM16Base64(new Float32Array([-1, 0, 1]));

  expect(encoded).toBe("AIAAAP9/");
});

test("times out when browser microphone request hangs", async () => {
  vi.useFakeTimers();
  vi.stubGlobal("navigator", {
    mediaDevices: {
      getUserMedia: vi.fn(() => new Promise(() => {})),
    },
  });

  const recorder = new AudioRecorder();
  const start = recorder.start(() => {});
  const expectation = expect(start).rejects.toThrow(
    "Microphone startup timed out",
  );

  await vi.advanceTimersByTimeAsync(10001);

  await expectation;
});
