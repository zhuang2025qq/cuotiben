//go:build !windows

package pdftext

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestExtractWithHelperOverride(t *testing.T) {
	dir := t.TempDir()
	helper := filepath.Join(dir, "fake-extract")
	script := "#!/bin/sh\ncat >/dev/null\nprintf '第一页 分数加法\\n第二页 同分母相加'\n"
	if err := os.WriteFile(helper, []byte(script), 0o755); err != nil {
		t.Fatalf("写入伪提取器: %v", err)
	}
	t.Setenv("CUOTIBEN_PDF_EXTRACTOR", helper)

	text, err := Extract(context.Background(), []byte("%PDF-1.4\nfake"))
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if !strings.Contains(text, "分数加法") || !strings.Contains(text, "同分母相加") {
		t.Fatalf("提取文本错误: %q", text)
	}
}

func TestExtractRejectsNonPDF(t *testing.T) {
	if _, err := Extract(context.Background(), []byte("not a pdf")); err == nil {
		t.Fatal("非 PDF 输入应报错")
	}
	if _, err := Extract(context.Background(), nil); err == nil {
		t.Fatal("空输入应报错")
	}
}

func TestExtractMissingHelperFallsBackAndFails(t *testing.T) {
	t.Setenv("CUOTIBEN_PDF_EXTRACTOR", "/nonexistent/pdf-extract")
	// 屏蔽 PATH 里的 python，让兜底也失败（如果环境里存在 python 且装了解析库则跳过断言）
	t.Setenv("PATH", t.TempDir())
	_, err := Extract(context.Background(), []byte("%PDF-1.4\nfake"))
	if err == nil {
		t.Fatal("无可用提取器时应返回错误")
	}
	if !strings.Contains(err.Error(), "PDF 文本提取失败") {
		t.Fatalf("错误信息应说明提取失败: %v", err)
	}
}
