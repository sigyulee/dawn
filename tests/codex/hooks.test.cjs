const { test } = require("node:test");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { execFileSync } = require("node:child_process");

function fixture(t, env) {
  const root = fs.mkdtempSync(path.join(os.tmpdir(), "dawn-codex-test-"));
  t.after(() => fs.rmSync(root, { recursive: true, force: true }));
  const home = path.join(root, "home");
  fs.mkdirSync(path.join(home, ".codex"), { recursive: true });
  const ctx = { run: { env, cwd: root, initial_prompt: "test", session_id: "test" }, config: { input: { config_toml: 'model = "test"\n' } }, paths: { run_home: home, install_dir: root } };
  const contextPath = path.join(root, "context.json");
  fs.writeFileSync(contextPath, JSON.stringify(ctx));
  return { home, run(hook) { return JSON.parse(execFileSync(process.execPath, [path.join(__dirname, "../../configs/agent-definitions/codex/hooks", hook)], { env: { ...process.env, AGENT_CONTEXT_JSON: contextPath }, encoding: "utf8" })); } };
}

test("selected auth.json wins over ambient keys", (t) => {
  const f = fixture(t, { DAWN_AUTH_MODE: "auth_json", OPENAI_API_KEY: "ambient-api", CODEX_API_KEY: "ambient-codex-key", CODEX_ACCESS_TOKEN: "ambient-pat" });
  const auth = path.join(f.home, ".codex/auth.json");
  fs.writeFileSync(auth, '{"tokens":{"access_token":"selected-file"}}');
  const result = f.run("run-prepare.js");
  assert.equal(result.env.OPENAI_API_KEY, "");
  assert.equal(result.env.CODEX_API_KEY, "");
  assert.equal(result.env.CODEX_ACCESS_TOKEN, "");
  assert.equal(JSON.parse(fs.readFileSync(auth)).tokens.access_token, "selected-file");
});

test("selected PAT remains distinct and removes conflicting staged auth", (t) => {
  const f = fixture(t, { DAWN_AUTH_MODE: "codex_access_token", OPENAI_API_KEY: "ambient-api", CODEX_API_KEY: "ambient-codex-key", CODEX_ACCESS_TOKEN: "selected-pat" });
  fs.writeFileSync(path.join(f.home, ".codex/auth.json"), '{"OPENAI_API_KEY":"old"}');
  const result = f.run("run-prepare.js");
  assert.equal(result.env.OPENAI_API_KEY, "");
  assert.equal(result.env.CODEX_ACCESS_TOKEN, "selected-pat");
  assert.equal(result.env.CODEX_API_KEY, "");
  assert.equal(fs.existsSync(path.join(f.home, ".codex/auth.json")), false);
});

test("selected API key replaces conflicting auth file", (t) => {
  const f = fixture(t, { DAWN_AUTH_MODE: "openai_api_key", OPENAI_API_KEY: "selected-api", CODEX_API_KEY: "ambient-codex-key", CODEX_ACCESS_TOKEN: "ambient-pat" });
  const auth = path.join(f.home, ".codex/auth.json");
  fs.writeFileSync(auth, '{"tokens":{"access_token":"old"}}');
  const result = f.run("run-prepare.js");
  assert.equal(result.env.CODEX_ACCESS_TOKEN, "");
  assert.equal(result.env.CODEX_API_KEY, "");
  assert.equal(JSON.parse(fs.readFileSync(auth)).OPENAI_API_KEY, "selected-api");
});

test("selected Codex API key uses its native invocation variable", (t) => {
  const f = fixture(t, { DAWN_AUTH_MODE: "codex_api_key", CODEX_API_KEY: "selected-codex-api", OPENAI_API_KEY: "ambient-openai", CODEX_ACCESS_TOKEN: "ambient-pat" });
  const auth = path.join(f.home, ".codex/auth.json");
  fs.writeFileSync(auth, '{"tokens":{"access_token":"old-file"}}');
  const result = f.run("run-prepare.js");
  assert.equal(result.env.CODEX_API_KEY, "selected-codex-api");
  assert.equal(result.env.OPENAI_API_KEY, "");
  assert.equal(result.env.CODEX_ACCESS_TOKEN, "");
  assert.equal(fs.existsSync(auth), false);
});

test("selected Codex API key needs no auth.json", (t) => {
  const f = fixture(t, { DAWN_AUTH_MODE: "codex_api_key", CODEX_API_KEY: "selected-native-key" });
  const result = f.run("run-prepare.js");
  assert.equal(result.env.CODEX_API_KEY, "selected-native-key");
  assert.equal(fs.existsSync(path.join(f.home, ".codex/auth.json")), false);
});

test("trajectory metrics use cumulative input and cache", (t) => {
  const f = fixture(t, {});
  const sessions = path.join(f.home, ".codex/sessions");
  fs.mkdirSync(sessions);
  const events = [
    { type: "session_meta", payload: { id: "test" } },
    { type: "response_item", payload: { type: "message", role: "assistant", content: [{ text: "Done" }] } },
    { type: "event_msg", payload: { type: "token_count", info: { total_token_usage: { input_tokens: 1000, cached_input_tokens: 600, output_tokens: 20 }, last_token_usage: { input_tokens: 100, cached_input_tokens: 30, output_tokens: 5 } } } },
  ];
  fs.writeFileSync(path.join(sessions, "rollout.jsonl"), events.map(JSON.stringify).join("\n") + "\n");
  const result = f.run("trajectory-collect.js");
  assert.equal(result.final_metrics.total_prompt_tokens, 1000);
  assert.equal(result.final_metrics.total_cached_tokens, 600);
  assert.equal(result.final_metrics.total_completion_tokens, 20);
});
