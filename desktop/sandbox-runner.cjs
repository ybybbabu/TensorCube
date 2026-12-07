#!/usr/bin/env node

const os = require("node:os");
const path = require("node:path");
const process = require("node:process");
const fs = require("node:fs");
const { spawn, spawnSync } = require("node:child_process");
const product = require("./branding.cjs");

async function main() {
  const args = process.argv.slice(2);
  if (args.includes("--install-windows")) {
    if (process.platform !== "win32") throw new Error("--install-windows is only available on Windows");
    const { installWindowsSandboxAsync } = await import("@anthropic-ai/sandbox-runtime");
    const result = await installWindowsSandboxAsync({ skipProfileGrant: true });
    console.log(JSON.stringify(result));
    return;
  }
  const cwdIndex = args.indexOf("--cwd");
  const networkIndex = args.indexOf("--network");
  const fileAccessIndex = args.indexOf("--file-access");
  const sshMode = args.includes("--ssh-host")
    ? "host"
    : args.includes("--ssh-agent")
      ? "agent"
      : "none";
  const sshEnabled = sshMode !== "none";
  const resolvedSSHAuthSock = sshEnabled ? resolveSSHAuthSock() : "";
  if (resolvedSSHAuthSock) process.env.SSH_AUTH_SOCK = resolvedSSHAuthSock;
  else delete process.env.SSH_AUTH_SOCK;
  const separator = args.indexOf("--");
  if (separator < 0) throw new Error("sandbox runner requires -- before the command");

  const cwd = path.resolve(cwdIndex >= 0 ? args[cwdIndex + 1] || process.cwd() : process.cwd());
  const network = networkIndex >= 0 ? args[networkIndex + 1] || "none" : "none";
  const command = args.slice(separator + 1);
  const fileAccess = fileAccessIndex >= 0 ? JSON.parse(args[fileAccessIndex + 1]) : {};
  if (command.length === 0) throw new Error("sandbox runner command is required");
  if (network !== "none" && network !== "all") {
    throw new Error(`unsupported sandbox network mode: ${network}`);
  }

  const { SandboxManager } = await import("@anthropic-ai/sandbox-runtime");
  const home = os.homedir();
  const npmCache = process.env.NPM_CONFIG_CACHE
    ? path.resolve(process.env.NPM_CONFIG_CACHE)
    : "";
  // uv defaults to ~/.cache/uv, which is intentionally outside the sandbox's
  // writable roots. Keep dependency downloads in the disposable temp area.
  const uvCache = process.env.UV_CACHE_DIR
    ? path.resolve(process.env.UV_CACHE_DIR)
    : path.join(os.tmpdir(), "workbench-uv-cache");
  const sandboxTmp = process.env.CLAUDE_CODE_TMPDIR || process.env.CLAUDE_TMPDIR
    ? path.resolve(process.env.CLAUDE_CODE_TMPDIR || process.env.CLAUDE_TMPDIR)
    : path.join(os.tmpdir(), "workbench-sandbox-tmp");
  const uvToolDir = process.env.UV_TOOL_DIR
    ? path.resolve(process.env.UV_TOOL_DIR)
    : path.join(os.tmpdir(), "workbench-uv-tools");
  fs.mkdirSync(uvCache, { recursive: true });
  fs.mkdirSync(sandboxTmp, { recursive: true });
  fs.mkdirSync(uvToolDir, { recursive: true });
  process.env.UV_CACHE_DIR = uvCache;
  process.env.UV_TOOL_DIR = uvToolDir;
  process.env.CLAUDE_CODE_TMPDIR = sandboxTmp;
  // uv's macOS proxy autodiscovery uses SystemConfiguration. That API can
  // return a null dynamic-store object inside the sandbox and panic. Pin uv
  // to the proxy already selected by the host process so it never probes the
  // system proxy service from inside the sandbox.
  const httpProxy = process.env.HTTP_PROXY || process.env.http_proxy || "";
  const httpsProxy = process.env.HTTPS_PROXY || process.env.https_proxy || httpProxy;
  if (httpProxy) process.env.UV_HTTP_PROXY = httpProxy;
  if (httpsProxy) process.env.UV_HTTPS_PROXY = httpsProxy;
  // Node.js fetch does not use HTTP(S)_PROXY unless this opt-in is enabled.
  // The Linux sandbox intentionally removes direct DNS/network access, so
  // Node-based MCP servers must use the proxy injected by sandbox-runtime.
  // sandbox-runtime may inject HTTP(S)_PROXY only into the wrapped child
  // command, after this runner starts, so this flag must be unconditional.
  process.env.NODE_USE_ENV_PROXY = "1";
  const noProxy = process.env.NO_PROXY || process.env.no_proxy || "";
  if (noProxy) process.env.UV_NO_PROXY = noProxy;
  const sshAuthSock = resolvedSSHAuthSock;
  const knownHosts = path.join(home, ".ssh", "known_hosts");
  const sensitivePaths = [
    ...(sshMode === "host" ? [] : [path.join(home, ".ssh")]),
    path.join(home, ".aws"),
    path.join(home, ".azure"),
    path.join(home, ".kube"),
    path.join(home, ".docker"),
    path.join(home, ".npmrc"),
    path.join(home, ".git-credentials"),
  ];
  const filesystem = buildFilesystemPolicy(fileAccess, cwd, home, npmCache, uvCache, sandboxTmp, uvToolDir);
  const denyRead = fileAccess.allow_sensitive === true ? [] : [...new Set(sensitivePaths.flatMap((entry) =>
    pathExists(entry) ? [entry, require("node:fs").realpathSync(entry)] : [entry],
  ))];
  const attachmentRoot = fileAccess.attachment_root;
  const attachmentReadRoot = fileAccess.attachment_read_root;
  const attachmentPaths = attachmentRoot && pathExists(attachmentRoot) ? [attachmentRoot] : [];
  const readableAttachments = attachmentReadRoot && pathExists(attachmentReadRoot) ? [attachmentReadRoot] : [];
  const allowRead = [...(sshEnabled && pathExists(knownHosts) ? [knownHosts] : []), ...readableAttachments];
  let child;
  try {
    // Linux SRT runs commands in an isolated network namespace even when
    // allowLocalBinding is enabled. "all" must also reach host-local services
    // such as Redis, so use the bwrap fallback without --unshare-net.
    if (process.platform === "linux" && network === "all") {
      throw new Error("linux host-network mode uses bwrap fallback");
    }
    await SandboxManager.initialize({
      network: buildNetworkPolicy(network),
      filesystem: {
        denyRead: [...denyRead, ...attachmentPaths],
        allowRead,
        allowWrite: filesystem.allowWrite,
        denyWrite: [...denyRead, ...attachmentPaths],
        allowGitConfig: true,
      },
      allowUnixSockets: process.platform === "darwin" && sshAuthSock ? [sshAuthSock] : [],
      allowAllUnixSockets: sshEnabled && process.platform === "linux",
      allowPty: false,
      allowAppleEvents: false,
    });
    const commandText = command.map((value) => quoteArgument(value)).join(" ");
    if (process.platform === "win32" && typeof SandboxManager.spawnSandboxed === "function") {
      child = await SandboxManager.spawnSandboxed(commandText, {
        cwd,
        env: process.env,
        commandId: crypto.randomUUID(),
        commandText,
      });
    } else if (typeof SandboxManager.wrapWithSandbox === "function") {
      // macOS/Linux expose a wrapped shell command rather than the Windows
      // MXC process handle returned by spawnSandboxed().
      const sandboxedCommand = await SandboxManager.wrapWithSandbox(commandText);
      const processHandle = spawn(sandboxedCommand, {
        cwd,
        env: process.env,
        shell: true,
        stdio: ["pipe", "pipe", "pipe"],
      });
      child = {
        stdin: processHandle.stdin,
        stdout: processHandle.stdout,
        stderr: processHandle.stderr,
        wait: () => waitForChild(processHandle),
        dispose: () => undefined,
      };
    } else {
      throw new Error("installed sandbox-runtime does not support command wrapping");
    }
  } catch (error) {
    if (process.platform !== "linux") throw error;
    // Bubblewrap is the Linux fallback when SRT cannot start (for example
    // when its proxy helper is unavailable). Network access remains an
    // explicit MCP policy: "all" shares the host namespace, "none" creates
    // an isolated namespace.
    child = spawnLinuxFallback(command, cwd, network, filesystem.allowWrite, [...denyRead, ...attachmentPaths], sshEnabled, sshAuthSock, knownHosts, readableAttachments);
  }
  if (child.stdout) child.stdout.pipe(process.stdout);
  if (child.stderr) child.stderr.pipe(process.stderr);
  if (child.stdin) {
    child.stdin.on("error", () => undefined);
    process.stdin.pipe(child.stdin);
  }
  let result;
  try {
    result = await child.wait();
  } finally {
    if (child.stdin) {
      process.stdin.unpipe(child.stdin);
      child.stdin.end();
    }
    child.dispose?.();
    // The sandbox runtime keeps proxy handles alive after a wrapped command
    // exits. Mirror its CLI cleanup so this runner terminates and Go receives
    // the shell result instead of waiting forever.
    SandboxManager.cleanupAfterCommand?.();
  }
  process.exit(result.exitCode);
}

function buildFilesystemPolicy(policy, cwd, home, npmCache, uvCache, sandboxTmp, uvToolDir) {
  const mode = policy.mode || "workspace";
  if (!["workspace", "custom", "all"].includes(mode)) throw new Error(`unsupported file access mode: ${mode}`);
  const normalize = (value) => {
    if (typeof value !== "string") throw new Error("sandbox directory must be a string");
    if (value === "~") value = home;
    else if (value.startsWith("~/")) value = path.join(home, value.slice(2));
    if (!path.isAbsolute(value)) throw new Error(`sandbox directory must be absolute: ${value}`);
    return path.resolve(value);
  };
  let roots = [cwd, ...(policy.workspace_roots || []).filter(Boolean)];
  if (mode === "custom") roots.push(...(policy.directories || []));
  if (mode === "all") {
    roots = process.platform === "win32"
      ? "ABCDEFGHIJKLMNOPQRSTUVWXYZ".split("").map((drive) => `${drive}:\\`).filter(pathExists)
      : ["/"];
  }
  return { allowWrite: [...new Set([...roots.map(normalize), os.tmpdir(), ...(npmCache ? [npmCache] : []), ...(uvCache ? [uvCache] : []), ...(sandboxTmp ? [sandboxTmp] : []), ...(uvToolDir ? [uvToolDir] : [])])] };
}

function buildNetworkPolicy(network) {
  return {
    allowedDomains: network === "all" ? ["*"] : [],
    deniedDomains: [],
    // Allow local MCP services, such as FreeCAD's localhost RPC endpoint,
    // whenever the user enables sandbox network access.
    allowLocalBinding: network === "all",
    allowMachLookup: process.platform === "darwin"
      ? ["com.apple.SystemConfiguration.configd"]
      : [],
  };
}

function linuxFallbackArgs(command, cwd, network, writeRoots, denyPaths, sshAgent, sshAuthSock, knownHosts, readOnlyPaths = []) {
  const args = [
    "--die-with-parent", "--new-session",
    "--unshare-user", "--unshare-pid", "--unshare-uts",
    "--unshare-ipc",
    "--ro-bind", "/", "/",
  ];
  if (network === "none") args.splice(6, 0, "--unshare-net");
  for (const root of [...writeRoots].sort((a, b) => a.length - b.length)) {
    args.push("--bind", root, root);
  }
  args.push("--proc", "/proc", "--dev-bind", "/dev", "/dev");
  const protectedDirectories = [];
  // 写目录绑定后再遮蔽敏感路径，防止父目录授权覆盖凭据保护。
  for (const denied of denyPaths) {
    if (!pathExists(denied)) continue;
    if (require("node:fs").statSync(denied).isDirectory()) {
      args.push("--tmpfs", denied);
      protectedDirectories.push(denied);
    } else {
      args.push("--ro-bind", "/dev/null", denied);
    }
  }
  if (sshAgent && knownHosts && pathExists(knownHosts)) {
    args.push("--ro-bind", knownHosts, knownHosts);
  }
  for (const directory of readOnlyPaths) {
    args.push("--ro-bind", directory, directory);
  }
  if (sshAgent && sshAuthSock && pathExists(sshAuthSock)) {
    args.push("--bind", sshAuthSock, sshAuthSock);
  }
  for (const directory of protectedDirectories) args.push("--remount-ro", directory);
  args.push("--chdir", cwd, "--", ...command);
  return args;
}

function spawnLinuxFallback(command, cwd, network, writeRoots, denyPaths, sshAgent, sshAuthSock, knownHosts, readOnlyPaths) {
  const args = linuxFallbackArgs(command, cwd, network, writeRoots, denyPaths, sshAgent, sshAuthSock, knownHosts, readOnlyPaths);
  const processHandle = spawn(process.env[product.env("BWRAP")] || "bwrap", args, {
    cwd,
    env: process.env,
    stdio: ["pipe", "pipe", "pipe"],
  });
  return {
    stdin: processHandle.stdin,
    stdout: processHandle.stdout,
    stderr: processHandle.stderr,
    wait: () => waitForChild(processHandle),
    dispose: () => undefined,
  };
}

function pathExists(value) {
  try {
    require("node:fs").accessSync(value);
    return true;
  } catch {
    return false;
  }
}

function resolveSSHAuthSock() {
  const candidates = [];
  const configured = String(process.env.SSH_AUTH_SOCK || "").trim();
  if (configured) candidates.push(configured);
  if (process.platform === "linux") {
    const runtimeDirectory = String(process.env.XDG_RUNTIME_DIR || `/run/user/${process.getuid?.() ?? ""}`).replace(/\/+$/, "");
    if (runtimeDirectory) {
      candidates.push(
        path.join(runtimeDirectory, "gcr", "ssh"),
        path.join(runtimeDirectory, "keyring", "ssh"),
      );
    }
  }
  for (const candidate of [...new Set(candidates)]) {
    if (isUsableSSHAgent(candidate)) return candidate;
  }
  return "";
}

function isUsableSSHAgent(socketPath) {
  if (!pathExists(socketPath)) return false;
  const result = spawnSync("ssh-add", ["-l"], {
    env: { ...process.env, SSH_AUTH_SOCK: socketPath },
    stdio: "ignore",
    timeout: 1000,
  });
  // ssh-add exits with 1 when the agent is alive but has no identities.
  return result.status === 0 || result.status === 1;
}

function waitForChild(child) {
  if (child.exitCode !== null || child.signalCode !== null) {
    return Promise.resolve({
      exitCode: typeof child.exitCode === "number" ? child.exitCode : child.signalCode ? 128 : 0,
      timedOut: false,
    });
  }
  return new Promise((resolve, reject) => {
    child.once("error", reject);
    child.once("exit", (code, signal) => resolve({
      exitCode: typeof code === "number" ? code : signal ? 128 : 0,
      timedOut: false,
    }));
  });
}

function quoteArgument(value) {
  if (process.platform === "win32") {
    if (!/[\s"]/u.test(value)) return value;
    return `"${value.replace(/(\\*)"/g, "$1$1\\\"").replace(/(\\+)$/g, "$1$1")}"`;
  }
  if (value === "") return "''";
  return `'${value.replace(/'/g, "'\\''")}'`;
}

module.exports = { buildFilesystemPolicy, buildNetworkPolicy, linuxFallbackArgs, resolveSSHAuthSock, waitForChild };

if (require.main === module) main().catch((error) => {
  console.error(`sandbox runner: ${error instanceof Error ? error.message : String(error)}`);
  process.exitCode = 126;
});
