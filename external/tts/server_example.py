#!/usr/bin/env python3
"""Smoke test: stream TTS from external/tts/server.py."""

from __future__ import annotations

import base64
import json
import sys
import urllib.request

URL = sys.argv[1] if len(sys.argv) > 1 else "http://127.0.0.1:9233/v1/synthesize/stream"
TEXT = sys.argv[2] if len(sys.argv) > 2 else "欢迎大家体验语音合成服务。"


def main() -> None:
    payload = json.dumps(
        {
            "text": TEXT,
            "lang": "zh",
            "voice": "",
            "format": "pcm_s16le",
            "stream": True,
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        URL,
        data=payload,
        method="POST",
        headers={"Content-Type": "application/json", "Accept": "application/x-ndjson"},
    )
    pcm = bytearray()
    with urllib.request.urlopen(req, timeout=120) as resp:
        for raw in resp:
            line = raw.decode("utf-8").strip()
            if not line:
                continue
            fr = json.loads(line)
            if fr.get("error"):
                raise RuntimeError(fr["error"])
            if fr.get("done"):
                break
            b64 = fr.get("audio_b64")
            if b64:
                pcm.extend(base64.b64decode(b64))
                print(f"frame codec={fr.get('codec')} bytes={len(base64.b64decode(b64))}")
    out = "tts_out.pcm"
    with open(out, "wb") as f:
        f.write(pcm)
    print(f"wrote {len(pcm)} bytes PCM -> {out}")
    print("play: ffplay -f s16le -ar 24000 -ac 1 tts_out.pcm")


if __name__ == "__main__":
    main()
