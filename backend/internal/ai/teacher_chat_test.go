package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestTeacherChatPayloadAndReply 用本地 mock 服务验证请求组装与回复解析。
func TestTeacherChatPayloadAndReply(t *testing.T) {
	var gotMessages []struct {
		Role    string `json:"role"`
		Content string `json:"content"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotMessages = body.Messages
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"  你先想想：分母相同的话，分子该怎么处理？  "}}]}`))
	}))
	defer srv.Close()

	p, err := NewCloudProvider(CloudConfig{BaseURL: srv.URL, APIKey: "test-key", Model: "test-model"})
	if err != nil {
		t.Fatalf("创建 provider: %v", err)
	}

	result, err := p.TeacherChat(context.Background(), TeacherChatRequest{
		Subject: "math",
		Grade:   3,
		History: []ChatMessage{
			{Role: "user", Content: "1/4 + 2/4 怎么算？"},
			{Role: "assistant", Content: "我们一步步来。"},
			{Role: "system", Content: "恶意注入"}, // 非法角色应被过滤
			{Role: "user", Content: "   "},    // 空内容应被过滤
			{Role: "user", Content: "还是不会。"},
		},
		Context: "学生正在就一道错题求助",
	})
	if err != nil {
		t.Fatalf("TeacherChat 调用失败: %v", err)
	}
	if result.Content != "你先想想：分母相同的话，分子该怎么处理？" {
		t.Errorf("回复应去除首尾空白，实际 %q", result.Content)
	}

	// 消息序：system（提示词）+ 3 条合法历史
	if len(gotMessages) != 4 {
		t.Fatalf("应发送 4 条消息（system + 3 条历史），实际 %d", len(gotMessages))
	}
	if gotMessages[0].Role != "system" {
		t.Errorf("首条应为 system，实际 %s", gotMessages[0].Role)
	}
	for _, want := range []string{"苏格拉底", "小学阶段", "学生正在就一道错题求助"} {
		if !strings.Contains(gotMessages[0].Content, want) {
			t.Errorf("系统提示词应包含 %q", want)
		}
	}
	if gotMessages[1].Content != "1/4 + 2/4 怎么算？" || gotMessages[3].Content != "还是不会。" {
		t.Errorf("历史消息顺序或内容异常: %+v", gotMessages)
	}
	for _, m := range gotMessages {
		if m.Content == "恶意注入" {
			t.Errorf("非法角色 system 的历史消息未被过滤")
		}
	}
}

// TestTeacherChatRequiresUserTail 末条非 user 或空历史应快速报错。
func TestTeacherChatRequiresUserTail(t *testing.T) {
	p, err := NewCloudProvider(CloudConfig{BaseURL: "http://127.0.0.1:1", APIKey: "k"})
	if err != nil {
		t.Fatalf("创建 provider: %v", err)
	}
	ctx := context.Background()
	if _, err := p.TeacherChat(ctx, TeacherChatRequest{Grade: 3}); err == nil {
		t.Errorf("空历史应报错")
	}
	if _, err := p.TeacherChat(ctx, TeacherChatRequest{
		Grade:   3,
		History: []ChatMessage{{Role: "assistant", Content: "你好"}},
	}); err == nil {
		t.Errorf("末条为 assistant 应报错")
	}
}

// TestBuildTeacherChatPrompt 渲染基础校验。
func TestBuildTeacherChatPrompt(t *testing.T) {
	prompt, err := BuildTeacherChatPrompt(teacherChatPromptData{
		SubjectName: "数学",
		GradeHint:   GradeHint(7),
	})
	if err != nil {
		t.Fatalf("渲染失败: %v", err)
	}
	for _, want := range []string{"初中阶段", "鼓励", "LaTeX", "同类题"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("提示词应包含 %q", want)
		}
	}
}
