const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { inspectAndDisableSkills } = require("../../configs/agent-definitions/codex/hooks/clean-app-server.js");
const { makeFixture } = require("./clean-test-fixture.cjs");

test("metadata probe terminates a nonresponsive app server within its bound", { timeout: 2_000 }, async (t) => {
  // Given an app server that stops replying at config/read.
  const fixture = makeFixture(t, { hangMethod: "config/read" });
  const codexHome = path.join(fixture.runHome, ".dawn-codex-clean", "home", ".codex");
  fs.mkdirSync(codexHome, { recursive: true });
  fs.writeFileSync(path.join(codexHome, "config.toml"), 'model = "fixture-model"\n');
  // When the metadata client reaches its explicit test timeout.
  await assert.rejects(inspectAndDisableSkills({
    binPath: fixture.binPath,
    env: { PATH: process.env.PATH, HOME: path.dirname(codexHome), CODEX_HOME: codexHome },
    cwd: fixture.workspace,
    timeoutMs: 500,
    validateInitialConfig: () => {},
    validateInitialCatalog: () => {},
  }), /closed before replying/);
});
