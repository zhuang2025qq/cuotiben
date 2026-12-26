// Package pdftext 提取 PDF 纯文本。
// 解析质量靠现成引擎，不在 Go 里自研 PDF 解析：
//  1. 随安装包分发的辅助程序 pdf-extract（PyInstaller 打包的 pypdfium2 提取器）；
//  2. 环境变量 CUOTIBEN_PDF_EXTRACTOR 指定的可执行文件；
//  3. 系统 python3 + 内置脚本（需要已安装 pypdfium2 或 pypdf）。
//
// 找不到可用提取器或解析失败时返回错误，由调用方降级（只保留标题）。
package pdftext

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// defaultTimeout 单份 PDF 解析超时（教材 PDF 页数多，留足时间）。
const defaultTimeout = 90 * time.Second

// Extract 从 PDF 字节流提取纯文本。ctx 未设截止时间时使用默认 90 秒超时。
func Extract(ctx context.Context, pdf []byte) (string, error) {
	if len(pdf) == 0 {
		return "", errors.New("PDF 内容为空")
	}
	if !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		return "", errors.New("输入不是有效的 PDF 文件")
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}

	var errs []string
	for _, helper := range helperCandidates() {
		text, err := runHelper(ctx, helper, pdf)
		if err == nil {
			return text, nil
		}
		errs = append(errs, fmt.Sprintf("%s: %v", helper, err))
	}
	if text, err := runPythonFallback(ctx, pdf); err == nil {
		return text, nil
	} else {
		errs = append(errs, fmt.Sprintf("python 兜底: %v", err))
	}
	return "", fmt.Errorf("PDF 文本提取失败（%s）", strings.Join(errs, "；"))
}

// helperCandidates 按优先级列出可能的辅助程序路径。
func helperCandidates() []string {
	name := "pdf-extract"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	var out []string
	if env := strings.TrimSpace(os.Getenv("CUOTIBEN_PDF_EXTRACTOR")); env != "" {
		out = append(out, env)
		return out
	}
	if exe, err := os.Executable(); err == nil {
		out = append(out, filepath.Join(filepath.Dir(exe), name))
	}
	if p, err := exec.LookPath(name); err == nil {
		out = append(out, p)
	}
	return out
}

// runHelper 调用辅助程序：PDF 从 stdin 输入，纯文本从 stdout 输出。
func runHelper(ctx context.Context, bin string, pdf []byte) (string, error) {
	info, err := os.Stat(bin)
	if err != nil || info.IsDir() {
		return "", errors.New("未找到可执行文件")
	}
	cmd := exec.CommandContext(ctx, bin)
	cmd.Stdin = bytes.NewReader(pdf)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg != "" {
			return "", fmt.Errorf("%v（%s）", err, msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// runPythonFallback 用系统 python + 内置脚本提取（需要 pypdfium2 或 pypdf）。
func runPythonFallback(ctx context.Context, pdf []byte) (string, error) {
	py := findPython()
	if py == "" {
		return "", errors.New("未找到 python3 / python")
	}
	tmp, err := os.CreateTemp("", "cuotiben-pdf-*.pdf")
	if err != nil {
		return "", fmt.Errorf("创建临时文件失败: %w", err)
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(pdf); err != nil {
		tmp.Close()
		return "", fmt.Errorf("写入临时文件失败: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	cmd := exec.CommandContext(ctx, py, "-c", pythonScript, tmpName)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	hideWindow(cmd)
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if len(msg) > 300 {
			msg = msg[:300]
		}
		if msg != "" {
			return "", fmt.Errorf("%v（%s）", err, msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// findPython 查找可用的 Python 解释器。
func findPython() string {
	candidates := []string{"python3"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "py", "python3"}
	}
	for _, name := range candidates {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// pythonScript 与 tools/pdf-extract/extract.py 行为一致（读文件路径，输出 UTF-8 文本）。
const pythonScript = `
import sys
path = sys.argv[1]
data = open(path, "rb").read()
def via_pypdfium2():
    import pypdfium2 as pdfium
    doc = pdfium.PdfDocument(data)
    parts = []
    try:
        for i in range(len(doc)):
            page = doc[i]
            tp = page.get_textpage()
            parts.append(tp.get_text_range() or "")
            tp.close()
            page.close()
    finally:
        doc.close()
    return "\n".join(parts)
def via_pypdf():
    import io
    from pypdf import PdfReader
    reader = PdfReader(io.BytesIO(data))
    return "\n".join((p.extract_text() or "") for p in reader.pages)
errors = []
for fn in (via_pypdfium2, via_pypdf):
    try:
        text = fn()
        break
    except ImportError as e:
        errors.append("%s 缺少依赖(%s)" % (fn.__name__, e))
    except Exception as e:
        errors.append("%s 失败(%s)" % (fn.__name__, e))
else:
    sys.stderr.write("PDF 解析失败: " + "; ".join(errors))
    sys.exit(1)
sys.stdout.buffer.write((text or "")[:8000000].encode("utf-8"))
`
