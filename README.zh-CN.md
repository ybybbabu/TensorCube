# Tensor Cube

Tensor Cube 是一个开源、跨平台的 Agent 工作台，目标是让对话、工具、Skill、模型和工作区上下文独立于底层 Agent Runtime，用户可以更换运行时而不丢失产品侧的数据。

[English](README.md) · [产品文档网站](docs/) · [当前架构文档](docs/current/)

> 项目仍在持续开发中。当前适合本地开发和自托管使用，生产环境还需要完成安全、扩展性和运维加固。

## 产品特性

- **自定义界面与看板。** 让 Agent 创建项目看板、每日简报或汇集常用链接和操作的工作入口。页面可组合指标、图表、表格、链接和交互控件，也可嵌入白名单域名中的外部页面。给界面绑定一条指令，即可手动执行或按计划更新内容。
- **轻量本地知识库。** 把现有的项目文档、操作手册或工作笔记目录登记为知识库。在文件树中浏览资料，直接预览和编辑 Markdown。文件保存在运行 Tensor Cube 的机器上的原目录，Agent 可按需查阅。
- **可自托管的语音。** 接入本地运行的开源语音服务。FunASR 可将麦克风音频实时转成可编辑的对话草稿，API 可调用 CosyVoice 兼容服务合成语音回复。在设置中可分别开启语音识别和语音合成。
- **定时任务。** 让 Agent 执行一次性、固定间隔或 Cron 任务。任务可以关联已有对话、指定项目或创建新对话，运行后可查看最近执行情况和错误。
- **持久化对话与项目工作区。** 可以从某条回复分叉出新对话，继续尝试另一种思路。对话可绑定主目录、副目录或 Git worktree，支持浏览文件、查看 Diff 和添加图片或文件附件。
- **可复用的 Skill 与 MCP 工具。** 在对话中用 `$` 引用 Skill，复用已有的指令和流程。支持连接 stdio 和 Streamable HTTP MCP 服务，后台启动并按需加载工具定义。管理页可刷新状态和查看失败原因。
- **模型与 Agent 运行时。** 支持 OpenAI 兼容 Chat Completions、Responses 和 Anthropic Messages，可设置默认模型或为单个对话选模型。Go 运行时支持读写文件、执行 Shell、请求审批和委派子 Agent，外部客户端可通过 ACP 接入。
- **Web 与桌面客户端。** 可在浏览器中使用，也可运行于 Windows、macOS 和 Linux。Electron 桌面端提供本地 API 进程、原生终端、内置浏览器和文件目录选择。
- **团队管理与诊断。** 支持管理团队和对话成员，可通过 OpenTelemetry 和 Trace ID 追踪服务端请求及事件。

## 截图
<img width="5078" height="2482" alt="cap2-interface" src="https://github.com/user-attachments/assets/df5b864e-88ab-4227-bbc7-c023cd6cd9f3" />

<img width="5120" height="2486" alt="cap1-main" src="https://github.com/user-attachments/assets/7da4b5e7-e66d-4719-bbd4-10fd8085fc3d" />


## 架构概览

~~~text
Web / Electron
              |
       HTTP + WebSocket
              |
       Go API + Conversation Host
        |                   |
  SQLite 用户数据       ReAct Runtime
                     |      |      |
                 LLM   MCP   工作区 / 子 Agent
~~~

`cube serve` 启动产品 API，负责认证、对话持久化、用户运行配置和运行时调度。对话事件和语音状态通过 WebSocket 推送。HTTP 轮次流接口还支持 SSE。外部 ACP 客户端可连接 API 的 ACP 端点，也可以单独运行 `cube acp`。

详细架构请阅读 [架构指南](docs/architecture.md) 和 [当前架构文档](docs/current/README.md)。

## 快速开始

### 环境要求

- Go 1.22 或更高版本
- Web 和 Electron 客户端需要 Node.js 20 或更高版本及 npm
- 发起对话需要模型端点，可使用远程供应商或提供 OpenAI 兼容端点的本地 Ollama

### 启动 API

在仓库根目录运行以下命令，在回环地址上启动免登录的本地实例。

~~~sh
cp config/config.example.yaml config/config.local.yaml
AUTH_ENABLED=false go run ./cmd/cube serve --config config/config.local.yaml --http 127.0.0.1:8085
~~~

健康检查地址为 `http://127.0.0.1:8085/healthz`。免登录模式仅限本机使用。共享部署应开启认证、配置账号和独立的 `AUTH_JWT_SECRET`，并配置 HTTPS 和浏览器来源。

如需配置服务启动时的备用模型，可在 `config/config.local.yaml` 中设置 `llm.protocol`、`llm.base_url` 和 `llm.model`。供应商要求密钥时，通过环境变量 `LLM_API_KEY` 提供。

### 启动 Web

~~~sh
cd web
npm ci
npm run dev
~~~

打开 Vite 打印的地址，通常是 `http://localhost:5173`。在**设置 → 模型**中添加供应商，然后在对话中选用模型或将它设为默认模型。Web 客户端默认连接 `http://127.0.0.1:8085`。要连接其他后端，在 `web/.env.local` 中设置 `VITE_AGENT_API_URL`，并将 Web 客户端的来源加入后端的 `http.cors_origins`。

### 可选语音服务

纯文字对话无需语音服务。可从仓库根目录安装并启动 FunASR。

~~~sh
python3 -m pip install -r external/funasr/requirements.txt
python3 external/funasr/server.py --host 127.0.0.1
~~~

在**设置 → 语音**中启用 ASR，保存地址 `ws://127.0.0.1:10095`。需要语音输出时，启用 TTS 并连接已运行的 CosyVoice 兼容服务。项目附带的 [TTS 桥接程序](external/tts/server.py) 默认使用测试引擎，端口为 `9233`，实际语音合成需要配置语音引擎。

## 桌面端

Electron 桌面端复用 Web 渲染层，并通过 preload bridge 提供本机能力：

~~~sh
npm --prefix web ci
npm --prefix web run build
cd desktop
npm ci
npm run build:cube
npm run dev
~~~

构建当前平台的应用或安装包：

~~~sh
npm run package
npm run dist
~~~

macOS 默认生成 DMG 和 ZIP，Windows 默认生成 NSIS 和 ZIP，Linux 默认生成 AppImage 和 deb。桌面端会优先复用 `127.0.0.1:8085` 上的 API，找不到服务时通过本地 `cube` 启动。启动 Electron 时可通过 `TENSORCUBE_SERVER_URL` 指定已有 API 的地址。

## ACP 兼容运行时

使用快速开始创建的配置，按客户端支持的协议选择一条命令。以下 HTTP 和 WebSocket 示例仅用于本机免登录连接。

~~~sh
go run ./cmd/cube acp --config config/config.local.yaml --stdio
AUTH_ENABLED=false go run ./cmd/cube acp --config config/config.local.yaml --http 127.0.0.1:7331
AUTH_ENABLED=false go run ./cmd/cube acp --config config/config.local.yaml --ws 127.0.0.1:7332
~~~

产品 API 同时提供 `/acp` 和 `/acp/ws`。ACP 会话通过 Conversation Host 持久化产品侧的对话数据。

## 开发校验

~~~sh
go test ./...
cd web && npm ci && npm test && npm run build
cd ../desktop && npm ci && npm run test:acp
~~~

## 产品文档网站

docs 目录是产品文档网站的源文件。mkdocs.yml 和 .github/workflows/docs.yml 会通过 GitHub Pages 自动构建和发布，仓库设置中将 Pages 的来源选择为 GitHub Actions 即可。

文档网站包含：

- 产品能力和使用流程；
- Web、桌面和远程部署；
- API、WebSocket、SSE、ACP、MCP 和工具执行；
- 对话持久化、上下文压缩、工作区和子 Agent；
- 开源发布准备、安全边界和已知限制。

GitHub Pages 只托管静态文档，不运行 Tensor Cube API、数据库、ASR、TTS 或 MCP 进程。

## 公开发布前仍需处理

- 轮换已经提交过的密钥，并清理 Git 历史中的敏感内容；
- 确定安装包的发布与签名策略；
- 完善认证、刷新/吊销、限流、审计和滥用防护；
- 为多用户远程部署规划 PostgreSQL 或其他服务端数据库；
- 增加备份、迁移、健康检查和运维指标；
- 对 Shell、文件访问、MCP、附件和桌面 IPC 做安全审查；
- 明确使用统计和链路追踪的数据隐私政策。

完整清单见 [开源发布准备](docs/open-source-readiness.md)。

## 参与贡献

提交 Pull Request 前请阅读 [CONTRIBUTING.md](CONTRIBUTING.md)。安全问题请按照 [SECURITY.md](SECURITY.md) 私下报告，不要先公开漏洞细节。

## 许可协议

Apache License 2.0，详见 [LICENSE](LICENSE) 与 [NOTICE](NOTICE)。
