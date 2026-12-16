#!/usr/bin/env bash
# Source this file (". ./env.sh") to use the self-contained Go toolchain.
# Everything Go reads or writes lives under this directory, so `rm -rf` of it removes it all.
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"

export GOROOT="$ROOT/toolchain/go"
export GOPATH="$ROOT/home/gopath"
export GOMODCACHE="$ROOT/home/gopath/pkg/mod"
export GOCACHE="$ROOT/home/cache/go-build"
export GOENV="$ROOT/home/goenv"
export XDG_CONFIG_HOME="$ROOT/home/config"   # Go telemetry/config would otherwise go to ~/.config
export XDG_CACHE_HOME="$ROOT/home/cache"
export GOTOOLCHAIN=local                     # never auto-download other toolchains
export GOFLAGS=-modcacherw                   # module cache stays deletable without chmod
export PATH="$GOROOT/bin:$PATH"
