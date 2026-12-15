#!/usr/bin/env bash
# 三平台交叉编译脚本
# 用法: scripts/build-all.sh
set -euo pipefail

cd "$(dirname "$0")/.."
ROOT="$(pwd)"
VERSION="${VERSION:-0.1.0-dev}"
LDFLAGS="-s -w"
BIN="cuotiben"

echo "==> [1/2] 构建前端"
cd "$ROOT/frontend"
npm install --silent
npm run build

echo "==> [2/2] 交叉编译后端（三平台）"
mkdir -p "$ROOT/dist"
cd "$ROOT/backend"

build() {
  local goos="$1" goarch="$2" ext="$3"
  local out="$ROOT/dist/${BIN}-${goos}-${goarch}${ext}"
  echo "    -> ${goos}/${goarch} : ${out#$ROOT/}"
  CGO_ENABLED=0 GOOS="$goos" GOARCH="$goarch" \
    go build -ldflags "$LDFLAGS" -o "$out" ./cmd/cuotiben
}

build darwin  arm64 ""
build darwin  amd64 ""
build linux   amd64 ""
build windows amd64 ".exe"

echo "==> 完成，产物:"
ls -lh "$ROOT/dist/"
