#!/bin/sh
# Installs (or updates) prq for Linux and macOS: finds your system, downloads the matching release,
# checks its checksum and puts `prq` in ~/.local/bin.
#
#   curl -fsSL https://raw.githubusercontent.com/Hjaltechristensen/prq/main/install.sh | sh
#
# Optional: PRQ_VERSION=v0.1.0 to pick a version, PRQ_INSTALL_DIR=/some/dir to pick the folder.
set -eu

REPO="Hjaltechristensen/prq"
DIR="${PRQ_INSTALL_DIR:-$HOME/.local/bin}"

exe=prq
case "$(uname -s)" in
  Linux)  os=linux ;;   # also WSL
  Darwin) os=darwin ;;
  MINGW*|MSYS*|CYGWIN*)  # Git Bash on Windows
    os=windows; exe=prq.exe
    DIR="${PRQ_INSTALL_DIR:-$HOME/bin}" ;; # Git Bash puts ~/bin on the PATH when it exists
  *) echo "Unsupported system: $(uname -s)." >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64|amd64)  arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  *) echo "Unsupported CPU: $(uname -m)" >&2; exit 1 ;;
esac

name="prq_${os}_${arch}.tar.gz"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $name ..."
viagh=0
if command -v gh >/dev/null 2>&1 && gh auth status >/dev/null 2>&1; then
  viagh=1
  # gh uses your login, so this also works while the repository is private
  gh release download ${PRQ_VERSION:+"$PRQ_VERSION"} -R "$REPO" -p "$name" -p checksums.txt -D "$tmp"
else
  if [ -n "${PRQ_VERSION:-}" ]; then base="https://github.com/$REPO/releases/download/$PRQ_VERSION"
  else base="https://github.com/$REPO/releases/latest/download"; fi
  curl -fsSL -o "$tmp/$name" "$base/$name"
  curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"
fi

echo "Verifying checksum ..."
want="$(grep " $name\$" "$tmp/checksums.txt" | cut -d' ' -f1)"
if command -v sha256sum >/dev/null 2>&1; then got="$(sha256sum "$tmp/$name" | cut -d' ' -f1)"
else got="$(shasum -a 256 "$tmp/$name" | cut -d' ' -f1)"; fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  echo "Checksum mismatch - not installing." >&2
  exit 1
fi

# The checksum only proves the file was not damaged. The build provenance proves who built it:
# GitHub signed that this exact file came out of this repository's release workflow.
if [ "$viagh" = 1 ] && gh attestation --help >/dev/null 2>&1; then
  echo "Verifying build provenance ..."
  if ! gh attestation verify "$tmp/$name" -R "$REPO" >/dev/null 2>&1; then
    echo "Build provenance check failed - not installing." >&2
    exit 1
  fi
else
  echo "Note: build provenance was not checked (needs gh 2.49 or newer, logged in). The checksum was verified." >&2
fi

mkdir "$tmp/unpacked"
tar -xzf "$tmp/$name" -C "$tmp/unpacked"
mkdir -p "$DIR"
if [ "$os" = windows ] && [ -e "$DIR/$exe" ]; then
  # a running prq.exe cannot be overwritten, but it can be renamed out of the way
  mv -f "$DIR/$exe" "$DIR/$exe.old"
fi
install -m 755 "$tmp/unpacked/$exe" "$DIR/$exe"
rm -f "$DIR/$exe.old" 2>/dev/null || true

echo "Installed: $("$DIR/$exe" --version) -> $DIR/$exe"
case ":$PATH:" in
  *":$DIR:"*) ;;
  *) echo "Note: $DIR is not on your PATH. Add this to your shell profile:  export PATH=\"$DIR:\$PATH\"" ;;
esac
command -v gh >/dev/null 2>&1 || echo "Note: prq needs the GitHub CLI (https://cli.github.com/)."
