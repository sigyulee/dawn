const EXACT_VERSION = /^\d+\.\d+\.\d+(?:-[0-9A-Za-z.-]+)?$/;

function executionProfile(configInput) {
  return String((configInput || {}).execution_profile || "ordinary").trim();
}

function requireExecutionProfile(configInput) {
  const profile = executionProfile(configInput);
  if (profile !== "ordinary" && profile !== "clean") {
    throw new Error("DAWN_CODEX_PROFILE_UNSUPPORTED: execution_profile must be ordinary or clean");
  }
  return profile;
}

function requestedVersion(configInput) {
  return String((configInput || {}).codex_version || "latest").trim();
}

function observedVersion(value) {
  const line = String(value || "").trim().split(/\r?\n/, 1)[0].trim();
  const match = /^codex-cli\s+([^\s]+)$/.exec(line);
  return (match ? match[1] : line).replace(/^[vV]/, "");
}

function isExactVersion(value) {
  return EXACT_VERSION.test(String(value || "").trim());
}

function requireRequestedVersion(configInput) {
  const profile = requireExecutionProfile(configInput);
  const version = requestedVersion(configInput);
  if (profile === "clean" && !isExactVersion(version)) {
    throw new Error("DAWN_CODEX_CLEAN_VERSION_UNPINNED: clean profile requires an exact numeric Codex version");
  }
  return version;
}

module.exports = { executionProfile, isExactVersion, observedVersion, requestedVersion, requireExecutionProfile, requireRequestedVersion };
