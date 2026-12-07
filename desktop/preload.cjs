const { contextBridge, ipcRenderer } = require("electron");
const product = require("./branding.cjs");

contextBridge.exposeInMainWorld("desktopBridge", {
  isDesktop: true,
  platform: process.platform,
  titlebar: {
    minimize: () => ipcRenderer.send("window:minimize"),
    maximize: () => ipcRenderer.send("window:maximize"),
    close: () => ipcRenderer.send("window:close"),
  },
  tray: {
    reportRecentConversations: (entries) => ipcRenderer.send("app:recent-conversations", entries),
    onNewConversation: (listener) => {
      const handler = () => listener();
      ipcRenderer.on("app:new-conversation", handler);
      return () => ipcRenderer.removeListener("app:new-conversation", handler);
    },
    onOpenConversation: (listener) => {
      const handler = (_event, entry) => listener(entry);
      ipcRenderer.on("app:open-conversation", handler);
      return () => ipcRenderer.removeListener("app:open-conversation", handler);
    },
  },
  pickDirectory: () => ipcRenderer.invoke("dialog:pick-directory"),
  openWorkspace: (kind, directory) => ipcRenderer.invoke("workspace:open", kind, directory),
  desktopCapabilities: () => ipcRenderer.invoke("desktop:capabilities"),
  showBrowser: () => ipcRenderer.invoke("desktop:show-browser"),
  navigateBrowser: (url) => ipcRenderer.invoke("desktop:navigate-browser", url),
  terminal: {
    start: (id, directory) => ipcRenderer.invoke("terminal:start", id, directory),
    input: (id, data) => ipcRenderer.invoke("terminal:input", id, data),
    resize: (id, rows, cols) => ipcRenderer.invoke("terminal:resize", id, rows, cols),
    close: (id) => ipcRenderer.invoke("terminal:close", id),
    onEvent: (listener) => {
      const handler = (_event, payload) => listener(payload);
      ipcRenderer.on("terminal:event", handler);
      return () => ipcRenderer.removeListener("terminal:event", handler);
    },
  },
  serverURL: process.env[product.env("SERVER_URL")]?.trim() || "http://127.0.0.1:8085",
  acp: {
    cwd: process.cwd(),
    connect: (id, spec) => ipcRenderer.invoke("acp:connect", id, spec),
    newSession: (id, options) => ipcRenderer.invoke("acp:new-session", id, options),
    loadSession: (id, sessionId, options) => ipcRenderer.invoke("acp:load-session", id, sessionId, options),
    prompt: (id, text) => ipcRenderer.invoke("acp:prompt", id, text),
    cancel: (id) => ipcRenderer.invoke("acp:cancel", id),
    listSkills: (id) => ipcRenderer.invoke("acp:list-skills", id),
    readSkill: (id, name) => ipcRenderer.invoke("acp:read-skill", id, name),
    close: (id) => ipcRenderer.invoke("acp:close", id),
    respondPermission: (requestId, optionId) => ipcRenderer.invoke("acp:permission-response", requestId, optionId),
    onPermissionRequest: (listener) => {
      const handler = (_event, payload) => listener(payload);
      ipcRenderer.on("acp:permission-request", handler);
      return () => ipcRenderer.removeListener("acp:permission-request", handler);
    },
    onEvent: (listener) => {
      const handler = (_event, payload) => listener(payload);
      ipcRenderer.on("acp:event", handler);
      return () => ipcRenderer.removeListener("acp:event", handler);
    },
  },
  versions: {
    electron: process.versions.electron,
    chrome: process.versions.chrome,
    node: process.versions.node,
  },
});
