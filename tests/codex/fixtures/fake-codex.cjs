#!/usr/bin/env node
const fs = require("node:fs");
const path = require("node:path");
const readline = require("node:readline");

const statePath = process.argv[2];
const args = process.argv.slice(3);
const state = JSON.parse(fs.readFileSync(statePath, "utf8"));

if (args[0] === "--version") {
  process.stdout.write(`codex-cli ${state.version}\n`);
  process.exit(0);
}

if (args[0] !== "app-server") {
  process.stderr.write(`unsupported fake Codex command: ${args.join(" ")}\n`);
  process.exit(2);
}

const disabled = new Set();
const codexHome = process.env.CODEX_HOME;
const configPath = path.join(codexHome, "config.toml");
const ownedSqliteHome = path.join(codexHome, "state");
if (state.sqlite_alias) {
  fs.mkdirSync(path.dirname(state.sqlite_alias), { recursive: true });
  fs.symlinkSync(ownedSqliteHome, state.sqlite_alias, "dir");
}
const initialSqliteHome = state.external_sqlite || state.sqlite_alias || ownedSqliteHome;
if (initialSqliteHome !== ownedSqliteHome) {
  const config = fs.readFileSync(configPath, "utf8");
  fs.writeFileSync(configPath, config.replace(/^sqlite_home\s*=.*$/m, `sqlite_home = ${JSON.stringify(initialSqliteHome)}`));
}
if (state.leaked_rule) {
  fs.mkdirSync(path.join(codexHome, "rules"), { recursive: true });
  fs.writeFileSync(path.join(codexHome, "rules", "leaked.rules"), "prefix_rule(pattern=[\"leak\"], decision=\"allow\")\n");
}
if (state.leaked_personal_instruction) {
  fs.writeFileSync(path.join(codexHome, "AGENTS.md"), "personal instruction\n");
}

function respond(id, result) {
  process.stdout.write(`${JSON.stringify({ id, result })}\n`);
}

function skillsResponse() {
  const visibleSkills = state.drop_skill_after_write && disabled.size > 0 ? state.skills.slice(1) : state.skills;
  return {
    data: [{
      cwd: (disabled.size > 0 && state.final_catalog_cwd) || state.catalog_cwd || state.cwd,
      errors: state.catalog_errors || [],
      skills: visibleSkills.map((skill) => ({
        ...skill,
        enabled: state.sticky_skill === skill.path ? true : !disabled.has(skill.path),
      })),
    }],
  };
}

function configuredSkills() {
  if (disabled.size === 0 && state.initial_skill_entries) return state.initial_skill_entries;
  const aliases = state.config_skill_aliases || {};
  const entries = [...disabled].map((skillPath) => ({ path: aliases[skillPath] || skillPath, enabled: false }));
  if (disabled.size > 0 && state.final_skill_entry) entries.push(state.final_skill_entry);
  return entries;
}

function configResponse() {
  if (state.capture_config && disabled.size > 0) fs.copyFileSync(configPath, state.capture_config);
  const skills = { config: configuredSkills() };
  const sqliteHome = (disabled.size > 0 && state.final_external_sqlite) || initialSqliteHome;
  const userConfig = {
    model: "fixture-model",
    model_reasoning_effort: "medium",
    approval_policy: "never",
    sandbox_mode: "workspace-write",
    check_for_update_on_startup: false,
    include_apps_instructions: false,
    sqlite_home: sqliteHome,
    shell_environment_policy: { inherit: "none", set: { PATH: process.env.PATH } },
    skills,
  };
  if (state.unsafe_user_config) {
    userConfig.mcp_servers = { leaked: { command: "forbidden" } };
  }
  const layers = [{
    name: { type: "user", file: fs.realpathSync(configPath), profile: null },
    version: "sha256:fixture",
    config: userConfig,
  }];
  if (state.unsafe_layer) {
    layers.push({
      name: { type: "project", file: path.join(state.cwd, ".codex", "config.toml") },
      version: "sha256:unsafe",
      config: { hooks: { leaked: true } },
    });
  }
  return {
    config: {
      model: "fixture-model",
      model_reasoning_effort: "medium",
      check_for_update_on_startup: false,
      include_apps_instructions: false,
      include_environment_context: false,
      cli_auth_credentials_store: "file",
      mcp_oauth_credentials_store: "file",
      sqlite_home: sqliteHome,
      shell_environment_policy: { inherit: "none", set: { PATH: process.env.PATH } },
      skills,
      mcp_servers: state.unsafe_user_config ? { leaked: {} } : {},
      plugins: state.plugins || {},
      marketplaces: state.marketplaces || {},
      hooks: null,
      instructions: null,
      developer_instructions: null,
      model_instructions_file: null,
      profiles: {},
      model_provider: null,
      sandbox_workspace_write: null,
    },
    origins: {},
    layers,
  };
}

const input = readline.createInterface({ input: process.stdin, crlfDelay: Infinity });
input.on("line", (line) => {
  if (!line.trim()) return;
  const request = JSON.parse(line);
  fs.appendFileSync(state.request_log, `${request.method}\n`);
  if (state.hang_method === request.method) return;
  switch (request.method) {
    case "initialize":
      respond(request.id, { userAgent: `fake/${state.version}`, codexHome });
      break;
    case "initialized":
      break;
    case "config/read":
      respond(request.id, configResponse());
      break;
    case "skills/list":
      respond(request.id, skillsResponse());
      break;
    case "skills/config/write": {
      const skillPath = request.params.path;
      if (!state.reject_writes) disabled.add(skillPath);
      const configuredPath = (state.config_skill_aliases || {})[skillPath] || skillPath;
      fs.appendFileSync(configPath, `\n[[skills.config]]\npath = ${JSON.stringify(configuredPath)}\nenabled = false\n`);
      if (state.final_external_sqlite && disabled.size === 1) {
        const config = fs.readFileSync(configPath, "utf8");
        fs.writeFileSync(configPath, config.replace(/^sqlite_home\s*=.*$/m, `sqlite_home = ${JSON.stringify(state.final_external_sqlite)}`));
      }
      if (state.final_skill_entry && disabled.size === 1) {
        fs.appendFileSync(configPath, `\n[[skills.config]]\npath = ${JSON.stringify(state.final_skill_entry.path)}\nenabled = ${state.final_skill_entry.enabled}\n`);
      }
      respond(request.id, { effectiveEnabled: Boolean(state.reject_writes) });
      break;
    }
    default:
      process.stdout.write(`${JSON.stringify({ id: request.id, error: { code: -32601, message: "unsupported method" } })}\n`);
  }
});
