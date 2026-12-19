const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");
const { makeFixture } = require("./clean-test-fixture.cjs");

function prepareFixture(t) {
  const fixture = makeFixture(t);
  const completed = fixture.run("run-prepare.js");
  assert.equal(completed.status, 0, completed.stderr);
  const cleanRoot = path.join(fixture.runHome, ".dawn-codex-clean");
  return {
    fixture,
    cleanRoot,
    markerPath: path.join(cleanRoot, "prepared.json"),
    home: path.join(cleanRoot, "home"),
    codexHome: path.join(cleanRoot, "home", ".codex"),
  };
}

function expectSnapshotRejected(fixture) {
  const completed = fixture.run("snapshot-prepare.js");
  assert.notEqual(completed.status, 0);
  assert.match(completed.stderr, /DAWN_CODEX_CLEAN_NOT_PREPARED/);
  assert.equal(completed.stdout, "");
}

function rewriteMarker(markerPath, mutate) {
  const marker = JSON.parse(fs.readFileSync(markerPath, "utf8"));
  mutate(marker);
  fs.writeFileSync(markerPath, `${JSON.stringify(marker)}\n`);
}

test("clean snapshot rejects malformed marker JSON", (t) => {
  // Given a completed preparation whose marker is no longer JSON.
  const prepared = prepareFixture(t);
  fs.writeFileSync(prepared.markerPath, "{\n");

  // When snapshot preparation validates the receipt.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects an incomplete marker object", (t) => {
  // Given marker JSON without the successful-preparation fields.
  const prepared = prepareFixture(t);
  fs.writeFileSync(prepared.markerPath, "{}\n");

  // When snapshot preparation validates the marker schema.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a marker for another profile", (t) => {
  // Given a structurally complete marker whose profile identity changed.
  const prepared = prepareFixture(t);
  rewriteMarker(prepared.markerPath, (marker) => { marker.profile = "ordinary"; });

  // When snapshot preparation binds the marker to clean mode.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a marker whose observed version differs", (t) => {
  // Given a marker whose observed CLI no longer matches its requested pin.
  const prepared = prepareFixture(t);
  rewriteMarker(prepared.markerPath, (marker) => { marker.observed_cli_version = "0.153.0"; });

  // When snapshot preparation checks version identity.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects current install metadata for another version", (t) => {
  // Given a valid marker but snapshot context for a different installed CLI.
  const prepared = prepareFixture(t);
  const context = JSON.parse(fs.readFileSync(prepared.fixture.contextPath, "utf8"));
  context.install.version = "codex-cli 0.153.0";
  fs.writeFileSync(prepared.fixture.contextPath, JSON.stringify(context));

  // When snapshot preparation binds the receipt to current install metadata.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a marker for another current requested pin", (t) => {
  // Given a valid marker but a snapshot context consistently requesting another pin.
  const prepared = prepareFixture(t);
  const context = JSON.parse(fs.readFileSync(prepared.fixture.contextPath, "utf8"));
  context.config.input.codex_version = "0.153.0";
  context.install.version = "codex-cli 0.153.0";
  fs.writeFileSync(prepared.fixture.contextPath, JSON.stringify(context));

  // When snapshot preparation binds the marker to its requested version.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects changed marker isolation identity", (t) => {
  // Given a marker whose declared CODEX_HOME relative identity changed.
  const prepared = prepareFixture(t);
  rewriteMarker(prepared.markerPath, (marker) => { marker.isolation.codex_home = ".dawn-codex-clean/other/.codex"; });

  // When snapshot preparation validates the canonical isolation declaration.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a generated config changed after preparation", (t) => {
  // Given a prepared config whose current bytes no longer match the marker hash.
  const prepared = prepareFixture(t);
  fs.appendFileSync(path.join(prepared.codexHome, "config.toml"), "# stale mutation\n");

  // When snapshot preparation checks config identity.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a missing isolated config file", (t) => {
  // Given a marker whose required generated config was removed.
  const prepared = prepareFixture(t);
  fs.rmSync(path.join(prepared.codexHome, "config.toml"));

  // When snapshot preparation checks required files.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a missing isolated auth file", (t) => {
  // Given a marker whose isolated auth file was removed.
  const prepared = prepareFixture(t);
  fs.rmSync(path.join(prepared.codexHome, "auth.json"));

  // When snapshot preparation checks required files.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot rejects a missing isolated home", (t) => {
  // Given a marker retained outside a removed clean home.
  const prepared = prepareFixture(t);
  fs.rmSync(prepared.home, { recursive: true });

  // When snapshot preparation checks canonical directories.
  expectSnapshotRejected(prepared.fixture);
});

test("clean snapshot permits isolated auth bytes to refresh", (t) => {
  // Given a valid preparation whose auth file was safely replaced in place.
  const prepared = prepareFixture(t);
  fs.writeFileSync(path.join(prepared.codexHome, "auth.json"), '{"token":"refreshed-synthetic-value"}\n', { mode: 0o600 });

  // When snapshot preparation validates without hashing credential contents.
  const completed = prepared.fixture.run("snapshot-prepare.js");

  // Then the still-isolated credential file remains compatible.
  assert.equal(completed.status, 0, completed.stderr);
  assert.equal(JSON.parse(completed.stdout).env.CODEX_HOME, prepared.codexHome);
});
