package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// CloudConfig 云端 Provider 配置（OpenAI 兼容）。
type CloudConfig struct {
	BaseURL    string `json:"base_url"`    // 如 https://api.openai.com/v1
	APIKey     string `json:"api_key"`     // 明文存本地 SQLite，P4 升级 AES 加密
	Model      string `json:"model"`       // 如 gpt-4o
	TimeoutSec int    `json:"timeout_sec"` // 默认 60
	MaxRetries int    `json:"max_retries"` // 默认 1
}

func (c *CloudConfig) normalize() {
	if c.BaseURL == "" {
		c.BaseURL = "https://api.openai.com/v1"
	}
	c.BaseURL = strings.TrimRight(strings.TrimSpace(c.BaseURL), "/")
	// 兼容用户粘贴完整 endpoint（含 /chat/completions）
	if strings.HasSuffix(c.BaseURL, "/chat/completions") {
		c.BaseURL = strings.TrimSuffix(c.BaseURL, "/chat/completions")
	}
	if c.Model == "" {
		c.Model = "gpt-4o"
	}
	if c.TimeoutSec <= 0 {
		c.TimeoutSec = 60
	}
	if c.MaxRetries < 0 {
		c.MaxRetries = 0
	}
}

// ErrNotConfigured AI 未配置。
var ErrNotConfigured = errors.New("AI 尚未配置，请先在设置页填写 Base URL / API Key / 模型名")

// ErrEmptyAPIKey API Key 为空。
var ErrEmptyAPIKey = errors.New("API Key 不能为空")

// CloudProvider OpenAI 兼容多模态实现。
type CloudProvider struct {
	cfg       CloudConfig
	client    *http.Client
	genClient *http.Client // 生成任务专用（长输出，超时更宽）
}

// NewCloudProvider 创建云端 Provider。
func NewCloudProvider(cfg CloudConfig) (*CloudProvider, error) {
	cfg.normalize()
	if cfg.APIKey == "" {
		return nil, ErrEmptyAPIKey
	}
	genTimeout := cfg.TimeoutSec
	if genTimeout < 150 { // 生成 3-6 道完整题目（含解答）输出量大，至少给 150s
		genTimeout = 150
	}
	return &CloudProvider{
		cfg: cfg,
		client: &http.Client{
			Timeout: time.Duration(cfg.TimeoutSec) * time.Second,
		},
		genClient: &http.Client{
			Timeout: time.Duration(genTimeout) * time.Second,
		},
	}, nil
}

func (p *CloudProvider) Name() string { return "cloud" }

// Extract 调用多模态接口提取错题结构。
func (p *CloudProvider) Extract(ctx context.Context, req ExtractRequest) (*ExtractResult, error) {
	prompt, err := BuildExtractPrompt(req.Subject, req.Grade)
	if err != nil {
		return nil, err
	}

	b64 := base64.StdEncoding.EncodeToString(req.ImageJPEG)
	payload := map[string]any{
		"model": p.cfg.Model,
		"messages": []map[string]any{
			{
				"role":    "system",
				"content": prompt, // 纯文本 system 消息（OpenAI 标准，兼容智谱等严格实现）
			},
			{
				"role": "user",
				"content": []map[string]any{
					{
						"type": "image_url",
						"image_url": map[string]any{
							"url":    "data:image/jpeg;base64," + b64,
							"detail": "high",
						},
					},
					{
						"type": "text",
						"text": "请提取这张错题图片的结构化信息。",
					},
				},
			},
		},
		"temperature": 0.2,
	}

	body, _ := json.Marshal(payload)

	var lastErr error
	attempts := 1 + p.cfg.MaxRetries
	for i := 0; i < attempts; i++ {
		content, usage, uerr := p.doChat(ctx, body)
		if uerr == nil {
			result, perr := parseExtractResult(content)
			if perr != nil {
				return nil, fmt.Errorf("解析 AI 返回失败: %w（原始输出前200字符: %s）", perr, truncate(content, 200))
			}
			result.Usage = usage
			return result, nil
		}
		lastErr = uerr
		// 4xx（认证/参数错误）不重试
		var he *httpError
		if errors.As(uerr, &he) && he.StatusCode >= 400 && he.StatusCode < 500 && he.StatusCode != 429 {
			return nil, uerr
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil, fmt.Errorf("AI 调用失败（已重试）: %w", lastErr)
}

type httpError struct {
	StatusCode int
	Body       string
}

// Diagnose 调用文本接口分析错题根因（A2）。
func (p *CloudProvider) Diagnose(ctx context.Context, req DiagnoseRequest) (*DiagnoseResult, error) {
	prompt, err := BuildDiagnosePrompt(diagnosePromptData{
		SubjectName:   SubjectName(req.Subject),
		Grade:         req.Grade,
		QuestionType:  req.QuestionType,
		Stem:          req.Stem,
		StudentAnswer: req.StudentAnswer,
		CorrectAnswer: req.CorrectAnswer,
		Solution:      req.Solution,
		Topics:        req.Topics,
		Profile:       req.Profile,
		Reference:     req.Reference,
	})
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"model": p.cfg.Model,
		"messages": []map[string]any{
			{
				"role":    "system",
				"content": prompt,
			},
			{
				"role":    "user",
				"content": "请分析这道题的错误原因。",
			},
		},
		"temperature": 0.3,
	}

	body, _ := json.Marshal(payload)

	var lastErr error
	attempts := 1 + p.cfg.MaxRetries
	for i := 0; i < attempts; i++ {
		content, usage, uerr := p.doChat(ctx, body)
		if uerr == nil {
			result, perr := parseDiagnoseResult(content)
			if perr != nil {
				return nil, fmt.Errorf("解析 AI 诊断结果失败: %w（原始输出前200字符: %s）", perr, truncate(content, 200))
			}
			result.Usage = usage
			return result, nil
		}
		lastErr = uerr
		var he *httpError
		if errors.As(uerr, &he) && he.StatusCode >= 400 && he.StatusCode < 500 && he.StatusCode != 429 {
			return nil, uerr
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil, fmt.Errorf("AI 调用失败（已重试）: %w", lastErr)
}

// Generate 生成同类变式训练题（A3，纯文本）。
func (p *CloudProvider) Generate(ctx context.Context, req GenerateRequest) (*GenerateResult, error) {
	prompt, err := BuildGeneratePrompt(generatePromptData{
		SubjectName:      SubjectName(req.Subject),
		Count:            req.Count,
		Stem:             req.Stem,
		QuestionType:     req.QuestionType,
		Difficulty:       req.Difficulty,
		StudentAnswer:    req.StudentAnswer,
		TopicNames:       req.TopicNames,
		ErrorCategories:  req.ErrorCategories,
		TopicName:        req.TopicName,
		Grade:            req.Grade,
		TopicDescription: req.TopicDescription,
		MasteryCriteria:  req.MasteryCriteria,
	})
	if err != nil {
		return nil, err
	}

	payload := map[string]any{
		"model": p.cfg.Model,
		"messages": []map[string]any{
			{
				"role":    "system",
				"content": prompt,
			},
			{
				"role":    "user",
				"content": "请按要求生成题目。",
			},
		},
		"temperature": 0.7, // 生成任务需要一定发散性
	}
	body, _ := json.Marshal(payload)

	var lastErr error
	attempts := 1 + p.cfg.MaxRetries
	for i := 0; i < attempts; i++ {
		content, usage, uerr := p.doChatWith(ctx, p.genClient, body)
		if uerr == nil {
			result, perr := parseGenerateResult(content)
			if perr != nil {
				return nil, fmt.Errorf("解析 AI 生成结果失败: %w（原始输出前200字符: %s）", perr, truncate(content, 200))
			}
			result.Usage = usage
			return result, nil
		}
		lastErr = uerr
		var he *httpError
		if errors.As(uerr, &he) && he.StatusCode >= 400 && he.StatusCode < 500 && he.StatusCode != 429 {
			return nil, uerr
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil, fmt.Errorf("AI 调用失败（已重试）: %w", lastErr)
}

// TeacherChat 数学老师答疑（苏格拉底式多轮引导，纯文本对话）。
func (p *CloudProvider) TeacherChat(ctx context.Context, req TeacherChatRequest) (*TeacherChatResult, error) {
	// 防御：末条必须是 user 消息（智谱等接口要求至少一条 user，否则 400；
	// 同时保证 AI 能收到本轮提问，暴露调用方漏传问题）
	if len(req.History) == 0 || req.History[len(req.History)-1].Role != "user" {
		return nil, errors.New("答疑请求缺少当前提问（消息序列应以 user 消息结尾）")
	}
	prompt, err := BuildTeacherChatPrompt(teacherChatPromptData{
		SubjectName: SubjectName(req.Subject),
		GradeHint:   GradeHint(req.Grade),
		Context:     req.Context,
		Profile:     req.Profile,
		Reference:   req.Reference,
	})
	if err != nil {
		return nil, err
	}

	messages := make([]map[string]any, 0, len(req.History)+2)
	messages = append(messages, map[string]any{"role": "system", "content": prompt})
	for _, m := range req.History {
		// 只接受合法角色，防御异常数据
		if m.Role != "user" && m.Role != "assistant" {
			continue
		}
		if strings.TrimSpace(m.Content) == "" {
			continue
		}
		messages = append(messages, map[string]any{"role": m.Role, "content": m.Content})
	}

	payload := map[string]any{
		"model":       p.cfg.Model,
		"messages":    messages,
		"temperature": 0.5, // 引导对话需要一定的表达自然度
		// 不设 max_tokens：GLM-4.6v 等推理模型的思考（reasoning）同样消耗该预算，
		// 出题等长思考场景会把小预算耗光导致正文为空；回复长度由提示词约束
	}
	body, _ := json.Marshal(payload)

	var lastErr error
	attempts := 1 + p.cfg.MaxRetries
	for i := 0; i < attempts; i++ {
		content, usage, uerr := p.doChat(ctx, body)
		if uerr == nil {
			content = strings.TrimSpace(content)
			if content == "" {
				return nil, errors.New("AI 返回内容为空")
			}
			return &TeacherChatResult{Content: content, Usage: usage}, nil
		}
		lastErr = uerr
		var he *httpError
		if errors.As(uerr, &he) && he.StatusCode >= 400 && he.StatusCode < 500 && he.StatusCode != 429 {
			return nil, uerr
		}
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil, fmt.Errorf("AI 调用失败（已重试）: %w", lastErr)
}

// parseGenerateResult 解析生成结果 JSON（容错提取）。
func parseGenerateResult(content string) (*GenerateResult, error) {
	raw := extractJSON(content)
	if raw == "" {
		return nil, fmt.Errorf("AI 返回中未找到 JSON 对象")
	}
	var result GenerateResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	// 过滤无题干的坏题
	var valid []*GeneratedQuestion
	for _, q := range result.Questions {
		if q != nil && strings.TrimSpace(q.Stem) != "" && strings.TrimSpace(q.Answer) != "" {
			valid = append(valid, q)
		}
	}
	if len(valid) == 0 {
		return nil, fmt.Errorf("生成结果为空或全部无效")
	}
	result.Questions = valid
	return &result, nil
}

// parseDiagnoseResult 解析诊断 JSON（复用 extractJSON 容错提取）。
func parseDiagnoseResult(content string) (*DiagnoseResult, error) {
	raw := extractJSON(content)
	if raw == "" {
		return nil, fmt.Errorf("AI 返回中未找到 JSON 对象")
	}
	var result DiagnoseResult
	if err := json.Unmarshal([]byte(raw), &result); err != nil {
		return nil, err
	}
	if len(result.ErrorCategories) == 0 && result.RootCause == "" {
		return nil, fmt.Errorf("诊断结果为空")
	}
	return &result, nil
}

func (e *httpError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, truncate(e.Body, 300))
}

// doChat 执行一次 chat/completions 调用，返回 content 文本与 token 用量。
func (p *CloudProvider) doChat(ctx context.Context, body []byte) (string, Usage, error) {
	return p.doChatWith(ctx, p.client, body)
}

// doChatWith 用指定 client 执行 chat/completions 调用（生成任务用长超时 genClient）。
func (p *CloudProvider) doChatWith(ctx context.Context, client *http.Client, body []byte) (string, Usage, error) {
	url := p.cfg.BaseURL + "/chat/completions"
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", Usage{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+p.cfg.APIKey)

	resp, err := client.Do(httpReq)
	if err != nil {
		return "", Usage{}, err
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return "", Usage{}, err
	}
	if resp.StatusCode != http.StatusOK {
		return "", Usage{}, &httpError{StatusCode: resp.StatusCode, Body: string(respBody)}
	}

	var chatResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
		Usage *struct {
			PromptTokens     int `json:"prompt_tokens"`
			CompletionTokens int `json:"completion_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(respBody, &chatResp); err != nil {
		return "", Usage{}, fmt.Errorf("解析响应 JSON 失败: %w", err)
	}
	if chatResp.Error != nil {
		return "", Usage{}, fmt.Errorf("API 错误: %s", chatResp.Error.Message)
	}
	if len(chatResp.Choices) == 0 {
		return "", Usage{}, errors.New("API 返回 choices 为空")
	}
	var usage Usage
	if chatResp.Usage != nil {
		usage = Usage{
			PromptTokens:     chatResp.Usage.PromptTokens,
			CompletionTokens: chatResp.Usage.CompletionTokens,
			Model:            p.cfg.Model,
		}
	}
	return chatResp.Choices[0].Message.Content, usage, nil
}

// TestConnectivity 发送最小文本请求测试连通性。
func (p *CloudProvider) TestConnectivity(ctx context.Context) error {
	payload := map[string]any{
		"model": p.cfg.Model,
		"messages": []map[string]any{
			{"role": "user", "content": "回复 ok"},
		},
		"max_tokens": 8,
	}
	body, _ := json.Marshal(payload)
	_, _, err := p.doChat(ctx, body)
	return err
}

// parseExtractResult 从模型输出中提取 JSON 并解析。
func parseExtractResult(content string) (*ExtractResult, error) {
	jsonStr := extractJSON(content)
	if jsonStr == "" {
		return nil, errors.New("输出中未找到 JSON")
	}
	var result ExtractResult
	if err := json.Unmarshal([]byte(jsonStr), &result); err != nil {
		return nil, err
	}
	if strings.TrimSpace(result.Stem) == "" && !result.MultiQuestion {
		return nil, errors.New("题干为空")
	}
	return &result, nil
}

// extractJSON 容错提取 JSON 对象文本：剥离 markdown 代码块，截取首个 { 至末个 }。
func extractJSON(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "```json", "")
	s = strings.ReplaceAll(s, "```JSON", "")
	s = strings.ReplaceAll(s, "```", "")
	s = strings.TrimSpace(s)
	start := strings.Index(s, "{")
	end := strings.LastIndex(s, "}")
	if start < 0 || end <= start {
		return ""
	}
	return repairJSONLatexEscapes(s[start : end+1])
}

// repairJSONLatexEscapes 修复 AI 输出 JSON 中的常见格式错误（模型常犯）：
//  1. 字符串值写 "$\frac{...}$" 而非 "$\\frac{...}$"——其中 \f \t \b \r 是合法 JSON
//     转义符（form feed / tab / backspace / CR），标准解析会静默把 "\frac" 变成
//     "\x0C + rac" 等损坏文本；对紧跟字母的单写 \f/\t/\b/\r 双写恢复原意。
//  2. "\[" "\]" "\(" "\)" 等是 JSON 非法转义，标准解析直接报错；双写使其可解析。
//  3. 字符串值内含裸换行/回车（未转义的 LF/CR）是非法 JSON；转为 \n \r 转义。
//  4. 字符串值内的裸 TAB：后跟字母的按 LaTeX 命令双写（\times 残留），否则转义为 \t。
//
// \n 后跟字母不修（真实换行常见，误伤代价大于 \neq 类罕见命令）；\uXXXX 合法 unicode 不修。
func repairJSONLatexEscapes(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	inString := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if !inString {
			if c == '"' {
				inString = true
			}
			b.WriteByte(c)
			continue
		}
		// 字符串内
		switch {
		case c == '"':
			inString = false
			b.WriteByte(c)
		case c == '\\':
			if i+1 >= len(raw) {
				b.WriteString(`\\`)
				continue
			}
			next := raw[i+1]
			// 已双写的 \\ 原样保留
			if next == '\\' {
				b.WriteString(`\\`)
				i++
				continue
			}
			// 单写 \f \t \b \r 且后跟字母 → 判定为 LaTeX 命令，双写修复
			if (next == 'f' || next == 't' || next == 'b' || next == 'r') &&
				i+2 < len(raw) && isASCIILetter(raw[i+2]) {
				b.WriteString(`\\`)
				b.WriteByte(next)
				i++
				continue
			}
			// 合法 JSON 转义原样保留：\" \/ \n 及后不跟字母的 \f \t \b \r
			if next == '"' || next == '/' || next == 'n' ||
				next == 'f' || next == 't' || next == 'b' || next == 'r' {
				b.WriteByte('\\')
				b.WriteByte(next)
				i++
				continue
			}
			// \uXXXX 合法 unicode 转义原样保留
			if next == 'u' && i+5 < len(raw) && isHex(raw[i+2]) && isHex(raw[i+3]) && isHex(raw[i+4]) && isHex(raw[i+5]) {
				b.WriteByte('\\')
				b.WriteByte('u')
				b.WriteString(raw[i+2 : i+6])
				i += 5
				continue
			}
			// 其余均为非法转义（\[ \] \( \) \% \{ 等 LaTeX 常用），双写使其合法可解析
			b.WriteString(`\\`)
			b.WriteByte(next)
			i++
		case c == '\n':
			b.WriteString(`\n`) // 裸换行 → JSON 转义
		case c == '\r':
			if i+1 < len(raw) && raw[i+1] == '\n' {
				i++ // CRLF 合并为一个换行
			}
			b.WriteString(`\n`)
		case c == '\t':
			// 裸 TAB：后随已知 LaTeX t-命令残留（\times/\theta/\text… 被吃掉 "\t"）
			// 时双写恢复；其余按普通 TAB 做 JSON 转义
			if matchLatexTRemnant(raw[i+1:]) {
				b.WriteString(`\\t`)
			} else {
				b.WriteString(`\t`)
			}
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func isASCIILetter(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

// latexTRemnants 常见以 t 开头的 LaTeX 命令（其 "\t" 前缀会被 JSON 转义吃掉反斜杠），
// 表中存命令去掉首字母后的剩余部分（\times → "imes"、\theta → "heta"）。
var latexTRemnants = []string{"imes", "heta", "ext", "ilde", "frac", "riangle", "an", "au", "o"}

// matchLatexTRemnant 判断裸 TAB 后的内容是否为某 t-命令被吃掉 "\t" 后的残留。
func matchLatexTRemnant(rest string) bool {
	if rest == "" {
		return false
	}
	for _, rem := range latexTRemnants {
		if len(rest) >= len(rem) && strings.EqualFold(rest[:len(rem)], rem) {
			return true
		}
	}
	return false
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// RequestHash 计算图片请求哈希（用于日志去重标识）。
func RequestHash(image []byte) string {
	h := sha256.Sum256(image)
	return fmt.Sprintf("%x", h[:8])
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
