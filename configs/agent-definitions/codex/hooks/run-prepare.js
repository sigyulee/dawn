#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const { requireExecutionProfile } = require("./codex-version.js");
const { prepareCleanProfile } = require("./clean-profile.js");

async function main() {
  const ctx = JSON.parse(fs.readFileSync(process.env.AGENT_CONTEXT_JSON, "utf8"));
  const run = ctx.run;
  const cfg = ctx.config.input;
  const paths = ctx.paths;
  const install = ctx.install || {};
  const runHome = paths.run_home;
  let codexHome = path.join(runHome, ".codex");
  const binPath = install.bin_path || path.join(paths.install_dir, "bin", "codex");
  const cleanProfile = requireExecutionProfile(cfg) === "clean";

  let env;
  if (cleanProfile) {
    const prepared = await prepareCleanProfile(ctx, cfg, binPath);
    codexHome = prepared.codexHome;
    env = prepared.env;
  } else {
    fs.mkdirSync(codexHome, { recursive: true });
    fs.writeFileSync(path.join(codexHome, "config.toml"), cfg.config_toml, "utf8");
    env = { ...run.env, CODEX_HOME: codexHome };
  }

  const authMode = env.DAWN_AUTH_MODE || cfg.auth_mode || "";
  const authPath = path.join(codexHome, "auth.json");
  if (!cleanProfile) {
    switch (authMode) {
    case "auth_json":
      env.OPENAI_API_KEY = "";
      env.CODEX_API_KEY = "";
      env.CODEX_ACCESS_TOKEN = "";
      if (!fs.existsSync(authPath)) throw new Error("Selected auth.json is unavailable");
      break;
    case "codex_access_token":
      env.OPENAI_API_KEY = "";
      env.CODEX_API_KEY = "";
      if (!String(env.CODEX_ACCESS_TOKEN || "").trim()) throw new Error("Selected CODEX_ACCESS_TOKEN is unavailable");
      if (fs.existsSync(authPath)) fs.unlinkSync(authPath);
      break;
    case "codex_api_key":
      env.OPENAI_API_KEY = "";
      env.CODEX_ACCESS_TOKEN = "";
      if (!String(env.CODEX_API_KEY || "").trim()) throw new Error("Selected CODEX_API_KEY is unavailable");
      if (fs.existsSync(authPath)) fs.unlinkSync(authPath);
      break;
    case "openai_api_key":
      env.CODEX_API_KEY = "";
      env.CODEX_ACCESS_TOKEN = "";
      if (!String(env.OPENAI_API_KEY || "").trim()) throw new Error("Selected OPENAI_API_KEY is unavailable");
      break;
    case "": break;
    default: throw new Error("Unsupported Codex authentication mode");
    }
    const apiKey = String(env.OPENAI_API_KEY || "").trim();
    if (apiKey && (authMode === "openai_api_key" || !fs.existsSync(authPath))) {
      fs.writeFileSync(authPath, JSON.stringify({ OPENAI_API_KEY: apiKey }) + "\n", { mode: 0o600 });
      fs.chmodSync(authPath, 0o600);
    }
  }

  const args = [
  "exec",
  "--dangerously-bypass-approvals-and-sandbox",
  "--skip-git-repo-check",
  "--enable",
  "unified_exec",
  ...(cfg.startup_args || []),
  ...(cfg.run_args || []),
  "--",
  run.initial_prompt,
  ];
  process.stdout.write(JSON.stringify({ path: binPath, args, env, dir: run.cwd }) + "\n");
}

main().catch((error) => {
  process.stderr.write(`${String(error && error.message ? error.message : error)}\n`);
  process.exitCode = 1;
});
