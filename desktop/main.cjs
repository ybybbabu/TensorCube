const { app, BrowserWindow, Menu, Tray, nativeImage, ipcMain, shell, session, dialog } = require("electron");
const path = require("node:path");
const { pathToFileURL } = require("node:url");
const { spawn } = require("node:child_process");
const fs = require("node:fs/promises");
const product = require("./branding.cjs");
const { AcpProcessManager } = require("./acp-manager.cjs");
const { DesktopCapabilityServer } = require("./desktop-capability-server.cjs");

const pendingApprovals = new Map();
let approvalSequence = 0;
let mainWindow;
let browserWindow;
let tray;
let quitting = false;
let recentConversations = [];
const terminalSessions = new Map();
let localApiProcess;
let localApiOwned = false;
const serverURLEnv = product.env("SERVER_URL");
const localApiURL = process.env[serverURLEnv]?.trim() || "http://127.0.0.1:8085";
app.setName(product.name);
const desktopCapabilities = new DesktopCapabilityServer({
  getWindow: () => browserWindow,
  createWindow: () => createBrowserWindow(),
});

const isDev = !app.isPackaged;
const devServerURL = process.env.ELECTRON_START_URL;
const acpManager = new AcpProcessManager({
  requestPermission: async (params) => {
    const requestId = `desktop_approval_${++approvalSequence}`;
    const window = BrowserWindow.getAllWindows()[0];
    if (!window || window.isDestroyed()) return "reject_once";
    window.webContents.send("acp:permission-request", { requestId, ...params });
    return new Promise((resolve) => pendingApprovals.set(requestId, resolve));
  },
});

function resolveAgentSpec(spec) {
  if (String(spec.command || "").trim() !== "agentd" && String(spec.command || "").trim() !== "cube") return spec;
  const binaryName = process.platform === "win32" ? "cube.exe" : "cube";
  const bundled = app.isPackaged
    ? path.join(process.resourcesPath, "agentd", binaryName)
    : path.join(__dirname, "build", binaryName);
  const defaultArgs = spec.args?.length
    ? spec.args.map((value) => String(value))
    : ["acp", "--stdio", "--config", "config/config.yaml"];
  if (require("node:fs").existsSync(bundled)) {
    const args = normalizeAgentArgs(defaultArgs, spec.ownerId);
    return {
      ...spec,
      command: bundled,
      args,
      cwd: app.isPackaged ? app.getPath("userData") : path.resolve(__dirname, ".."),
      env: { ...sandboxEnvironment(), ...(spec.env || {}) },
    };
  }
  const args = normalizeAgentArgs(defaultArgs, spec.ownerId);
  return {
    ...spec,
    command: "go",
    args: ["run", "./cmd/cube", ...args],
    cwd: path.resolve(__dirname, ".."),
    env: { ...sandboxEnvironment(), ...(spec.env || {}) },
  };
}

function sandboxEnvironment() {
  const runner = app.isPackaged
    ? path.join(app.getAppPath(), "sandbox-runner.cjs")
    : path.join(__dirname, "sandbox-runner.cjs");
  return {
    [product.env("SANDBOX_RUNNER")]: runner,
    [product.env("SANDBOX_NODE")]: app.isPackaged ? process.execPath : "node",
    ...(app.isPackaged ? { ELECTRON_RUN_AS_NODE: "1" } : {}),
  };
}

function resolveApiBinary() {
  const binaryName = process.platform === "win32" ? "cube.exe" : "cube";
  return app.isPackaged
    ? path.join(process.resourcesPath, "agentd", binaryName)
    : path.join(__dirname, "build", binaryName);
}

async function startLocalAPI() {
  if (process.env[serverURLEnv]?.trim()) return localApiURL.replace(/\/+$/, "");
  const endpoint = new URL(localApiURL);
  if (endpoint.hostname !== "127.0.0.1" && endpoint.hostname !== "localhost") return undefined;
  if (await checkLocalAPI(endpoint)) return endpoint.toString().replace(/\/+$/, "");
  const binary = resolveApiBinary();
  if (!require("node:fs").existsSync(binary)) {
    console.error(`[api] bundled API binary not found: ${binary}`);
    return undefined;
  }
  const configPath = app.isPackaged
    ? path.join(process.resourcesPath, "config", "config.yaml")
    : path.join(__dirname, "..", "config", "config.yaml");
  const args = ["serve", "--config", configPath, "--http", `${endpoint.hostname}:${endpoint.port || 8085}`, "--cors-origin", "*"];
  const child = spawn(binary, args, {
    cwd: app.isPackaged ? app.getPath("userData") : path.resolve(__dirname, ".."),
    env: { ...process.env, ...sandboxEnvironment() },
    stdio: ["ignore", "pipe", "pipe"],
  });
  localApiProcess = child;
  localApiOwned = true;
  child.stdout.on("data", (data) => console.log(`[api] ${String(data).trimEnd()}`));
  child.stderr.on("data", (data) => console.error(`[api] ${String(data).trimEnd()}`));
  child.once("exit", (code, signal) => {
    console.error(`[api] exited code=${code ?? ""} signal=${signal ?? ""}`);
    if (localApiProcess === child) localApiProcess = undefined;
  });
  await waitForLocalAPI(endpoint);
  return endpoint.toString().replace(/\/+$/, "");
}

async function checkLocalAPI(endpoint) {
  try {
    const response = await fetch(new URL("/healthz", endpoint));
    return response.ok;
  } catch {
    return false;
  }
}

async function waitForLocalAPI(endpoint) {
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    if (await checkLocalAPI(endpoint)) return;
    await new Promise((resolve) => setTimeout(resolve, 100));
  }
  throw new Error(`Local API did not become ready at ${endpoint}`);
}

function normalizeAgentArgs(args, ownerId) {
  const normalized = [...args];
  if (app.isPackaged) {
    const configIndex = normalized.indexOf("--config");
    if (configIndex >= 0 && normalized[configIndex + 1] === "config/config.yaml") {
      normalized[configIndex + 1] = path.join(process.resourcesPath, "config", "config.yaml");
    }
  }
  if (ownerId && !normalized.includes("--owner")) {
    normalized.push("--owner", ownerId);
  }
  return normalized;
}

function createWindow() {
  const win = new BrowserWindow({
    width: 1280,
    height: 820,
    minWidth: 1024,
    minHeight: 680,
    title: product.name,
    icon: process.platform === "darwin" ? undefined : appIconPath(),
    backgroundColor: "#eef4ff",
    // Custom title bar: the system bar is hidden and the web app draws its own
    // (drag region plus window buttons) via the titlebar bridge below.
    titleBarStyle: process.platform === "darwin" ? "hiddenInset" : "hidden",
    frame: process.platform !== "win32",
    webPreferences: {
      contextIsolation: true,
      nodeIntegration: false,
      preload: path.join(__dirname, "preload.cjs"),
      sandbox: false,
      webviewTag: true,
    },
  });
  mainWindow = win;

  // Closing the window hides it to the background: the local agent backend and
  // ACP sessions keep running so scheduled tasks and in-flight turns survive.
  // Full exit happens through the tray menu's 退出.
  win.on("close", (event) => {
    if (!quitting && process.platform !== "darwin") {
      event.preventDefault();
      win.hide();
    }
  });

  win.webContents.setWindowOpenHandler(({ url }) => {
    void shell.openExternal(url);
    return { action: "deny" };
  });

  void win.loadURL(appURL());

  if (isDev && process.env.ELECTRON_OPEN_DEVTOOLS === "1") {
    win.webContents.openDevTools({ mode: "detach" });
  }
}

function createBrowserWindow() {
  if (browserWindow && !browserWindow.isDestroyed()) {
    browserWindow.show();
    return browserWindow;
  }
  browserWindow = new BrowserWindow({
    parent: mainWindow,
    width: 1180,
    height: 820,
    minWidth: 760,
    minHeight: 560,
    title: `${product.name} Browser`,
    backgroundColor: "#ffffff",
    webPreferences: {
      contextIsolation: true,
      nodeIntegration: false,
      sandbox: true,
    },
  });
  browserWindow.on("closed", () => { browserWindow = undefined; });
  void browserWindow.loadURL("about:blank");
  browserWindow.show();
  return browserWindow;
}

function appIconPath() {
  if (app.isPackaged && process.platform === "darwin") return path.join(process.resourcesPath, "app-icon.icns");
  return app.isPackaged
    ? path.join(process.resourcesPath, "app-icon.png")
    : path.join(__dirname, "build", "icons", "512x512.png");
}

function trayIconPath() {
  if (app.isPackaged) return path.join(process.resourcesPath, "tray-icon.png");
  return path.join(__dirname, "build", "icons", process.platform === "darwin" ? "16x16.png" : "512x512.png");
}

function appURL() {
  if (isDev && devServerURL) {
    return devServerURL;
  }

  const indexPath = app.isPackaged
    ? path.join(process.resourcesPath, "web-dist", "index.html")
    : path.join(__dirname, "..", "web", "dist", "index.html");
  return pathToFileURL(indexPath).toString();
}

function installPermissionHandler() {
  session.defaultSession.setPermissionRequestHandler((_webContents, permission, callback) => {
    callback(permission === "media");
  });
}

function installAcpHandlers() {
	 ipcMain.handle("acp:permission-response", (_event, requestId, optionId) => {
	   const resolve = pendingApprovals.get(requestId);
	   if (resolve) {
	     pendingApprovals.delete(requestId);
	     resolve(optionId === "allow_once" ? "allow_once" : "reject_once");
	   }
	   return true;
	 });
  ipcMain.handle("acp:connect", async (event, id, spec) => {
    return acpManager.connect(id, resolveAgentSpec(spec), (type, payload) => {
      if (!event.sender.isDestroyed()) {
        event.sender.send("acp:event", { id, type, payload });
      }
    });
  });
  ipcMain.handle("acp:new-session", (_event, id, options) => acpManager.newSession(id, options));
  ipcMain.handle("acp:load-session", (_event, id, sessionId, options) => acpManager.loadSession(id, sessionId, options));
  ipcMain.handle("acp:prompt", (_event, id, text) => acpManager.prompt(id, text));
  ipcMain.handle("acp:cancel", (_event, id) => acpManager.cancel(id));
  ipcMain.handle("acp:list-skills", (_event, id) => acpManager.listSkills(id));
  ipcMain.handle("acp:read-skill", (_event, id, name) => acpManager.readSkill(id, name));
  ipcMain.handle("acp:close", (_event, id) => acpManager.close(id));
}

function installWindowControlHandlers() {
  const focused = () => BrowserWindow.fromWebContents?.(undefined) ?? mainWindow;
  ipcMain.on("window:minimize", (event) => { BrowserWindow.fromWebContents(event.sender)?.minimize(); });
  ipcMain.on("window:maximize", (event) => {
    const win = BrowserWindow.fromWebContents(event.sender);
    if (!win) return;
    if (win.isMaximized()) win.unmaximize(); else win.maximize();
  });
  ipcMain.on("window:close", (event) => { BrowserWindow.fromWebContents(event.sender)?.close(); });
}

function installDesktopCapabilityHandlers() {
  ipcMain.handle("desktop:capabilities", async () => { await desktopCapabilities.start(); return desktopCapabilities.config(); });
  ipcMain.handle("desktop:show-browser", () => { createBrowserWindow(); return true; });
  ipcMain.handle("desktop:navigate-browser", async (_event, url) => {
    const win = createBrowserWindow();
    await win.loadURL(String(url));
    return true;
  });
  ipcMain.handle("terminal:start", (event, id, directory) => startTerminal(event.sender, String(id), String(directory || "")));
  ipcMain.handle("terminal:input", (_event, id, data) => writeTerminal(String(id), String(data || "")));
  ipcMain.handle("terminal:resize", () => true);
  ipcMain.handle("terminal:close", (_event, id) => closeTerminal(String(id)));
}

function startTerminal(sender, id, directory) {
  closeTerminal(id);
  const cwd = path.resolve(directory || process.cwd());
  if (!require("node:fs").existsSync(cwd)) throw new Error("Terminal workspace does not exist");
  const shellCommand = process.platform === "win32" ? (process.env.COMSPEC || "cmd.exe") : (process.env.SHELL || "/bin/sh");
  const shellArgs = process.platform === "win32" ? ["/Q"] : ["-il"];
    const child = spawn(shellCommand, shellArgs, { cwd, env: { ...process.env, TERM: "xterm-256color", TERM_PROGRAM: product.id, COLORTERM: "truecolor" }, stdio: ["pipe", "pipe", "pipe"], windowsHide: true });
  const send = (type, data = "") => { if (!sender.isDestroyed()) sender.send("terminal:event", { id, type, data }); };
  child.stdout.on("data", (data) => send("output", String(data)));
  child.stderr.on("data", (data) => send("output", String(data)));
  child.once("error", (error) => send("error", error.message));
  child.once("exit", (code, signal) => { send("exit", code == null ? String(signal || "closed") : String(code)); terminalSessions.delete(id); });
  terminalSessions.set(id, { child, sender });
  send("ready", cwd);
  return true;
}

function writeTerminal(id, data) {
  const session = terminalSessions.get(id);
  if (!session || !session.child.stdin.writable) throw new Error("Terminal session is not available");
  session.child.stdin.write(data);
  return true;
}

function closeTerminal(id) {
  const session = terminalSessions.get(id);
  if (!session) return true;
  terminalSessions.delete(id);
  if (!session.child.killed) session.child.kill();
  return true;
}

function spawnDetached(command, args, options = {}) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, {
      detached: true,
      stdio: "ignore",
      ...options,
    });
    child.once("error", reject);
    child.once("spawn", () => {
      child.unref();
      resolve();
    });
  });
}

async function openApplication(command, args, macApplication) {
  try {
    await spawnDetached(command, args);
  } catch (error) {
    if (process.platform !== "darwin" || !macApplication) throw error;
    await spawnDetached("open", ["-a", macApplication, ...args]);
  }
}

function installDialogHandlers() {
  ipcMain.handle("dialog:pick-directory", async (event) => {
    const window = BrowserWindow.fromWebContents(event.sender);
    const result = await dialog.showOpenDialog(window, {
      properties: ["openDirectory", "createDirectory"],
      title: "Select workspace directory",
    });
    return result.canceled ? undefined : result.filePaths[0];
  });
  ipcMain.handle("workspace:open", async (_event, kind, directory) => {
    const target = String(directory || "").trim();
    if (!target) throw new Error("Workspace directory is empty");
    const info = await fs.stat(target).catch(() => null);
    if (!info?.isDirectory()) throw new Error("Workspace directory does not exist");
    if (kind === "file-manager") {
      const error = await shell.openPath(target);
      if (error) throw new Error(error);
      return;
    }
    if (kind === "vscode") {
      await openApplication("code", [target], "Visual Studio Code");
      return;
    }
    if (kind === "zed") {
      await openApplication("zed", [target], "Zed");
      return;
    }
    if (kind === "cursor") {
      await openApplication("cursor", [target], "Cursor");
      return;
    }
    if (kind === "terminal") {
      if (process.platform === "darwin") {
        await spawnDetached("open", ["-a", "Terminal", target]);
      } else if (process.platform === "win32") {
        await spawnDetached("cmd.exe", ["/c", "start", "", target], { windowsHide: true });
      } else {
        const terminal = process.env.TERMINAL || "x-terminal-emulator";
        await spawnDetached(terminal, ["--working-directory", target]);
      }
      return;
    }
    throw new Error("Unsupported workspace opener");
  });
}

function configureAboutPanel() {
  if (process.platform !== "darwin") return;
  app.setAboutPanelOptions({
    applicationName: product.name,
    applicationVersion: app.getVersion(),
    version: app.getVersion(),
    copyright: `Copyright © 2026 ${product.name} Contributors`,
    iconPath: appIconPath(),
  });
}

function buildApplicationMenu() {
  if (process.platform !== "darwin") return null;
  return Menu.buildFromTemplate([
    {
      label: product.name,
      submenu: [
        { role: "about", label: `About ${product.name}` },
        { type: "separator" },
        { role: "services" },
        { type: "separator" },
        { role: "hide", label: `Hide ${product.name}` },
        { role: "hideOthers", label: "Hide Others" },
        { role: "unhide", label: "Show All" },
        { type: "separator" },
        { role: "quit", label: `Quit ${product.name}` },
      ],
    },
    { role: "fileMenu" },
    { role: "editMenu" },
    { role: "viewMenu" },
    { role: "windowMenu" },
  ]);
}

function showMainWindow() {
  if (!mainWindow || mainWindow.isDestroyed()) {
    createWindow();
    return;
  }
  mainWindow.show();
  mainWindow.focus();
}

function buildTrayMenu() {
  const recentItems = recentConversations.slice(0, 5).map((entry) => ({
    label: entry.title || "未命名对话",
    click: () => {
      showMainWindow();
      if (mainWindow && !mainWindow.isDestroyed()) {
        mainWindow.webContents.send("app:open-conversation", entry);
      }
    },
  }));
  const template = [
    { label: `打开 ${product.name}`, click: () => showMainWindow() },
    {
      label: "新建对话",
      click: () => {
        showMainWindow();
        if (mainWindow && !mainWindow.isDestroyed()) mainWindow.webContents.send("app:new-conversation");
      },
    },
    { type: "separator" },
    { label: "最近对话", enabled: recentItems.length > 0, submenu: recentItems },
    { type: "separator" },
    { label: "退出", click: () => { quitting = true; app.quit(); } },
  ];
  return Menu.buildFromTemplate(template);
}

function createTray() {
  const icon = process.platform === "darwin"
    ? nativeImage.createFromPath(trayIconPath()).resize({ width: 16, height: 16 })
    : trayIconPath();
  if (process.platform === "darwin") icon.setTemplateImage(true);
  tray = new Tray(icon);
  tray.setToolTip(product.name);
  tray.setContextMenu(buildTrayMenu());
  tray.on("click", () => showMainWindow());
  // Keep the menu fresh as the renderer reports recent conversations.
  const refresh = () => tray && tray.setContextMenu(buildTrayMenu());
  ipcMain.on("app:recent-conversations", (_event, entries) => {
    recentConversations = Array.isArray(entries) ? entries : [];
    refresh();
  });
  return refresh;
}

app.whenReady().then(async () => {
  configureAboutPanel();
  Menu.setApplicationMenu(buildApplicationMenu());
  installPermissionHandler();
  installAcpHandlers();
  installDesktopCapabilityHandlers();
  installWindowControlHandlers();
  installDialogHandlers();
  void desktopCapabilities.start();
  try {
    const serverURL = await startLocalAPI();
    if (serverURL) process.env[serverURLEnv] = serverURL;
  } catch (error) {
    console.error(`[api] startup failed: ${error instanceof Error ? error.message : String(error)}`);
  }
  createWindow();
  createTray();

  app.on("activate", () => {
    if (BrowserWindow.getAllWindows().length === 0) {
      createWindow();
    }
  });
});

app.on("window-all-closed", () => {
  // The tray keeps the app (and the agent backend) alive; quitting only via 退出.
});

app.on("before-quit", () => {
  void acpManager.closeAll();
  void desktopCapabilities.stop();
  if (browserWindow && !browserWindow.isDestroyed()) browserWindow.destroy();
  for (const id of terminalSessions.keys()) closeTerminal(id);
  if (localApiOwned && localApiProcess && !localApiProcess.killed) localApiProcess.kill();
});
