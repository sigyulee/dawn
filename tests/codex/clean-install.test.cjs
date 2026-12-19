const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { makeFixture } = require("./clean-test-fixture.cjs");

function fakeNPM(fixture) {
  const binDir = path.join(fixture.root, "fake-npm-bin");
  const argsPath = path.join(fixture.root, "npm-args.txt");
  fs.mkdirSync(binDir);
  fs.writeFileSync(path.join(binDir, "npm"), `#!/bin/sh\nprintf '%s\\n' "$@" > ${JSON.stringify(argsPath)}\n`, { mode: 0o700 });
  return { argsPath, env: { PATH: `${binDir}${path.delimiter}${process.env.PATH}` } };
}

test("clean install rejects latest before invoking npm", (t) => {
  // Given a clean config with an unpinned package tag and a recording npm fake.
  const fixture = makeFixture(t, { requestedVersion: "latest" });
  const npm = fakeNPM(fixture);

  // When the install hook validates the requested package.
  const completed = fixture.run("install-run.js", npm.env);

  // Then it fails before the package manager can run.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_VERSION_UNPINNED/);
  assert.equal(fs.existsSync(npm.argsPath), false);
});

test("clean install retains the exact requested npm package version", (t) => {
  // Given an exact clean version and a recording npm fake.
  const fixture = makeFixture(t);
  const npm = fakeNPM(fixture);

  // When the install hook constructs the package-manager request.
  const completed = fixture.run("install-run.js", npm.env);

  // Then npm receives the exact version rather than a mutable tag or range.
  assert.equal(completed.status, 0, completed.stderr);
  const args = fs.readFileSync(npm.argsPath, "utf8").trim().split("\n");
  assert.equal(args.at(-1), "@openai/codex@0.154.0");
  assert.equal(JSON.parse(completed.stdout).version, "codex-cli 0.154.0");
});

test("clean install rejects a package whose binary reports another version", (t) => {
  // Given an exact request whose installed executable reports a different release.
  const fixture = makeFixture(t, { version: "0.153.0" });
  const npm = fakeNPM(fixture);

  // When the install hook verifies the result of the exact npm request.
  const completed = fixture.run("install-run.js", npm.env);

  // Then it fails instead of publishing mismatched install metadata.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_INSTALL_VERSION_MISMATCH/);
});

test("clean install check rejects latest even when a binary exists", (t) => {
  // Given a present Codex binary but an unpinned clean request.
  const fixture = makeFixture(t, { requestedVersion: "latest" });

  // When the install check validates the clean profile.
  const completed = fixture.run("install-check.js");

  // Then it rejects the mutable version rather than accepting the binary.
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_VERSION_UNPINNED/);
});
