#!/usr/bin/env bash
set -euo pipefail

REPO="${DAWN_RELEASE_REPO:-}"
API_BASE_URL="${DAWN_API_BASE_URL:-https://api.github.com}"
DOWNLOAD_BASE_URL="${DAWN_DOWNLOAD_BASE_URL:-https://github.com}"
DEFAULT_INSTALL_DIR="${HOME}/.local/bin"
DAWN_HOME="${DAWN_HOME:-${HOME}/.dawn}"
METADATA_PATH="${DAWN_METADATA_PATH:-${DAWN_HOME}/install.json}"

MANAGED_CONFIG_DIRS=(
  "agent-definitions"
  "example-agent-configs"
  "example-eval-configs"
)

fail() {
  echo "error: $*" >&2
  exit 1
}

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || fail "missing required command: $1"
}

require_dir() {
  local path="$1"
  [[ -d "${path}" ]] || fail "release archive is missing required directory: ${path}"
}

install_managed_tree() {
  local src="$1"
  local dest="$2"
  rm -rf "${dest}"
  mkdir -p "$(dirname "${dest}")"
  cp -R "${src}" "${dest}" || fail "install ${dest}"
}

sha256_file() {
  local path="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "${path}" | awk '{print $1}'
    return
  fi
  if command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "${path}" | awk '{print $1}'
    return
  fi
  fail "need sha256sum or shasum"
}

json_escape() {
  printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

resolve_goos() {
  if [[ -n "${DAWN_TARGET_OS:-}" ]]; then
    printf '%s' "${DAWN_TARGET_OS}"
    return
  fi
  case "$(uname -s)" in
    Darwin) printf 'darwin' ;;
    Linux) printf 'linux' ;;
    *) fail "unsupported operating system: $(uname -s)" ;;
  esac
}

resolve_goarch() {
  if [[ -n "${DAWN_TARGET_ARCH:-}" ]]; then
    printf '%s' "${DAWN_TARGET_ARCH}"
    return
  fi
  case "$(uname -m)" in
    x86_64|amd64) printf 'amd64' ;;
    arm64|aarch64) printf 'arm64' ;;
    *) fail "unsupported architecture: $(uname -m)" ;;
  esac
}

resolve_latest_stable_tag() {
  local body
  body="$(curl -fsSL -H 'Accept: application/vnd.github+json' "${API_BASE_URL}/repos/${REPO}/releases/latest")" || fail "fetch latest stable release"
  local tag
  tag="$(printf '%s\n' "${body}" | sed -n 's/.*"tag_name"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  [[ -n "${tag}" ]] || fail "could not resolve latest stable release tag"
  printf '%s' "${tag}"
}

resolve_channel() {
  case "$1" in
    *-beta.*) printf 'beta' ;;
    *) printf 'stable' ;;
  esac
}

main() {
  [[ -n "${REPO}" ]] || fail "Set DAWN_RELEASE_REPO to your Dawn release repository, or build locally with scripts/build-dawn.sh."
  need_cmd curl
  need_cmd tar

  local install_dir="${DAWN_INSTALL_DIR:-${DEFAULT_INSTALL_DIR}}"
  [[ -n "${install_dir}" ]] || fail "DAWN_INSTALL_DIR must not be empty"

  local tag="${DAWN_VERSION:-}"
  if [[ -z "${tag}" ]]; then
    tag="$(resolve_latest_stable_tag)"
  fi

  local channel
  channel="$(resolve_channel "${tag}")"
  local goos
  goos="$(resolve_goos)"
  local goarch
  goarch="$(resolve_goarch)"

  local archive_name="dawn_${tag}_${goos}_${goarch}.tar.gz"
  local checksum_name="dawn_${tag}_SHA256SUMS.txt"
  local temp_dir
  temp_dir="$(mktemp -d)"
  trap 'rm -rf "${temp_dir:-}"' EXIT

  local archive_path="${temp_dir}/${archive_name}"
  local checksum_path="${temp_dir}/${checksum_name}"

  echo "Downloading Dawn ${tag} for ${goos}/${goarch}..."
  curl -fsSL "${DOWNLOAD_BASE_URL}/${REPO}/releases/download/${tag}/${archive_name}" -o "${archive_path}" || fail "download ${archive_name}"
  curl -fsSL "${DOWNLOAD_BASE_URL}/${REPO}/releases/download/${tag}/${checksum_name}" -o "${checksum_path}" || fail "download ${checksum_name}"

  local expected
  expected="$(awk -v target="./${archive_name}" '$2 == target { print $1; exit }' "${checksum_path}")"
  [[ -n "${expected}" ]] || fail "checksum for ${archive_name} not found"
  local actual
  actual="$(sha256_file "${archive_path}")"
  [[ "${expected}" == "${actual}" ]] || fail "checksum mismatch for ${archive_name}"

  tar -xzf "${archive_path}" -C "${temp_dir}" || fail "extract ${archive_name}"
  [[ -f "${temp_dir}/dawn" ]] || fail "release archive is missing the dawn binary"
  require_dir "${temp_dir}/configs"
  for rel in "${MANAGED_CONFIG_DIRS[@]}"; do
    require_dir "${temp_dir}/configs/${rel}"
  done

  mkdir -p "${install_dir}" "$(dirname "${METADATA_PATH}")" "${DAWN_HOME}/configs"
  local binary_path="${install_dir}/dawn"
  mv "${temp_dir}/dawn" "${binary_path}" || fail "install dawn to ${binary_path}"
  chmod 0755 "${binary_path}" || fail "chmod ${binary_path}"

  for rel in "${MANAGED_CONFIG_DIRS[@]}"; do
    install_managed_tree "${temp_dir}/configs/${rel}" "${DAWN_HOME}/configs/${rel}"
  done

  cat > "${METADATA_PATH}" <<EOF
{
  "schema_version": 1,
  "installed_via": "official-installer",
  "repo": "$(json_escape "${REPO}")",
  "channel": "$(json_escape "${channel}")",
  "binary_path": "$(json_escape "${binary_path}")",
  "installed_version": "$(json_escape "${tag}")"
}
EOF

  echo "Installed dawn ${tag} to ${binary_path}"
  echo "Installed starter configs to ${DAWN_HOME}/configs"
  if [[ ":${PATH}:" != *":${install_dir}:"* ]]; then
    echo
    echo "Add ${install_dir} to your PATH before using dawn."
  fi
  echo
  echo "Docker must be installed and running before you execute dawn evals."
  echo "Starter quickstart paths:"
  echo "  agent-config: ${DAWN_HOME}/configs/example-agent-configs/codex-unified"
  echo "  eval: ${DAWN_HOME}/configs/example-eval-configs/default.toml"
  echo "Run 'dawn --version' or 'dawn help' to verify the install and 'dawn update' for manual updates."
}

main "$@"
