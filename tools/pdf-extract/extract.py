#!/usr/bin/env python3
# -*- coding: utf-8 -*-
"""从标准输入读取 PDF，提取纯文本写到标准输出。

作为错题本后端（internal/pdftext）的 PDF 文本提取辅助程序：
  - 优先 pypdfium2（Apache-2.0/BSD-3，PDFium 内核，中文/版面表现好）；
  - 回退 pypdf（BSD-3，纯 Python）。
由 scripts/build-pdf-extract.sh 用 PyInstaller 打成单文件可执行程序 pdf-extract。
"""
import sys

MAX_OUTPUT_CHARS = 8_000_000


def via_pypdfium2(data: bytes) -> str:
    import pypdfium2 as pdfium

    doc = pdfium.PdfDocument(data)
    parts = []
    try:
        for i in range(len(doc)):
            page = doc[i]
            textpage = page.get_textpage()
            parts.append(textpage.get_text_range() or "")
            textpage.close()
            page.close()
    finally:
        doc.close()
    return "\n".join(parts)


def via_pypdf(data: bytes) -> str:
    import io

    from pypdf import PdfReader

    reader = PdfReader(io.BytesIO(data))
    return "\n".join((p.extract_text() or "") for p in reader.pages)


def main() -> int:
    data = sys.stdin.buffer.read()
    if not data:
        sys.stderr.write("没有读取到 PDF 数据\n")
        return 1
    if not data.startswith(b"%PDF-"):
        sys.stderr.write("输入不是 PDF 文件\n")
        return 1

    errors = []
    text = None
    for fn in (via_pypdfium2, via_pypdf):
        try:
            text = fn(data)
            break
        except ImportError as exc:
            errors.append(f"{fn.__name__} 缺少依赖({exc})")
        except Exception as exc:  # noqa: BLE001 解析器可能抛任意异常
            errors.append(f"{fn.__name__} 解析失败({exc})")
    if text is None:
        sys.stderr.write("PDF 解析失败: " + "; ".join(errors) + "\n")
        return 1

    sys.stdout.buffer.write((text or "")[:MAX_OUTPUT_CHARS].encode("utf-8"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
