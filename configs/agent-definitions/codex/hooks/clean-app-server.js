const { spawn } = require("node:child_process");

class AppServerSession {
  constructor(binPath, env, cwd, timeoutMs) {
    this.methods = [];
    this.nextID = 1;
    this.pending = new Map();
    this.buffer = "";
    this.closed = new Promise((resolve) => {
      this.child = spawn(binPath, ["app-server", "--stdio", "--strict-config"], {
        cwd,
        env,
        stdio: ["pipe", "pipe", "pipe"],
      });
      this.child.once("close", (code) => {
        clearTimeout(this.timer);
        clearTimeout(this.forceTimer);
        for (const { reject } of this.pending.values()) reject(new Error("app server closed before replying"));
        this.pending.clear();
        resolve(code);
      });
    });
    this.child.stdout.setEncoding("utf8");
    this.child.stdout.on("data", (chunk) => this.consume(chunk));
    this.child.stderr.resume();
    this.child.once("error", (error) => {
      for (const { reject } of this.pending.values()) reject(error);
      this.pending.clear();
    });
    this.timer = setTimeout(() => this.terminate(), timeoutMs);
  }

  consume(chunk) {
    this.buffer += chunk;
    for (;;) {
      const newline = this.buffer.indexOf("\n");
      if (newline < 0) return;
      const line = this.buffer.slice(0, newline).trim();
      this.buffer = this.buffer.slice(newline + 1);
      if (!line) continue;
      let message;
      try {
        message = JSON.parse(line);
      } catch {
        continue;
      }
      if (message.id === undefined || message.id === null) continue;
      const waiter = this.pending.get(message.id);
      if (!waiter) continue;
      this.pending.delete(message.id);
      if (message.error) waiter.reject(new Error(String(message.error.message || "app server request failed")));
      else waiter.resolve(message.result);
    }
  }

  request(method, params) {
    const id = this.nextID++;
    this.methods.push(method);
    return new Promise((resolve, reject) => {
      this.pending.set(id, { resolve, reject });
      this.child.stdin.write(`${JSON.stringify({ id, method, params })}\n`);
    });
  }

  notify(method) {
    this.methods.push(method);
    this.child.stdin.write(`${JSON.stringify({ method })}\n`);
  }

  async finish() {
    if (!this.child.stdin.destroyed) this.child.stdin.end();
    const code = await this.closed;
    if (code !== 0) throw new Error("app server metadata probe failed");
  }

  async stop() {
    this.terminate();
    await this.closed;
  }

  terminate() {
    if (this.child.exitCode !== null || this.child.signalCode !== null) return;
    this.child.kill("SIGTERM");
    if (!this.forceTimer) this.forceTimer = setTimeout(() => this.child.kill("SIGKILL"), 1_000);
  }
}

async function inspectAndDisableSkills(options) {
  const { binPath, env, cwd, validateInitialConfig, validateInitialCatalog, timeoutMs = 10_000 } = options;
  const session = new AppServerSession(binPath, env, cwd, timeoutMs);
  try {
    await session.request("initialize", { clientInfo: { name: "dawn-clean-profile", version: "1" } });
    session.notify("initialized");
    const initialConfig = await session.request("config/read", { cwd, includeLayers: true });
    validateInitialConfig(initialConfig);
    const initialCatalog = await session.request("skills/list", { cwds: [cwd], forceReload: true });
    validateInitialCatalog(initialCatalog);
    const entry = initialCatalog && Array.isArray(initialCatalog.data) ? initialCatalog.data[0] : undefined;
    const skills = entry && Array.isArray(entry.skills) ? entry.skills : [];
    const writeResults = [];
    for (const skill of skills) {
      writeResults.push(await session.request("skills/config/write", { path: skill.path, enabled: false }));
    }
    const finalCatalog = await session.request("skills/list", { cwds: [cwd], forceReload: true });
    const finalConfig = await session.request("config/read", { cwd, includeLayers: true });
    await session.finish();
    return { initialCatalog, finalCatalog, initialConfig, finalConfig, writeResults, methods: session.methods };
  } catch (error) {
    await session.stop();
    throw error;
  }
}

module.exports = { inspectAndDisableSkills };
