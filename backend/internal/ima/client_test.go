package ima

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// newTestClient 构造指向 httptest 服务的客户端，并校验鉴权 Header。
func newTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("ima-openapi-clientid") != "cid-test" || r.Header.Get("ima-openapi-apikey") != "key-test" {
			t.Errorf("鉴权 Header 缺失或错误: %v", r.Header)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("Content-Type 应为 application/json，got %q", r.Header.Get("Content-Type"))
		}
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	c := NewClient("cid-test", "key-test")
	c.baseURL = srv.URL
	return c
}

func TestListAddableKnowledgeBases(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openapi/wiki/v1/get_addable_knowledge_base_list" {
			t.Errorf("路径错误: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"addable_knowledge_base_list":[
			{"id":"kb_1","name":"小学资料"},
			{"kb_id":"kb_2","kb_name":"兼容命名"}
		],"is_end":true}}`)
	})
	kbs, err := c.ListAddableKnowledgeBases(context.Background())
	if err != nil {
		t.Fatalf("ListAddableKnowledgeBases: %v", err)
	}
	if len(kbs) != 2 || kbs[0].ID != "kb_1" || kbs[0].Name != "小学资料" {
		t.Fatalf("解析知识库列表错误: %+v", kbs)
	}
	if kbs[1].ID != "kb_2" || kbs[1].Name != "兼容命名" {
		t.Fatalf("兼容字段解析错误: %+v", kbs[1])
	}
}

func TestSearchKnowledgePagination(t *testing.T) {
	pages := 0
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		pages++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["knowledge_base_id"] != "kb_1" || body["query"] != "分数加法" {
			t.Errorf("请求参数错误: %v", body)
		}
		if pages == 1 {
			if body["cursor"] != "" {
				t.Errorf("首次请求 cursor 应为空，got %v", body["cursor"])
			}
			_, _ = io.WriteString(w, `{"retcode":0,"errmsg":"成功","data":{
				"info_list":[{"media_id":"m1","title":"分数加法讲解","highlight_content":"同分母<em>分数</em>相加"}],
				"is_end":false,"next_cursor":"c2"}}`)
			return
		}
		if body["cursor"] != "c2" {
			t.Errorf("第二页 cursor 应为 c2，got %v", body["cursor"])
		}
		_, _ = io.WriteString(w, `{"retcode":0,"errmsg":"成功","data":{
			"info_list":[{"media_id":"m2","title":"例题"}],
			"is_end":true}}`)
	})
	items, err := c.SearchKnowledge(context.Background(), "kb_1", "分数加法")
	if err != nil {
		t.Fatalf("SearchKnowledge: %v", err)
	}
	if len(items) != 2 || items[0].MediaID != "m1" || items[1].Title != "例题" {
		t.Fatalf("翻页结果错误: %+v", items)
	}
	if pages != 2 {
		t.Fatalf("应翻 2 页，got %d", pages)
	}
}

func TestSearchKnowledgeErrorCode(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"code":20004,"msg":"apiKey 鉴权失败"}`)
	})
	_, err := c.SearchKnowledge(context.Background(), "kb_1", "分数")
	if err == nil || !strings.Contains(err.Error(), "20004") || !strings.Contains(err.Error(), "鉴权失败") {
		t.Fatalf("应返回带错误码与 msg 的错误，got %v", err)
	}
}

func TestImportAndAppendDoc(t *testing.T) {
	var got map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		got = nil
		_ = json.NewDecoder(r.Body).Decode(&got)
		switch r.URL.Path {
		case "/openapi/note/v1/import_doc":
			_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"note_id":"n_123"}}`)
		case "/openapi/note/v1/append_doc":
			_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"note_id":"n_123"}}`)
		default:
			t.Errorf("未知路径: %s", r.URL.Path)
		}
	})
	id, err := c.ImportDoc(context.Background(), "错题本 · 数学学习报告", "正文", "错题本")
	if err != nil || id != "n_123" {
		t.Fatalf("ImportDoc: id=%q err=%v", id, err)
	}
	if got["content_format"] != float64(1) || got["folder_name"] != "错题本" {
		t.Fatalf("ImportDoc 参数错误: %v", got)
	}
	content, _ := got["content"].(string)
	if !strings.HasPrefix(content, "# 错题本 · 数学学习报告") || !strings.Contains(content, "正文") {
		t.Fatalf("ImportDoc 正文应包含一级标题: %q", content)
	}

	if err := c.AppendDoc(context.Background(), "n_123", "追加内容"); err != nil {
		t.Fatalf("AppendDoc: %v", err)
	}
	if got["note_id"] != "n_123" || got["content"] != "追加内容" {
		t.Fatalf("AppendDoc 参数错误: %v", got)
	}
}

func TestSearchNote(t *testing.T) {
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/openapi/note/v1/search_note" {
			t.Errorf("路径错误: %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"search_note_infos":[
			{"note_book_info":{"note_id":"n_1","title":"错题本 · 数学学习报告"}},
			{"note_book_info":{"note_id":"","title":"缺 ID 应忽略"}}
		]}}`)
	})
	notes, err := c.SearchNote(context.Background(), "错题本 · 数学学习报告")
	if err != nil {
		t.Fatalf("SearchNote: %v", err)
	}
	if len(notes) != 1 || notes[0].NoteID != "n_1" {
		t.Fatalf("SearchNote 结果错误: %+v", notes)
	}
}

func TestFetchMediaText(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/openapi/wiki/v1/get_media_info":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["media_id"] == "m_pdf" {
				_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"media_type":1,"url_info":{"url":""}}}`)
				return
			}
			_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"media_type":7,"url_info":{
				"url":"http://`+r.Host+`/file/a.md","headers":{"X-IMA-Sign":"sig-1"}}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/file/a.md":
			if r.Header.Get("X-IMA-Sign") != "sig-1" {
				t.Errorf("下载未携带签名头: %v", r.Header)
			}
			_, _ = io.WriteString(w, "# 分数加法\n先通分再相加")
		default:
			t.Errorf("意外请求: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c := NewClient("cid-test", "key-test")
	c.baseURL = srv.URL

	text, err := c.FetchMediaText(context.Background(), "m_md")
	if err != nil {
		t.Fatalf("FetchMediaText: %v", err)
	}
	if !strings.Contains(text, "先通分再相加") {
		t.Fatalf("正文内容错误: %q", text)
	}
	if _, err := c.FetchMediaText(context.Background(), "m_pdf"); err == nil {
		t.Fatal("PDF 等非文本媒体应返回错误")
	}
}

func TestFetchPDFText(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("依赖 shell 伪提取器，Windows 跳过")
	}
	dir := t.TempDir()
	fakeHelper := filepath.Join(dir, "pdf-extract")
	if err := os.WriteFile(fakeHelper, []byte("#!/bin/sh\ncat >/dev/null\nprintf '同分母分数加法讲解'\n"), 0o755); err != nil {
		t.Fatalf("写入伪提取器: %v", err)
	}
	t.Setenv("CUOTIBEN_PDF_EXTRACTOR", fakeHelper)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/openapi/wiki/v1/get_media_info":
			_, _ = io.WriteString(w, `{"code":0,"msg":"success","data":{"media_type":1,"url_info":{
				"url":"http://`+r.Host+`/file/book.pdf","headers":{"X-IMA-Sign":"sig-pdf"}}}}`)
		case r.Method == http.MethodGet && r.URL.Path == "/file/book.pdf":
			if r.Header.Get("X-IMA-Sign") != "sig-pdf" {
				t.Errorf("下载未携带签名头: %v", r.Header)
			}
			_, _ = w.Write([]byte("%PDF-1.4\nfake-pdf-bytes"))
		default:
			t.Errorf("意外请求: %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	c := NewClient("cid-test", "key-test")
	c.baseURL = srv.URL

	text, err := c.FetchPDFText(context.Background(), "pdf_1")
	if err != nil {
		t.Fatalf("FetchPDFText: %v", err)
	}
	if !strings.Contains(text, "同分母分数加法") {
		t.Fatalf("PDF 提取文本错误: %q", text)
	}
}

func TestNotConfigured(t *testing.T) {
	c := NewClient("", "")
	if _, err := c.ListAddableKnowledgeBases(context.Background()); err == nil {
		t.Fatal("未配置凭证应返回错误")
	}
}
