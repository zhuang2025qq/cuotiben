package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
	"cuotiben/internal/queue"
)

// GeneratePayload 训练题生成任务参数。
type GeneratePayload struct {
	SourceType string `json:"source_type"` // question | topic
	SourceID   string `json:"source_id"`
	Count      int    `json:"count"`
}

// GenerateTaskResult 生成任务结果。
type GenerateTaskResult struct {
	QuestionIDs []string `json:"question_ids"`
	FromKG      int      `json:"from_kg"` // 图谱题库抽取数量
	FromAI      int      `json:"from_ai"` // AI 生成数量
}

// MaxAITrainingPerQuestion 每道错题 AI 生成同类训练题的累计上限（防库膨胀）。
const MaxAITrainingPerQuestion = 15

// NewGenerateHandler 构造训练题生成任务处理器。
// 按 topic 生成：优先图谱内置题库，不足 AI 补充；
// 按 question 生成：若错题已归因到知识点，同样优先图谱抽取（秒出），不足 AI 补充。
func NewGenerateHandler(mgr *ai.Manager, db *sql.DB, kgSvc *kg.Service, logger *zap.Logger) queue.Handler {
	return func(ctx context.Context, t *queue.Task, progress func(int)) (any, error) {
		var p GeneratePayload
		raw, _ := json.Marshal(t.Payload)
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("任务参数错误: %w", err)
		}
		if p.Count <= 0 {
			p.Count = 3
		}
		if p.Count > 6 {
			p.Count = 6
		}

		var result GenerateTaskResult
		now := time.Now().UnixMilli()

		// 确定图谱抽取的知识点范围
		var kgTopics []string
		if p.SourceType == "topic" {
			kgTopics = []string{p.SourceID}
		} else if p.SourceType == "question" {
			// 提速：已归因的错题优先从图谱题库抽同知识点题目（毫秒级），AI 只补差额
			targets, _, err := kgSvc.QuestionTopicIDs(ctx, p.SourceID)
			if err == nil {
				kgTopics = resolveTrainingTopics(kgSvc, db, targets, p.SourceID)
			}
		}

		if len(kgTopics) > 0 {
			picked, err := pickKGQuestions(ctx, db, kgTopics, p.Count)
			if err != nil {
				return nil, err
			}
			// 同源去重：跳过已生成过的题（防重复抽同一道图谱题膨胀题库）
			existing := existingTrainingStems(ctx, db, p)
			deduped := picked[:0]
			for _, kq := range picked {
				if existing[kq.Stem] {
					continue
				}
				existing[kq.Stem] = true
				deduped = append(deduped, kq)
			}
			picked = deduped
			for _, kq := range picked {
				row := trainingQuestionRow{
					Stem:         kq.Stem,
					Options:      kq.Options,
					Answer:       kq.Answer,
					Solution:     kq.Solution,
					Difficulty:   kq.Difficulty,
					QuestionType: kq.QuestionType,
					TopicIDs:     []string{kq.TopicID},
					Rationale:    "图谱内置题库",
					CreatedAt:    now,
				}
				if p.SourceType == "question" {
					row.SourceQuestionID = p.SourceID // 关联错题：作答记录参与掌握度闭环
					row.SourceTopicID = kq.TopicID
				} else {
					row.SourceTopicID = p.SourceID
				}
				id, err := insertTrainingQuestion(db, row)
				if err != nil {
					return nil, err
				}
				result.QuestionIDs = append(result.QuestionIDs, id)
				result.FromKG++
			}
			progress(30 + 60*len(picked)/p.Count)
			p.Count -= len(picked) // 剩余数量由 AI 补充
			if p.Count == 0 {
				logger.Info("训练题生成完成（全部图谱题库，零 AI 开销）",
					zap.String("source_type", p.SourceType),
					zap.String("source_id", p.SourceID),
					zap.Int("count", result.FromKG))
				return result, nil
			}
		}

		// AI 生成（每道错题累计不超过 MaxAITrainingPerQuestion，防库膨胀）
		aiCount := p.Count
		if p.SourceType == "question" {
			remain := MaxAITrainingPerQuestion - countAITrainingForQuestion(ctx, db, p.SourceID)
			if aiCount > remain {
				aiCount = remain
			}
		}
		if aiCount <= 0 {
			progress(100)
			logger.Info("训练题生成完成（AI 额度已满，仅图谱题库）",
				zap.String("source_type", p.SourceType),
				zap.String("source_id", p.SourceID),
				zap.Int("from_kg", result.FromKG))
			return result, nil
		}

		req, err := buildGenerateRequest(ctx, db, kgSvc, p)
		if err != nil {
			return nil, err
		}
		req.Count = aiCount
		progress(35)

		provider, err := mgr.Provider()
		if err != nil {
			return nil, err
		}
		start := time.Now()
		gen, err := provider.Generate(ctx, *req)
		duration := time.Since(start).Milliseconds()
		var usage ai.Usage
		if gen != nil {
			usage = gen.Usage
		}
		logAICall(db, ai.TaskGenerate, "cloud", mgr.CloudConfig().Model,
			err == nil, duration, p.SourceID, errText(err), usage)
		if err != nil {
			return nil, err
		}
		progress(80)

		for _, q := range gen.Questions[:min(len(gen.Questions), aiCount)] {
			// 二次额度校验（并发竞态防御：AI 生成耗时数秒，插入前额度可能已被并发任务占用）
			if p.SourceType == "question" &&
				countAITrainingForQuestion(ctx, db, p.SourceID) >= MaxAITrainingPerQuestion {
				break
			}
			// AI 返回的知识点名称解析回图谱 id（解析失败保留名称兜底）
			topics := []string{}
			for _, name := range q.TopicNames {
				if TopicIDByName != nil {
					if id := TopicIDByName(name); id != "" && id != name {
						topics = append(topics, id)
						continue
					}
				}
				topics = append(topics, name)
			}
			if p.SourceType == "topic" && p.SourceID != "" {
				topics = []string{p.SourceID}
			}
			id, err := insertTrainingQuestion(db, trainingQuestionRow{
				SourceQuestionID: sourceQuestionID(p),
				SourceTopicID:    sourceTopicID(p),
				Stem:             q.Stem,
				Options:          q.Options,
				Answer:           q.Answer,
				Solution:         q.Solution,
				Difficulty:       q.Difficulty,
				QuestionType:     q.QuestionType,
				TopicIDs:         topics,
				Rationale:        q.Rationale,
				AIProvider:       provider.Name(),
				AIModel:          mgr.CloudConfig().Model,
				CreatedAt:        now,
			})
			if err != nil {
				return nil, err
			}
			result.QuestionIDs = append(result.QuestionIDs, id)
			result.FromAI++
		}
		progress(100)

		logger.Info("训练题生成完成",
			zap.String("task_id", t.ID),
			zap.String("source_type", p.SourceType),
			zap.Int("from_kg", result.FromKG),
			zap.Int("from_ai", result.FromAI),
			zap.Int64("duration_ms", duration),
		)
		return result, nil
	}
}

func sourceQuestionID(p GeneratePayload) string {
	if p.SourceType == "question" {
		return p.SourceID
	}
	return ""
}

// resolveTrainingTopics 归一错题的知识点关联为可抽取的图谱 id 列表。
// 图谱 id 直接保留；名称式归因（AI 诊断的宽泛名称）联合投票解析到
// 同一真实考点，避免逐个模糊匹配发散到无关知识点（如「一元一次方程」
// 被发散到「一次函数与一元一次方程」）；最后只保留题库有题的节点。
// 年级不限制（学生跨级做题常见，跑偏风险由「题库有题」+数量上限控制）。
func resolveTrainingTopics(kgSvc *kg.Service, db *sql.DB, targets []string, questionID string) []string {
	engine := kgSvc.Engine()
	// 原题学科（兜底匹配域）
	subject := ""
	_ = db.QueryRow(`SELECT subject FROM wrong_questions WHERE id = ?`, questionID).Scan(&subject)

	seen := map[string]bool{}
	var out []string
	add := func(id string) {
		if id != "" && !seen[id] {
			seen[id] = true
			out = append(out, id)
		}
	}
	var names []string
	for _, t := range targets {
		if _, ok := engine.Get(t); ok {
			add(t) // 已是图谱 id
			continue
		}
		names = append(names, t)
	}
	if len(names) > 0 {
		for _, id := range engine.ResolveNamesBest(names, subject) {
			add(id)
		}
	}

	// 只保留题库有题的节点（最多取 4 个，避免抽取发散）
	var withQuestions []string
	for _, id := range out {
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM kg_questions WHERE topic_id = ?`, id).Scan(&n); err == nil && n > 0 {
			withQuestions = append(withQuestions, id)
			if len(withQuestions) >= 4 {
				break
			}
		}
	}
	return withQuestions
}

func sourceTopicID(p GeneratePayload) string {
	if p.SourceType == "topic" {
		return p.SourceID
	}
	return ""
}

// countAITrainingForQuestion 该错题已 AI 生成的训练题数（额度控制）。
func countAITrainingForQuestion(ctx context.Context, db *sql.DB, questionID string) int {
	var n int
	_ = db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM training_questions WHERE source_question_id = ? AND COALESCE(ai_provider,'') != ''`,
		questionID).Scan(&n)
	return n
}

// existingTrainingStems 该源已生成的训练题题干集合（防重复抽题）。
func existingTrainingStems(ctx context.Context, db *sql.DB, p GeneratePayload) map[string]bool {
	out := map[string]bool{}
	var rows *sql.Rows
	var err error
	if p.SourceType == "question" {
		rows, err = db.QueryContext(ctx,
			`SELECT COALESCE(stem,'') FROM training_questions WHERE source_question_id = ?`, p.SourceID)
	} else {
		rows, err = db.QueryContext(ctx,
			`SELECT COALESCE(stem,'') FROM training_questions WHERE source_topic_id = ? AND COALESCE(source_question_id,'') = ''`, p.SourceID)
	}
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var s string
		if rows.Scan(&s) == nil && s != "" {
			out[s] = true
		}
	}
	return out
}

// buildGenerateRequest 组装 AI 生成请求（按错题带原题上下文，按知识点带图谱上下文）。
func buildGenerateRequest(ctx context.Context, db *sql.DB, kgSvc *kg.Service, p GeneratePayload) (*ai.GenerateRequest, error) {
	req := &ai.GenerateRequest{Count: p.Count}

	if p.SourceType == "question" {
		var subject string
		var grade int
		var qType, stem, studentAns, diff, cats sql.NullString
		err := db.QueryRowContext(ctx, `
			SELECT subject, grade, question_type, stem, student_answer, difficulty, error_categories
			FROM wrong_questions WHERE id = ? AND deleted_at IS NULL`, p.SourceID).
			Scan(&subject, &grade, &qType, &stem, &studentAns, &diff, &cats)
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("错题不存在: %s", p.SourceID)
		}
		if err != nil {
			return nil, err
		}
		req.Subject, req.Grade = subject, grade
		req.Stem = stem.String
		req.QuestionType = qType.String
		req.StudentAnswer = studentAns.String
		req.Difficulty = diff.String
		if cats.Valid && cats.String != "" && cats.String != "null" {
			_ = json.Unmarshal([]byte(cats.String), &req.ErrorCategories)
		}
		targets, _, err := kgSvc.QuestionTopicIDs(ctx, p.SourceID)
		if err != nil {
			return nil, err
		}
		for _, id := range targets {
			if tp, ok := kgSvc.Engine().Get(id); ok {
				req.TopicNames = append(req.TopicNames, tp.Name)
			}
		}
		return req, nil
	}

	// 按知识点
	t, ok := kgSvc.Engine().Get(p.SourceID)
	if !ok {
		return nil, fmt.Errorf("知识点不存在: %s", p.SourceID)
	}
	req.Subject, req.Grade = t.Subject, t.Grade
	req.TopicName = t.Name
	req.TopicDescription = t.Description
	req.MasteryCriteria = t.MasteryCriteria
	req.TopicNames = []string{t.Name}
	return req, nil
}

// ---- 图谱题库抽取 ----

type kgQuestion struct {
	TopicID      string
	QuestionType string
	Difficulty   string
	Stem         string
	Answer       string
	Solution     string
	Options      map[string]string
}

// pickKGQuestions 从内置题库随机抽取知识点训练题（支持多个知识点混合抽取）。
func pickKGQuestions(ctx context.Context, db *sql.DB, topicIDs []string, count int) ([]*kgQuestion, error) {
	if len(topicIDs) == 0 || count <= 0 {
		return nil, nil
	}
	placeholders := strings.Repeat("?,", len(topicIDs))
	placeholders = placeholders[:len(placeholders)-1]
	args := make([]any, 0, len(topicIDs)+1)
	for _, id := range topicIDs {
		args = append(args, id)
	}
	args = append(args, count)
	rows, err := db.QueryContext(ctx, `
		SELECT topic_id, question_type, difficulty, stem, answer, COALESCE(solution,''), options
		FROM kg_questions WHERE topic_id IN (`+placeholders+`)
		ORDER BY RANDOM() LIMIT ?`, args...)
	if err != nil {
		return nil, fmt.Errorf("抽取图谱题库: %w", err)
	}
	defer rows.Close()

	var out []*kgQuestion
	for rows.Next() {
		var q kgQuestion
		var opts sql.NullString
		if err := rows.Scan(&q.TopicID, &q.QuestionType, &q.Difficulty, &q.Stem, &q.Answer, &q.Solution, &opts); err != nil {
			return nil, err
		}
		if opts.Valid && opts.String != "" && opts.String != "null" {
			var arr []struct {
				Key  string `json:"key"`
				Text string `json:"text"`
			}
			if json.Unmarshal([]byte(opts.String), &arr) == nil && len(arr) > 0 {
				q.Options = make(map[string]string, len(arr))
				for _, o := range arr {
					q.Options[o.Key] = o.Text
				}
			}
		}
		// 类型/难度归一化
		if q.QuestionType == "self" {
			q.QuestionType = "short"
		}
		if q.Difficulty == "challenge" {
			q.Difficulty = "advanced"
		}
		out = append(out, &q)
	}
	return out, rows.Err()
}

// ---- 写入 ----

type trainingQuestionRow struct {
	SourceQuestionID string
	SourceTopicID    string
	Stem             string
	Options          map[string]string
	Answer           string
	Solution         string
	Difficulty       string
	QuestionType     string
	TopicIDs         []string
	Rationale        string
	AIProvider       string
	AIModel          string
	CreatedAt        int64
}

func insertTrainingQuestion(db *sql.DB, r trainingQuestionRow) (string, error) {
	id := "t_" + uuid.NewString()[:12]
	opts, _ := json.Marshal(r.Options)
	if r.Options == nil {
		opts = nil
	}
	topics, _ := json.Marshal(r.TopicIDs)
	_, err := db.Exec(`INSERT INTO training_questions
		(id, source_question_id, source_topic_id, stem, options, answer, solution, difficulty, question_type, topic_ids, rationale, ai_provider, ai_model, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		id, r.SourceQuestionID, r.SourceTopicID, r.Stem, opts, r.Answer, r.Solution,
		r.Difficulty, r.QuestionType, string(topics), r.Rationale, r.AIProvider, r.AIModel, r.CreatedAt)
	if err != nil {
		return "", fmt.Errorf("写入训练题: %w", err)
	}
	return id, nil
}

// SubmitGenerate 提交训练题生成任务。
// ErrGenerateInProgress 同源生成任务进行中（防并发竞态与重复提交）。
var ErrGenerateInProgress = errors.New("该错题/知识点已有生成任务进行中，请稍候")

func SubmitGenerate(q *queue.Queue, sourceType, sourceID string, count int) (*queue.Task, error) {
	// 同源互斥：并发生成会导致 AI 额度检查竞态、重复抽题
	if q.HasActiveTask(ai.TaskGenerate, func(payload any) bool {
		p, ok := payload.(GeneratePayload)
		return ok && p.SourceID == sourceID
	}) {
		return nil, ErrGenerateInProgress
	}
	return q.Submit(ai.TaskGenerate, GeneratePayload{
		SourceType: sourceType,
		SourceID:   sourceID,
		Count:      count,
	})
}
