package service

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"cuotiben/internal/ai"
	"cuotiben/internal/store"
)

// setupTeacherTestDB 内存库 + 迁移 + 一道关联用错题。
func setupTeacherTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("打开内存库: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	if err := store.Migrate(db); err != nil {
		t.Fatalf("执行迁移: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO wrong_questions
		(id, subject, grade, question_type, stem, student_answer, correct_answer, root_cause, status, created_at, updated_at)
		VALUES ('q_test1', 'math', 3, 'numeric', '计算 $\\frac{1}{4}+\\frac{2}{4}$', '3/8', '3/4', '同分母加法时误加分子分母', 'confirmed', 1, 1)`); err != nil {
		t.Fatalf("插入测试错题: %v", err)
	}
	return db
}

func TestCreateTeacherSession(t *testing.T) {
	db := setupTeacherTestDB(t)
	ctx := context.Background()

	// 正常创建
	s, err := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 3})
	if err != nil {
		t.Fatalf("正常创建失败: %v", err)
	}
	if !strings.HasPrefix(s.ID, "ts_") || s.Subject != "math" || s.Grade != 3 || s.Title != "新对话" {
		t.Errorf("会话字段异常: %+v", s)
	}

	// grade 非法
	if _, err := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 0}); !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("grade=0 应返回业务错误，得到 %v", err)
	}

	// 二选一冲突
	if _, err := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{
		Grade: 3, QuestionID: "q_test1", TopicID: "cnm_1"}); !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("同时传 question_id/topic_id 应返回业务错误，得到 %v", err)
	}

	// 关联错题不存在
	if _, err := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{
		Grade: 3, QuestionID: "q_missing"}); !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("关联不存在的错题应返回业务错误，得到 %v", err)
	}

	// 关联错题：学科年级以错题为准
	s2, err := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{QuestionID: "q_test1"})
	if err != nil {
		t.Fatalf("关联错题创建失败: %v", err)
	}
	if s2.Grade != 3 || s2.QuestionID != "q_test1" {
		t.Errorf("关联错题后 grade/question_id 应取错题值: %+v", s2)
	}
}

func TestTeacherSessionListDelete(t *testing.T) {
	db := setupTeacherTestDB(t)
	ctx := context.Background()

	// 空列表应返回非 nil 空切片（JSON 序列化为 []，前端依赖此约定）
	if items, err := ListTeacherSessions(ctx, db, 0); err != nil || items == nil || len(items) != 0 {
		t.Fatalf("空列表应返回 [] 非 nil: %v %v", items, err)
	}

	s1, _ := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 3})
	s2, _ := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 4})
	// s2 updated_at 推高到当前时间之后，应排在前
	if err := touchTeacherSession(db, s2.ID, time.Now().UnixMilli()+10_000); err != nil {
		t.Fatalf("更新会话时间: %v", err)
	}

	items, err := ListTeacherSessions(ctx, db, 0)
	if err != nil || len(items) != 2 {
		t.Fatalf("应列出 2 个会话: %v %d", err, len(items))
	}
	if items[0].ID != s2.ID {
		t.Errorf("最近更新的会话应排第一，实际 %s", items[0].ID)
	}

	// 删除后：列表不可见、详情 404、再删报不存在
	if err := DeleteTeacherSession(ctx, db, s1.ID); err != nil {
		t.Fatalf("删除失败: %v", err)
	}
	if items, _ = ListTeacherSessions(ctx, db, 0); len(items) != 1 {
		t.Errorf("删除后应剩 1 个会话，实际 %d", len(items))
	}
	if _, _, err := GetTeacherSession(ctx, db, s1.ID); !errors.Is(err, ErrTeacherNotFound) {
		t.Errorf("已删会话详情应返回 ErrTeacherNotFound，得到 %v", err)
	}
	if err := DeleteTeacherSession(ctx, db, s1.ID); !errors.Is(err, ErrTeacherNotFound) {
		t.Errorf("重复删除应返回 ErrTeacherNotFound，得到 %v", err)
	}
}

func TestListTeacherMessagesLimit(t *testing.T) {
	db := setupTeacherTestDB(t)
	ctx := context.Background()
	const total = 30

	s, _ := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 3})
	for i := 0; i < total; i++ {
		role := "user"
		if i%2 == 1 {
			role = "assistant"
		}
		if _, err := db.ExecContext(ctx,
			`INSERT INTO teacher_messages(id, session_id, role, content, created_at) VALUES (?,?,?,?,?)`,
			"tm_"+strings.Repeat("a", i+1), s.ID, role, "msg", i+1); err != nil {
			t.Fatalf("插入消息: %v", err)
		}
	}

	all, err := listTeacherMessages(ctx, db, s.ID, 0)
	if err != nil || len(all) != total {
		t.Fatalf("limit=0 应返回全部 %d 条: %v %d", total, err, len(all))
	}

	recent, err := listTeacherMessages(ctx, db, s.ID, TeacherHistoryLimit)
	if err != nil {
		t.Fatalf("截断查询失败: %v", err)
	}
	if len(recent) != TeacherHistoryLimit {
		t.Fatalf("应截取 %d 条，实际 %d", TeacherHistoryLimit, len(recent))
	}
	// 应保留最新的（created_at = 11..30），且顺序旧→新
	if recent[0].CreatedAt != int64(total-TeacherHistoryLimit+1) || recent[len(recent)-1].CreatedAt != total {
		t.Errorf("截断应保留最新 %d 条且旧→新排序，首 %d 末 %d",
			TeacherHistoryLimit, recent[0].CreatedAt, recent[len(recent)-1].CreatedAt)
	}
}

func TestTeacherChatValidation(t *testing.T) {
	db := setupTeacherTestDB(t)
	ctx := context.Background()
	mgr := ai.NewManager(t.TempDir()+"/config.yaml", db) // 未配置 AI

	s, _ := CreateTeacherSession(ctx, db, nil, CreateTeacherSessionInput{Grade: 3})

	// 会话不存在
	if _, err := TeacherChat(ctx, db, nil, mgr, nil, "ts_missing", "你好"); !errors.Is(err, ErrTeacherNotFound) {
		t.Errorf("不存在会话应返回 ErrTeacherNotFound，得到 %v", err)
	}
	// 空消息
	if _, err := TeacherChat(ctx, db, nil, mgr, nil, s.ID, "   "); !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("空消息应返回业务错误，得到 %v", err)
	}
	// 超长消息
	if _, err := TeacherChat(ctx, db, nil, mgr, nil, s.ID, strings.Repeat("长", MaxTeacherMessageLen+1)); !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("超长消息应返回业务错误，得到 %v", err)
	}
	// AI 未配置
	if _, err := TeacherChat(ctx, db, nil, mgr, nil, s.ID, "这道题怎么做？"); !errors.Is(err, ai.ErrNotConfigured) {
		t.Errorf("AI 未配置应返回 ErrNotConfigured，得到 %v", err)
	}
}

func TestBuildTeacherContextQuestion(t *testing.T) {
	db := setupTeacherTestDB(t)
	ctx := context.Background()

	s := &TeacherSession{QuestionID: "q_test1"}
	bg, err := buildTeacherContext(ctx, db, nil, s)
	if err != nil {
		t.Fatalf("构建错题上下文失败: %v", err)
	}
	for _, want := range []string{"错题", "题干", "学生当时的答案", "3/8", "根因"} {
		if !strings.Contains(bg, want) {
			t.Errorf("上下文应包含 %q，实际:\n%s", want, bg)
		}
	}

	// 关联错题已删除：降级为空背景
	s2 := &TeacherSession{QuestionID: "q_deleted"}
	bg2, err := buildTeacherContext(ctx, db, nil, s2)
	if err != nil || bg2 != "" {
		t.Errorf("已删错题应降级为空背景，得到 %q %v", bg2, err)
	}
}

func TestTeacherBadInputMessage(t *testing.T) {
	err := teacherBadInput("grade 必须为 1-12（课纲限制依据）")
	if err.Error() != "grade 必须为 1-12（课纲限制依据）" {
		t.Errorf("业务错误文案应干净无哨兵前缀，实际 %q", err.Error())
	}
	if !errors.Is(err, ErrTeacherBadInput) {
		t.Errorf("errors.Is 应命中 ErrTeacherBadInput")
	}
}

func TestBuildTeacherHistory(t *testing.T) {
	// 首条提问：历史为空，当前提问必须是唯一/末条 user 消息
	msgs := buildTeacherHistory(nil, "这道题怎么做？")
	if len(msgs) != 1 || msgs[0].Role != "user" || msgs[0].Content != "这道题怎么做？" {
		t.Fatalf("空历史时应只含当前提问，实际 %+v", msgs)
	}

	// 多轮：历史在前，当前提问追加为末条 user
	history := []*TeacherMessage{
		{Role: "user", Content: "第一问"},
		{Role: "assistant", Content: "第一答"},
	}
	msgs = buildTeacherHistory(history, "第二问")
	if len(msgs) != 3 {
		t.Fatalf("应为 历史2条+当前1条=3 条，实际 %d", len(msgs))
	}
	last := msgs[len(msgs)-1]
	if last.Role != "user" || last.Content != "第二问" {
		t.Errorf("末条必须是当前提问，实际 %+v", last)
	}
}

func TestTruncateRunes(t *testing.T) {
	if got := truncateRunes("一二三四五", 3); got != "一二三…" {
		t.Errorf("截断结果 %q", got)
	}
	if got := truncateRunes("短", 10); got != "短" {
		t.Errorf("不超长不应截断，得到 %q", got)
	}
}

// touchTeacherSession 测试辅助：直接推高会话 updated_at。
func touchTeacherSession(db *sql.DB, id string, ts int64) error {
	_, err := db.Exec(`UPDATE teacher_sessions SET updated_at = ? WHERE id = ?`, ts, id)
	return err
}
