#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { executionProfile, observedVersion, requireRequestedVersion } = require("./codex-version.js");

function loadContext() {
  return JSON.parse(fs.readFileSync(process.env.AGENT_CONTEXT_JSON, "utf8"));
}

function detectVersion(binPath) {
  const result = spawnSync(binPath, ["--version"], { encoding: "utf8" });
  if (result.status !== 0) {
    throw new Error(result.stderr || result.stdout || "version probe failed");
  }
  return String(result.stdout || "").trim().split(/\r?\n/, 1)[0].trim();
}

const ctx = loadContext();
const installDir = ctx.paths.install_dir;
const requested = requireRequestedVersion(((ctx.config || {}).input) || {});
fs.mkdirSync(installDir, { recursive: true });
let pkg = "@openai/codex";
if (requested && requested !== "latest") {
  pkg += `@${requested}`;
}

const install = spawnSync("npm", ["install", "--global", "--prefix", installDir, pkg], {
  stdio: ["ignore", "ignore", "pipe"],
  encoding: "utf8",
});
if (install.stdout) {
  process.stderr.write(install.stdout);
}
if (install.stderr) {
  process.stderr.write(install.stderr);
}
if (install.status !== 0) {
  process.exit(install.status || 1);
}

const binPath = path.join(installDir, "bin", "codex");
const version = detectVersion(binPath);
if (executionProfile(((ctx.config || {}).input) || {}) === "clean" && observedVersion(version) !== requested) {
  throw new Error("DAWN_CODEX_CLEAN_INSTALL_VERSION_MISMATCH: installed Codex binary does not match the requested version");
}
process.stdout.write(JSON.stringify({
  installed: true,
  bin_path: binPath,
  version,
  install_method: "npm",
  package: "@openai/codex",
}) + "\n");
