const fs = require("node:fs");
const path = require("node:path");

const SAFE_ENV = [
  "COLORTERM", "IS_SANDBOX", "LANG", "LC_ALL", "NODE_EXTRA_CA_CERTS", "NO_COLOR",
  "NPM_CONFIG_CAFILE", "PATH", "SSL_CERT_DIR", "SSL_CERT_FILE", "TERM", "TZ",
];
const ALLOWED_USER_FIELDS = new Set([
  "approval_policy", "check_for_update_on_startup", "cli_auth_credentials_store",
  "include_apps_instructions", "include_environment_context", "mcp_oauth_credentials_store",
  "model", "model_reasoning_effort", "sandbox_mode", "shell_environment_policy",
  "skills", "sqlite_home",
]);

function buildEnvironment(source, paths) {
  const env = {};
  for (const name of SAFE_ENV) {
    if (typeof source[name] === "string" && source[name] !== "") env[name] = source[name];
  }
  env.HOME = paths.home;
  env.CODEX_HOME = paths.codexHome;
  env.XDG_CONFIG_HOME = path.join(paths.home, ".config");
  env.XDG_DATA_HOME = path.join(paths.home, ".local", "share");
  env.XDG_STATE_HOME = path.join(paths.home, ".local", "state");
  env.XDG_CACHE_HOME = path.join(paths.home, ".cache");
  env.TMPDIR = path.join(paths.root, "tmp");
  return env;
}

function renderConfig(base, env, paths) {
  const lines = [
    base.trimEnd(), "", "# Dawn clean Codex profile controls",
    "check_for_update_on_startup = false",
    "include_apps_instructions = false",
    "include_environment_context = false",
    'cli_auth_credentials_store = "file"',
    'mcp_oauth_credentials_store = "file"',
    `sqlite_home = ${JSON.stringify(path.join(paths.codexHome, "state"))}`,
    "", "[shell_environment_policy]", 'inherit = "none"', "ignore_default_excludes = false",
    "", "[shell_environment_policy.set]",
  ];
  for (const name of Object.keys(env).sort()) lines.push(`${JSON.stringify(name)} = ${JSON.stringify(env[name])}`);
  return `${lines.join("\n")}\n`;
}

function canonicalPath(value) {
  if (typeof value !== "string" || value === "") return null;
  try {
    return fs.realpathSync(value);
  } catch {
    return null;
  }
}

function pathIdentity(value) {
  return canonicalPath(value) || (typeof value === "string" && path.isAbsolute(value) ? path.normalize(value) : null);
}

function configuredSkillEntries(config, code, fail) {
  const skills = config && config.skills;
  if (skills === null || skills === undefined) return [];
  if (!skills || typeof skills !== "object" || Array.isArray(skills) || Object.keys(skills).some((field) => field !== "config")) {
    fail(code, "Codex returned malformed configured-skill metadata");
  }
  if (skills.config === null || skills.config === undefined) return [];
  if (!Array.isArray(skills.config)) fail(code, "Codex returned malformed configured-skill metadata");
  return skills.config;
}

function configuredSkillIdentities(config, code, fail) {
  const identities = configuredSkillEntries(config, code, fail).map((entry) => {
    if (!entry || typeof entry !== "object" || Array.isArray(entry) || entry.enabled !== false) {
      fail(code, "final configured skills must be catalog-known disabled entries");
    }
    const identity = pathIdentity(entry.path);
    if (!identity) fail(code, "final configured skills must use absolute paths");
    return identity;
  }).sort();
  if (new Set(identities).size !== identities.length) fail(code, "final configured skills contain duplicate paths");
  return identities;
}

function validateConfiguredSkills(snapshot, userLayers, expectedSkillPaths, fail) {
  const configs = [snapshot.config, ...userLayers];
  if (expectedSkillPaths === undefined) {
    if (configs.some((config) => configuredSkillEntries(config, "SKILL_CONFIG_INITIAL", fail).length !== 0)) {
      fail("SKILL_CONFIG_INITIAL", "clean input already contains configured skills");
    }
    return;
  }
  const expected = expectedSkillPaths.map(pathIdentity).sort();
  if (expected.some((identity) => !identity) || new Set(expected).size !== expected.length) {
    fail("SKILL_CONFIG_FINAL", "catalog paths cannot define final configured skills");
  }
  for (const config of configs) {
    const actual = configuredSkillIdentities(config, "SKILL_CONFIG_FINAL", fail);
    if (JSON.stringify(actual) !== JSON.stringify(expected)) {
      fail("SKILL_CONFIG_FINAL", "final configured skills differ from the disabled catalog");
    }
  }
}

function validateLayerFiles(snapshot, configPath, fail) {
  const configDirs = new Set([path.dirname(configPath)]);
  for (const layer of snapshot.layers) {
    const file = layer && layer.name && layer.name.file;
    if (typeof file === "string" && file) configDirs.add(path.dirname(file));
  }
  for (const configDir of configDirs) {
    for (const filename of ["AGENTS.md", "AGENTS.override.md"]) {
      if (fs.existsSync(path.join(configDir, filename))) fail("PERSONAL_INSTRUCTIONS", "an active config layer contains global instructions");
    }
    const rulesDir = path.join(configDir, "rules");
    if (!fs.existsSync(rulesDir)) continue;
    let info;
    try {
      info = fs.lstatSync(rulesDir);
    } catch {
      fail("RULES_INSPECT", "an active config layer rules path cannot be inspected");
    }
    if (!info.isDirectory() || info.isSymbolicLink()) fail("RULES", "an active config layer rules path is not an isolated directory");
    let entries;
    try {
      entries = fs.readdirSync(rulesDir);
    } catch {
      fail("RULES_INSPECT", "an active config layer rules directory cannot be inspected");
    }
    if (entries.length) fail("RULES", "an active config layer contains rules");
  }
}

function validateConfigSnapshot(snapshot, configPath, fail, expectedSkillPaths) {
  if (!snapshot || !snapshot.config || !Array.isArray(snapshot.layers)) fail("CONFIG_READ", "Codex returned malformed config metadata");
  validateLayerFiles(snapshot, configPath, fail);
  const expectedConfig = canonicalPath(configPath);
  const expectedState = canonicalPath(path.join(path.dirname(configPath), "state"));
  const userLayers = [];
  for (const layer of snapshot.layers) {
    const layerConfig = layer && layer.config && typeof layer.config === "object" ? layer.config : {};
    if (Object.keys(layerConfig).length === 0) continue;
    const name = layer && layer.name ? layer.name : {};
    const layerFile = canonicalPath(name.file);
    if (name.type !== "user" || layerFile !== expectedConfig) fail("CONFIG_LAYER", "an unexpected non-empty Codex config layer is active");
    const allowed = layerConfig && !Array.isArray(layerConfig) && Object.keys(layerConfig).every((field) => ALLOWED_USER_FIELDS.has(field));
    if (!allowed) fail("CONFIG_FIELD", "the isolated Codex config contains an unsupported field");
    userLayers.push(layerConfig);
  }
  const effective = snapshot.config;
  for (const config of [effective, ...userLayers]) {
    if (!expectedState || canonicalPath(config.sqlite_home) !== expectedState) {
      fail("SQLITE_HOME", "Codex sqlite_home is not the attempt-owned state directory");
    }
  }
  validateConfiguredSkills(snapshot, userLayers, expectedSkillPaths, fail);
  if (effective.check_for_update_on_startup !== false || effective.include_apps_instructions !== false || effective.include_environment_context !== false) {
    fail("ISOLATION_CONFIG", "Codex did not retain the clean isolation settings");
  }
  if (effective.cli_auth_credentials_store !== "file" || effective.mcp_oauth_credentials_store !== "file") {
    fail("CREDENTIAL_STORE", "Codex credential stores are not isolated files");
  }
  if (!effective.shell_environment_policy || effective.shell_environment_policy.inherit !== "none") {
    fail("ENVIRONMENT_POLICY", "Codex shell environment inheritance is not disabled");
  }
  for (const field of ["mcp_servers", "plugins", "marketplaces", "profiles"]) {
    const value = effective[field];
    if (value && typeof value === "object" && Object.keys(value).length) fail("INTEGRATION", `effective ${field} must be empty`);
  }
  for (const field of ["hooks", "instructions", "developer_instructions", "model_instructions_file", "model_provider", "sandbox_workspace_write"]) {
    if (effective[field] !== null && effective[field] !== undefined) fail("CONFIG_FIELD", `effective ${field} must be unset`);
  }
}

module.exports = { buildEnvironment, canonicalPath, pathIdentity, renderConfig, validateConfigSnapshot };
