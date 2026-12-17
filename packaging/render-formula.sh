#!/usr/bin/env bash
# Renders the Homebrew formula for a release on stdout.
# Usage: render-formula.sh <tag, e.g. v1.2.3> <checksums.txt>
set -euo pipefail

tag=${1:?usage: render-formula.sh <tag> <checksums.txt>}
sums=${2:?usage: render-formula.sh <tag> <checksums.txt>}

if [[ ! $tag =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "refusing: '$tag' is not a plain release version (vX.Y.Z)" >&2
  exit 1
fi

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
out=$(<"$here/prq.rb.tmpl")
out=${out//@VERSION@/${tag#v}}

for target in darwin_arm64 darwin_amd64 linux_arm64 linux_amd64; do
  sha=$(awk -v f="prq_${target}.tar.gz" '$2 == f { print $1 }' "$sums")
  if [[ ! $sha =~ ^[0-9a-f]{64}$ ]]; then
    echo "no valid checksum for prq_${target}.tar.gz in $sums" >&2
    exit 1
  fi
  key=SHA_$(tr '[:lower:]' '[:upper:]' <<<"$target")
  out=${out//@${key}@/$sha}
done

printf '%s\n' "$out"
