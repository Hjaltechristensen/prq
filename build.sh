#!/usr/bin/env bash
# Builds ./prtui from ./src.
# Uses the self-contained toolchain in ./toolchain if it exists (the Raspberry Pi setup),
# otherwise the `go` found on PATH (any other machine).
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
if [ -x "$ROOT/toolchain/go/bin/go" ]; then
  source "$ROOT/env.sh"
elif ! command -v go >/dev/null; then
  echo "Go is not installed. Get it from https://go.dev/dl/ and run this script again." >&2
  exit 1
fi
cd "$ROOT/src"
go build -o "$ROOT/prtui" .
echo "Built $ROOT/prtui"
