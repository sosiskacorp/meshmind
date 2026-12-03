#!/usr/bin/env bash
set -euo pipefail

echo "Building frontend..."
(cd web && npm ci && npm run build)

mkdir -p dist

build_target() {
  local goos="$1"
  local goarch="$2"
  local out="$3"
  echo "Compiling ${goos}/${goarch} -> ${out}"
  CGO_ENABLED=0 GOOS="${goos}" GOARCH="${goarch}" go build -ldflags="-s -w" -o "${out}" ./cmd/meshmind
}

build_target windows amd64 dist/meshmind-windows-amd64.exe
build_target linux   amd64 dist/meshmind-linux-amd64
build_target darwin  amd64 dist/meshmind-darwin-amd64
build_target darwin  arm64 dist/meshmind-darwin-arm64

echo "All cross-platform binaries ready in ./dist"
