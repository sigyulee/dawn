const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { spawnSync } = require("node:child_process");

const definitionRoot = path.resolve(__dirname, "../../configs/agent-definitions/codex");
const fakeCodex = path.join(__dirname, "fixtures", "fake-codex.cjs");

function makeFixture(t, overrides = {}) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "dawn-codex-clean-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const runHome = path.join(root, "run-home");
  const workspace = path.join(root, "workspace");
  const artifactsDir = path.join(root, "artifacts");
  const installDir = path.join(root, "install");
  const binDir = path.join(installDir, "bin");
  for (const dir of [path.join(runHome, ".codex"), workspace, artifactsDir, binDir]) {
    fs.mkdirSync(dir, { recursive: true });
  }
  const fakeSecret = "fixture-secret-that-must-not-leak";
  fs.writeFileSync(path.join(runHome, ".codex", "auth.json"), JSON.stringify({ token: fakeSecret }), { mode: 0o600 });
  const requestLog = path.join(root, "requests.log");
  const cleanCodexHome = path.join(runHome, ".dawn-codex-clean", "home", ".codex");
  const skills = overrides.skills || [
    { name: "bundled", description: "fixture", path: path.join(cleanCodexHome, "skills", ".system", "bundled", "SKILL.md"), scope: "system" },
    { name: "repository", description: "fixture", path: path.join(workspace, ".agents", "skills", "repo", "SKILL.md"), scope: "repo" },
  ];
  const statePath = path.join(root, "fake-state.json");
  fs.writeFileSync(statePath, JSON.stringify({
    version: overrides.version || "0.154.0",
    cwd: workspace,
    request_log: requestLog,
    skills,
    sticky_skill: overrides.stickySkill,
    reject_writes: overrides.rejectWrites,
    catalog_errors: overrides.catalogErrors,
    unsafe_user_config: overrides.unsafeUserConfig,
    unsafe_layer: overrides.unsafeLayer,
    plugins: overrides.plugins,
    marketplaces: overrides.marketplaces,
    drop_skill_after_write: overrides.dropSkillAfterWrite,
    leaked_rule: overrides.leakedRule,
    leaked_personal_instruction: overrides.leakedPersonalInstruction,
    hang_method: overrides.hangMethod,
    catalog_cwd: overrides.catalogCwd,
    final_catalog_cwd: overrides.finalCatalogCwd,
    external_sqlite: overrides.externalSqlite,
    final_external_sqlite: overrides.finalExternalSqlite,
    sqlite_alias: overrides.sqliteAlias,
    initial_skill_entries: overrides.initialSkillEntries,
    final_skill_entry: overrides.finalSkillEntry,
    config_skill_aliases: overrides.configSkillAliases,
    capture_config: overrides.captureConfig,
  }));
  const binPath = path.join(binDir, "codex");
  fs.writeFileSync(binPath, `#!/bin/sh\nexec ${JSON.stringify(process.execPath)} ${JSON.stringify(fakeCodex)} ${JSON.stringify(statePath)} "$@"\n`, { mode: 0o700 });
  const input = {
    auth_mode: overrides.authMode || "auth_json",
    execution_profile: overrides.profile || "clean",
    codex_version: overrides.requestedVersion || "0.154.0",
    startup_args: overrides.startupArgs || [],
    run_args: overrides.runArgs || [],
    config_toml: overrides.configToml || 'model = "fixture-model"\nmodel_reasoning_effort = "medium"\napproval_policy = "never"\nsandbox_mode = "workspace-write"\n',
  };
  const context = {
    config: { input, skills: overrides.configSkills || [], agents_md: overrides.agentsMD },
    install: { bin_path: binPath, version: `codex-cli ${overrides.installVersion || "0.154.0"}` },
    paths: { run_home: runHome, install_dir: installDir, artifacts_dir: artifactsDir },
    run: {
      env: {
        HOME: path.join(root, "ambient-home"),
        PATH: process.env.PATH,
        TERM: "xterm-256color",
        ANTHROPIC_API_KEY: "ambient-anthropic",
        AWS_SECRET_ACCESS_KEY: "ambient-aws",
        OPENAI_API_KEY: "ambient-openai",
        CODEX_ACCESS_TOKEN: "ambient-codex-token",
      },
      args: overrides.runContextArgs || [],
      cwd: workspace,
      initial_prompt: "fixture prompt",
      session_id: "fixture-session",
    },
  };
  const contextPath = path.join(root, "context.json");
  fs.writeFileSync(contextPath, JSON.stringify(context));
  return {
    root, runHome, workspace, artifactsDir, installDir, binPath, fakeSecret, requestLog, statePath, contextPath, input,
    run(hook, hookEnv = {}) {
      return spawnSync(process.execPath, [path.join(definitionRoot, "hooks", hook)], {
        env: { ...process.env, ...hookEnv, AGENT_CONTEXT_JSON: contextPath },
        encoding: "utf8",
      });
    },
  };
}

module.exports = { makeFixture };
