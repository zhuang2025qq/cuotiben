// Package ima 封装腾讯 IMA 云资料库开放接口（OpenAPI）。
// 协议：HTTP POST + JSON，Base https://ima.qq.com；
// 鉴权 Header：ima-openapi-clientid / ima-openapi-apikey（凭证在 https://ima.qq.com/agent-interface 申请）。
package ima

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"cuotiben/internal/pdftext"
)

// DefaultBaseURL IMA 开放接口地址。
const DefaultBaseURL = "https://ima.qq.com"

// 知识库搜索翻页控制（控制延迟与调用量）：每页 20 条，最多翻 2 页。
const (
	searchPageLimit = 2
)

// ErrNotConfigured 未配置 Client ID / API Key。
var ErrNotConfigured = errors.New("IMA 未配置（缺少 Client ID 或 API Key）")

// Client IMA 开放接口客户端。
type Client struct {
	baseURL  string
	clientID string
	apiKey   string
	http     *http.Client
}

// NewClient 创建客户端；clientID / apiKey 为空时调用会返回 ErrNotConfigured。
func NewClient(clientID, apiKey string) *Client {
	return &Client{
		baseURL:  DefaultBaseURL,
		clientID: strings.TrimSpace(clientID),
		apiKey:   strings.TrimSpace(apiKey),
		http:     &http.Client{Timeout: 30 * time.Second},
	}
}

// KnowledgeBase 可写入的知识库信息。
type KnowledgeBase struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// SearchItem 知识库搜索命中条目。
type SearchItem struct {
	MediaID          string `json:"media_id"`
	Title            string `json:"title"`
	ParentFolderID   string `json:"parent_folder_id"`
	HighlightContent string `json:"highlight_content"`
	MediaType        int    `json:"media_type"`
}

// 支持的媒体类型与下载上限。
const (
	mediaTypePDF      = 1
	mediaTypeMarkdown = 7
	mediaTypeTXT      = 13

	// maxMediaTextBytes 拉取纯文本正文的最大字节数。
	maxMediaTextBytes = 2 << 20
	// maxPDFBytes 拉取 PDF 原文件的最大字节数（电子教材通常几十 MB）。
	maxPDFBytes = 80 << 20
)

// IsTextMedia 是否为可直接抓取正文的纯文本资料（Markdown / TXT）。
func (it SearchItem) IsTextMedia() bool {
	return it.MediaType == mediaTypeMarkdown || it.MediaType == mediaTypeTXT
}

// IsPDF 是否为 PDF 资料。
func (it SearchItem) IsPDF() bool {
	return it.MediaType == mediaTypePDF
}

// Note 笔记摘要（用于找回已同步的笔记）。
type Note struct {
	NoteID string `json:"note_id"`
	Title  string `json:"title"`
}

// envelope 兼容两种返回包裹：{"code":0,"msg":"","data":{}} 与 {"retcode":0,"errmsg":"","data":{}}。
type envelope struct {
	Code    *int            `json:"code"`
	Msg     string          `json:"msg"`
	Retcode *int            `json:"retcode"`
	Errmsg  string          `json:"errmsg"`
	Data    json.RawMessage `json:"data"`
}

// do 发送一次 POST 请求并解析统一包裹。
func (c *Client) do(ctx context.Context, path string, body, out any) error {
	if c.clientID == "" || c.apiKey == "" {
		return ErrNotConfigured
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("编码请求体: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(raw))
	if err != nil {
		return fmt.Errorf("构造请求: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("ima-openapi-clientid", c.clientID)
	req.Header.Set("ima-openapi-apikey", c.apiKey)

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("请求 IMA 接口失败: %w", err)
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("读取 IMA 响应: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("IMA 接口 HTTP %d: %s", resp.StatusCode, truncate(string(payload), 200))
	}
	var env envelope
	if err := json.Unmarshal(payload, &env); err != nil {
		return fmt.Errorf("解析 IMA 响应失败: %w", err)
	}
	code, msg := 0, ""
	switch {
	case env.Code != nil:
		code, msg = *env.Code, env.Msg
	case env.Retcode != nil:
		code, msg = *env.Retcode, env.Errmsg
	}
	if code != 0 {
		return fmt.Errorf("IMA 接口错误(%d): %s", code, msg)
	}
	if out != nil && len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, out); err != nil {
			return fmt.Errorf("解析 IMA 数据失败: %w", err)
		}
	}
	return nil
}

// rawKB 兼容 id/name 与 kb_id/kb_name 两种字段命名。
type rawKB struct {
	ID     string `json:"id"`
	KBID   string `json:"kb_id"`
	Name   string `json:"name"`
	KBName string `json:"kb_name"`
}

// ListAddableKnowledgeBases 获取当前账号可写入的知识库列表。
func (c *Client) ListAddableKnowledgeBases(ctx context.Context) ([]KnowledgeBase, error) {
	var data struct {
		List []rawKB `json:"addable_knowledge_base_list"`
	}
	if err := c.do(ctx, "/openapi/wiki/v1/get_addable_knowledge_base_list",
		map[string]any{"cursor": "", "limit": 50}, &data); err != nil {
		return nil, err
	}
	out := make([]KnowledgeBase, 0, len(data.List))
	for _, kb := range data.List {
		id := kb.ID
		if id == "" {
			id = kb.KBID
		}
		name := kb.Name
		if name == "" {
			name = kb.KBName
		}
		if id == "" {
			continue
		}
		out = append(out, KnowledgeBase{ID: id, Name: name})
	}
	return out, nil
}

// SearchKnowledge 在知识库中搜索关键词；自动翻页（最多 searchPageLimit 页）。
// 命中条目会带上 platform 返回的 highlight_content 片段。
func (c *Client) SearchKnowledge(ctx context.Context, kbID, query string) ([]SearchItem, error) {
	if strings.TrimSpace(kbID) == "" {
		return nil, errors.New("缺少知识库 ID")
	}
	cursor := ""
	var all []SearchItem
	for page := 0; page < searchPageLimit; page++ {
		var data struct {
			InfoList   []SearchItem `json:"info_list"`
			IsEnd      bool         `json:"is_end"`
			NextCursor string       `json:"next_cursor"`
		}
		if err := c.do(ctx, "/openapi/wiki/v1/search_knowledge", map[string]any{
			"query":             query,
			"cursor":            cursor,
			"knowledge_base_id": kbID,
		}, &data); err != nil {
			return nil, err
		}
		all = append(all, data.InfoList...)
		if data.IsEnd || data.NextCursor == "" {
			break
		}
		cursor = data.NextCursor
	}
	return all, nil
}

// downloadMedia 通过 get_media_info 换取签名地址并下载资料原始内容。
func (c *Client) downloadMedia(ctx context.Context, mediaID string, maxBytes int64) (int, []byte, error) {
	if strings.TrimSpace(mediaID) == "" {
		return 0, nil, errors.New("缺少 media_id")
	}
	var data struct {
		MediaType int `json:"media_type"`
		URLInfo   struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"url_info"`
	}
	if err := c.do(ctx, "/openapi/wiki/v1/get_media_info", map[string]any{"media_id": mediaID}, &data); err != nil {
		return data.MediaType, nil, err
	}
	if data.URLInfo.URL == "" {
		return data.MediaType, nil, errors.New("IMA 未返回下载地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, data.URLInfo.URL, nil)
	if err != nil {
		return data.MediaType, nil, fmt.Errorf("构造下载请求: %w", err)
	}
	for k, v := range data.URLInfo.Headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return data.MediaType, nil, fmt.Errorf("下载资料失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return data.MediaType, nil, fmt.Errorf("下载资料 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return data.MediaType, nil, fmt.Errorf("读取资料内容: %w", err)
	}
	if int64(len(raw)) > maxBytes {
		return data.MediaType, nil, fmt.Errorf("资料超过最大下载限制（%d MB）", maxBytes>>20)
	}
	return data.MediaType, raw, nil
}

// FetchMediaText 下载 Markdown / TXT 类资料正文（用于搜索无高亮片段时补抓摘要）。
// IMA 搜索接口实测 highlight_content 常为空，正文可通过 get_media_info 换签名地址后下载。
// 非纯文本媒体（PDF / Word 等）返回错误，由调用方跳过。
func (c *Client) FetchMediaText(ctx context.Context, mediaID string) (string, error) {
	mt, raw, err := c.downloadMedia(ctx, mediaID, maxMediaTextBytes)
	if err != nil {
		return "", err
	}
	if mt != mediaTypeMarkdown && mt != mediaTypeTXT {
		return "", fmt.Errorf("媒体类型 %d 不支持提取正文", mt)
	}
	// 防二进制内容：含 NUL 字节视为不可读文本
	if bytes.IndexByte(raw, 0) >= 0 {
		return "", errors.New("资料内容不是纯文本")
	}
	return string(raw), nil
}

// FetchPDFText 下载 PDF 资料并提取纯文本。
// 解析依赖本机 pdftext 提供的辅助程序（随安装包分发）或系统 Python 的 pypdfium2/pypdf。
func (c *Client) FetchPDFText(ctx context.Context, mediaID string) (string, error) {
	mt, raw, err := c.downloadMedia(ctx, mediaID, maxPDFBytes)
	if err != nil {
		return "", err
	}
	if mt != mediaTypePDF {
		return "", fmt.Errorf("媒体类型 %d 不是 PDF", mt)
	}
	return pdftext.Extract(ctx, raw)
}

// ImportDoc 新建 Markdown 笔记并返回 note_id。
// IMA 笔记标题取自正文首行，因此这里自动把 title 作为一级标题写入 content 开头；
// folderName 为目标笔记本名称（为空则放到默认位置）。
func (c *Client) ImportDoc(ctx context.Context, title, content, folderName string) (string, error) {
	body := map[string]any{
		"content_format": 1, // 1 = MARKDOWN
		"content":        "# " + title + "\n\n" + content,
	}
	if folderName != "" {
		body["folder_name"] = folderName
	}
	var data struct {
		NoteID string `json:"note_id"`
	}
	if err := c.do(ctx, "/openapi/note/v1/import_doc", body, &data); err != nil {
		return "", err
	}
	if data.NoteID == "" {
		return "", errors.New("IMA 未返回 note_id")
	}
	return data.NoteID, nil
}

// AppendDoc 在已有笔记末尾追加 Markdown 内容。
func (c *Client) AppendDoc(ctx context.Context, noteID, content string) error {
	if strings.TrimSpace(noteID) == "" {
		return errors.New("缺少 note_id")
	}
	return c.do(ctx, "/openapi/note/v1/append_doc", map[string]any{
		"note_id":        noteID,
		"content_format": 1,
		"content":        content,
	}, nil)
}

// SearchNote 按标题搜索笔记（用于找回归属笔记，避免重复新建）。
func (c *Client) SearchNote(ctx context.Context, title string) ([]Note, error) {
	var data struct {
		Infos []struct {
			NoteBookInfo Note `json:"note_book_info"`
		} `json:"search_note_infos"`
	}
	if err := c.do(ctx, "/openapi/note/v1/search_note", map[string]any{
		"search_type": 0, // 0 = 按标题
		"query_info":  map[string]any{"title": title},
		"start":       0,
		"end":         20,
	}, &data); err != nil {
		return nil, err
	}
	out := make([]Note, 0, len(data.Infos))
	for _, it := range data.Infos {
		if it.NoteBookInfo.NoteID != "" {
			out = append(out, it.NoteBookInfo)
		}
	}
	return out, nil
}

// truncate 截断字符串到 n 个字符（按 rune，避免切坏中文）。
func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
