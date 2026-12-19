const crypto = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");

function repositoryInstructions(cwd, fail) {
  const start = fs.realpathSync(cwd);
  let root = start;
  for (;;) {
    if (fs.existsSync(path.join(root, ".git"))) break;
    const parent = path.dirname(root);
    if (parent === root) {
      root = start;
      break;
    }
    root = parent;
  }
  const names = new Set(["AGENTS.md", "AGENTS.override.md"]);
  const found = [];
  const pending = [root];
  while (pending.length) {
    const dir = pending.pop();
    for (const entry of fs.readdirSync(dir, { withFileTypes: true })) {
      if (entry.name === ".git") continue;
      const entryPath = path.join(dir, entry.name);
      if (entry.isDirectory()) pending.push(entryPath);
      else if (names.has(entry.name)) {
        if (entry.isSymbolicLink()) fail("INSTRUCTION_SYMLINK", "repository instruction symlinks are not eligible for clean mode");
        const content = fs.readFileSync(entryPath);
        found.push({
          path: path.relative(root, entryPath),
          bytes: content.length,
          sha256: crypto.createHash("sha256").update(content).digest("hex"),
        });
      }
    }
  }
  return found.sort((left, right) => left.path.localeCompare(right.path));
}

module.exports = { repositoryInstructions };
