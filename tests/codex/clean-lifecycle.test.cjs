const { test } = require("node:test");
const assert = require("node:assert/strict");
const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const { makeFixture } = require("./clean-test-fixture.cjs");

test("clean metadata preserves requested model and effort", (t) => {
  // Given a clean config with a model and reasoning effort that differ from defaults.
  const fixture = makeFixture(t);

  // When clean preparation reads back the effective isolated config.
  const completed = fixture.run("run-prepare.js");

  // Then the safe receipt records those exact effective settings.
  assert.equal(completed.status, 0, completed.stderr);
  const metadata = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual(metadata.effective, { model: "fixture-model", model_reasoning_effort: "medium" });
  assert.deepEqual(metadata.credential_stores, { cli: "file", mcp_oauth: "file" });
  assert.deepEqual(metadata.custom_bind_inventory, {
    status: "unverified_by_hook",
    required_precondition: "zero_custom_agent_binds",
  });
  assert.deepEqual(metadata.integrations, {
    mcp_servers: 0,
    plugins: 0,
    marketplaces: 0,
    rules: 0,
    personal_instructions: 0,
    unexpected_config_layers: 0,
  });
  assert.deepEqual(metadata.config_layers, { reported: 1, empty_external: 0, nonempty_unexpected: 0 });
});

test("clean metadata hashes repository instructions without rewriting them", (t) => {
  // Given repository-owned root and nested instruction assets.
  const fixture = makeFixture(t);
  const rootInstructions = path.join(fixture.workspace, "AGENTS.md");
  const nestedDir = path.join(fixture.workspace, "src");
  const nestedInstructions = path.join(nestedDir, "AGENTS.override.md");
  fs.mkdirSync(nestedDir);
  fs.writeFileSync(rootInstructions, "root instruction\n");
  fs.writeFileSync(nestedInstructions, "nested instruction\n");
  const before = [fs.readFileSync(rootInstructions), fs.readFileSync(nestedInstructions)];

  // When clean preparation inventories repository instructions.
  const completed = fixture.run("run-prepare.js");

  // Then both files are byte-preserved and represented by relative path and SHA-256.
  assert.equal(completed.status, 0, completed.stderr);
  const metadata = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual(metadata.repository_instructions, [
    { path: "AGENTS.md", bytes: before[0].length, sha256: crypto.createHash("sha256").update(before[0]).digest("hex") },
    { path: "src/AGENTS.override.md", bytes: before[1].length, sha256: crypto.createHash("sha256").update(before[1]).digest("hex") },
  ]);
  assert.deepEqual(fs.readFileSync(rootInstructions), before[0]);
  assert.deepEqual(fs.readFileSync(nestedInstructions), before[1]);
});

test("clean metadata includes instructions above a nested working directory", (t) => {
  // Given a repository root instruction and a nested initial working directory.
  const fixture = makeFixture(t);
  fs.mkdirSync(path.join(fixture.workspace, ".git"));
  const nested = path.join(fixture.workspace, "src", "package");
  fs.mkdirSync(nested, { recursive: true });
  const instructions = Buffer.from("root instruction for nested cwd\n");
  fs.writeFileSync(path.join(fixture.workspace, "AGENTS.md"), instructions);
  const context = JSON.parse(fs.readFileSync(fixture.contextPath, "utf8"));
  context.run.cwd = nested;
  fs.writeFileSync(fixture.contextPath, JSON.stringify(context));
  const state = JSON.parse(fs.readFileSync(fixture.statePath, "utf8"));
  state.cwd = nested;
  fs.writeFileSync(fixture.statePath, JSON.stringify(state));

  // When clean preparation records the effective repository assets.
  const completed = fixture.run("run-prepare.js");

  // Then the root instruction is hashed relative to the repository root.
  assert.equal(completed.status, 0, completed.stderr);
  const metadata = JSON.parse(fs.readFileSync(path.join(fixture.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual(metadata.repository_instructions, [{
    path: "AGENTS.md",
    bytes: instructions.length,
    sha256: crypto.createHash("sha256").update(instructions).digest("hex"),
  }]);
});

test("clean snapshot reuses only the successfully prepared isolated home", (t) => {
  // Given a completed clean preparation receipt.
  const fixture = makeFixture(t);
  const prepared = fixture.run("run-prepare.js");
  assert.equal(prepared.status, 0, prepared.stderr);

  // When snapshot preparation resumes the session.
  const completed = fixture.run("snapshot-prepare.js");

  // Then snapshot state remains inside the same clean home.
  assert.equal(completed.status, 0, completed.stderr);
  const result = JSON.parse(completed.stdout);
  assert.equal(result.env.HOME, path.join(fixture.runHome, ".dawn-codex-clean", "home"));
  assert.equal(result.env.CODEX_HOME, path.join(fixture.runHome, ".dawn-codex-clean", "home", ".codex"));
  assert.equal(Object.hasOwn(result.env, "ANTHROPIC_API_KEY"), false);
});

test("clean trajectory collection reads the isolated session directory", (t) => {
  // Given a clean preparation and a synthetic session in its isolated CODEX_HOME.
  const fixture = makeFixture(t);
  const prepared = fixture.run("run-prepare.js");
  assert.equal(prepared.status, 0, prepared.stderr);
  const sessions = path.join(fixture.runHome, ".dawn-codex-clean", "home", ".codex", "sessions");
  const events = [
    { type: "session_meta", payload: { id: "clean-session" } },
    { type: "response_item", payload: { type: "message", role: "assistant", content: [{ text: "done" }] } },
    { type: "event_msg", payload: { type: "token_count", info: { total_token_usage: { input_tokens: 10, cached_input_tokens: 2, output_tokens: 3 } } } },
  ];
  fs.writeFileSync(path.join(sessions, "rollout.jsonl"), `${events.map(JSON.stringify).join("\n")}\n`);

  // When the existing trajectory collector runs.
  const completed = fixture.run("trajectory-collect.js");

  // Then it finds the clean session rather than the ordinary run-home path.
  assert.equal(completed.status, 0, completed.stderr);
  assert.equal(JSON.parse(completed.stdout).session_id, "clean-session");
});

test("clean catalog disables every reported discovery scope", (t) => {
  // Given one catalog entry for each supported Codex skill scope.
  const placeholder = makeFixture(t);
  const cleanHome = path.join(placeholder.runHome, ".dawn-codex-clean", "home");
  const skills = [
    { name: "user", description: "fixture", path: path.join(cleanHome, ".agents", "skills", "user", "SKILL.md"), scope: "user" },
    { name: "repo", description: "fixture", path: path.join(placeholder.workspace, ".agents", "skills", "repo", "SKILL.md"), scope: "repo" },
    { name: "system", description: "fixture", path: path.join(cleanHome, ".codex", "skills", ".system", "system", "SKILL.md"), scope: "system" },
    { name: "admin", description: "fixture", path: "/etc/codex/skills/admin/SKILL.md", scope: "admin" },
  ];
  const state = JSON.parse(fs.readFileSync(placeholder.statePath, "utf8"));
  state.skills = skills;
  fs.writeFileSync(placeholder.statePath, JSON.stringify(state));

  // When clean preparation enumerates and disables the catalog.
  const completed = placeholder.run("run-prepare.js");

  // Then every supported scope is present and has no enabled entry.
  assert.equal(completed.status, 0, completed.stderr);
  const metadata = JSON.parse(fs.readFileSync(path.join(placeholder.artifactsDir, "codex-clean-profile.json"), "utf8"));
  assert.deepEqual(metadata.skills.by_scope, { user: 1, repo: 1, system: 1, admin: 1 });
  assert.equal(metadata.skills.enabled, 0);
});
