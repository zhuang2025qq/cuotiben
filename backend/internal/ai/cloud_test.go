package ai

import (
	"strings"
	"testing"
)

// TestRepairJSONLatexEscapes 验证 AI 输出中未双写 LaTeX 转义的修复。
func TestRepairJSONLatexEscapes(t *testing.T) {
	cases := []struct{ name, in, want string }{
		// \frac 未双写：\f 是合法 JSON 转义（form feed），须双写修复
		{"frac未双写", `{"s":"$\frac{x}{2}$"}`, `{"s":"$\\frac{x}{2}$"}`},
		// 已双写的合法转义不动
		{"frac已双写", `{"s":"$\\frac{x}{2}$"}`, `{"s":"$\\frac{x}{2}$"}`},
		// \times 的 \t、\beta 的 \b、\right 的 \r 同理
		{"times", `{"s":"8\times 9"}`, `{"s":"8\\times 9"}`},
		{"beta与right", `{"s":"\beta+\rho"}`, `{"s":"\\beta+\\rho"}`},
		// 真换行 \n 不动
		{"真换行", `{"s":"第一行\n第二行"}`, `{"s":"第一行\n第二行"}`},
		// \" \/ 等其它转义不动
		{"引号转义", `{"s":"a\"b"}`, `{"s":"a\"b"}`},
		// \uXXXX unicode 转义不动
		{"unicode转义", `{"s":"\u4e2d"}`, `{"s":"\u4e2d"}`},
		// \n 后跟字母（可能是 \neq）保守不修
		{"neq不修", `{"s":"a\nb"}`, `{"s":"a\nb"}`},
		// 字符串内裸换行（非法 JSON）→ 转义为 \n
		{"裸换行", "{\"s\":\"第一行\n第二行\"}", `{"s":"第一行\n第二行"}`},
		{"裸CRLF", "{\"s\":\"a\r\nb\"}", `{"s":"a\nb"}`},
		// 裸 TAB 后跟字母（\times 残留）→ 双写恢复 LaTeX；后不跟字母 → JSON 转义
		{"裸tab字母", "{\"s\":\"8\times9\"}", `{"s":"8\\times9"}`},
		{"裸tab缩进", "{\"s\":\"a\tb\"}", `{"s":"a\tb"}`},
	}
	for _, c := range cases {
		got := repairJSONLatexEscapes(c.in)
		if got != c.want {
			t.Errorf("%s:\n  in:  %s\n  got: %s\n  want:%s", c.name, c.in, got, c.want)
		}
	}
}

// TestParseGenerateResultWithLatex 端到端：AI 原始输出（含未双写 LaTeX）解析后公式完好。
func TestParseGenerateResultWithLatex(t *testing.T) {
	// 模拟智谱真实返回：\frac 未双写（\f 会被吃成 form feed），
	// \[ \] 也未双写（JSON 非法转义，标准解析直接报错）
	content := "```json\n{\"questions\":[{\"question_type\":\"numeric\",\"difficulty\":\"basic\",\"stem\":\"求 $\\frac{x-12}{8}$ 的值\",\"answer\":\"3\",\"solution\":\"\\[x = 148\\] 所以 x=148\"}]}\n```"
	result, err := parseGenerateResult(content)
	if err != nil {
		t.Fatalf("解析失败: %v", err)
	}
	if len(result.Questions) != 1 {
		t.Fatalf("应解析出 1 题，得到 %d", len(result.Questions))
	}
	q := result.Questions[0]
	if !strings.Contains(q.Stem, `\frac{x-12}{8}`) {
		t.Errorf("stem 中 \\frac 应完好，实际: %q", q.Stem)
	}
	if !strings.Contains(q.Solution, `\[x = 148\]`) {
		t.Errorf("solution 中 \\[ \\] 应保留原样，实际: %q", q.Solution)
	}
	// 验证标准 JSON 解码无 form feed 残留
	if strings.ContainsRune(q.Stem, '\x0c') || strings.ContainsRune(q.Solution, '\x0c') {
		t.Errorf("文本中不应残留 form feed 控制字符")
	}
}

// TestParseGenerateResultRawNewline 端到端：AI 在字符串值里输出裸换行（非法 JSON）。
func TestParseGenerateResultRawNewline(t *testing.T) {
	// stem 里有真实裸换行（AI 想多行显示）
	content := "{\n  \"questions\": [\n    {\n      \"question_type\": \"numeric\",\n      \"difficulty\": \"basic\",\n      \"stem\": \"第一行：设 x 个班级\n第二行：列方程\",\n      \"answer\": \"3\",\n      \"solution\": \"解：见下\"\n    }\n  ]\n}"
	result, err := parseGenerateResult(content)
	if err != nil {
		t.Fatalf("含裸换行的输出应可解析: %v", err)
	}
	if len(result.Questions) != 1 || !strings.Contains(result.Questions[0].Stem, "第一行：设 x 个班级\n第二行：列方程") {
		t.Errorf("裸换行应解码为真实换行，实际: %q", result.Questions[0].Stem)
	}
}
