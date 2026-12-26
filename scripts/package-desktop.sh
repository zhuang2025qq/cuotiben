#!/usr/bin/env bash
# 桌面安装包打包脚本：按目标平台/架构先构建匹配的后端二进制，再调用 electron-builder
# 用法：
#   scripts/package-desktop.sh mac arm64
#   scripts/package-desktop.sh mac amd64
#   scripts/package-desktop.sh win amd64
#   scripts/package-desktop.sh linux amd64
# 输出：desktop/release/
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PLATFORM="${1:-}"
ARCH="${2:-}"
VERSION="${VERSION:-0.1.0-dev}"

if [ -z "$PLATFORM" ] || [ -z "$ARCH" ]; then
  echo "用法: $0 <mac|win|linux> <arm64|amd64>" >&2
  exit 1
fi

case "$PLATFORM" in
  mac)   GOOS="darwin" ;;
  win)   GOOS="windows" ;;
  linux) GOOS="linux" ;;
  *) echo "未知平台: $PLATFORM（支持 mac / win / linux）" >&2; exit 1 ;;
esac

case "$ARCH" in
  arm64) GOARCH="arm64"; EB_ARCH="arm64" ;;
  amd64) GOARCH="amd64"; EB_ARCH="x64" ;;
  *) echo "未知架构: $ARCH（支持 arm64 / amd64）" >&2; exit 1 ;;
esac

echo "==> 构建前端"
cd "$ROOT/frontend"
if [ ! -d node_modules ]; then npm ci --no-audit --no-fund; fi
npm run build

echo "==> 构建 ${GOOS}/${GOARCH} 后端"
VERSION="$VERSION" bash "$ROOT/scripts/build-desktop-server.sh" "$GOOS" "$GOARCH"

echo "==> 构建 PDF 文本提取辅助程序"
# PyInstaller 不能交叉编译：仅当主机架构与目标架构一致时构建，否则跳过（运行时回退系统 Python）
HOST_ARCH="$(uname -m)"
case "$HOST_ARCH" in
  arm64|aarch64) HOST_GOARCH="arm64" ;;
  x86_64|amd64)  HOST_GOARCH="amd64" ;;
  *)             HOST_GOARCH="$HOST_ARCH" ;;
esac
HOST_OS="$(uname -s)"
case "$PLATFORM" in
  mac)   TARGET_HOST_OS="Darwin" ;;
  win)   TARGET_HOST_OS="MINGW" ;;
  linux) TARGET_HOST_OS="Linux" ;;
esac
if [ "$HOST_GOARCH" = "$GOARCH" ] && [[ "$HOST_OS" == *"$TARGET_HOST_OS"* ]]; then
  bash "$ROOT/scripts/build-pdf-extract.sh"
else
  echo "跳过 PDF 辅助程序构建（主机 ${HOST_OS}/${HOST_GOARCH} 与目标 ${PLATFORM}/${GOARCH} 不一致，无法交叉编译）"
  rm -f "$ROOT/desktop/bin/pdf-extract" "$ROOT/desktop/bin/pdf-extract.exe"
fi

echo "==> electron-builder ${PLATFORM} ${EB_ARCH}"
cd "$ROOT/desktop"
if [ ! -d node_modules ]; then npm ci --no-audit --no-fund; fi
case "$PLATFORM" in
  mac)   npx electron-builder --mac --"$EB_ARCH"   --publish never ;;
  win)   npx electron-builder --win nsis --"$EB_ARCH" --publish never ;;
  linux) npx electron-builder --linux AppImage deb --"$EB_ARCH" --publish never ;;
esac

echo "==> 产物："
ls -lh "$ROOT/desktop/release/" | grep -E 'dmg|zip|exe|AppImage|deb' || true
