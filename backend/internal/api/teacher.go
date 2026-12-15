package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
	"cuotiben/internal/service"
)

// RegisterTeacher 注册 AI 数学老师（答疑）路由。
func RegisterTeacher(r *gin.Engine, db *sql.DB, kgSvc *kg.Service, aiMgr *ai.Manager, logger *zap.Logger) {
	h := &teacherHandler{db: db, kgSvc: kgSvc, aiMgr: aiMgr, logger: logger}
	r.POST("/api/v1/teacher/sessions", h.create)
	r.GET("/api/v1/teacher/sessions", h.list)
	r.GET("/api/v1/teacher/sessions/:id", h.get)
	r.POST("/api/v1/teacher/sessions/:id/chat", h.chat)
	r.DELETE("/api/v1/teacher/sessions/:id", h.remove)
}

type teacherHandler struct {
	db     *sql.DB
	kgSvc  *kg.Service
	aiMgr  *ai.Manager
	logger *zap.Logger
}

// create 创建答疑会话（可关联一道错题或一个知识点作为求助背景）。
func (h *teacherHandler) create(c *gin.Context) {
	var in struct {
		Subject    string `json:"subject"`
		Grade      int    `json:"grade"`
		QuestionID string `json:"question_id"`
		TopicID    string `json:"topic_id"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误")
		return
	}
	s, err := service.CreateTeacherSession(c.Request.Context(), h.db, h.kgSvc, service.CreateTeacherSessionInput{
		Subject:    in.Subject,
		Grade:      in.Grade,
		QuestionID: in.QuestionID,
		TopicID:    in.TopicID,
	})
	if err != nil {
		failTeacherErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, s)
}

// list 答疑会话列表（最近更新在前）。
func (h *teacherHandler) list(c *gin.Context) {
	limit := atoiDefault(c.Query("limit"), 50)
	items, err := service.ListTeacherSessions(c.Request.Context(), h.db, limit)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

// get 答疑会话详情（含全部消息）。
func (h *teacherHandler) get(c *gin.Context) {
	s, msgs, err := service.GetTeacherSession(c.Request.Context(), h.db, c.Param("id"))
	if err != nil {
		failTeacherErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"session": s, "messages": msgs})
}

// chat 学生提问，返回老师回复（同步；AI 未配置返回 503）。
func (h *teacherHandler) chat(c *gin.Context) {
	var in struct {
		Content string `json:"content" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "消息内容不能为空")
		return
	}
	reply, err := service.TeacherChat(c.Request.Context(), h.db, h.kgSvc, h.aiMgr, h.logger, c.Param("id"), in.Content)
	if err != nil {
		if errors.Is(err, ai.ErrNotConfigured) {
			fail(c, http.StatusServiceUnavailable, CodeAINotReady, "AI 尚未配置，请先在设置页完成配置")
			return
		}
		failTeacherErr(c, err)
		return
	}
	c.JSON(http.StatusOK, reply)
}

// remove 软删除答疑会话。
func (h *teacherHandler) remove(c *gin.Context) {
	if err := service.DeleteTeacherSession(c.Request.Context(), h.db, c.Param("id")); err != nil {
		failTeacherErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// failTeacherErr 答疑错误统一映射：会话不存在 404、业务校验 400、其余 500。
func failTeacherErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrTeacherNotFound):
		fail(c, http.StatusNotFound, CodeNotFound, "答疑会话不存在")
	case errors.Is(err, service.ErrTeacherBadInput):
		fail(c, http.StatusBadRequest, CodeInvalidParam, err.Error())
	default:
		failErr(c, err)
	}
}
