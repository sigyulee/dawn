const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const { makeFixture } = require("./clean-test-fixture.cjs");

function expectRejected(fixture, code) {
  const completed = fixture.run("run-prepare.js");
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, new RegExp(`DAWN_CODEX_CLEAN_${code}`));
  assert.equal(fs.existsSync(`${fixture.artifactsDir}/codex-clean-profile.json`), false);
}

test("unknown execution profile is rejected rather than treated as ordinary", (t) => {
  // Given an unsupported execution profile name.
  const fixture = makeFixture(t, { profile: "mystery" });

  // When run preparation selects a profile.
  const completed = fixture.run("run-prepare.js");

  // Then it fails instead of inheriting the ordinary profile.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_PROFILE_UNSUPPORTED/);
});

test("clean profile rejects mismatched install metadata before catalog inspection", (t) => {
  // Given install metadata for a different CLI version.
  const fixture = makeFixture(t, { installVersion: "0.153.0" });

  // When clean preparation verifies the selected install.
  expectRejected(fixture, "INSTALL_VERSION_MISMATCH");

  // Then the catalog was never queried.
  assert.equal(fs.existsSync(fixture.requestLog), false);
});

test("clean profile rejects a binary whose observed version differs", (t) => {
  // Given a binary that differs from both the requested pin and install metadata.
  const fixture = makeFixture(t, { version: "0.152.0" });

  // When clean preparation probes the actual executable.
  expectRejected(fixture, "BINARY_VERSION_MISMATCH");

  // Then the catalog was never queried.
  assert.equal(fs.existsSync(fixture.requestLog), false);
});

test("clean profile rejects a skill that remains enabled after override", (t) => {
  // Given a CLI whose repo skill ignores the supported disabled override.
  const fixture = makeFixture(t);
  const context = JSON.parse(fs.readFileSync(fixture.contextPath, "utf8"));
  const stickySkill = `${fixture.workspace}/.agents/skills/repo/SKILL.md`;
  const state = JSON.parse(fs.readFileSync(fixture.statePath));
  state.sticky_skill = stickySkill;
  fs.writeFileSync(fixture.statePath, JSON.stringify(state));
  fs.writeFileSync(fixture.contextPath, JSON.stringify(context));

  // When the post-disable catalog is force-reloaded.
  expectRejected(fixture, "SKILL_ENABLED");
});

test("clean profile rejects a relative catalog skill path", (t) => {
  // Given malformed catalog metadata that is not an absolute discovered path.
  const fixture = makeFixture(t, { skills: [{ name: "relative", description: "fixture", path: "relative/SKILL.md", scope: "repo" }] });

  // When clean preparation parses the catalog boundary.
  expectRejected(fixture, "CATALOG_PATH");
});

test("clean profile rejects a catalog that loses a skill after overrides", (t) => {
  // Given a catalog whose force-reloaded inventory differs from the initial scan.
  const fixture = makeFixture(t, { dropSkillAfterWrite: true });

  // When clean preparation compares both catalog passes.
  expectRejected(fixture, "CATALOG_CHANGED");
});

test("clean profile rejects catalog discovery errors", (t) => {
  // Given a catalog with an unreadable discovered skill.
  const fixture = makeFixture(t, { catalogErrors: [{ path: "/fixture", message: "unreadable" }] });

  // When clean preparation enumerates the catalog.
  expectRejected(fixture, "CATALOG_ERRORS");
});

test("clean profile rejects a nonempty project config layer", (t) => {
  // Given a project layer that injects hooks.
  const fixture = makeFixture(t, { unsafeLayer: true });

  // When the effective config layers are inspected.
  expectRejected(fixture, "CONFIG_LAYER");

  // Then no skill/config mutation request is sent after the unsafe layer is found.
  assert.deepEqual(fs.readFileSync(fixture.requestLog, "utf8").trim().split("\n"), ["initialize", "initialized", "config/read"]);
});

test("clean profile rejects MCP from its isolated user config", (t) => {
  // Given an otherwise isolated user config with an MCP server.
  const fixture = makeFixture(t, { unsafeUserConfig: true });

  // When the isolated user layer is inspected.
  expectRejected(fixture, "CONFIG_FIELD");

  // Then no skill/config mutation request is sent after the unsafe field is found.
  assert.deepEqual(fs.readFileSync(fixture.requestLog, "utf8").trim().split("\n"), ["initialize", "initialized", "config/read"]);
});

test("clean profile rejects Dawn skill materialization", (t) => {
  // Given a configured Dawn skill that runtime would materialize before the hook.
  const fixture = makeFixture(t, { configSkills: [{ name: "personal", description: "injected" }] });

  // When clean preparation validates the hook context.
  expectRejected(fixture, "INJECTED_SKILLS");
});

test("clean profile rejects injected agents_md", (t) => {
  // Given explicitly injected personal instructions.
  const fixture = makeFixture(t, { agentsMD: { content: "personal" } });

  // When clean preparation validates the hook context.
  expectRejected(fixture, "INJECTED_INSTRUCTIONS");
});

test("clean profile rejects non-file authentication", (t) => {
  // Given an API-key mode that could expose credentials through the process environment.
  const fixture = makeFixture(t, { authMode: "openai_api_key" });

  // When clean preparation validates credential isolation.
  expectRejected(fixture, "AUTH_MODE");
});

test("clean profile rejects installed plugin metadata", (t) => {
  // Given a nonempty effective plugin map in the isolated config readback.
  const fixture = makeFixture(t, { plugins: { leaked: { enabled: true } } });

  // When clean preparation validates integrations.
  expectRejected(fixture, "INTEGRATION");
});

test("clean profile rejects marketplace metadata", (t) => {
  // Given a nonempty marketplace map in the isolated config readback.
  const fixture = makeFixture(t, { marketplaces: { leaked: {} } });

  // When clean preparation validates integrations.
  expectRejected(fixture, "INTEGRATION");
});

test("clean profile rejects rules beside an active config layer", (t) => {
  // Given a rule file introduced beside the isolated user config.
  const fixture = makeFixture(t, { leakedRule: true });

  // When clean preparation inspects every active layer's rules directory.
  expectRejected(fixture, "RULES");
});

test("clean profile rejects personal instructions in CODEX_HOME", (t) => {
  // Given a global instruction file introduced into the isolated Codex home.
  const fixture = makeFixture(t, { leakedPersonalInstruction: true });

  // When clean preparation inspects personal instruction sources.
  expectRejected(fixture, "PERSONAL_INSTRUCTIONS");
});

test("clean profile rejects extra bind or override arguments", (t) => {
  // Given a run-level extra directory argument.
  const fixture = makeFixture(t, { runContextArgs: ["--add-dir", "/private"] });

  // When clean preparation validates argv.
  expectRejected(fixture, "EXTRA_ARGS");
});

test("clean profile rejects a missing staged auth file", (t) => {
  // Given auth_json mode without the normally staged credential file.
  const fixture = makeFixture(t);
  fs.rmSync(`${fixture.runHome}/.codex/auth.json`);

  // When clean preparation materializes the isolated auth store.
  expectRejected(fixture, "AUTH_FILE");
});

test("clean profile rejects symlinked repository instructions", (t) => {
  // Given an instruction symlink whose provenance cannot be represented as repository bytes.
  const fixture = makeFixture(t);
  const target = `${fixture.workspace}/instruction-target.md`;
  fs.writeFileSync(target, "synthetic instruction\n");
  fs.symlinkSync(target, `${fixture.workspace}/AGENTS.md`);

  // When repository instruction assets are hashed.
  expectRejected(fixture, "INSTRUCTION_SYMLINK");
});

test("clean snapshot rejects a run without a successful preparation receipt", (t) => {
  // Given a clean config whose run preparation has not completed.
  const fixture = makeFixture(t);

  // When snapshot preparation tries to reuse clean state.
  const completed = fixture.run("snapshot-prepare.js");

  // Then it fails closed instead of falling back to the ordinary home.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_NOT_PREPARED/);
});

test("clean profile refuses to reuse attempt state", (t) => {
  // Given a clean profile that has already produced a successful receipt.
  const fixture = makeFixture(t);
  const first = fixture.run("run-prepare.js");
  assert.equal(first.status, 0, first.stderr);

  // When preparation is attempted again against the same run home.
  const second = fixture.run("run-prepare.js");

  // Then the attempt fails closed before another catalog request.
  assert.notEqual(second.status, 0);
  assert.match(second.stderr, /DAWN_CODEX_CLEAN_HOME_REUSED/);
});
