package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/queue"
)

// RegisterTasks 注册任务查询路由：轮询 + SSE。
func RegisterTasks(r *gin.Engine, q *queue.Queue) {
	r.GET("/api/v1/tasks/:id", func(c *gin.Context) {
		t, ok := q.Get(c.Param("id"))
		if !ok {
			fail(c, http.StatusNotFound, CodeNotFound, "任务不存在或已过期")
			return
		}
		c.JSON(http.StatusOK, t)
	})

	// SSE 进度流：每 500ms 推送任务状态，终态后结束
	r.GET("/api/v1/tasks/:id/events", func(c *gin.Context) {
		id := c.Param("id")
		if _, ok := q.Get(id); !ok {
			fail(c, http.StatusNotFound, CodeNotFound, "任务不存在或已过期")
			return
		}
		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")

		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		deadline := time.Now().Add(10 * time.Minute)

		c.SSEvent("progress", mustGetTask(q, id))
		c.Writer.Flush()

		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-ticker.C:
				t, ok := q.Get(id)
				if !ok {
					return
				}
				c.SSEvent("progress", t)
				c.Writer.Flush()
				switch t.Status {
				case queue.StatusSucceeded, queue.StatusFailed, queue.StatusCancelled:
					return
				}
				if time.Now().After(deadline) {
					return
				}
			}
		}
	})
}

func mustGetTask(q *queue.Queue, id string) *queue.Task {
	t, _ := q.Get(id)
	return t
}
