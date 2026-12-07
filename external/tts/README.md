# TTS HTTP sidecar (agent-go)

Python HTTP streaming TTS service compatible with `internal/tts/httpstream/client.go` (used by `cosyvoice`, `piper`, `fishspeech`, `qwen` clients).

Layout mirrors [external/funasr](../funasr/README.md): local dev sidecar without Docker.

## Install

Use the repo-wide conda env **`agent`** — see [environment.yml](../../environment.yml) at repo root.

```bash
PIP_INDEX_URL=https://pypi.tuna.tsinghua.edu.cn/simple \
  conda env update -n agent -f environment.yml --prune
conda activate agent
```

## Run

```bash
cd external/tts
python3 server.py
# http://0.0.0.0:9233
```

| Variable | Default | Meaning |
|----------|---------|---------|
| `TTS_HOST` | `0.0.0.0` | bind address |
| `TTS_PORT` | `9233` | HTTP port |
| `TTS_ENGINE` | `stub` | `stub` \| `proxy` \| `piper` \| … |
| `TTS_SAMPLE_RATE` | `24000` | output PCM rate for stub/piper |
| `TTS_UPSTREAM_URL` | — | when `engine=proxy`, forward here |

Engines:

| `--engine` | Behavior |
|------------|----------|
| `stub` | Local sine-wave placeholder (pipeline smoke test) |
| `proxy` | POST to `TTS_UPSTREAM_URL` (e.g. [deploy/cosyvoice/adapter.py](../../deploy/cosyvoice/adapter.py)) |
| `piper` | `piper` CLI + `PIPER_MODEL` if installed, else stub |

## Connect agent-go

```bash
export TTS_ENGINE=cosyvoice
export COSYVOICE_TTS_URL=http://127.0.0.1:9233
export TTS_OUTPUT_FORMAT=pcm_s16le
go run ./cmd/agentd
```

(`TTS_ENGINE=cosyvoice` selects the Go client that calls this HTTP API.)

## API

**POST** `/v1/synthesize/stream`

```json
{
  "text": "你好，世界",
  "lang": "zh",
  "voice": "",
  "format": "pcm_s16le",
  "stream": true
}
```

**Response:** `application/x-ndjson`

```json
{"codec":"pcm_s16le","sample_rate":24000,"channels":1,"mime_type":"audio/pcm","audio_b64":"...","done":false}
{"done":true}
```

**GET** `/health` → `{"ok":true,"engine":"stub",...}`

## Smoke test

```bash
python3 server.py &
python3 server_example.py
# ffplay -f s16le -ar 24000 -ac 1 tts_out.pcm
```

Postman: POST `http://127.0.0.1:9233/v1/synthesize/stream`, body raw JSON as above; save binary from decoding `audio_b64` or use the example script.

## With real CosyVoice

1. Start CosyVoice FastAPI (see [deploy/README.md](../../deploy/README.md)).
2. Start bridge: `python deploy/cosyvoice/adapter.py` (port 9233).
3. Either use the bridge directly **or** run this sidecar with `--engine proxy --upstream http://127.0.0.1:9233`.

## vs `scripts/tts_server.py`

Same wire protocol. `external/tts/server.py` is the recommended local entry for parity with `external/funasr/server.py`; `scripts/tts_server.py` remains a multi-engine launcher in the repo scripts tree.
