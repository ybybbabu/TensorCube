const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawn, spawnSync } = require("node:child_process");
const { buildFilesystemPolicy, buildNetworkPolicy, linuxFallbackArgs, resolveSSHAuthSock, waitForChild } = require("./sandbox-runner.cjs");

test("允许网络时同时允许本机回环访问", () => {
  assert.equal(buildNetworkPolicy("none").allowLocalBinding, false);
  assert.equal(buildNetworkPolicy("all").allowLocalBinding, true);
  assert.deepEqual(buildNetworkPolicy("all").allowedDomains, ["*"]);
});

test("Linux 允许网络时保留宿主网络命名空间", { skip: process.platform !== "linux" }, () => {
  const allArgs = linuxFallbackArgs(["true"], process.cwd(), "all", [], [], false, "", "");
  const noneArgs = linuxFallbackArgs(["true"], process.cwd(), "none", [], [], false, "", "");
  assert.equal(allArgs.includes("--unshare-net"), false);
  assert.equal(noneArgs.includes("--unshare-net"), true);
});

test("子进程已退出时 waitForChild 仍可返回结果", async () => {
  const child = spawn(process.execPath, ["-e", ""]);
  await new Promise((resolve, reject) => {
    child.once("exit", resolve);
    child.once("error", reject);
  });

  const result = await waitForChild(child);
  assert.equal(result.exitCode, 0);
});

test("文件范围包含副目录，自定义目录只在 custom 模式生效", () => {
  const primary = path.join(os.homedir(), "primary");
  const additional = path.join(os.homedir(), "additional");
  const extra = path.join(os.homedir(), "extra");
  const uvCache = path.join(os.tmpdir(), "uv-cache");
  const sandboxTmp = path.join(os.tmpdir(), "sandbox-tmp");
  const uvToolDir = path.join(os.tmpdir(), "uv-tools");
  for (const mode of ["workspace", "custom", "all"]) {
    const policy = buildFilesystemPolicy({ mode, workspace_roots: [primary, additional], directories: [extra] }, primary, os.homedir(), "", uvCache, sandboxTmp, uvToolDir);
    if (mode === "all") assert.ok(policy.allowWrite.includes(path.parse(primary).root));
    else {
      assert.ok(policy.allowWrite.includes(additional));
      assert.equal(policy.allowWrite.includes(extra), mode === "custom");
    }
    assert.ok(policy.allowWrite.includes(uvCache));
    assert.ok(policy.allowWrite.includes(sandboxTmp));
    assert.ok(policy.allowWrite.includes(uvToolDir));
  }
  assert.throws(() => buildFilesystemPolicy({ mode: "invalid" }, primary, os.homedir(), ""));
  assert.throws(() => buildFilesystemPolicy({ mode: "custom", directories: ["relative"] }, primary, os.homedir(), ""));
});

test("Linux 附件目录仅向当前账号提供只读访问", { skip: process.platform !== "linux" }, () => {
  const root = fs.mkdtempSync(path.join(os.homedir(), ".attachment-sandbox-test-"));
  try {
    const storage = path.join(root, "attachments");
    const owned = path.join(storage, "owner");
    const others = path.join(storage, "other");
    for (const directory of [storage, owned, others]) fs.mkdirSync(directory);
    const file = path.join(owned, "document.txt");
    fs.writeFileSync(file, "attachment content");
    fs.writeFileSync(path.join(others, "document.txt"), "test-only");
    const command = ["sh", "-c", 'cat "$1" && test ! -w "$1" && test ! -r "$2"', "test", file, path.join(others, "document.txt")];
    const args = linuxFallbackArgs(command, root, "none", [root], [storage], false, "", "", [owned]);
    const result = spawnSync("bwrap", args, { encoding: "utf8" });
    assert.equal(result.status, 0, result.stderr);
    assert.equal(result.stdout, "attachment content");
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});

test("自动选择可用的 SSH Agent socket", () => {
  const previous = process.env.SSH_AUTH_SOCK;
  process.env.SSH_AUTH_SOCK = "/tmp/invalid-ssh-agent";
  const resolved = resolveSSHAuthSock();
  if (process.platform === "linux" && fs.existsSync("/run/user/1000/gcr/ssh")) {
    assert.equal(resolved, "/run/user/1000/gcr/ssh");
  } else {
    assert.equal(resolved, "");
  }
  if (previous === undefined) delete process.env.SSH_AUTH_SOCK;
  else process.env.SSH_AUTH_SOCK = previous;
});

test("Linux 实际隔离：主副目录、额外目录、Git fetch、敏感目录和网络命名空间", { skip: process.platform !== "linux" }, () => {
  const probe = spawnSync("bwrap", ["--ro-bind", "/", "/", "--", "true"]);
  assert.equal(probe.status, 0, String(probe.stderr));
  // 不能放在 /tmp；临时目录本来就允许写入。
  const root = fs.mkdtempSync(path.join(os.homedir(), ".sandbox-test-"));
  try {
    const primary = path.join(root, "primary");
    const additional = path.join(root, "additional");
    const extra = path.join(root, "extra");
    const secret = path.join(root, "credentials");
    for (const directory of [primary, additional, extra, secret]) fs.mkdirSync(directory);
    fs.writeFileSync(path.join(secret, "key"), "test-only-secret");
    const knownHosts = path.join(secret, "known_hosts");
    fs.writeFileSync(knownHosts, "test-host");
    const git = (...args) => {
      const result = spawnSync("git", args, { encoding: "utf8" });
      assert.equal(result.status, 0, result.stderr);
    };
    git("init", "-q", primary);
    git("-C", primary, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--allow-empty", "-qm", "test");
    git("init", "-q", extra);
    const run = (mode, command, protect = true) => {
      const policy = buildFilesystemPolicy({ mode, workspace_roots: [primary, additional], directories: [extra] }, primary, os.homedir(), "");
      const args = linuxFallbackArgs(["sh", "-c", command, "test", additional, extra, secret, primary], primary, "none", policy.allowWrite, protect ? [secret] : [], false, "", "");
      return spawnSync("bwrap", args, { encoding: "utf8" });
    };
    assert.equal(run("workspace", 'touch "$1/allowed"').status, 0);
    assert.notEqual(run("workspace", 'touch "$2/denied"').status, 0);
    const fetched = run("custom", 'git -C "$2" fetch "$4" HEAD && test -s "$2/.git/FETCH_HEAD"');
    assert.equal(fetched.status, 0, fetched.stderr);
    assert.equal(run("all", 'touch "$2/all-allowed"').status, 0);
    assert.notEqual(run("all", 'cat "$3/key"').status, 0);
    assert.notEqual(run("all", 'touch "$3/new-key"').status, 0);
    assert.equal(run("all", 'cat "$3/key"', false).stdout.trim(), "test-only-secret");
    assert.notEqual(run("all", "readlink /proc/self/ns/net").stdout.trim(), fs.readlinkSync("/proc/self/ns/net"));
    const sshArgs = linuxFallbackArgs(["sh", "-c", 'cat "$1"; test ! -r "$2"', "test", knownHosts, path.join(secret, "key")],
      primary, "none", [root], [secret], true, "", knownHosts);
    const ssh = spawnSync("bwrap", sshArgs, { encoding: "utf8" });
    assert.equal(ssh.status, 0, ssh.stderr);
    assert.equal(ssh.stdout, "test-host");
  } finally {
    fs.rmSync(root, { recursive: true, force: true });
  }
});
