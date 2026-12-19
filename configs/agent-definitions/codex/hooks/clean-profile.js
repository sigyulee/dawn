const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { spawnSync } = require("node:child_process");
const { inspectAndDisableSkills } = require("./clean-app-server.js");
const { buildEnvironment, canonicalPath, pathIdentity, renderConfig, validateConfigSnapshot } = require("./clean-config.js");
const { repositoryInstructions } = require("./clean-instructions.js");
const { isExactVersion, observedVersion, requestedVersion } = require("./codex-version.js");

class CleanProfileError extends Error {
  constructor(code, message) {
    super(`DAWN_CODEX_CLEAN_${code}: ${message}`);
    this.name = "CleanProfileError";
  }
}

function fail(code, message) {
  throw new CleanProfileError(code, message);
}

function cleanPaths(runHome) {
  const root = path.join(runHome, ".dawn-codex-clean");
  const home = path.join(root, "home");
  return {
    root,
    home,
    codexHome: path.join(home, ".codex"),
    config: path.join(home, ".codex", "config.toml"),
    marker: path.join(root, "prepared.json"),
  };
}

function validateInput(ctx, cfg) {
  const version = requestedVersion(cfg);
  if (!isExactVersion(version)) fail("VERSION_UNPINNED", "clean profile requires an exact numeric Codex version");
  if (String(cfg.auth_mode || "") !== "auth_json") fail("AUTH_MODE", "clean profile requires auth_json");
  if ((cfg.startup_args || []).length || (cfg.run_args || []).length || (ctx.run.args || []).length) {
    fail("EXTRA_ARGS", "clean profile does not allow extra command arguments");
  }
  if (((ctx.config || {}).skills || []).length) fail("INJECTED_SKILLS", "clean profile does not allow configured Dawn skills");
  if ((ctx.config || {}).agents_md) fail("INJECTED_INSTRUCTIONS", "clean profile does not allow injected agents_md");
  const configText = String(cfg.config_toml || "");
  if (!configText.trim()) fail("CONFIG", "config_toml is required");
  if (/^\s*\[/m.test(configText)) fail("CONFIG", "clean config_toml may contain only top-level model settings");
  return version;
}

function verifyVersion(binPath, env, cwd, expected, installVersion) {
  const installed = observedVersion(installVersion);
  if (installed !== expected) fail("INSTALL_VERSION_MISMATCH", "install metadata does not match the requested Codex version");
  const probe = spawnSync(binPath, ["--version"], { cwd, env, encoding: "utf8", timeout: 5_000 });
  if (probe.status !== 0) fail("VERSION_PROBE", "Codex --version metadata probe failed");
  const observed = observedVersion(probe.stdout);
  if (observed !== expected) fail("BINARY_VERSION_MISMATCH", "Codex binary does not match the requested version");
  return observed;
}

function catalogEntry(catalog, requestedCwd) {
  if (!catalog || !Array.isArray(catalog.data) || catalog.data.length !== 1) fail("CATALOG", "Codex returned malformed skills metadata");
  const entry = catalog.data[0];
  if (!Array.isArray(entry.skills) || !Array.isArray(entry.errors)) fail("CATALOG", "Codex returned malformed skills metadata");
  const expectedCwd = canonicalPath(requestedCwd);
  if (!expectedCwd || canonicalPath(entry.cwd) !== expectedCwd) fail("CATALOG_CWD", "Codex returned skills metadata for another workspace");
  if (entry.errors.length) fail("CATALOG_ERRORS", "Codex reported a skill discovery error");
  const scopes = new Set(["user", "repo", "system", "admin"]);
  for (const skill of entry.skills) {
    if (!skill || typeof skill.name !== "string" || !skill.name || typeof skill.path !== "string" || !path.isAbsolute(skill.path)) {
      fail("CATALOG_PATH", "Codex returned a skill without an absolute path");
    }
    if (!scopes.has(skill.scope)) fail("CATALOG_SCOPE", "Codex returned an unsupported skill scope");
  }
  return entry;
}

function summarizeSkills(initialCatalog, finalCatalog, writeResults, requestedCwd) {
  const initial = catalogEntry(initialCatalog, requestedCwd).skills;
  const final = catalogEntry(finalCatalog, requestedCwd).skills;
  const catalogIdentity = (skills) => skills.map((skill) => `${skill.scope}\u0000${skill.name}\u0000${pathIdentity(skill.path)}`).sort();
  if (JSON.stringify(catalogIdentity(initial)) !== JSON.stringify(catalogIdentity(final))) fail("CATALOG_CHANGED", "Codex skill inventory changed during clean preparation");
  if (writeResults.some((result) => !result || result.effectiveEnabled !== false)) fail("SKILL_DISABLE", "Codex did not confirm a disabled skill override");
  if (final.some((skill) => skill.enabled !== false)) fail("SKILL_ENABLED", "a discovered Codex skill remains enabled");
  const byScope = {};
  for (const skill of final) byScope[skill.scope] = (byScope[skill.scope] || 0) + 1;
  const digest = crypto.createHash("sha256").update(JSON.stringify(final.map((skill) => ({ name: skill.name, scope: skill.scope, enabled: skill.enabled })).sort((a, b) => JSON.stringify(a).localeCompare(JSON.stringify(b))))).digest("hex");
  return { discovered: initial.length, disabled: final.length, enabled: 0, errors: 0, by_scope: byScope, catalog_sha256: digest };
}

async function prepareCleanProfile(ctx, cfg, binPath) {
  const expected = validateInput(ctx, cfg);
  const paths = cleanPaths(ctx.paths.run_home);
  if (fs.existsSync(paths.root)) fail("HOME_REUSED", "the attempt clean home already exists");
  try {
    for (const dir of [paths.codexHome, path.join(paths.codexHome, "sessions"), path.join(paths.codexHome, "state"), path.join(paths.home, ".config"), path.join(paths.home, ".local", "share"), path.join(paths.home, ".local", "state"), path.join(paths.home, ".cache"), path.join(paths.root, "tmp")]) {
      fs.mkdirSync(dir, { recursive: true, mode: 0o700 });
    }
    const stagedAuth = path.join(ctx.paths.run_home, ".codex", "auth.json");
    if (!fs.existsSync(stagedAuth)) fail("AUTH_FILE", "the selected staged auth.json is unavailable");
    fs.copyFileSync(stagedAuth, path.join(paths.codexHome, "auth.json"));
    fs.chmodSync(path.join(paths.codexHome, "auth.json"), 0o600);
    const env = buildEnvironment(ctx.run.env || {}, paths);
    fs.writeFileSync(paths.config, renderConfig(String(cfg.config_toml), env, paths), { mode: 0o600 });
    const observed = verifyVersion(binPath, env, ctx.run.cwd, expected, (ctx.install || {}).version);
    const audit = await inspectAndDisableSkills({
      binPath,
      env,
      cwd: ctx.run.cwd,
      validateInitialConfig: (snapshot) => validateConfigSnapshot(snapshot, paths.config, fail),
      validateInitialCatalog: (catalog) => catalogEntry(catalog, ctx.run.cwd),
    });
    const initialSkills = catalogEntry(audit.initialCatalog, ctx.run.cwd).skills;
    validateConfigSnapshot(audit.finalConfig, paths.config, fail, initialSkills.map((skill) => skill.path));
    const skills = summarizeSkills(audit.initialCatalog, audit.finalCatalog, audit.writeResults, ctx.run.cwd);
    const instructions = repositoryInstructions(ctx.run.cwd, fail);
    const emptyLayers = audit.finalConfig.layers.filter((layer) => !layer.config || Object.keys(layer.config).length === 0).length;
    const metadata = {
      schema_version: "dawn.codex-clean-profile.v1",
      profile: "clean",
      requested_cli_version: expected,
      observed_cli_version: observed,
      effective: { model: audit.finalConfig.config.model || null, model_reasoning_effort: audit.finalConfig.config.model_reasoning_effort || null },
      credential_stores: { cli: "file", mcp_oauth: "file" },
      custom_bind_inventory: { status: "unverified_by_hook", required_precondition: "zero_custom_agent_binds" },
      config_sha256: crypto.createHash("sha256").update(fs.readFileSync(paths.config)).digest("hex"),
      isolation: { fresh: true, home: ".dawn-codex-clean/home", codex_home: ".dawn-codex-clean/home/.codex", state: ".dawn-codex-clean/home/.codex/state" },
      environment_names: Object.keys(env).sort(),
      catalog_request_methods: audit.methods,
      model_generation_request_count: 0,
      skills,
      integrations: { mcp_servers: 0, plugins: 0, marketplaces: 0, rules: 0, personal_instructions: 0, unexpected_config_layers: 0 },
      config_layers: { reported: audit.finalConfig.layers.length, empty_external: emptyLayers, nonempty_unexpected: 0 },
      repository_instructions: instructions,
    };
    fs.writeFileSync(paths.marker, `${JSON.stringify(metadata, null, 2)}\n`, { mode: 0o600 });
    fs.writeFileSync(path.join(ctx.paths.artifacts_dir, "codex-clean-profile.json"), `${JSON.stringify(metadata, null, 2)}\n`, { mode: 0o600 });
    return { codexHome: paths.codexHome, env };
  } catch (error) {
    fs.rmSync(paths.root, { recursive: true, force: true });
    if (error instanceof CleanProfileError) throw error;
    fail("PROBE", "Codex metadata isolation probe failed");
  }
}

function isPlainObject(value) {
  return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function preparedCleanPaths(runHome, configInput, installVersion) {
  const paths = cleanPaths(runHome);
  let markerInfo;
  let markerText;
  try {
    markerInfo = fs.lstatSync(paths.marker);
    markerText = fs.readFileSync(paths.marker, "utf8");
  } catch {
    fail("NOT_PREPARED", "clean profile snapshot requires a successful preparation receipt");
  }
  if (!markerInfo.isFile() || markerInfo.isSymbolicLink()) fail("NOT_PREPARED", "clean preparation marker is not a regular file");
  let marker;
  try {
    marker = JSON.parse(markerText);
  } catch {
    fail("NOT_PREPARED", "clean preparation marker is malformed");
  }
  const expectedVersion = requestedVersion(configInput);
  const isolation = marker && marker.isolation;
  const validMarker = isPlainObject(marker)
    && marker.schema_version === "dawn.codex-clean-profile.v1"
    && marker.profile === "clean"
    && isExactVersion(expectedVersion)
    && marker.requested_cli_version === expectedVersion
    && marker.observed_cli_version === expectedVersion
    && typeof marker.config_sha256 === "string"
    && /^[0-9a-f]{64}$/.test(marker.config_sha256)
    && isPlainObject(isolation)
    && isolation.fresh === true
    && isolation.home === ".dawn-codex-clean/home"
    && isolation.codex_home === ".dawn-codex-clean/home/.codex"
    && isolation.state === ".dawn-codex-clean/home/.codex/state";
  if (!validMarker) fail("NOT_PREPARED", "clean preparation marker identity is invalid");
  const installedText = String(installVersion || "").trim();
  if (installedText && observedVersion(installedText) !== expectedVersion) fail("NOT_PREPARED", "clean preparation version no longer matches install metadata");
  let homeInfo;
  let codexHomeInfo;
  let configInfo;
  let authInfo;
  try {
    homeInfo = fs.lstatSync(paths.home);
    codexHomeInfo = fs.lstatSync(paths.codexHome);
    configInfo = fs.lstatSync(paths.config);
    authInfo = fs.lstatSync(path.join(paths.codexHome, "auth.json"));
  } catch {
    fail("NOT_PREPARED", "clean preparation files are incomplete");
  }
  if (!homeInfo.isDirectory() || !codexHomeInfo.isDirectory() || !configInfo.isFile() || !authInfo.isFile()) {
    fail("NOT_PREPARED", "clean preparation files have invalid types");
  }
  const canonicalHome = canonicalPath(paths.home);
  const canonicalCodexHome = canonicalPath(paths.codexHome);
  const canonicalConfig = canonicalPath(paths.config);
  const canonicalAuth = canonicalPath(path.join(paths.codexHome, "auth.json"));
  if (!canonicalHome || canonicalCodexHome !== path.join(canonicalHome, ".codex")
      || canonicalConfig !== path.join(canonicalCodexHome, "config.toml")
      || canonicalAuth !== path.join(canonicalCodexHome, "auth.json")) {
    fail("NOT_PREPARED", "clean preparation paths do not have the required canonical identity");
  }
  const configDigest = crypto.createHash("sha256").update(fs.readFileSync(paths.config)).digest("hex");
  if (configDigest !== marker.config_sha256) fail("NOT_PREPARED", "clean preparation config identity is stale");
  return paths;
}

function preparedCleanEnvironment(options) {
  const paths = preparedCleanPaths(options.runHome, options.configInput, options.installVersion);
  return { paths, env: buildEnvironment(options.sourceEnv || {}, paths) };
}

module.exports = { prepareCleanProfile, preparedCleanEnvironment };
