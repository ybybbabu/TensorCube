# Tensor Cube Desktop

Electron shell for the Tensor Cube React/Vite workbench.

## Development

Install desktop dependencies once:

```sh
cd desktop
npm install
```

Use the packaged renderer flow:

```sh
cd desktop
npm run build:web
npm run dev
```

For renderer hot reload, start Vite in one terminal:

```sh
cd desktop
npm run dev:renderer
```

Then start Electron with the dev server URL:

```sh
cd desktop
ELECTRON_START_URL=http://localhost:5173 npm run dev
```

On Windows PowerShell:

```powershell
cd desktop
$env:ELECTRON_START_URL = "http://localhost:5173"
npm run dev
```

## 服务地址配置

桌面应用默认会在本机启动配套的 API 进程（`http://127.0.0.1:8085`），并继续通过 stdio 启动本机 `agentd`。API 和 agentd 使用同一份用户数据目录中的 SQLite 数据库。若 8085 已有服务，桌面应用会复用它；如果设置了 `TENSORCUBE_SERVER_URL`，则跳过本地 API，直接连接指定的远程 API，无需重新打包：

```sh
TENSORCUBE_SERVER_URL=http://192.168.1.20:9000 tensorcube
```

AppImage 使用方式：

```sh
TENSORCUBE_SERVER_URL=https://api.example.com ./Tensor Cube.AppImage
```

开发模式下也支持同一个运行时变量。桌面运行时变量的优先级高于 Web 构建时的 `VITE_AGENT_API_URL`。本地 API 启动失败时，Electron 仍会打开界面，但登录和会话接口会不可用；应先查看主进程日志中的 `[api]` 错误。

## Packaging

Build the current platform unpacked app:

```sh
cd desktop
npm run package
```

Build installers/packages:

```sh
cd desktop
npm run dist
```

Default targets:

- macOS: `dmg`, `zip`
- Windows: `nsis`, `zip`
- Linux: `AppImage`, `deb`

Cross-platform release builds should run on each target OS or in CI workers for macOS, Windows, and Linux.
