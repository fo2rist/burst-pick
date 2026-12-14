#!/bin/sh
set -eu
cd "$(dirname "$0")"
mkdir -p .build
build_stage=$(mktemp -d .build/build.XXXXXX)
trap 'rm -rf "$build_stage"' EXIT HUP INT TERM
export GOCACHE="${TMPDIR:-/tmp}/burstpick-go-cache"
swiftc -O -module-cache-path "${TMPDIR:-/tmp}/burstpick-swift-cache" native/main.swift -o "$build_stage/helper"
mv -f "$build_stage/helper" native/helper
go build -trimpath -ldflags='-s -w' -o "$build_stage/burstpick" .
mv -f "$build_stage/burstpick" ./burstpick
echo "Built $(pwd)/burstpick"
