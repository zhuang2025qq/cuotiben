package api

import (
	"database/sql"
	"errors"
	"io"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/imgproc"
	"cuotiben/internal/kg"
	"cuotiben/internal/platform"
	"cuotiben/internal/queue"
	"cuotiben/internal/service"
)

// RegisterQuestions 注册错题相关路由。
func RegisterQuestions(r *gin.Engine, db *sql.DB, q *queue.Queue, kgSvc *kg.Service) {
	h := &questionsHandler{db: db, q: q, kgSvc: kgSvc}

	r.POST("/api/v1/questions/upload", h.upload)
	r.POST("/api/v1/questions", h.create)
	r.GET("/api/v1/questions", h.list)
	r.GET("/api/v1/questions/:id", h.get)
	r.PUT("/api/v1/questions/:id", h.update)
	r.DELETE("/api/v1/questions/:id", h.remove)
	r.POST("/api/v1/questions/:id/analyze", h.analyze)
}

type questionsHandler struct {
	db    *sql.DB
	q     *queue.Queue
	kgSvc *kg.Service
}

// upload 上传图片 → 创建 AI 提取任务。
func (h *questionsHandler) upload(c *gin.Context) {
	fh, err := c.FormFile("image")
	if err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "缺少图片文件字段 image")
		return
	}
	if fh.Size > imgproc.MaxUploadBytes {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "图片超过 10MB 上限")
		return
	}
	f, err := fh.Open()
	if err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "读取上传文件失败")
		return
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, imgproc.MaxUploadBytes+1))
	if err != nil || len(raw) > imgproc.MaxUploadBytes {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "读取上传文件失败")
		return
	}

	subject := c.DefaultPostForm("subject", "math")
	grade, _ := strconv.Atoi(c.DefaultPostForm("grade", "7"))

	// 保留原始后缀，内容以文件头为准（imgproc.Process 负责解码校验）
	ext := extOf(fh.Filename)
	name, err := platform.SaveUpload(raw, ext)
	if err != nil {
		failErr(c, err)
		return
	}

	task, err := h.q.Submit("extract", service.ExtractPayload{
		UploadName: name,
		Subject:    subject,
		Grade:      grade,
	})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, CodeInternal, "任务队列已满，请稍后重试")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"task_id": task.ID, "status": task.Status})
}

// create 确认入库（AI 提取确认 / 手动录入共用）。
func (h *questionsHandler) create(c *gin.Context) {
	var in service.QuestionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
		return
	}
	detail, err := service.CreateQuestion(h.db, in)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, detail)
}

// list 列表 + 筛选 + 搜索。
func (h *questionsHandler) list(c *gin.Context) {
	p := service.ListParams{
		Subject:      c.Query("subject"),
		Grade:        atoiDefault(c.Query("grade"), 0),
		QuestionType: c.Query("question_type"),
		Difficulty:   c.Query("difficulty"),
		Status:       c.Query("status"),
		Keyword:      c.Query("keyword"),
		TopicID:      c.Query("topic_id"),
		Page:         atoiDefault(c.Query("page"), 1),
		PageSize:     atoiDefault(c.Query("page_size"), 20),
	}
	items, total, err := service.ListQuestions(h.db, p)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": p.Page, "page_size": p.PageSize})
}

// get 详情。
func (h *questionsHandler) get(c *gin.Context) {
	detail, err := service.GetQuestion(h.db, c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "错题不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// update 更新。
func (h *questionsHandler) update(c *gin.Context) {
	var in service.QuestionInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
		return
	}
	if err := service.UpdateQuestion(h.db, c.Param("id"), in); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, CodeNotFound, "错题不存在")
			return
		}
		failErr(c, err)
		return
	}
	detail, err := service.GetQuestion(h.db, c.Param("id"))
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// remove 软删除。
func (h *questionsHandler) remove(c *gin.Context) {
	if err := service.SoftDeleteQuestion(h.db, c.Param("id")); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, CodeNotFound, "错题不存在")
			return
		}
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

// analyze 触发 AI 错因分析（异步任务）。
func (h *questionsHandler) analyze(c *gin.Context) {
	id := c.Param("id")
	// 校验错题存在
	if _, err := service.GetQuestion(h.db, id); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			fail(c, http.StatusNotFound, CodeNotFound, "错题不存在")
			return
		}
		failErr(c, err)
		return
	}
	task, err := service.SubmitDiagnose(h.q, id)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, CodeInternal, "任务队列已满，请稍后重试")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"task_id": task.ID, "status": task.Status})
}

func atoiDefault(s string, def int) int {
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

func extOf(name string) string {
	for i := len(name) - 1; i >= 0; i-- {
		if name[i] == '.' {
			return name[i:]
		}
	}
	return ".jpg"
}
