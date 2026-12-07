# Tensor Cube

Tensor Cube is an open-source, cross-platform agent workbench for people who want conversations, tools, skills, models, and workspace context to remain independent from a replaceable agent runtime.

[![License: Apache-2.0](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

[简体中文](README.zh-CN.md) · [Product documentation](docs/) · [Architecture documentation](docs/current/)

> The project is under active development. Local development and self-hosting are supported; production deployments still need security, scaling, and operational hardening.

## Product features

- **Custom interfaces and dashboards.** Ask the Agent to build a project dashboard, a daily briefing, or a page that brings together links and actions for a workflow. Pages can include metrics, charts, tables, links, and interactive controls, as well as embedded pages from allowed domains. Run an instruction on demand or on a schedule to let the Agent update the page.
- **Lightweight local knowledge bases.** Register an existing folder of project docs, operating notes, or runbooks. Browse its file tree and preview or edit Markdown in the workbench. Files stay in their original folders on the machine running Tensor Cube, and the Agent can look them up when needed.
- **Self-hosted voice.** Connect to locally hosted open-source speech services. FunASR streams microphone transcription into the editable chat input, and the API can use a CosyVoice-compatible service to synthesize speech for audio responses. Configure ASR and TTS independently in Settings.
- **Scheduled tasks.** Run an Agent instruction once, at a fixed interval, or on a Cron schedule. Target an existing chat, a project, or a new chat, and check the last run and any errors in the task view.
- **Persistent chats and project workspaces.** Fork a chat from a reply to try another approach. Give each chat a primary folder, additional directories, or a Git worktree. Browse files, inspect diffs, and attach images or files for the Agent to use.
- **Reusable Skills and MCP tools.** Reference a Skill in chat with `$`. Connect stdio or Streamable HTTP MCP servers and load tool schemas on demand. Servers start in the background, and the MCP page shows failures and lets you refresh their status.
- **Models and agent runtime.** Use OpenAI-compatible Chat Completions or Responses endpoints or an Anthropic Messages endpoint. Set an account default or choose a model per chat. The Go runtime can inspect and edit files, run shell commands, request approval, and delegate work to subagents. External clients can connect via ACP.
- **Web and desktop clients.** Use the workbench in a browser or on Windows, macOS, and Linux. The Electron client adds a local API process, a native terminal, an embedded browser, and file and folder pickers.
- **Teams and diagnostics.** Manage teams and chat members. Use OpenTelemetry traces and trace IDs to correlate server-side requests and events.

## Screenshot
<img width="5078" height="2482" alt="cap2-interface" src="https://github.com/user-attachments/assets/df5b864e-88ab-4227-bbc7-c023cd6cd9f3" />

<img width="5120" height="2486" alt="cap1-main" src="https://github.com/user-attachments/assets/7da4b5e7-e66d-4719-bbd4-10fd8085fc3d" />


## Architecture at a glance

~~~text
Web / Electron
              |
       HTTP + WebSocket
              |
     Go API + Conversation Host
       |                  |
 SQLite conversation   ReAct runtime
 and user data          |       |
                 LLM providers  MCP / workspace / subagents
~~~

The `cube serve` command runs the product API. It authenticates users, stores conversation state, resolves the user's runtime configuration, and streams live conversation and speech status events over WebSocket. The HTTP turn-stream endpoint also supports SSE. ACP clients can use the API's ACP endpoints or run `cube acp` separately.

The runtime configuration is user-scoped. There is no product-level collection of independent Agent instances: model providers, MCP settings, and system prompt mode belong to the user, while working directories, selected model, permissions, and layout belong to each conversation.

See the [architecture guide](docs/architecture.md) and [current architecture documents](docs/current/README.md) for more detail.

## Quick start

### Prerequisites

- Go 1.22 or newer
- Node.js 20 or newer and npm for the Web and Electron clients
- A model endpoint for chatting, such as a hosted provider or a local Ollama instance with an OpenAI-compatible endpoint

### Start the API

From the repository root, start a local instance without login on the loopback address.

~~~sh
cp config/config.example.yaml config/config.local.yaml
AUTH_ENABLED=false go run ./cmd/cube serve --config config/config.local.yaml --http 127.0.0.1:8085
~~~

The API health endpoint is at `http://127.0.0.1:8085/healthz`. Keep this no-login setup local. For a shared instance, enable authentication, provision users, set a unique `AUTH_JWT_SECRET`, and configure HTTPS and browser origins.

For a server-side fallback model, set `llm.protocol`, `llm.base_url`, and `llm.model` in `config/config.local.yaml`. Supply a provider key through `LLM_API_KEY` when the endpoint requires one.

### Start the web client

~~~sh
cd web
npm ci
npm run dev
~~~

Open the URL printed by Vite, normally `http://localhost:5173`. Add a provider under **Settings → Models**, then select its model in the conversation or set it as the default. The Web renderer defaults to `http://127.0.0.1:8085`. To use a different backend, set `VITE_AGENT_API_URL` in `web/.env.local` and include the Web client's origin in `http.cors_origins`.

### Optional voice services

Text conversations work without voice services. To try FunASR locally, install and start it from the repository root.

~~~sh
python3 -m pip install -r external/funasr/requirements.txt
python3 external/funasr/server.py --host 127.0.0.1
~~~

Open **Settings → Speech**, enable ASR, and save `ws://127.0.0.1:10095`. For speech output, enable TTS and point it at a running CosyVoice-compatible endpoint. The included [TTS bridge](external/tts/server.py) listens on port `9233` by default and uses a stub engine unless configured for speech synthesis.

## Desktop client

The Electron client reuses the web renderer and adds native capabilities through a preload bridge. It targets macOS, Windows, and Linux.

~~~sh
npm --prefix web ci
npm --prefix web run build
cd desktop
npm ci
npm run build:cube
npm run dev
~~~

Build a local unpacked app or installer:

~~~sh
npm run package   # unpacked app for the current platform
npm run dist      # DMG/ZIP on macOS, NSIS/ZIP on Windows, AppImage/deb on Linux
~~~

The desktop app reuses the API at `127.0.0.1:8085` when available and otherwise starts its local `cube` binary. To explicitly choose an existing API, launch Electron with `TENSORCUBE_SERVER_URL` set to its base URL.

Build each release on its target operating system or a matching CI runner.

## ACP compatibility runtime

Use the configuration created in Quick Start for external ACP clients. Choose one transport. The HTTP and WebSocket examples are for local, no-login use.

~~~sh
go run ./cmd/cube acp --config config/config.local.yaml --stdio
AUTH_ENABLED=false go run ./cmd/cube acp --config config/config.local.yaml --http 127.0.0.1:7331
AUTH_ENABLED=false go run ./cmd/cube acp --config config/config.local.yaml --ws 127.0.0.1:7332
~~~

The product API also exposes ACP at `/acp` and `/acp/ws`. ACP sessions use Conversation Host for product-side persistence.

## Configuration

Important configuration groups are:

| Group | Purpose |
| --- | --- |
| http | API address and browser CORS origins |
| database | SQLite URL and driver |
| auth | Authentication, default user, JWT secret, session TTL |
| llm | Default provider, endpoint, model, and request timeout |
| agent | ReAct step limit, turn timeout, and server system prompt |
| observability | OpenTelemetry traces |
| usage_stats | Optional product usage endpoint, disabled by default |

Environment variables override YAML keys by replacing dots with underscores and uppercasing them. Use [the configuration template](config/config.example.yaml) for server settings and **Settings → Speech** for ASR and TTS.

## Development checks

~~~sh
go test ./...
cd web && npm ci && npm test && npm run build
cd ../desktop && npm ci && npm run test:acp
~~~

The CI workflow is configured to run Go and Web checks on pull requests. Run desktop smoke tests locally from `desktop/`.

## Documentation website

The repository contains the source for a product documentation site in docs/. mkdocs.yml and .github/workflows/docs.yml publish it with GitHub Pages after the repository's Pages source is set to GitHub Actions.

The site covers:

- product capabilities and user workflows;
- local, desktop, and remote deployment;
- API, WebSocket, SSE, ACP, MCP, and tool execution behavior;
- conversation persistence, context compaction, subagents, and workspaces;
- open-source readiness, security concerns, and known limitations.

GitHub Pages hosts static documentation only. It does not run Tensor Cube's API, database, ASR, TTS, or MCP processes.

## Project status and limitations

Before a public production deployment, the project still needs:

- secret rotation and repository history cleanup for any credentials ever committed;
- a release and signing policy;
- production authentication hardening, refresh/revocation, rate limits, abuse controls, and audit policy;
- a server database plan beyond SQLite for multi-user scale;
- deployment manifests, backups, migrations, health checks, and operational metrics;
- a security review for shell execution, file access, MCP servers, attachments, and desktop IPC;
- a documented privacy policy for optional usage analytics and trace exports.

See open-source readiness in the documentation for the checklist and ownership boundaries.

## Contributing

Please read CONTRIBUTING.md before opening a pull request. Security reports should follow SECURITY.md and should not be posted publicly before a fix is coordinated.

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
