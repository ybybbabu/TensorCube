const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const desktopDir = path.resolve(__dirname, "..");
const output = path.join(
  desktopDir,
  "build",
  process.platform === "win32" ? "cube.exe" : "cube",
);

fs.mkdirSync(path.dirname(output), { recursive: true });
const result = spawnSync("go", ["build", "-o", output, "../cmd/cube"], {
  cwd: desktopDir,
  stdio: "inherit",
});
if (result.error) throw result.error;
if (result.status !== 0) process.exit(result.status ?? 1);
