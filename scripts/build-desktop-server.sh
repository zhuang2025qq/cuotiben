#!/usr/bin/env bash
# 为当前 Electron 打包平台准备后端可执行文件（desktop/bin/ 下）
# 用法：
#   scripts/build-desktop-server.sh [goos] [goarch]
# 默认按当前主机平台选择；例如在 macOS 上打包 mac 时调用：
#   scripts/build-desktop-server.sh darwin arm64
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
GOOS="${1:-$(go env GOOS)}"
GOARCH="${2:-$(go env GOARCH)}"
VERSION="${VERSION:-0.1.0-dev}"

cd "$ROOT/backend"
mkdir -p "$ROOT/desktop/bin"

EXT=""
if [ "$GOOS" = "windows" ]; then
  EXT=".exe"
fi

# electron 壳按 process.platform 查找固定名：Windows=cuotiben-server.exe，其他=cuotiben-server
NAME="cuotiben-server${EXT}"

# 清掉上次构建遗留的其它平台二进制，避免被 electron-builder 误打进包里
rm -f "$ROOT/desktop/bin/cuotiben-server" "$ROOT/desktop/bin/cuotiben-server.exe"

echo "==> 构建后端 ${GOOS}/${GOARCH} -> desktop/bin/${NAME}"
CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" \
  go build -ldflags "-s -w -X cuotiben/internal/config.Version=${VERSION}" \
  -o "$ROOT/desktop/bin/${NAME}" ./cmd/cuotiben
chmod +x "$ROOT/desktop/bin/${NAME}" 2>/dev/null || true
echo "完成: $ROOT/desktop/bin/${NAME}"
