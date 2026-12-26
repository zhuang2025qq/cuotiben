package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
	"cuotiben/internal/queue"
)

// DiagnosePayload 错因分析任务参数。
type DiagnosePayload struct {
	QuestionID string `json:"question_id"`
}

// NewDiagnoseHandler 构造 AI 错因分析任务处理器。
func NewDiagnoseHandler(mgr *ai.Manager, db *sql.DB, kgSvc *kg.Service, logger *zap.Logger) queue.Handler {
	return func(ctx context.Context, t *queue.Task, progress func(int)) (any, error) {
		var p DiagnosePayload
		raw, _ := json.Marshal(t.Payload)
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("任务参数错误: %w", err)
		}
		if p.QuestionID == "" {
			return nil, fmt.Errorf("缺少题目 id")
		}

		// 读取错题
		var subject string
		var grade int
		var qType, stem, studentAns, correctAns, solution string
		var opts sql.NullString
		err := db.QueryRowContext(ctx, `
			SELECT subject, grade, question_type, stem, COALESCE(student_answer,''),
			       COALESCE(correct_answer,''), COALESCE(solution,''), options
			FROM wrong_questions WHERE id = ? AND deleted_at IS NULL`, p.QuestionID).
			Scan(&subject, &grade, &qType, &stem, &studentAns, &correctAns, &solution, &opts)
		if err == sql.ErrNoRows {
			return nil, fmt.Errorf("错题不存在: %s", p.QuestionID)
		}
		if err != nil {
			return nil, fmt.Errorf("读取错题: %w", err)
		}
		progress(15)

		// 组装知识点上下文（target 知识点 + 各自直接先修点）
		var topicCtx []ai.TopicContext
		if kgSvc != nil {
			targets, _, err := kgSvc.QuestionTopicIDs(ctx, p.QuestionID)
			if err != nil {
				return nil, fmt.Errorf("读取关联知识点: %w", err)
			}
			for _, id := range targets {
				tp, ok := kgSvc.Engine().Get(id)
				if !ok {
					continue // 自定义知识点无图谱上下文
				}
				tc := ai.TopicContext{
					Name:            tp.Name,
					Description:     tp.Description,
					MasteryCriteria: tp.MasteryCriteria,
				}
				for _, e := range kgSvc.Engine().PrereqsOf(id) {
					if e.Strength != "hard" {
						continue
					}
					if pre, ok := kgSvc.Engine().Get(e.PrerequisiteID); ok {
						tc.Prereqs = append(tc.Prereqs, pre.Name)
					}
				}
				topicCtx = append(topicCtx, tc)
			}
		}
		progress(25)

		// 学习者画像（跨会话）：判断反复出错还是偶发；失败降级为不注入
		topicNames := make([]string, 0, len(topicCtx))
		for _, tc := range topicCtx {
			topicNames = append(topicNames, tc.Name)
		}
		var profile string
		if p, perr := BuildLearnerProfile(ctx, db, subject, grade, topicNames); perr != nil {
			if logger != nil {
				logger.Warn("构建学习者画像失败，本次不注入", zap.Error(perr))
			}
		} else {
			profile = p
		}
		// 云资料库参考资料（IMA 入站同步缓存；无命中为空串，不注入）
		reference := BuildKnowledgeReference(ctx, db, topicNames)

		provider, err := mgr.Provider()
		if err != nil {
			return nil, err
		}
		progress(30)

		start := time.Now()
		result, err := provider.Diagnose(ctx, ai.DiagnoseRequest{
			Subject:       subject,
			Grade:         grade,
			QuestionType:  qType,
			Stem:          stem,
			StudentAnswer: studentAns,
			CorrectAnswer: correctAns,
			Solution:      solution,
			Topics:        topicCtx,
			Profile:       profile,
			Reference:     reference,
		})
		duration := time.Since(start).Milliseconds()

		var usage ai.Usage
		if result != nil {
			usage = result.Usage
		}
		logAICall(db, ai.TaskDiagnose, "cloud", mgr.CloudConfig().Model,
			err == nil, duration, p.QuestionID, errText(err), usage)
		if err != nil {
			return nil, err
		}
		progress(75)

		// 结果落库：主表字段 + gap 关联
		catsJSON, _ := json.Marshal(result.ErrorCategories)
		if _, err := db.ExecContext(ctx, `
			UPDATE wrong_questions SET
				error_categories = ?, root_cause = ?, specific_mistake = ?,
				suggestion = ?, ai_confidence = ?, ai_provider = ?, ai_model = ?, updated_at = ?
			WHERE id = ?`,
			string(catsJSON), result.RootCause, result.SpecificMistake,
			result.Suggestion, result.Confidence, provider.Name(), mgr.CloudConfig().Model,
			time.Now().UnixMilli(), p.QuestionID); err != nil {
			return nil, fmt.Errorf("保存诊断结果: %w", err)
		}

		if kgSvc != nil {
			// 清旧 gap 记录，写入新 gap（名称 → 图谱 id 解析，未匹配保留名称）
			if _, err := db.ExecContext(ctx,
				`DELETE FROM question_topics WHERE question_id = ? AND relation IN ('gap','prereq_gap')`, p.QuestionID); err != nil {
				return nil, fmt.Errorf("清理旧缺口记录: %w", err)
			}
			now := time.Now().UnixMilli()
			for _, name := range result.KnowledgeGaps {
				insertTopicRelation(db, p.QuestionID, kgSvc.Engine().ResolveName(name), "gap", now)
			}
			for _, name := range result.PrerequisiteGaps {
				insertTopicRelation(db, p.QuestionID, kgSvc.Engine().ResolveName(name), "prereq_gap", now)
			}
		}
		progress(100)

		logger.Info("AI 诊断完成",
			zap.String("task_id", t.ID),
			zap.String("question_id", p.QuestionID),
			zap.String("error_categories", strings.Join(result.ErrorCategories, ",")),
			zap.Float64("confidence", result.Confidence),
			zap.Int64("duration_ms", duration),
		)
		return result, nil
	}
}

// insertTopicRelation 写入知识点关联（冲突忽略）。
func insertTopicRelation(db *sql.DB, questionID, topicID, relation string, now int64) {
	if topicID == "" {
		return
	}
	_, _ = db.Exec(`INSERT OR IGNORE INTO question_topics(question_id, topic_id, relation, is_confirmed, created_at)
		VALUES (?, ?, ?, 1, ?)`, questionID, topicID, relation, now)
}

// SubmitDiagnose 提交错因分析任务。
func SubmitDiagnose(q *queue.Queue, questionID string) (*queue.Task, error) {
	return q.Submit(ai.TaskDiagnose, DiagnosePayload{QuestionID: questionID})
}
