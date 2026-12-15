package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/imgproc"
	"cuotiben/internal/platform"
	"cuotiben/internal/queue"
)

// ExtractPayload 提取任务参数。
type ExtractPayload struct {
	UploadName string `json:"upload_name"` // uploads/ 下临时文件名
	Subject    string `json:"subject"`
	Grade      int    `json:"grade"`
}

// ExtractTaskResult 提取任务结果（前端确认入库时回传 upload_name）。
type ExtractTaskResult struct {
	Draft      *ai.ExtractResult `json:"draft"`
	UploadName string            `json:"upload_name"`
}

// NewExtractHandler 构造 AI 提取任务处理器。
func NewExtractHandler(mgr *ai.Manager, db *sql.DB, logger *zap.Logger) queue.Handler {
	return func(ctx context.Context, t *queue.Task, progress func(int)) (any, error) {
		var p ExtractPayload
		raw, _ := json.Marshal(t.Payload)
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, fmt.Errorf("任务参数错误: %w", err)
		}
		if p.UploadName == "" {
			return nil, fmt.Errorf("缺少上传文件")
		}

		upPath, err := platform.UploadPath(p.UploadName)
		if err != nil {
			return nil, err
		}
		rawImg, err := os.ReadFile(upPath)
		if err != nil {
			return nil, fmt.Errorf("读取上传文件失败: %w", err)
		}
		progress(15)

		// 发给 AI 前本地预处理：灰度化 + 缩小（1536）+ 锐化，降低 vision token 成本与传输耗时
		jpegBytes, err := imgproc.ProcessForAI(rawImg)
		if err != nil {
			return nil, err
		}
		progress(25)

		provider, err := mgr.Provider()
		if err != nil {
			// 未配置 AI：保留临时文件供后续重新分析
			return nil, err
		}
		progress(30)

		start := time.Now()
		result, err := provider.Extract(ctx, ai.ExtractRequest{
			ImageJPEG: jpegBytes,
			Subject:   p.Subject,
			Grade:     p.Grade,
		})
		duration := time.Since(start).Milliseconds()
		reqHash := ai.RequestHash(jpegBytes)

		var usage ai.Usage
		if result != nil {
			usage = result.Usage
		}
		logAICall(db, ai.TaskExtract, "cloud", mgr.CloudConfig().Model,
			err == nil, duration, reqHash, errText(err), usage)

		if err != nil {
			// 提取失败保留临时文件，用户可稍后重新分析
			return nil, err
		}
		// 图谱年级推断：知识点命中图谱则以课标年级覆盖 AI 粗判（确认表单预填更准，用户仍可手改）
		applyGradeInference(result, p.Subject)
		progress(100)

		logger.Info("AI 提取完成",
			zap.String("task_id", t.ID),
			zap.String("question_type", result.QuestionType),
			zap.Float64("confidence", result.Confidence),
			zap.Int64("duration_ms", duration),
		)
		return ExtractTaskResult{Draft: result, UploadName: p.UploadName}, nil
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// applyGradeInference 用图谱年级修正 AI 粗判的预填年级：
// 学科优先取 AI 识别结果（空则回退上传学科）；知识点命中图谱时覆盖，
// 未命中保持 AI 判断。
func applyGradeInference(result *ai.ExtractResult, subject string) {
	if result == nil || InferGradeByTopics == nil {
		return
	}
	s := result.Subject
	if s == "" {
		s = subject
	}
	if g, ok := InferGradeByTopics(result.CandidateTopics, s); ok {
		result.Grade = g
	}
}

// logAICall 记录 AI 调用日志（失败不影响主流程）。
func logAICall(db *sql.DB, taskType, provider, model string, ok bool, durationMs int64, reqHash string, errMsg string, usage ai.Usage) {
	status := "success"
	if !ok {
		status = "failed"
	}
	_, _ = db.Exec(`INSERT INTO ai_calls(task_type, provider, model, status, duration_ms, prompt_tokens, completion_tokens, error, request_hash, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		taskType, provider, model, status, durationMs, usage.PromptTokens, usage.CompletionTokens, errMsg, reqHash, time.Now().UnixMilli())
}

// ReAnalyze 对已有上传文件重新提交提取任务（AI 失败重试用）。
func ReAnalyze(q *queue.Queue, uploadName, subject string, grade int) (*queue.Task, error) {
	return q.Submit(ai.TaskExtract, ExtractPayload{
		UploadName: uploadName,
		Subject:    subject,
		Grade:      grade,
	})
}
