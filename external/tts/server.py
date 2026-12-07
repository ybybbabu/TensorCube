#!/usr/bin/env python3
"""
HTTP streaming TTS sidecar for agent-go.

Protocol matches internal/tts/httpstream/client.go:
  POST /v1/synthesize/stream
  Body: {"text","lang","voice","format":"pcm_s16le|wav|amr_wb","stream":true}
  Response: application/x-ndjson lines with audio_b64 per frame, final {"done":true}

Mirrors external/funasr/server.py layout (env + argparse + health).
"""

from __future__ import annotations

import argparse
import asyncio
import base64
import io
import json
import math
import os
import shutil
import struct
import subprocess
import sys
import urllib.error
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from typing import Iterator

try:
    from fastapi import FastAPI, Request
    from fastapi.responses import JSONResponse, StreamingResponse
    import uvicorn
except ImportError:
    print("pip install fastapi uvicorn", file=sys.stderr)
    raise

_engine = "stub"
_sample_rate = 24000
_upstream = ""
_executor = ThreadPoolExecutor(max_workers=max(2, (os.cpu_count() or 2)))

app = FastAPI(title="agent-go TTS sidecar")


def _safe_int(value: str | None, default: int) -> int:
    try:
        return int(value) if value is not None else default
    except (TypeError, ValueError):
        return default


def _stub_pcm(text: str, sample_rate: int) -> bytes:
    dur = min(12.0, 0.25 + len(text) * 0.08)
    n = int(sample_rate * dur)
    out = bytearray()
    for i in range(n):
        t = i / sample_rate
        env = max(0.0, 0.35 * (1 - t / dur))
        v = env * math.sin(2 * math.pi * 440.0 * t)
        out.extend(struct.pack("<h", int(max(-1.0, min(1.0, v)) * 32767)))
    return bytes(out)


def _pcm_to_wav(pcm: bytes, sample_rate: int, channels: int = 1) -> bytes:
    data_size = len(pcm)
    buf = io.BytesIO()
    buf.write(b"RIFF")
    buf.write(struct.pack("<I", 36 + data_size))
    buf.write(b"WAVEfmt ")
    buf.write(
        struct.pack(
            "<IHHIIHH", 16, 1, channels, sample_rate, sample_rate * channels * 2, channels * 2, 16
        )
    )
    buf.write(b"data")
    buf.write(struct.pack("<I", data_size))
    buf.write(pcm)
    return buf.getvalue()


def _resample_pcm(pcm: bytes, src_rate: int, dst_rate: int) -> bytes:
    if src_rate == dst_rate or not pcm:
        return pcm
    import numpy as np

    x = np.frombuffer(pcm, dtype=np.int16).astype(np.float32)
    if len(x) == 0:
        return pcm
    duration = len(x) / src_rate
    dst_len = max(1, int(duration * dst_rate))
    src_t = np.linspace(0, duration, num=len(x), endpoint=False)
    dst_t = np.linspace(0, duration, num=dst_len, endpoint=False)
    y = np.interp(dst_t, src_t, x)
    return y.astype(np.int16).tobytes()


def _to_amr_wb(pcm: bytes, sample_rate: int = 16000) -> bytes:
    ffmpeg = shutil.which("ffmpeg")
    if not ffmpeg:
        raise RuntimeError("ffmpeg not found; install ffmpeg to use amr_wb output")
    proc = subprocess.run(
        [
            ffmpeg,
            "-hide_banner",
            "-loglevel",
            "error",
            "-f",
            "s16le",
            "-ar",
            str(sample_rate),
            "-ac",
            "1",
            "-i",
            "pipe:0",
            "-ar",
            "16000",
            "-ac",
            "1",
            "-c:a",
            "libvo_amrwbenc",
            "-f",
            "amrwb",
            "pipe:1",
        ],
        input=pcm,
        capture_output=True,
        check=False,
    )
    if proc.returncode != 0:
        err = proc.stderr.decode("utf-8", errors="replace")
        raise RuntimeError(f"amr_wb encode failed: {err}")
    return proc.stdout


def _wrap_format(
    pcm: bytes, fmt: str, sample_rate: int
) -> tuple[bytes, str, str, int]:
    fmt = (fmt or "pcm_s16le").lower()
    if fmt == "amr_wb":
        if sample_rate != 16000:
            pcm = _resample_pcm(pcm, sample_rate, 16000)
        payload = _to_amr_wb(pcm, 16000)
        return payload, "amr_wb", "audio/amr-wb", 16000
    if fmt == "wav":
        payload = _pcm_to_wav(pcm, sample_rate)
        return payload, "wav", "audio/wav", sample_rate
    return pcm, "pcm_s16le", "audio/pcm", sample_rate


def _synth_proxy(text: str, lang: str, voice: str) -> bytes:
    url = (_upstream or "http://127.0.0.1:9233").rstrip("/") + "/v1/synthesize/stream"
    payload = json.dumps(
        {
            "text": text,
            "lang": lang,
            "voice": voice,
            "format": "pcm_s16le",
            "stream": True,
        }
    ).encode("utf-8")
    req = urllib.request.Request(
        url, data=payload, method="POST", headers={"Content-Type": "application/json"}
    )
    pcm = bytearray()
    with urllib.request.urlopen(req, timeout=300) as resp:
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
    if not pcm:
        raise RuntimeError("upstream returned no audio")
    return bytes(pcm)


def _synth_piper(text: str, lang: str, voice: str, sample_rate: int) -> bytes:
    model = os.environ.get("PIPER_MODEL", voice or "")
    if model and shutil.which("piper"):
        proc = subprocess.run(
            ["piper", "--model", model, "--output_file", "-"],
            input=text.encode("utf-8"),
            capture_output=True,
            check=False,
        )
        if proc.returncode == 0 and proc.stdout:
            data = proc.stdout
            if len(data) > 44 and data[:4] == b"RIFF":
                return data[44:]
            return data
    _ = lang
    print("[tts] piper unavailable, using stub tone", flush=True)
    return _stub_pcm(text, sample_rate)


def _synthesize(engine: str, text: str, lang: str, voice: str) -> bytes:
    text = (text or "").strip()
    if not text:
        return b""
    engine = engine.lower()
    if engine in ("proxy", "upstream", "cosyvoice", "cosyvoice3"):
        try:
            return _synth_proxy(text, lang, voice)
        except (urllib.error.URLError, RuntimeError, TimeoutError) as exc:
            print(f"[tts] proxy failed ({exc}), stub fallback", flush=True)
            return _stub_pcm(text, _sample_rate)
    if engine == "piper":
        return _synth_piper(text, lang, voice, _sample_rate)
    if engine in ("fishspeech", "fish", "qwen", "qwen-tts"):
        print(f"[tts] engine {engine!r} not wired; stub tone", flush=True)
    return _stub_pcm(text, _sample_rate)


def _ndjson_frames(
    pcm: bytes, fmt: str, sample_rate: int, *, chunk_ms: int = 250
) -> Iterator[bytes]:
    if not pcm:
        yield json.dumps({"done": True}).encode("utf-8")
        return
    bps = 2
    frame_bytes = max(bps, int(sample_rate * chunk_ms / 1000) * bps)
    for i in range(0, len(pcm), frame_bytes):
        part = pcm[i : i + frame_bytes]
        payload, codec, mime, sr = _wrap_format(part, fmt, sample_rate)
        line = {
            "codec": codec,
            "sample_rate": sr,
            "channels": 1,
            "mime_type": mime,
            "audio_b64": base64.b64encode(payload).decode("ascii"),
            "done": False,
        }
        yield (json.dumps(line, ensure_ascii=False) + "\n").encode("utf-8")
    yield json.dumps({"done": True}).encode("utf-8")


def _stream_sync(
    engine: str, text: str, lang: str, voice: str, fmt: str
) -> Iterator[bytes]:
    pcm = _synthesize(engine, text, lang, voice)
    yield from _ndjson_frames(pcm, fmt, _sample_rate)


@app.get("/health")
async def health():
    return {
        "ok": True,
        "engine": _engine,
        "sample_rate": _sample_rate,
        "upstream": _upstream or None,
    }


@app.post("/v1/synthesize/stream")
async def synthesize_stream(request: Request):
    try:
        body = await request.json()
    except Exception:
        return JSONResponse({"error": "invalid json body"}, status_code=400)

    text = (body.get("text") or "").strip()
    if not text:
        return JSONResponse({"error": "text is required"}, status_code=400)

    lang = body.get("lang") or "zh"
    voice = body.get("voice") or ""
    fmt = (body.get("format") or "pcm_s16le").lower()

    loop = asyncio.get_running_loop()

    def produce() -> list[bytes]:
        return list(_stream_sync(_engine, text, lang, voice, fmt))

    try:
        chunks = await loop.run_in_executor(_executor, produce)
    except RuntimeError as exc:
        return JSONResponse({"error": str(exc)}, status_code=500)

    async def body():
        for chunk in chunks:
            yield chunk

    return StreamingResponse(body(), media_type="application/x-ndjson")


def main() -> None:
    global _engine, _sample_rate, _upstream

    parser = argparse.ArgumentParser(description="agent-go TTS HTTP sidecar")
    parser.add_argument("--host", default=os.environ.get("TTS_HOST", "0.0.0.0"))
    parser.add_argument(
        "--port",
        type=int,
        default=_safe_int(os.environ.get("TTS_PORT"), 9233),
    )
    parser.add_argument(
        "--engine",
        default=os.environ.get("TTS_ENGINE", "stub"),
        choices=["stub", "proxy", "piper", "cosyvoice", "fishspeech", "qwen"],
        help="stub=local tone; proxy=forward to TTS_UPSTREAM_URL",
    )
    parser.add_argument(
        "--sample-rate",
        type=int,
        default=_safe_int(os.environ.get("TTS_SAMPLE_RATE"), 24000),
    )
    parser.add_argument(
        "--upstream",
        default=os.environ.get("TTS_UPSTREAM_URL", os.environ.get("COSYVOICE_TTS_URL", "")),
        help="for engine=proxy|cosyvoice, e.g. http://127.0.0.1:9233",
    )
    args = parser.parse_args()

    _engine = args.engine
    if _engine == "cosyvoice":
        _engine = "proxy"
    _sample_rate = args.sample_rate
    _upstream = (args.upstream or "").strip()

    print(
        f"[tts] engine={_engine} listen=http://{args.host}:{args.port} "
        f"sample_rate={_sample_rate} upstream={_upstream or '-'}",
        flush=True,
    )
    uvicorn.run(app, host=args.host, port=args.port, log_level="info")


if __name__ == "__main__":
    try:
        main()
    finally:
        _executor.shutdown(wait=False, cancel_futures=True)
