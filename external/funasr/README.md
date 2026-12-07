# FunASR streaming server (agent-go)

Python WebSocket ASR service compatible with `internal/asr/funasr/client.go`.

Uses the same streaming inference pattern as `server_example.py` (`paraformer-zh-streaming` + `cache`).

## Install

Use the repo-wide conda env **`agent`**:

```bash
# from repo root — 国内镜像（推荐一条命令）
PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple \
  conda env update -n agent -f environment.yml --prune

conda activate agent
```

或使用仓库里的 `pip.conf`（同终端内有效）：

```bash
export PIP_CONFIG_FILE="$(pwd)/pip.conf"
conda env update -n agent -f environment.yml --prune
conda activate agent
```

## Run

```bash
cd external/funasr
python3 server.py
# ws://0.0.0.0:10095
```

Environment variables:

| Variable | Default |
|----------|---------|
| `FUNASR_HOST` | `0.0.0.0` |
| `FUNASR_PORT` | `10095` |
| `FUNASR_MODEL` | `paraformer-zh-streaming` |
| `FUNASR_DEVICE` | `cpu` |

## Connect agent-go

```bash
export ASR_ENGINE=funasr
export FUNASR_WS_URL=ws://127.0.0.1:10095
# start agent-go API, then use voice WebSocket / HTTP ingest with PCM 16k mono s16le
```

Client protocol (already implemented in Go):

1. JSON start: `mode`, `chunk_size` `[5,10,5]`, `chunk_interval` `10`, `is_speaking: true`, `audio_fs: 16000`
2. Binary uplink: PCM chunks
3. JSON end: `{"is_speaking": false}`
4. Server downlink: `{"text","is_final","mode","wav_name"}`

Postman / API tools: connect to `ws://127.0.0.1:10095`, send the JSON config as **Text**, then PCM as **Binary** (no `Sec-WebSocket-Protocol` header required).

Example config message:

```json
{"mode":"online","chunk_size":[5,10,5],"chunk_interval":10,"wav_name":"test","is_speaking":true,"audio_fs":16000}
```

## Local smoke test (file)

```bash
python3 server_example.py   # offline file chunk demo (stdout)
```

For WSS, use agent-go voice UI or any client that speaks the protocol above.

## Note vs Docker runtime

`deploy/docker-compose.yml` runs the official C++ 2pass runtime (VAD + online + offline correction).

This Python server implements **streaming online** recognition only (no VAD / offline 2pass pass). For production Chinese 2pass correction, keep using the Docker image; use this server for local dev with `AutoModel` and the same wire protocol.
