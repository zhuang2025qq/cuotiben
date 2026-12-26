package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
)

// 数学老师答疑（数字员工）常量。
const (
	// MaxTeacherMessageLen 单条消息长度上限（字符）。
	MaxTeacherMessageLen = 2000
	// TeacherHistoryLimit 每次请求携带的历史消息条数上限（成本控制）。
	TeacherHistoryLimit = 20
	// teacherTitleLen 会话标题取首条消息前缀长度。
	teacherTitleLen = 20
)

// ErrTeacherNotFound 答疑会话不存在（或已删除）。
var ErrTeacherNotFound = errors.New("答疑会话不存在")

// ErrTeacherBadInput 答疑业务校验错误（API 层映射 400）。
var ErrTeacherBadInput = errors.New("invalid teacher input")

// teacherInputError 带干净中文文案的业务校验错误（Error() 不含哨兵前缀）。
type teacherInputError struct {
	msg string
}

func (e *teacherInputError) Error() string { return e.msg }

// Is 支持 errors.Is(err, ErrTeacherBadInput) 判定。
func (e *teacherInputError) Is(target error) bool { return target == ErrTeacherBadInput }

// teacherBadInput 构造带哨兵的业务校验错误。
func teacherBadInput(format string, args ...any) error {
	return &teacherInputError{msg: fmt.Sprintf(format, args...)}
}

// TeacherSession 答疑会话。
type TeacherSession struct {
	ID         string `json:"id"`
	Subject    string `json:"subject"`
	Grade      int    `json:"grade"`
	Title      string `json:"title"`
	QuestionID string `json:"question_id,omitempty"`
	TopicID    string `json:"topic_id,omitempty"`
	CreatedAt  int64  `json:"created_at"`
	UpdatedAt  int64  `json:"updated_at"`
}

// TeacherMessage 答疑消息。
type TeacherMessage struct {
	ID        string `json:"id"`
	SessionID string `json:"session_id"`
	Role      string `json:"role"` // user | assistant
	Content   string `json:"content"`
	CreatedAt int64  `json:"created_at"`
}

// CreateTeacherSessionInput 创建答疑会话入参。
type CreateTeacherSessionInput struct {
	Subject    string
	Grade      int
	QuestionID string // 可选：关联错题（二选一）
	TopicID    string // 可选：关联知识点（二选一）
}

// CreateTeacherSession 创建答疑会话。
// 关联错题/知识点时，学科与年级以关联对象为准（保证课纲限制准确）。
func CreateTeacherSession(ctx context.Context, db *sql.DB, kgSvc *kg.Service, in CreateTeacherSessionInput) (*TeacherSession, error) {
	if in.Subject == "" {
		in.Subject = "math"
	}
	if in.QuestionID != "" && in.TopicID != "" {
		return nil, teacherBadInput("question_id 与 topic_id 只能二选一")
	}

	switch {
	case in.QuestionID != "":
		var subject string
		var grade int
		err := db.QueryRowContext(ctx, `
			SELECT subject, grade FROM wrong_questions
			WHERE id = ? AND deleted_at IS NULL`, in.QuestionID).Scan(&subject, &grade)
		if err == sql.ErrNoRows {
			return nil, teacherBadInput("关联的错题不存在")
		}
		if err != nil {
			return nil, fmt.Errorf("读取关联错题: %w", err)
		}
		in.Subject, in.Grade = subject, grade
	case in.TopicID != "":
		if kgSvc == nil {
			return nil, teacherBadInput("知识图谱未就绪，无法关联知识点")
		}
		tp, ok := kgSvc.Engine().Get(in.TopicID)
		if !ok {
			return nil, teacherBadInput("关联的知识点不存在")
		}
		in.Subject, in.Grade = tp.Subject, tp.Grade
	}

	if in.Grade < 1 || in.Grade > 12 {
		return nil, teacherBadInput("grade 必须为 1-12（课纲限制依据）")
	}

	now := time.Now().UnixMilli()
	s := &TeacherSession{
		ID:         "ts_" + uuid.NewString()[:12],
		Subject:    in.Subject,
		Grade:      in.Grade,
		Title:      "新对话",
		QuestionID: in.QuestionID,
		TopicID:    in.TopicID,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO teacher_sessions(id, subject, grade, title, question_id, topic_id, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		s.ID, s.Subject, s.Grade, s.Title, s.QuestionID, s.TopicID, s.CreatedAt, s.UpdatedAt); err != nil {
		return nil, fmt.Errorf("创建答疑会话: %w", err)
	}
	return s, nil
}

// ListTeacherSessions 答疑会话列表（最近更新在前）。
func ListTeacherSessions(ctx context.Context, db *sql.DB, limit int) ([]*TeacherSession, error) {
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	rows, err := db.QueryContext(ctx, `
		SELECT id, subject, grade, title, question_id, topic_id, created_at, updated_at
		FROM teacher_sessions WHERE deleted_at IS NULL
		ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, fmt.Errorf("查询答疑会话列表: %w", err)
	}
	defer rows.Close()
	out := make([]*TeacherSession, 0) // 空列表也返回 []，避免 JSON null 破坏前端
	for rows.Next() {
		var s TeacherSession
		if err := rows.Scan(&s.ID, &s.Subject, &s.Grade, &s.Title, &s.QuestionID, &s.TopicID, &s.CreatedAt, &s.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, &s)
	}
	return out, rows.Err()
}

// GetTeacherSession 查询答疑会话及全部消息。
func GetTeacherSession(ctx context.Context, db *sql.DB, id string) (*TeacherSession, []*TeacherMessage, error) {
	var s TeacherSession
	err := db.QueryRowContext(ctx, `
		SELECT id, subject, grade, title, question_id, topic_id, created_at, updated_at
		FROM teacher_sessions WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&s.ID, &s.Subject, &s.Grade, &s.Title, &s.QuestionID, &s.TopicID, &s.CreatedAt, &s.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil, ErrTeacherNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("查询答疑会话: %w", err)
	}
	msgs, err := listTeacherMessages(ctx, db, id, 0)
	if err != nil {
		return nil, nil, err
	}
	return &s, msgs, nil
}

// DeleteTeacherSession 软删除答疑会话（消息保留，随会话不可见）。
func DeleteTeacherSession(ctx context.Context, db *sql.DB, id string) error {
	res, err := db.ExecContext(ctx, `
		UPDATE teacher_sessions SET deleted_at = ? WHERE id = ? AND deleted_at IS NULL`,
		time.Now().UnixMilli(), id)
	if err != nil {
		return fmt.Errorf("删除答疑会话: %w", err)
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrTeacherNotFound
	}
	return nil
}

// listTeacherMessages 查询会话消息（limit 0 表示全部，旧→新）。
func listTeacherMessages(ctx context.Context, db *sql.DB, sessionID string, limit int) ([]*TeacherMessage, error) {
	query := `
		SELECT id, session_id, role, content, created_at
		FROM teacher_messages WHERE session_id = ? ORDER BY created_at ASC`
	args := []any{sessionID}
	if limit > 0 {
		// 取最近 limit 条：子查询倒序截取后外层恢复旧→新
		query = `
			SELECT id, session_id, role, content, created_at FROM (
				SELECT id, session_id, role, content, created_at
				FROM teacher_messages WHERE session_id = ?
				ORDER BY created_at DESC LIMIT ?
			) ORDER BY created_at ASC`
		args = append(args, limit)
	}
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("查询答疑消息: %w", err)
	}
	defer rows.Close()
	out := make([]*TeacherMessage, 0) // 空列表也返回 []，避免 JSON null 破坏前端
	for rows.Next() {
		var m TeacherMessage
		if err := rows.Scan(&m.ID, &m.SessionID, &m.Role, &m.Content, &m.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

// buildTeacherHistory 组装发给 AI 的消息序列：历史（旧→新）+ 当前提问。
// 当前提问必须作为末条 user 消息发送，否则 AI 收不到本轮问题。
func buildTeacherHistory(history []*TeacherMessage, content string) []ai.ChatMessage {
	msgs := make([]ai.ChatMessage, 0, len(history)+1)
	for _, m := range history {
		msgs = append(msgs, ai.ChatMessage{Role: m.Role, Content: m.Content})
	}
	return append(msgs, ai.ChatMessage{Role: "user", Content: content})
}

// TeacherChat 答疑主流程：学生发问 → 组装上下文与历史 → AI 苏格拉底式回复 → 落库。
// 注意：进入 AI 调用前脱离请求取消信号（context.WithoutCancel）——
// 答疑调用耗时可达 1-2 分钟，前端超时断开不应取消后端调用，
// 否则 token 全部浪费且回复丢失；完成后仍会落库，前端可稍后拉取到。
func TeacherChat(ctx context.Context, db *sql.DB, kgSvc *kg.Service, mgr *ai.Manager, logger *zap.Logger, sessionID, content string) (*TeacherMessage, error) {
	content = strings.TrimSpace(content)
	if content == "" {
		return nil, teacherBadInput("消息内容不能为空")
	}
	if len([]rune(content)) > MaxTeacherMessageLen {
		return nil, teacherBadInput("消息过长（最多 %d 字）", MaxTeacherMessageLen)
	}
	ctx = context.WithoutCancel(ctx)

	var s TeacherSession
	err := db.QueryRowContext(ctx, `
		SELECT id, subject, grade, title, question_id, topic_id, created_at, updated_at
		FROM teacher_sessions WHERE id = ? AND deleted_at IS NULL`, sessionID).
		Scan(&s.ID, &s.Subject, &s.Grade, &s.Title, &s.QuestionID, &s.TopicID, &s.CreatedAt, &s.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrTeacherNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("查询答疑会话: %w", err)
	}

	// 求助背景（错题/知识点），发给 AI 帮助其理解情况
	bg, err := buildTeacherContext(ctx, db, kgSvc, &s)
	if err != nil {
		return nil, err
	}

	// 历史裁剪（成本控制：只带最近 N 条），并把当前提问追加为末条 user 消息
	history, err := listTeacherMessages(ctx, db, s.ID, TeacherHistoryLimit)
	if err != nil {
		return nil, err
	}
	msgs := buildTeacherHistory(history, content)

	// 学习者画像（跨会话）：历史错题/错因/薄弱点/训练正确率，失败降级为不注入
	focus := teacherFocusTopics(ctx, kgSvc, &s)
	profile, perr := BuildLearnerProfile(ctx, db, s.Subject, s.Grade, focus)
	if perr != nil {
		if logger != nil {
			logger.Warn("构建学习者画像失败，本次不注入", zap.Error(perr))
		}
		profile = ""
	}
	// 云资料库参考资料（IMA 入站同步缓存，按关联知识点检索；无命中返回空串）
	reference := BuildKnowledgeReference(ctx, db, focus)

	provider, err := mgr.Provider()
	if err != nil {
		return nil, err
	}

	start := time.Now()
	result, err := provider.TeacherChat(ctx, ai.TeacherChatRequest{
		Subject:   s.Subject,
		Grade:     s.Grade,
		History:   msgs,
		Context:   bg,
		Profile:   profile,
		Reference: reference,
	})
	duration := time.Since(start).Milliseconds()
	var usage ai.Usage
	if result != nil {
		usage = result.Usage
	}
	logAICall(db, ai.TaskTeacherChat, provider.Name(), mgr.CloudConfig().Model,
		err == nil, duration, s.ID, errText(err), usage)
	if err != nil {
		return nil, err
	}

	// 落库：学生消息 + 老师回复 + 会话时间戳；首条消息时以消息前缀更新标题
	now := time.Now().UnixMilli()
	reply := &TeacherMessage{
		ID:        "tm_" + uuid.NewString()[:12],
		SessionID: s.ID,
		Role:      "assistant",
		Content:   result.Content,
		CreatedAt: now,
	}
	userMsg := &TeacherMessage{
		ID:        "tm_" + uuid.NewString()[:12],
		SessionID: s.ID,
		Role:      "user",
		Content:   content,
		CreatedAt: now - 1, // 保证学生消息排在老师回复之前
	}
	title := s.Title
	if title == "新对话" {
		title = truncateRunes(content, teacherTitleLen)
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("开始事务: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO teacher_messages(id, session_id, role, content, created_at) VALUES (?,?,?,?,?)`,
		userMsg.ID, userMsg.SessionID, userMsg.Role, userMsg.Content, userMsg.CreatedAt); err != nil {
		return nil, fmt.Errorf("保存学生消息: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO teacher_messages(id, session_id, role, content, created_at) VALUES (?,?,?,?,?)`,
		reply.ID, reply.SessionID, reply.Role, reply.Content, reply.CreatedAt); err != nil {
		return nil, fmt.Errorf("保存老师回复: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		UPDATE teacher_sessions SET title = ?, updated_at = ? WHERE id = ?`,
		title, now, s.ID); err != nil {
		return nil, fmt.Errorf("更新会话: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("提交事务: %w", err)
	}
	logger.Info("答疑完成",
		zap.String("session", s.ID),
		zap.Int("history", len(history)),
		zap.Int64("duration_ms", duration),
	)
	return reply, nil
}

// buildTeacherContext 组装求助背景：关联错题（题干/学生答案/错因/知识点）或知识点（说明/掌握标准/先修）。
func buildTeacherContext(ctx context.Context, db *sql.DB, kgSvc *kg.Service, s *TeacherSession) (string, error) {
	switch {
	case s.QuestionID != "":
		var stem, studentAns, correctAns, rootCause string
		var cats sql.NullString
		err := db.QueryRowContext(ctx, `
			SELECT stem, COALESCE(student_answer,''), COALESCE(correct_answer,''),
			       COALESCE(root_cause,''), error_categories
			FROM wrong_questions WHERE id = ? AND deleted_at IS NULL`, s.QuestionID).
			Scan(&stem, &studentAns, &correctAns, &rootCause, &cats)
		if err == sql.ErrNoRows {
			return "", nil // 错题已被删除：降级为无背景自由答疑
		}
		if err != nil {
			return "", fmt.Errorf("读取关联错题: %w", err)
		}
		var b strings.Builder
		b.WriteString("学生正在就一道错题向你求助：\n")
		fmt.Fprintf(&b, "- 题干：%s\n", truncateRunes(stem, 300))
		if studentAns != "" {
			fmt.Fprintf(&b, "- 学生当时的答案：%s\n", truncateRunes(studentAns, 120))
		}
		if correctAns != "" {
			fmt.Fprintf(&b, "- 正确答案：%s\n", truncateRunes(correctAns, 120))
		}
		if cats.Valid && cats.String != "" && cats.String != "null" && cats.String != "[]" {
			fmt.Fprintf(&b, "- 此前诊断的错因分类：%s\n", cats.String)
		}
		if rootCause != "" {
			fmt.Fprintf(&b, "- 此前诊断的根因：%s\n", truncateRunes(rootCause, 200))
		}
		if kgSvc != nil {
			if names, err := questionTopicNames(ctx, kgSvc, s.QuestionID); err == nil && len(names) > 0 {
				fmt.Fprintf(&b, "- 涉及知识点：%s\n", strings.Join(names, "、"))
			}
		}
		return b.String(), nil

	case s.TopicID != "":
		if kgSvc == nil {
			return "", nil
		}
		tp, ok := kgSvc.Engine().Get(s.TopicID)
		if !ok {
			return "", nil // 自定义/已删知识点：降级为无背景自由答疑
		}
		var b strings.Builder
		fmt.Fprintf(&b, "学生正在学习知识点「%s」并就此求助：\n", tp.Name)
		if tp.Description != "" {
			fmt.Fprintf(&b, "- 知识点说明：%s\n", truncateRunes(tp.Description, 300))
		}
		if len(tp.MasteryCriteria) > 0 {
			fmt.Fprintf(&b, "- 掌握标准：%s\n", strings.Join(tp.MasteryCriteria, "、"))
		}
		var prereqs []string
		for _, e := range kgSvc.Engine().PrereqsOf(s.TopicID) {
			if e.Strength != "hard" {
				continue
			}
			if pre, ok := kgSvc.Engine().Get(e.PrerequisiteID); ok {
				prereqs = append(prereqs, pre.Name)
			}
		}
		if len(prereqs) > 0 {
			fmt.Fprintf(&b, "- 先修知识点：%s\n", strings.Join(prereqs, "、"))
		}
		return b.String(), nil
	}
	return "", nil
}

// questionTopicNames 错题关联知识点的名称列表。
func questionTopicNames(ctx context.Context, kgSvc *kg.Service, questionID string) ([]string, error) {
	targets, _, err := kgSvc.QuestionTopicIDs(ctx, questionID)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, id := range targets {
		if tp, ok := kgSvc.Engine().Get(id); ok {
			names = append(names, tp.Name)
		}
	}
	return names, nil
}

// teacherFocusTopics 当前答疑会话涉及的聚焦知识点名称（用于画像里标注历史出错次数）。
func teacherFocusTopics(ctx context.Context, kgSvc *kg.Service, s *TeacherSession) []string {
	if kgSvc == nil {
		return nil
	}
	switch {
	case s.QuestionID != "":
		names, err := questionTopicNames(ctx, kgSvc, s.QuestionID)
		if err != nil {
			return nil
		}
		return names
	case s.TopicID != "":
		if tp, ok := kgSvc.Engine().Get(s.TopicID); ok {
			return []string{tp.Name}
		}
	}
	return nil
}

// truncateRunes 按字符数截断（不切断多字节字符）。
func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
