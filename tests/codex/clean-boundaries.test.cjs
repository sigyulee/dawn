const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { makeFixture } = require("./clean-test-fixture.cjs");

function updateState(fixture, fields) {
  const state = JSON.parse(fs.readFileSync(fixture.statePath, "utf8"));
  Object.assign(state, fields);
  fs.writeFileSync(fixture.statePath, JSON.stringify(state));
}

function expectRejected(fixture, code) {
  const completed = fixture.run("run-prepare.js");
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, new RegExp(`DAWN_CODEX_CLEAN_${code}`));
  assert.equal(fs.existsSync(path.join(fixture.artifactsDir, "codex-clean-profile.json")), false);
  return completed;
}

test("clean preparation rejects a catalog row for another canonical cwd", (t) => {
  // Given a valid-looking catalog row for a different existing workspace.
  const fixture = makeFixture(t);
  const otherWorkspace = path.join(fixture.root, "other-workspace");
  fs.mkdirSync(otherWorkspace);
  updateState(fixture, { catalog_cwd: otherWorkspace });

  // When the initial catalog is bound to the requested workspace.
  expectRejected(fixture, "CATALOG_CWD");
});

test("clean preparation rejects a reloaded catalog row for another canonical cwd", (t) => {
  // Given an initial catalog for the requested workspace that changes cwd after writes.
  const fixture = makeFixture(t);
  const otherWorkspace = path.join(fixture.root, "other-reloaded-workspace");
  fs.mkdirSync(otherWorkspace);
  updateState(fixture, { final_catalog_cwd: otherWorkspace });

  // When the force-reloaded catalog is bound to the requested workspace.
  expectRejected(fixture, "CATALOG_CWD");
});

test("clean preparation accepts a catalog cwd symlinked to the requested workspace", (t) => {
  // Given two path spellings for the same existing workspace.
  const fixture = makeFixture(t);
  const workspaceAlias = path.join(fixture.root, "workspace-alias");
  fs.symlinkSync(fixture.workspace, workspaceAlias, "dir");
  updateState(fixture, { catalog_cwd: workspaceAlias });

  // When the catalog is checked by canonical identity.
  const completed = fixture.run("run-prepare.js");

  // Then legitimate aliasing does not invalidate clean preparation.
  assert.equal(completed.status, 0, completed.stderr);
});

test("clean preparation rejects SQLite state outside the owned clean home", (t) => {
  // Given an effective and user-layer sqlite_home at another existing directory.
  const fixture = makeFixture(t);
  const externalState = path.join(fixture.root, "external-state");
  fs.mkdirSync(externalState);
  updateState(fixture, { external_sqlite: externalState });

  // When config metadata is validated before catalog mutation.
  expectRejected(fixture, "SQLITE_HOME");
});

test("clean preparation rejects SQLite state changed after skill mutations", (t) => {
  // Given an initially safe config whose final file and metadata move sqlite_home outside.
  const fixture = makeFixture(t);
  const externalState = path.join(fixture.root, "late-external-state");
  const capturedConfig = path.join(fixture.root, "captured-late-sqlite.toml");
  fs.mkdirSync(externalState);
  updateState(fixture, { final_external_sqlite: externalState, capture_config: capturedConfig });

  // When the post-mutation config snapshot is validated.
  expectRejected(fixture, "SQLITE_HOME");

  // Then the actual final generated file contains the external value that was rejected.
  assert.ok(fs.readFileSync(capturedConfig, "utf8").includes(externalState));
});

test("clean preparation accepts a SQLite path alias for the owned state directory", (t) => {
  // Given sqlite_home spelled as a symlink to the owned state directory.
  const fixture = makeFixture(t);
  const stateAlias = path.join(fixture.root, "owned-state-alias");
  updateState(fixture, { sqlite_alias: stateAlias });

  // When the effective and layer paths are compared canonically.
  const completed = fixture.run("run-prepare.js");

  // Then the same directory remains valid despite its different spelling.
  assert.equal(completed.status, 0, completed.stderr);
});

test("clean preparation rejects initial skills parsed from dotted inline TOML", (t) => {
  // Given caller TOML whose structured config contains an enabled skill entry.
  const fixture = makeFixture(t);
  const callerSkill = path.join(fixture.root, "caller-skill", "SKILL.md");
  fs.mkdirSync(path.dirname(callerSkill));
  fs.writeFileSync(callerSkill, "---\nname: caller\ndescription: fixture\n---\n");
  const context = JSON.parse(fs.readFileSync(fixture.contextPath, "utf8"));
  context.config.input.config_toml += `skills.config = [{ path = ${JSON.stringify(callerSkill)}, enabled = true }]\n`;
  fs.writeFileSync(fixture.contextPath, JSON.stringify(context));
  updateState(fixture, { initial_skill_entries: [{ path: callerSkill, enabled: true }] });

  // When the initial structured config is read.
  expectRejected(fixture, "SKILL_CONFIG_INITIAL");

  // Then no catalog or mutation request follows the rejection.
  assert.deepEqual(fs.readFileSync(fixture.requestLog, "utf8").trim().split("\n"), ["initialize", "initialized", "config/read"]);
});

test("clean preparation rejects a final enabled skill outside the catalog", (t) => {
  // Given a metadata process that adds an unlisted enabled entry during disable writes.
  const fixture = makeFixture(t);
  const extraSkill = path.join(fixture.root, "extra-skill", "SKILL.md");
  const capturedConfig = path.join(fixture.root, "captured-final-config.toml");
  fs.mkdirSync(path.dirname(extraSkill));
  fs.writeFileSync(extraSkill, "---\nname: extra\ndescription: fixture\n---\n");
  updateState(fixture, {
    final_skill_entry: { path: extraSkill, enabled: true },
    capture_config: capturedConfig,
  });

  // When final effective config is checked after all catalog writes.
  expectRejected(fixture, "SKILL_CONFIG_FINAL");

  // Then the captured real generated file demonstrates the rejected entry.
  const finalConfig = fs.readFileSync(capturedConfig, "utf8");
  assert.ok(finalConfig.includes(extraSkill));
  assert.match(finalConfig, /enabled = true/);
});

test("clean preparation accepts canonical aliases for final disabled catalog paths", (t) => {
  // Given one real skill and a symlinked spelling written into final config.
  const fixture = makeFixture(t, { skills: [] });
  const skillDir = path.join(fixture.root, "catalog-skill");
  const skillPath = path.join(skillDir, "SKILL.md");
  const aliasDir = path.join(fixture.root, "catalog-skill-alias");
  const aliasPath = path.join(aliasDir, "SKILL.md");
  fs.mkdirSync(skillDir);
  fs.writeFileSync(skillPath, "---\nname: canonical\ndescription: fixture\n---\n");
  fs.symlinkSync(skillDir, aliasDir, "dir");
  updateState(fixture, {
    skills: [{ name: "canonical", description: "fixture", path: skillPath, scope: "repo" }],
    config_skill_aliases: { [skillPath]: aliasPath },
  });

  // When final entries are compared with the catalog by canonical identity.
  const completed = fixture.run("run-prepare.js");

  // Then the known disabled skill is accepted under its alias.
  assert.equal(completed.status, 0, completed.stderr);
  const receipt = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual({ discovered: receipt.skills.discovered, disabled: receipt.skills.disabled, enabled: receipt.skills.enabled }, { discovered: 1, disabled: 1, enabled: 0 });
});

test("clean preparation accepts a verified empty catalog and empty skill config", (t) => {
  // Given a valid clean environment with zero discovered skills.
  const fixture = makeFixture(t, { skills: [] });

  // When clean preparation completes its two catalog passes.
  const completed = fixture.run("run-prepare.js");

  // Then zero remains a valid proved catalog count.
  assert.equal(completed.status, 0, completed.stderr);
  const receipt = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual({ discovered: receipt.skills.discovered, disabled: receipt.skills.disabled, enabled: receipt.skills.enabled }, { discovered: 0, disabled: 0, enabled: 0 });
});
