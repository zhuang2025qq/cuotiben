package api

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// RegisterUsage 注册 AI 用量统计路由（数据源 ai_calls 调用日志表）。
func RegisterUsage(r *gin.Engine, db *sql.DB) {
	r.GET("/api/v1/ai/usage", func(c *gin.Context) {
		days := atoiDefault(c.Query("days"), 30)
		if days < 1 || days > 90 {
			days = 30
		}
		cutoff := (time.Now().UnixMilli()/1000 - int64(days)*86400) * 1000

		out, err := queryUsage(c.Request.Context(), db, cutoff)
		if err != nil {
			failErr(c, err)
			return
		}
		c.JSON(http.StatusOK, out)
	})
}

// queryUsage 汇总指定时间窗内的调用、状态与 token 用量。
func queryUsage(ctx context.Context, db *sql.DB, cutoff int64) (gin.H, error) {
	// 汇总
	var calls, success int
	var prompt, completion int64
	err := db.QueryRowContext(ctx, `
		SELECT COUNT(*), COALESCE(SUM(status = 'success'), 0),
		       COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0)
		FROM ai_calls WHERE created_at >= ?`, cutoff).
		Scan(&calls, &success, &prompt, &completion)
	if err != nil {
		return nil, fmt.Errorf("汇总 AI 用量: %w", err)
	}

	// 按任务类型
	type taskRow struct {
		TaskType      string  `json:"task_type"`
		Calls         int     `json:"calls"`
		Success       int     `json:"success"`
		PromptTokens  int64   `json:"prompt_tokens"`
		CompletionTok int64   `json:"completion_tokens"`
		AvgDurationMs float64 `json:"avg_duration_ms"`
	}
	taskRows := []taskRow{}
	rows, err := db.QueryContext(ctx, `
		SELECT task_type, COUNT(*), COALESCE(SUM(status = 'success'), 0),
		       COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0),
		       COALESCE(AVG(duration_ms), 0)
		FROM ai_calls WHERE created_at >= ?
		GROUP BY task_type ORDER BY COUNT(*) DESC`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("按任务汇总 AI 用量: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var t taskRow
		if err := rows.Scan(&t.TaskType, &t.Calls, &t.Success, &t.PromptTokens, &t.CompletionTok, &t.AvgDurationMs); err != nil {
			return nil, err
		}
		taskRows = append(taskRows, t)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// 按天
	type dayRow struct {
		Date         string `json:"date"`
		Calls        int    `json:"calls"`
		PromptTokens int64  `json:"prompt_tokens"`
		CompletionTk int64  `json:"completion_tokens"`
	}
	dayRows := []dayRow{}
	drows, err := db.QueryContext(ctx, `
		SELECT date(created_at / 1000, 'unixepoch', 'localtime') AS d,
		       COUNT(*), COALESCE(SUM(prompt_tokens), 0), COALESCE(SUM(completion_tokens), 0)
		FROM ai_calls WHERE created_at >= ?
		GROUP BY d ORDER BY d`, cutoff)
	if err != nil {
		return nil, fmt.Errorf("按天汇总 AI 用量: %w", err)
	}
	defer drows.Close()
	for drows.Next() {
		var d dayRow
		if err := drows.Scan(&d.Date, &d.Calls, &d.PromptTokens, &d.CompletionTk); err != nil {
			return nil, err
		}
		dayRows = append(dayRows, d)
	}
	if err := drows.Err(); err != nil {
		return nil, err
	}

	// 最近调用（最多 50 条）
	type callRow struct {
		ID          int64  `json:"id"`
		TaskType    string `json:"task_type"`
		Model       string `json:"model"`
		Status      string `json:"status"`
		DurationMs  int64  `json:"duration_ms"`
		PromptTk    int64  `json:"prompt_tokens"`
		CompletionT int64  `json:"completion_tokens"`
		Error       string `json:"error"`
		CreatedAt   int64  `json:"created_at"`
	}
	callRows := []callRow{}
	crows, err := db.QueryContext(ctx, `
		SELECT id, task_type, COALESCE(model, ''), status, COALESCE(duration_ms, 0),
		       COALESCE(prompt_tokens, 0), COALESCE(completion_tokens, 0), COALESCE(error, ''), created_at
		FROM ai_calls ORDER BY created_at DESC LIMIT 50`)
	if err != nil {
		return nil, fmt.Errorf("查询最近 AI 调用: %w", err)
	}
	defer crows.Close()
	for crows.Next() {
		var r callRow
		if err := crows.Scan(&r.ID, &r.TaskType, &r.Model, &r.Status, &r.DurationMs, &r.PromptTk, &r.CompletionT, &r.Error, &r.CreatedAt); err != nil {
			return nil, err
		}
		callRows = append(callRows, r)
	}
	if err := crows.Err(); err != nil {
		return nil, err
	}

	return gin.H{
		"summary": gin.H{
			"calls":             calls,
			"success":           success,
			"failed":            calls - success,
			"prompt_tokens":     prompt,
			"completion_tokens": completion,
		},
		"by_task": taskRows,
		"daily":   dayRows,
		"recent":  callRows,
	}, nil
}
