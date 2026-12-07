const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { appBuilderPath } = require("app-builder-bin");

if (process.platform !== "darwin") {
  process.exit(0);
}

const desktopDir = path.resolve(__dirname, "..");
const source = path.join(desktopDir, "build", "icon.png");
const output = path.join(desktopDir, "build", "icon.icns");
if (!fs.existsSync(source)) {
  throw new Error(`Icon source not found: ${source}`);
}

const outputDirectory = fs.mkdtempSync(path.join(os.tmpdir(), "desktop-icons-"));
try {
  const result = spawnSync(appBuilderPath, [
    "icon",
    "--format",
    "icns",
    "--root",
    desktopDir,
    "--out",
    outputDirectory,
    "--input",
    "build/icon.png",
  ], { stdio: "inherit" });
  if (result.error) throw result.error;
  if (result.status !== 0) process.exit(result.status ?? 1);
  fs.copyFileSync(path.join(outputDirectory, "icon.icns"), output);
} finally {
  fs.rmSync(outputDirectory, { recursive: true, force: true });
}
