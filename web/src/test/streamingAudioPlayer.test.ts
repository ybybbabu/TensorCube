import { describe, expect, test } from "vitest";
import { decodePCM16Bytes } from "../client/streamingAudioPlayer";

describe("decodePCM16Bytes", () => {
  test("decodes little-endian mono PCM16 samples", () => {
    const bytes = new Uint8Array([
      0x00, 0x80,
      0x00, 0x00,
      0xff, 0x7f,
    ]);

    const [channel] = decodePCM16Bytes(bytes, 1);

    expect(Array.from(channel)).toEqual([-1, 0, 32767 / 32768]);
  });

  test("deinterleaves stereo samples", () => {
    const bytes = new Uint8Array([
      0x00, 0x40, 0x00, 0xc0,
      0x00, 0x20, 0x00, 0xe0,
    ]);

    const [left, right] = decodePCM16Bytes(bytes, 2);

    expect(Array.from(left)).toEqual([0.5, 0.25]);
    expect(Array.from(right)).toEqual([-0.5, -0.25]);
  });
});
