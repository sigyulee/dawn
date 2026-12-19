const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { makeFixture } = require("./clean-test-fixture.cjs");

test("ordinary profile keeps the existing run preparation contract", (t) => {
  // Given an ordinary direct configuration with no profile field.
  const fixture = makeFixture(t, { profile: "ordinary" });
  delete fixture.input.execution_profile;
  const context = JSON.parse(fs.readFileSync(fixture.contextPath, "utf8"));
  delete context.config.input.execution_profile;
  fs.writeFileSync(fixture.contextPath, JSON.stringify(context));

  // When the ordinary run hook prepares the command.
  const completed = fixture.run("run-prepare.js");

  // Then the established argv and CODEX_HOME remain unchanged.
  assert.equal(completed.status, 0, completed.stderr);
  const result = JSON.parse(completed.stdout);
  assert.equal(result.env.CODEX_HOME, path.join(fixture.runHome, ".codex"));
  assert.equal(result.env.HOME, path.join(fixture.root, "ambient-home"));
  assert.deepEqual(result.args.slice(0, 5), ["exec", "--dangerously-bypass-approvals-and-sandbox", "--skip-git-repo-check", "--enable", "unified_exec"]);
  assert.equal(fs.readFileSync(path.join(fixture.runHome, ".codex", "config.toml"), "utf8"), fixture.input.config_toml);
});

test("clean profile isolates state and records a verified no-generation catalog", (t) => {
  // Given fake credentials, ambient provider credentials, and system/repo skills.
  const fixture = makeFixture(t);

  // When the clean run hook prepares the command.
  const completed = fixture.run("run-prepare.js");

  // Then only isolated state reaches Codex and the safe audit proves all skills disabled.
  assert.equal(completed.status, 0, completed.stderr);
  const result = JSON.parse(completed.stdout);
  const cleanHome = path.join(fixture.runHome, ".dawn-codex-clean", "home");
  assert.equal(result.env.HOME, cleanHome);
  assert.equal(result.env.CODEX_HOME, path.join(cleanHome, ".codex"));
  for (const name of ["HOME", "CODEX_HOME", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "TMPDIR"]) {
    assert.equal(result.env[name].startsWith(fixture.runHome), true, name);
    assert.equal(fs.statSync(result.env[name]).isDirectory(), true, name);
  }
  assert.equal(fs.statSync(path.join(result.env.CODEX_HOME, "sessions")).isDirectory(), true);
  assert.equal(fs.statSync(path.join(result.env.CODEX_HOME, "state")).isDirectory(), true);
  for (const forbidden of ["ANTHROPIC_API_KEY", "AWS_SECRET_ACCESS_KEY", "OPENAI_API_KEY", "CODEX_ACCESS_TOKEN", "CODEX_API_KEY"]) {
    assert.equal(Object.hasOwn(result.env, forbidden), false, forbidden);
  }
  const copiedAuth = path.join(result.env.CODEX_HOME, "auth.json");
  assert.equal(JSON.parse(fs.readFileSync(copiedAuth, "utf8")).token, fixture.fakeSecret);
  assert.equal(fs.statSync(copiedAuth).mode & 0o777, 0o600);
  const generatedConfig = fs.readFileSync(path.join(result.env.CODEX_HOME, "config.toml"), "utf8");
  assert.equal(generatedConfig.includes(path.join(fixture.root, "ambient-home")), false);
  assert.equal(generatedConfig.includes(fixture.fakeSecret), false);
  const metadata = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.equal(metadata.schema_version, "dawn.codex-clean-profile.v1");
  assert.equal(metadata.skills.discovered, 2);
  assert.equal(metadata.skills.enabled, 0);
  assert.equal(metadata.skills.disabled, 2);
  assert.equal(metadata.model_generation_request_count, 0);
  assert.equal(JSON.stringify(metadata).includes(fixture.fakeSecret), false);
  assert.deepEqual(fs.readFileSync(fixture.requestLog, "utf8").trim().split("\n"), [
    "initialize",
    "initialized",
    "config/read",
    "skills/list",
    "skills/config/write",
    "skills/config/write",
    "skills/list",
    "config/read",
  ]);
});

test("clean profile rejects an unpinned version before catalog inspection", (t) => {
  // Given the explicit clean profile with the mutable latest tag.
  const fixture = makeFixture(t, { requestedVersion: "latest" });

  // When the clean run hook validates the profile.
  const completed = fixture.run("run-prepare.js");

  // Then preparation fails closed before any app-server request.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_VERSION_UNPINNED/);
  assert.equal(fs.existsSync(fixture.requestLog), false);
});

test("install check recognizes the exact numeric version printed by Codex", (t) => {
  // Given a pinned clean config and a binary that prints `codex-cli 0.154.0`.
  const fixture = makeFixture(t);

  // When the install check compares the requested and observed versions.
  const completed = fixture.run("install-check.js");

  // Then the exact package version is installed.
  assert.equal(completed.status, 0, completed.stderr);
  assert.equal(JSON.parse(completed.stdout).installed, true);
});
