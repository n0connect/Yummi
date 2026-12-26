#!/usr/bin/env bash
# Lints the four Go modules: the whole tree by .golangci.yml, code written since
# the revision named in .golangci.new-code.yml by the stricter rules there.
# `make lint` and CI both run this script.
set -euo pipefail

root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
status=0

for module in . shared orchestrator sandbox-mcp; do
  for config in .golangci.yml .golangci.new-code.yml; do
    echo "[lint] ${module} (${config})"
    (cd "${root}/${module}" && golangci-lint run --config "${root}/${config}") || status=1
  done
done

exit "${status}"
