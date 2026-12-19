#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
BIN_DIR="${ROOT_DIR}/bin"
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.25.4}"

mkdir -p "${BIN_DIR}"

echo "Building CLI binary..."
"${ROOT_DIR}/scripts/build-dawn.sh" --output "${BIN_DIR}/dawn"

echo "Build complete:"
echo "  ${BIN_DIR}/dawn"
