#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
export GOTOOLCHAIN="${GOTOOLCHAIN:-go1.25.4}"
bash scripts/prepare-embedded-agent-server.sh

packages=(
  ./cli/...
  ./agent-server/...
  ./runner/runner-core/...
  ./runner/runner-local/...
  ./agent-server/integration/testdata/fake-agent-server
)
flags=(-count=1)
if [[ "${RACE:-0}" == 1 ]]; then
  flags+=(-race)
fi
go vet "${packages[@]}"
go test "${flags[@]}" "${packages[@]}"
node --test tests/codex/*.test.cjs
