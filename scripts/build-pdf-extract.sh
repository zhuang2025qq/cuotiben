#!/usr/bin/env bash
# 构建 PDF 文本提取辅助程序（Qt 无关，纯命令行）
# 产物：desktop/bin/pdf-extract（Windows 为 pdf-extract.exe）
# 由 scripts/package-desktop.sh 在 electron-builder 之前调用；
# 也可单独执行用于本地开发验证。
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PY="${PYTHON:-python3}"

case "$(uname -s)" in
  MINGW*|MSYS*|CYGWIN*)
    VENV_BIN="Scripts"
    EXT=".exe"
    ;;
  *)
    VENV_BIN="bin"
    EXT=""
    ;;
esac

if ! command -v "$PY" >/dev/null 2>&1; then
  echo "错误: 未找到 Python（$PY），请安装 Python 3.9+ 后重试" >&2
  exit 1
fi

WORK_DIR="${PDF_EXTRACT_BUILD_DIR:-$ROOT/desktop/bin/pdf-build}"
rm -rf "$WORK_DIR"
mkdir -p "$WORK_DIR"

echo "==> 创建构建虚拟环境"
"$PY" -m venv "$WORK_DIR/venv"
VPY="$WORK_DIR/venv/$VENV_BIN/python${EXT}"
"$VPY" -m pip install --quiet --upgrade pip
echo "==> 安装 pypdfium2 / pypdf / pyinstaller"
"$VPY" -m pip install --quiet -r "$ROOT/tools/pdf-extract/requirements.txt"

echo "==> PyInstaller 打包 pdf-extract"
# pypdfium2 需要把内置的 pdfium 动态库一并收集
"$VPY" -m PyInstaller --noconfirm --clean --onefile \
  --collect-all pypdfium2 \
  --collect-all pypdfium2_raw \
  --distpath "$WORK_DIR/dist" \
  --workpath "$WORK_DIR/build" \
  --specpath "$WORK_DIR" \
  --name pdf-extract \
  "$ROOT/tools/pdf-extract/extract.py"

mkdir -p "$ROOT/desktop/bin"
rm -f "$ROOT/desktop/bin/pdf-extract" "$ROOT/desktop/bin/pdf-extract.exe"
cp "$WORK_DIR/dist/pdf-extract${EXT}" "$ROOT/desktop/bin/pdf-extract${EXT}"
chmod +x "$ROOT/desktop/bin/pdf-extract${EXT}" 2>/dev/null || true
rm -rf "$WORK_DIR"
echo "完成: $ROOT/desktop/bin/pdf-extract${EXT}"
