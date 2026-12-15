package service

// 诊断题库更新：为指定知识点重新生成 AI 诊断题并替换旧题。
// 诊断选题 L1 层（AI 诊断题库）优先随机复用 → 刷新后新题立即生效；
// 生成失败的知识点保留旧题，不影响使用。

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
)

// DiagnoseBankRefreshJob 题库刷新任务状态（异步，前端轮询）。
type DiagnoseBankRefreshJob struct {
	Running      bool     `json:"running"`
	Subject      string   `json:"subject"`
	Grade        int      `json:"grade"`
	Total        int      `json:"total"`                   // 知识点数
	Done         int      `json:"done"`                    // 已处理（含失败）
	Failed       int      `json:"failed"`                  // 生成失败（旧题保留）
	CurrentTopic string   `json:"current_topic,omitempty"` // 正在生成
	StartedAt    int64    `json:"started_at"`
	FinishedAt   int64    `json:"finished_at,omitempty"`
	Errors       []string `json:"errors,omitempty"` // 失败摘要（最近 10 条）
}

// 刷新任务仓库（单机同时只允许一个）。
var bankRefresh = struct {
	sync.Mutex
	job *DiagnoseBankRefreshJob
}{}

// StartDiagnoseBankRefresh 启动题库刷新任务：逐知识点生成 count 道全新诊断题，
// 成功后事务替换该知识点的旧 AI 诊断题；失败保留旧题。全量更新慎用（AI 调用
// 次数 = 知识点数，耗时与额度消耗随之增长）。
func StartDiagnoseBankRefresh(db *sql.DB, mgr *ai.Manager, logger *zap.Logger,
	subject string, grade int, topicIDs []string, count int) (*DiagnoseBankRefreshJob, error) {
	bankRefresh.Lock()
	defer bankRefresh.Unlock()
	if bankRefresh.job != nil && bankRefresh.job.Running {
		return nil, fmt.Errorf("已有题库更新任务进行中，请等待完成")
	}
	if _, err := mgr.Provider(); err != nil {
		return nil, fmt.Errorf("AI 未配置或不可用，请先在设置页配置")
	}
	if len(topicIDs) == 0 || len(topicIDs) > 200 {
		return nil, fmt.Errorf("知识点数量须为 1-200")
	}
	if count < 3 {
		count = 3
	}
	if count > 10 {
		count = 10
	}
	job := &DiagnoseBankRefreshJob{
		Running:   true,
		Subject:   subject,
		Grade:     grade,
		Total:     len(topicIDs),
		StartedAt: time.Now().UnixMilli(),
	}
	bankRefresh.job = job
	// 脱离请求生命周期（请求结束 ctx 取消不影响后台生成）
	go runDiagnoseBankRefresh(db, mgr, logger, job, topicIDs, count)
	return job, nil
}

// GetDiagnoseBankRefresh 当前（或最近一次）刷新任务状态（返回拷贝，读安全）。
func GetDiagnoseBankRefresh() *DiagnoseBankRefreshJob {
	bankRefresh.Lock()
	defer bankRefresh.Unlock()
	j := bankRefresh.job
	if j == nil {
		return nil
	}
	cp := *j
	if len(j.Errors) > 0 {
		cp.Errors = append([]string{}, j.Errors...)
	}
	return &cp
}

// bankRefreshStep 更新任务进度（Done++；失败时记录摘要）。
func bankRefreshStep(fail bool, tid, name, msg string) {
	bankRefresh.Lock()
	defer bankRefresh.Unlock()
	j := bankRefresh.job
	if j == nil {
		return
	}
	j.Done++
	if fail {
		j.Failed++
		label := name
		if label == "" {
			label = tid
		}
		if len(j.Errors) < 10 {
			j.Errors = append(j.Errors, label+"："+msg)
		}
	}
}

func runDiagnoseBankRefresh(db *sql.DB, mgr *ai.Manager, logger *zap.Logger,
	job *DiagnoseBankRefreshJob, topicIDs []string, count int) {
	provider, err := mgr.Provider()
	if err != nil {
		bankRefresh.Lock()
		job.Running = false
		job.FinishedAt = time.Now().UnixMilli()
		job.Errors = append(job.Errors, "AI 不可用："+err.Error())
		bankRefresh.Unlock()
		return
	}
	// 知识点名称（进度展示）
	names := make(map[string]string, len(topicIDs))
	for _, tid := range topicIDs {
		var nm string
		if err := db.QueryRow(`SELECT name FROM kg_topics WHERE topic_id = ?`, tid).Scan(&nm); err == nil {
			names[tid] = nm
		}
	}
	ctx := context.Background()
	for _, tid := range topicIDs {
		bankRefresh.Lock()
		job.CurrentTopic = names[tid]
		bankRefresh.Unlock()

		req := ai.GenerateRequest{
			Subject: job.Subject,
			Grade:   job.Grade,
			Count:   count,
			// 单知识点全新生成：避免与旧题雷同
			TopicName: names[tid],
			TopicDescription: "请为该知识点生成全新的诊断题，用于评估学生掌握情况" +
				"（难度由易到难搭配，优先可自动判分的 choice/numeric 题型）",
		}
		gen, err := provider.Generate(ctx, req)
		if err != nil {
			bankRefreshStep(true, tid, names[tid], "AI 生成失败："+err.Error())
			continue
		}
		if gen == nil || len(gen.Questions) == 0 {
			bankRefreshStep(true, tid, names[tid], "AI 未返回有效题目")
			continue
		}
		// 事务替换：删旧题 → 插新题（任一失败回滚，保留旧题）
		if err := replaceDiagnoseQuestions(db, tid, job, gen, provider); err != nil {
			bankRefreshStep(true, tid, names[tid], err.Error())
			logger.Warn("题库更新失败", zap.String("topic", tid), zap.Error(err))
			continue
		}
		bankRefreshStep(false, tid, names[tid], "")
	}
	bankRefresh.Lock()
	job.Running = false
	job.CurrentTopic = ""
	job.FinishedAt = time.Now().UnixMilli()
	bankRefresh.Unlock()
	logger.Info("题库更新完成",
		zap.Int("total", job.Total), zap.Int("failed", job.Failed))
}

// replaceDiagnoseQuestions 事务替换知识点旧题。
func replaceDiagnoseQuestions(db *sql.DB, tid string, job *DiagnoseBankRefreshJob,
	gen *ai.GenerateResult, provider interface{ Name() string }) error {
	tx, err := db.Begin()
	if err != nil {
		return fmt.Errorf("开启事务失败: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM diagnose_questions WHERE topic_ids LIKE ?`,
		`%"`+tid+`"%`); err != nil {
		return fmt.Errorf("删除旧题失败: %w", err)
	}
	inserted := 0
	for _, q := range gen.Questions {
		if q.Stem == "" || q.Answer == "" {
			continue
		}
		qType := q.QuestionType
		if qType != "choice" && qType != "numeric" {
			qType = "short"
		}
		q.QuestionType = qType
		if err := insertDiagnoseQuestion(tx, "dq_"+uuid.NewString()[:12], []string{tid},
			job.Subject, job.Grade, q, provider.Name()); err != nil {
			return fmt.Errorf("新题入库失败: %w", err)
		}
		inserted++
	}
	if inserted == 0 {
		return fmt.Errorf("生成题目均无效（缺题干或答案）")
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("提交事务失败: %w", err)
	}
	return nil
}
