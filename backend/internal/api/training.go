package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/queue"
	"cuotiben/internal/service"
)

// RegisterTraining 注册训练相关路由。
func RegisterTraining(r *gin.Engine, db *sql.DB, q *queue.Queue) {
	h := &trainingHandler{db: db, q: q}

	r.POST("/api/v1/training/generate", h.generate)
	r.GET("/api/v1/training/questions", h.list)
	r.GET("/api/v1/training/questions/:id", h.get)
	r.POST("/api/v1/training/questions/:id/answer", h.answer)
	r.GET("/api/v1/training/records", h.records)
}

type trainingHandler struct {
	db *sql.DB
	q  *queue.Queue
}

// generate 生成训练题（异步任务）。
func (h *trainingHandler) generate(c *gin.Context) {
	var in struct {
		SourceType string `json:"source_type" binding:"required,oneof=question topic"`
		SourceID   string `json:"source_id" binding:"required"`
		Count      int    `json:"count"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: source_type(question|topic) 与 source_id 必填")
		return
	}
	if in.Count <= 0 {
		in.Count = 3
	}
	if in.Count > 6 {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "单次生成数量不能超过 6")
		return
	}
	task, err := service.SubmitGenerate(h.q, in.SourceType, in.SourceID, in.Count)
	if err != nil {
		if errors.Is(err, service.ErrGenerateInProgress) {
			fail(c, http.StatusConflict, CodeInvalidParam, err.Error())
			return
		}
		fail(c, http.StatusServiceUnavailable, CodeInternal, "任务队列已满，请稍后重试")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"task_id": task.ID, "status": task.Status})
}

// list 训练题列表。
func (h *trainingHandler) list(c *gin.Context) {
	p := service.TrainingListParams{
		SourceQuestionID: c.Query("source_question_id"),
		SourceTopicID:    c.Query("source_topic_id"),
		Page:             atoiDefault(c.Query("page"), 1),
		PageSize:         atoiDefault(c.Query("page_size"), 20),
	}
	items, total, err := service.ListTrainingQuestions(h.db, p)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": p.Page, "page_size": p.PageSize})
}

// get 训练题详情。
func (h *trainingHandler) get(c *gin.Context) {
	d, err := service.GetTrainingQuestion(h.db, c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "训练题不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, d)
}

// answer 提交作答（自动判分/自评）。
func (h *trainingHandler) answer(c *gin.Context) {
	var in service.AnswerInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
		return
	}
	res, err := service.AnswerTrainingQuestion(h.db, c.Param("id"), in)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "训练题不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

// records 训练记录列表。
func (h *trainingHandler) records(c *gin.Context) {
	items, total, err := service.ListTrainingRecords(h.db, atoiDefault(c.Query("page"), 1), atoiDefault(c.Query("page_size"), 20))
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}
