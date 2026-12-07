const { createServer } = require("node:http");
const { spawn } = require("node:child_process");
const { URL } = require("node:url");
const fs = require("node:fs/promises");
const os = require("node:os");
const path = require("node:path");

const MCP_PROTOCOL_VERSION = "2024-11-05";
const ELEMENT_ID_ATTRIBUTE = "data-workbench-element-id";

// The desktop capability server is deliberately local-only. Agentd talks to
// it through MCP, while Electron keeps control of the browser window and OS
// input boundary. No browser or web client can expose these capabilities.
class DesktopCapabilityServer {
  constructor(options = {}) {
    this.createWindow = options.createWindow;
    this.getWindow = options.getWindow;
    this.server = null;
    this.endpoint = "";
    this.sessions = new Set();
  }

  async start() {
    if (this.server) return this.endpoint;
    this.server = createServer((req, res) => void this.handle(req, res));
    await new Promise((resolve, reject) => {
      this.server.once("error", reject);
      this.server.listen(0, "127.0.0.1", () => {
        this.server.off("error", reject);
        resolve();
      });
    });
    const address = this.server.address();
    this.endpoint = `http://127.0.0.1:${address.port}/mcp`;
    return this.endpoint;
  }

  async stop() {
    if (!this.server) return;
    await new Promise((resolve) => this.server.close(resolve));
    this.server = null;
    this.endpoint = "";
    this.sessions.clear();
  }

  config() {
    return this.endpoint ? {
      name: "desktop",
      enabled: true,
      transport: "streamable_http",
      url: this.endpoint,
      command: "",
      args: [],
    } : undefined;
  }

  async handle(req, res) {
    applyCors(res);
    if (req.method === "OPTIONS") {
      res.writeHead(204);
      res.end();
      return;
    }
    const requestURL = new URL(req.url || "/", "http://127.0.0.1");
    if (requestURL.pathname !== "/mcp") {
      res.writeHead(404);
      res.end("Not Found");
      return;
    }
    if (req.method === "DELETE") {
      const session = req.headers["mcp-session-id"];
      if (session) this.sessions.delete(String(session));
      res.writeHead(204);
      res.end();
      return;
    }
    if (req.method !== "POST") {
      res.writeHead(405, { Allow: "POST, DELETE, OPTIONS" });
      res.end("Method Not Allowed");
      return;
    }
    let request;
    try {
      request = JSON.parse(await readBody(req));
    } catch {
      writeJSON(res, 400, { jsonrpc: "2.0", error: { code: -32700, message: "invalid JSON" } });
      return;
    }
    const sessionID = String(req.headers["mcp-session-id"] || randomID());
    this.sessions.add(sessionID);
    res.setHeader("Mcp-Session-Id", sessionID);
    if (!request.id) {
      res.writeHead(202);
      res.end();
      return;
    }
    try {
      const result = await this.dispatch(request.method, request.params || {});
      writeJSON(res, 200, { jsonrpc: "2.0", id: request.id, result });
    } catch (error) {
      writeJSON(res, 200, { jsonrpc: "2.0", id: request.id, error: { code: -32000, message: error instanceof Error ? error.message : String(error) } });
    }
  }

  async dispatch(method, params) {
    if (method === "initialize") {
      return { protocolVersion: MCP_PROTOCOL_VERSION, capabilities: { tools: {} }, serverInfo: { name: "desktop-workbench", version: "0.1.0" } };
    }
    if (method === "notifications/initialized") return {};
    if (method === "tools/list") return { tools: toolDefinitions() };
    if (method === "tools/call") return this.callTool(String(params.name || ""), params.arguments || {});
    throw new Error(`Unsupported MCP method: ${method}`);
  }

  async callTool(name, args) {
    if (name === "browser_navigate" || name === "browser_open") {
      const win = await this.ensureWindow();
      const url = normalizeURL(args.url);
      await win.loadURL(url);
      return textResult(`Browser navigated to ${url}`);
    }
    if (name === "browser_snapshot") {
      const win = await this.ensureWindow();
      return textResult(await snapshot(win));
    }
    if (name === "browser_click") {
      const win = await this.ensureWindow();
      await clickElement(win, args);
      return textResult("Browser element clicked.");
    }
    if (name === "browser_type") {
      const win = await this.ensureWindow();
      await typeIntoElement(win, args);
      return textResult("Text entered in the browser.");
    }
    if (name === "browser_press") {
      const win = await this.ensureWindow();
      await pressKey(win, String(args.key || "Enter"));
      return textResult(`Pressed ${String(args.key || "Enter")}.`);
    }
    if (name === "browser_back") {
      const win = await this.ensureWindow();
      if (win.webContents.canGoBack()) win.webContents.goBack();
      return textResult("Browser navigated back.");
    }
    if (name === "browser_reload") {
      const win = await this.ensureWindow();
      win.webContents.reload();
      return textResult("Browser reloaded.");
    }
    if (name === "computer_click") {
      const win = await this.ensureWindow();
      const x = numberArg(args.x, "x");
      const y = numberArg(args.y, "y");
      win.webContents.sendInputEvent({ type: "mouseDown", x, y, button: args.button || "left", clickCount: 1 });
      win.webContents.sendInputEvent({ type: "mouseUp", x, y, button: args.button || "left", clickCount: 1 });
      return textResult(`Clicked browser coordinates (${x}, ${y}).`);
    }
    if (name === "computer_type") {
      const win = await this.ensureWindow();
      const text = String(args.text || "");
      win.webContents.insertText(text);
      return textResult("Typed text into the focused browser element.");
    }
    if (name === "computer_key") {
      const win = await this.ensureWindow();
      await pressKey(win, String(args.key || "Enter"));
      return textResult(`Pressed ${String(args.key || "Enter")}.`);
    }
    if (name === "computer_scroll") {
      const win = await this.ensureWindow();
      const x = numberArg(args.x, "x", 10);
      const y = numberArg(args.y, "y", 10);
      const deltaX = numberArg(args.deltaX, "deltaX", 0);
      const deltaY = numberArg(args.deltaY, "deltaY", 600);
      win.webContents.sendInputEvent({ type: "mouseWheel", x, y, deltaX, deltaY, canScroll: true });
      return textResult(`Scrolled browser by (${deltaX}, ${deltaY}).`);
    }
    if (name === "computer_screenshot") {
      const win = await this.ensureWindow();
      const image = await win.webContents.capturePage();
      const target = path.join(os.tmpdir(), `browser-capture-${Date.now()}.png`);
      await fs.writeFile(target, image.toPNG());
      return textResult(`Screenshot saved to ${target}. Use the native browser window to inspect it.`);
    }
    if (name === "computer_desktop_click") {
      const x = numberArg(args.x, "x");
      const y = numberArg(args.y, "y");
      await runDesktopInput("click", { x, y, button: args.button || "left" });
      return textResult(`Clicked desktop coordinates (${x}, ${y}).`);
    }
    if (name === "computer_desktop_type") {
      const value = String(args.text || "");
      if (!value) throw new Error("text is required");
      await runDesktopInput("type", { text: value });
      return textResult("Typed text into the active desktop application.");
    }
    if (name === "computer_desktop_key") {
      const key = String(args.key || "ENTER");
      await runDesktopInput("key", { key });
      return textResult(`Pressed ${key} in the active desktop application.`);
    }
    if (name === "computer_desktop_screenshot") {
      const target = path.join(os.tmpdir(), `desktop-capture-${Date.now()}.png`);
      await captureDesktop(target);
      return textResult(`Desktop screenshot saved to ${target}.`);
    }
    throw new Error(`Unknown desktop tool: ${name}`);
  }

  async ensureWindow() {
    let win = this.getWindow?.();
    if (!win || win.isDestroyed()) win = await this.createWindow();
    if (win.isMinimized()) win.restore();
    win.show();
    return win;
  }
}

function toolDefinitions() {
  const string = { type: "string" };
  const number = { type: "number" };
  return [
    { name: "browser_navigate", description: "Open a URL in the desktop browser.", inputSchema: { type: "object", properties: { url: string }, required: ["url"] } },
    { name: "browser_open", description: "Open a URL in the desktop browser.", inputSchema: { type: "object", properties: { url: string }, required: ["url"] } },
    { name: "browser_snapshot", description: "Read the current native browser page as text and stable element IDs.", inputSchema: { type: "object", properties: {} } },
    { name: "browser_click", description: "Click a native browser element by element_id, CSS selector, or coordinates.", inputSchema: { type: "object", properties: { element_id: string, selector: string, x: number, y: number } } },
    { name: "browser_type", description: "Type text into a native browser element by element_id or selector.", inputSchema: { type: "object", properties: { text: string, element_id: string, selector: string }, required: ["text"] } },
    { name: "browser_press", description: "Press a keyboard key in the native browser.", inputSchema: { type: "object", properties: { key: string }, required: ["key"] } },
    { name: "browser_back", description: "Navigate the native browser back.", inputSchema: { type: "object", properties: {} } },
    { name: "browser_reload", description: "Reload the native browser page.", inputSchema: { type: "object", properties: {} } },
    { name: "computer_click", description: "Click coordinates in the native browser window.", inputSchema: { type: "object", properties: { x: number, y: number, button: string }, required: ["x", "y"] } },
    { name: "computer_type", description: "Type into the currently focused native browser control.", inputSchema: { type: "object", properties: { text: string }, required: ["text"] } },
    { name: "computer_key", description: "Press a key in the native browser window.", inputSchema: { type: "object", properties: { key: string }, required: ["key"] } },
    { name: "computer_scroll", description: "Scroll the native browser window.", inputSchema: { type: "object", properties: { x: number, y: number, deltaX: number, deltaY: number } } },
    { name: "computer_screenshot", description: "Capture the native browser window to a temporary PNG file.", inputSchema: { type: "object", properties: {} } },
    { name: "computer_desktop_click", description: "Click any screen coordinate in the native desktop. Requires OS accessibility/input permission.", inputSchema: { type: "object", properties: { x: number, y: number, button: string }, required: ["x", "y"] } },
    { name: "computer_desktop_type", description: "Type text into the active native desktop application. Requires OS accessibility/input permission.", inputSchema: { type: "object", properties: { text: string }, required: ["text"] } },
    { name: "computer_desktop_key", description: "Press a key in the active native desktop application. Requires OS accessibility/input permission.", inputSchema: { type: "object", properties: { key: string }, required: ["key"] } },
    { name: "computer_desktop_screenshot", description: "Capture the native desktop screen to a temporary PNG file.", inputSchema: { type: "object", properties: {} } },
  ];
}

async function snapshot(win) {
  const result = await win.webContents.executeJavaScript(`(() => {
    const nodes = [...document.querySelectorAll('a,button,input,textarea,select,[role="button"]')].slice(0, 120);
    const elements = nodes.map((node, index) => {
      const id = 'element-' + (index + 1);
      node.setAttribute('${ELEMENT_ID_ATTRIBUTE}', id);
      return { id, tag: node.tagName.toLowerCase(), text: (node.innerText || node.getAttribute('aria-label') || node.getAttribute('placeholder') || '').trim().slice(0, 160), value: 'value' in node ? node.value : undefined };
    });
    return { url: location.href, title: document.title, text: (document.body?.innerText || '').slice(0, 12000), elements };
  })()`, true);
  return JSON.stringify(result, null, 2);
}

async function clickElement(win, args) {
  if (Number.isFinite(args.x) && Number.isFinite(args.y)) {
    const x = Number(args.x); const y = Number(args.y);
    win.webContents.sendInputEvent({ type: "mouseDown", x, y, button: "left", clickCount: 1 });
    win.webContents.sendInputEvent({ type: "mouseUp", x, y, button: "left", clickCount: 1 });
    return;
  }
  const expression = elementExpression(args);
  if (!expression) throw new Error("browser_click requires element_id, selector, or x/y");
  const clicked = await win.webContents.executeJavaScript(`(() => { const node = ${expression}; if (!node) return false; node.click(); return true; })()`, true);
  if (!clicked) throw new Error("browser element was not found");
}

async function typeIntoElement(win, args) {
  const expression = elementExpression(args);
  if (expression) {
    const typed = await win.webContents.executeJavaScript(`(() => { const node = ${expression}; if (!node) return false; node.focus(); return true; })()`, true);
    if (!typed) throw new Error("browser element was not found");
  }
  win.webContents.insertText(String(args.text || ""));
}

async function pressKey(win, key) {
  const mapping = { Enter: "ENTER", Tab: "TAB", Escape: "ESC", Backspace: "BACKSPACE", ArrowUp: "UP", ArrowDown: "DOWN", ArrowLeft: "LEFT", ArrowRight: "RIGHT", " ": "SPACE" };
  const accelerator = mapping[key] || String(key).toUpperCase();
  win.webContents.sendInputEvent({ type: "keyDown", keyCode: accelerator });
  win.webContents.sendInputEvent({ type: "keyUp", keyCode: accelerator });
}

function elementExpression(args) {
  if (args.element_id) return `document.querySelector('[${ELEMENT_ID_ATTRIBUTE}="${escapeJS(String(args.element_id))}"]')`;
  if (args.selector) return `document.querySelector(${JSON.stringify(String(args.selector))})`;
  return "";
}

function normalizeURL(value) {
  const url = String(value || "").trim();
  if (!/^https?:\/\//i.test(url)) throw new Error("Only http and https URLs are allowed");
  return url;
}

function numberArg(value, name, fallback) {
  if (value === undefined && fallback !== undefined) return fallback;
  const result = Number(value);
  if (!Number.isFinite(result)) throw new Error(`${name} must be a number`);
  return result;
}

function textResult(text) { return { content: [{ type: "text", text: String(text) }] }; }
function randomID() { return `desktop-${Date.now()}-${Math.random().toString(16).slice(2)}`; }
function escapeJS(value) { return value.replaceAll("\\", "\\\\").replaceAll('"', '\\"'); }
function readBody(req) { return new Promise((resolve, reject) => { let body = ""; req.setEncoding("utf8"); req.on("data", (chunk) => { body += chunk; if (body.length > 4 * 1024 * 1024) req.destroy(new Error("request too large")); }); req.on("end", () => resolve(body)); req.on("error", reject); }); }
function writeJSON(res, status, payload) { res.writeHead(status, { "Content-Type": "application/json" }); res.end(JSON.stringify(payload)); }
function applyCors(res) { res.setHeader("Access-Control-Allow-Origin", "http://127.0.0.1"); res.setHeader("Access-Control-Allow-Headers", "Content-Type, Mcp-Session-Id"); res.setHeader("Access-Control-Allow-Methods", "POST, DELETE, OPTIONS"); }

function runDesktopInput(action, args) {
  if (process.platform === "darwin") {
    if (action === "click") {
      const button = args.button === "right" ? "right click" : "click";
      return runProcess("osascript", ["-e", `tell application \"System Events\" to ${button} at {${args.x}, ${args.y}}`]);
    }
    if (action === "type") return runProcess("osascript", ["-e", `tell application \"System Events\" to keystroke ${appleScriptString(args.text)}`]);
    return runProcess("osascript", ["-e", `tell application \"System Events\" to key code ${macKeyCode(args.key)}`]);
  }
  if (process.platform === "win32") {
    if (action === "click") {
      const button = args.button === "right" ? "0x0008,0x0010" : "0x0002,0x0004";
      return runPowerShell(`Add-Type -TypeDefinition 'using System; using System.Runtime.InteropServices; public static class M { [DllImport(\"user32.dll\")] public static extern bool SetCursorPos(int X,int Y); [DllImport(\"user32.dll\")] public static extern void mouse_event(uint f,uint dx,uint dy,uint data,UIntPtr e); }'; [M]::SetCursorPos(${args.x},${args.y}); [M]::mouse_event(${button},0,0,0,[UIntPtr]::Zero)`);
    }
    if (action === "type") return runPowerShell(`Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait(${powershellString(args.text)})`);
    return runPowerShell(`Add-Type -AssemblyName System.Windows.Forms; [System.Windows.Forms.SendKeys]::SendWait(${powershellString(keyToSendKeys(args.key))})`);
  }
  const xdotool = action === "click" ? ["mousemove", String(args.x), String(args.y), "click", args.button === "right" ? "3" : "1"]
    : action === "type" ? ["type", "--clearmodifiers", args.text]
      : ["key", keyToXdotool(args.key)];
  return runProcess("xdotool", xdotool);
}

function captureDesktop(target) {
  if (process.platform === "darwin") return runProcess("screencapture", ["-x", target]);
  if (process.platform === "win32") return runPowerShell(`Add-Type -AssemblyName System.Windows.Forms; Add-Type -AssemblyName System.Drawing; $b=[System.Windows.Forms.Screen]::PrimaryScreen.Bounds; $i=New-Object Drawing.Bitmap $b.Width,$b.Height; $g=[Drawing.Graphics]::FromImage($i); $g.CopyFromScreen($b.Location,[Drawing.Point]::Empty,$b.Size); $i.Save(${powershellString(target)},[Drawing.Imaging.ImageFormat]::Png)`);
  return runProcess("gnome-screenshot", ["-f", target]).catch(() => runProcess("import", ["-window", "root", target]));
}

function runProcess(command, args) {
  return new Promise((resolve, reject) => {
    const child = spawn(command, args, { stdio: ["ignore", "pipe", "pipe"] });
    let stderr = "";
    child.stderr.on("data", (value) => { stderr += String(value); });
    child.once("error", reject);
    child.once("exit", (code) => code === 0 ? resolve() : reject(new Error(`${command} failed (${code}): ${stderr.trim() || "check OS permissions or install the required utility"}`)));
  });
}

function runPowerShell(script) { return runProcess("powershell.exe", ["-NoProfile", "-NonInteractive", "-Command", script]); }
function appleScriptString(value) { return JSON.stringify(String(value)); }
function powershellString(value) { return `'${String(value).replaceAll("'", "''")}'`; }
function macKeyCode(key) { const map = { ENTER: 36, RETURN: 36, TAB: 48, ESCAPE: 53, SPACE: 49, BACKSPACE: 51, DELETE: 117, LEFT: 123, RIGHT: 124, DOWN: 125, UP: 126 }; return map[String(key).toUpperCase()] ?? 36; }
function keyToSendKeys(key) { const map = { ENTER: "{ENTER}", RETURN: "{ENTER}", TAB: "{TAB}", ESCAPE: "{ESC}", SPACE: " ", BACKSPACE: "{BACKSPACE}", DELETE: "{DELETE}", LEFT: "{LEFT}", RIGHT: "{RIGHT}", DOWN: "{DOWN}", UP: "{UP}" }; return map[String(key).toUpperCase()] || `{${String(key).toUpperCase()}}`; }
function keyToXdotool(key) { const map = { ENTER: "Return", RETURN: "Return", TAB: "Tab", ESCAPE: "Escape", SPACE: "space", BACKSPACE: "BackSpace", DELETE: "Delete", LEFT: "Left", RIGHT: "Right", DOWN: "Down", UP: "Up" }; return map[String(key).toUpperCase()] || String(key); }

module.exports = { DesktopCapabilityServer };
