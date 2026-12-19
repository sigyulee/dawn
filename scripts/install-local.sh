#!/usr/bin/env bash
set -euo pipefail

SOURCE_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
DAWN_BIN_DIR="${DAWN_INSTALL_DIR:-${HOME}/.local/bin}"
DAWN_SOURCE_BINARY="${SOURCE_ROOT}/bin/dawn"

bash "${SOURCE_ROOT}/scripts/build-dawn.sh" --output "${DAWN_SOURCE_BINARY}"
mkdir -p "${DAWN_BIN_DIR}"
install -m 755 "${DAWN_SOURCE_BINARY}" "${DAWN_BIN_DIR}/dawn"
printf 'Installed Dawn at %s/dawn\nRun dawn to open the setup wizard.\n' "${DAWN_BIN_DIR}"
