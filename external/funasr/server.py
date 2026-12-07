#!/usr/bin/env python3
"""
Streaming FunASR WebSocket server for agent-go.

Protocol matches internal/asr/funasr/client.go and FunASR runtime WSS:
  - Client sends JSON config (mode, chunk_size, chunk_interval, is_speaking, audio_fs, ...)
  - Client sends binary PCM s16le mono frames
  - Client sends {"is_speaking": false} to flush
  - Server replies JSON: {"text", "is_final", "mode", "wav_name"}

Inference follows external/funasr/server_example.py (paraformer streaming + cache).
"""

from __future__ import annotations

import argparse
import asyncio
import json
import os
from concurrent.futures import ThreadPoolExecutor
from typing import Any

import websockets
from funasr import AutoModel

# Loaded in main()
_model: AutoModel | None = None
_executor = ThreadPoolExecutor(max_workers=max(2, (os.cpu_count() or 2)))


def _safe_int(value: Any, default: int) -> int:
    try:
        return int(value)
    except (TypeError, ValueError):
        return default


def _parse_chunk_size(raw: Any) -> list[int]:
    if raw is None:
        return [5, 10, 5]
    if isinstance(raw, str):
        parts = [p.strip() for p in raw.split(",") if p.strip()]
        return [int(x) for x in parts]
    return [int(x) for x in raw]


def _generate_sync(audio_in: bytes | None, status: dict[str, Any]) -> list[dict[str, Any]]:
    assert _model is not None
    if not audio_in:
        audio_in = b""
    return _model.generate(input=audio_in, **status, disable_pbar=True)


async def _run_generate(audio_in: bytes | None, status: dict[str, Any]) -> list[dict[str, Any]]:
    loop = asyncio.get_running_loop()
    return await loop.run_in_executor(_executor, _generate_sync, audio_in, status)


async def _send_partial(
    websocket: websockets.WebSocketServerProtocol,
    *,
    text: str,
    wav_name: str,
    client_mode: str,
    is_final: bool,
) -> None:
    text = (text or "").strip()
    if not text:
        return
    reply_mode = "2pass-online" if client_mode == "2pass" else client_mode
    payload = {
        "mode": reply_mode,
        "text": text,
        "wav_name": wav_name,
        "is_final": is_final,
    }
    await websocket.send(json.dumps(payload, ensure_ascii=False))


async def _asr_online(
    websocket: websockets.WebSocketServerProtocol,
    audio_in: bytes,
    status: dict[str, Any],
    *,
    wav_name: str,
    client_mode: str,
    is_speaking: bool,
) -> None:
    if not audio_in and not status.get("is_final"):
        return

    out = await _run_generate(audio_in, status)
    if not out:
        return
    text = out[0].get("text", "")
    is_final = bool(status.get("is_final")) or (not is_speaking)
    await _send_partial(
        websocket,
        text=text,
        wav_name=wav_name,
        client_mode=client_mode,
        is_final=is_final,
    )


async def ws_handler(websocket: websockets.WebSocketServerProtocol) -> None:
    status: dict[str, Any] = {
        "cache": {},
        "is_final": False,
        "chunk_size": [5, 10, 5],
        "encoder_chunk_look_back": 4,
        "decoder_chunk_look_back": 1,
    }
    chunk_interval = 10
    client_mode = "online"
    wav_name = "agent-go"
    is_speaking = True
    frames_online: list[bytes] = []
    configured = False

    peer = getattr(websocket, "remote_address", None)
    print(f"[funasr-ws] connected {peer}", flush=True)

    try:
        async for message in websocket:
            if isinstance(message, str):
                try:
                    cfg = json.loads(message)
                except json.JSONDecodeError as exc:
                    print(f"[funasr-ws] bad json: {exc}", flush=True)
                    continue

                if "chunk_interval" in cfg:
                    chunk_interval = max(1, _safe_int(cfg["chunk_interval"], chunk_interval))

                if "wav_name" in cfg:
                    wav_name = str(cfg.get("wav_name") or wav_name)

                if "chunk_size" in cfg:
                    status["chunk_size"] = _parse_chunk_size(cfg["chunk_size"])

                if "encoder_chunk_look_back" in cfg:
                    status["encoder_chunk_look_back"] = _safe_int(
                        cfg["encoder_chunk_look_back"], 4
                    )

                if "decoder_chunk_look_back" in cfg:
                    status["decoder_chunk_look_back"] = _safe_int(
                        cfg["decoder_chunk_look_back"], 1
                    )

                if "mode" in cfg and cfg["mode"]:
                    client_mode = str(cfg["mode"])

                if "hotwords" in cfg:
                    status["hotword"] = cfg["hotwords"]

                if "audio_fs" in cfg:
                    pass  # accepted for protocol compatibility; model expects 16 kHz PCM

                if any(
                    k in cfg
                    for k in ("mode", "chunk_size", "chunk_interval", "wav_name")
                ):
                    configured = True
                    print(
                        f"[funasr-ws] config mode={client_mode} "
                        f"chunk_size={status['chunk_size']} "
                        f"interval={chunk_interval} wav_name={wav_name}",
                        flush=True,
                    )

                if "is_speaking" in cfg:
                    is_speaking = bool(cfg["is_speaking"])
                    status["is_final"] = not is_speaking
                    if (
                        not is_speaking
                        and configured
                        and client_mode in ("online", "2pass")
                    ):
                        audio_in = b"".join(frames_online)
                        frames_online = []
                        await _asr_online(
                            websocket,
                            audio_in,
                            status,
                            wav_name=wav_name,
                            client_mode=client_mode,
                            is_speaking=is_speaking,
                        )
                        status["cache"] = {}
                        status["is_final"] = False
                continue

            if not configured:
                print("[funasr-ws] audio before config, ignored", flush=True)
                continue

            frames_online.append(message)
            should_infer = (
                len(frames_online) % chunk_interval == 0
                or status.get("is_final")
            )
            if not should_infer:
                continue

            audio_in = b"".join(frames_online)
            frames_online = []
            if client_mode in ("online", "2pass"):
                await _asr_online(
                    websocket,
                    audio_in,
                    status,
                    wav_name=wav_name,
                    client_mode=client_mode,
                    is_speaking=is_speaking,
                )

    except websockets.ConnectionClosed:
        print(f"[funasr-ws] closed {peer}", flush=True)
    finally:
        status["cache"] = {}


async def main() -> None:
    global _model

    parser = argparse.ArgumentParser(description="FunASR streaming WebSocket for agent-go")
    parser.add_argument("--host", default=os.environ.get("FUNASR_HOST", "0.0.0.0"))
    parser.add_argument(
        "--port",
        type=int,
        default=_safe_int(os.environ.get("FUNASR_PORT"), 10095),
    )
    parser.add_argument(
        "--model",
        default=os.environ.get("FUNASR_MODEL", "paraformer-zh-streaming"),
    )
    parser.add_argument(
        "--device",
        default=os.environ.get("FUNASR_DEVICE", "cpu"),
        help="cpu or cuda",
    )
    args = parser.parse_args()

    print(f"[funasr-ws] loading model {args.model!r} on {args.device} ...", flush=True)
    _model = AutoModel(
        model=args.model,
        device=args.device,
        disable_update=True,
        disable_pbar=True,
        disable_log=True,
    )
    print("[funasr-ws] model ready", flush=True)

    # Do not require Sec-WebSocket-Protocol: binary — agent-go and Postman omit it.
    async with websockets.serve(
        ws_handler,
        args.host,
        args.port,
        ping_interval=None,
    ):
        print(f"[funasr-ws] listening ws://{args.host}:{args.port}", flush=True)
        await asyncio.Future()


if __name__ == "__main__":
    try:
        asyncio.run(main())
    finally:
        _executor.shutdown(wait=False, cancel_futures=True)
