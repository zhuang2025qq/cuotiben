package api

import (
	"database/sql"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"cuotiben/internal/ai"
	"cuotiben/internal/kg"
	"cuotiben/internal/service"
)

// RegisterDiagnose 注册知识诊断路由。
func RegisterDiagnose(r *gin.Engine, db *sql.DB, kgSvc *kg.Service, aiMgr *ai.Manager, logger *zap.Logger) {
	h := &diagnoseHandler{db: db, kgSvc: kgSvc, aiMgr: aiMgr, logger: logger}
	r.GET("/api/v1/diagnose/plan", h.plan)
	r.POST("/api/v1/diagnose/sessions", h.create)
	r.GET("/api/v1/diagnose/sessions/:id", h.get)
	r.POST("/api/v1/diagnose/sessions/:id/answer", h.answer)
	r.GET("/api/v1/diagnose/sessions/:id/report", h.report)
	r.GET("/api/v1/diagnose/reports", h.reports)
	// 诊断题库更新（部分/全量）：AI 重新生成并替换旧题
	r.POST("/api/v1/diagnose/bank/refresh", h.bankRefresh)
	r.GET("/api/v1/diagnose/bank/refresh/status", h.bankRefreshStatus)
}

type diagnoseHandler struct {
	db     *sql.DB
	kgSvc  *kg.Service
	aiMgr  *ai.Manager
	logger *zap.Logger
}

// plan 诊断计划：某年级学科可诊断的知识点清单（内置题库有题的节点）。
func (h *diagnoseHandler) plan(c *gin.Context) {
	subject := c.DefaultQuery("subject", "math")
	grade := atoiDefault(c.Query("grade"), 0)
	if grade < 1 || grade > 12 {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "grade 必须为 1-12")
		return
	}
	items, err := service.PlanDiagnose(h.db, subject, grade)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

// create 创建诊断会话：为所选知识点各选一道诊断题。
func (h *diagnoseHandler) create(c *gin.Context) {
	var in struct {
		Subject  string   `json:"subject"`
		Grade    int      `json:"grade"`
		TopicIDs []string `json:"topic_ids" binding:"required,min=1,max=60"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请选择要诊断的知识点（最多 60 个）")
		return
	}
	if in.Subject == "" {
		in.Subject = "math"
	}
	if in.Grade < 1 || in.Grade > 12 {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "grade 必须为 1-12")
		return
	}
	s, err := service.CreateDiagnoseSession(c.Request.Context(), h.db, h.aiMgr, h.logger, in.Subject, in.Grade, in.TopicIDs)
	if err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, err.Error())
		return
	}
	c.JSON(http.StatusOK, service.DiagnoseSessionPublic(s))
}

// get 查询诊断会话（当前题不含答案）。
func (h *diagnoseHandler) get(c *gin.Context) {
	s, ok := service.GetDiagnoseSession(c.Param("id"))
	if !ok {
		fail(c, http.StatusNotFound, CodeNotFound, "诊断会话不存在或已过期")
		return
	}
	c.JSON(http.StatusOK, service.DiagnoseSessionPublic(s))
}

// answer 提交当前题作答：判分并前进到下一题。
func (h *diagnoseHandler) answer(c *gin.Context) {
	var in service.AnswerInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误")
		return
	}
	res, err := service.AnswerDiagnose(h.db, h.kgSvc, h.logger, c.Param("id"), in)
	if err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, err.Error())
		return
	}
	c.JSON(http.StatusOK, res)
}

// report 诊断报告：掌握/薄弱清单与薄弱点先修链。
func (h *diagnoseHandler) report(c *gin.Context) {
	rep, err := service.DiagnoseReportOf(h.db, h.kgSvc, c.Param("id"))
	if err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, err.Error())
		return
	}
	c.JSON(http.StatusOK, rep)
}

// reports 历史诊断报告列表（按完成时间倒序，报告完成即存档）。
func (h *diagnoseHandler) reports(c *gin.Context) {
	limit := atoiDefault(c.Query("limit"), 50)
	items, err := service.ListDiagnoseReports(h.db, limit)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

// bankRefresh 更新诊断题库：为所选知识点重新生成 AI 诊断题并替换旧题
// （异步任务，逐知识点生成，前端轮询 status；全量更新 = 传全部知识点，慎用）。
func (h *diagnoseHandler) bankRefresh(c *gin.Context) {
	var in struct {
		Subject  string   `json:"subject"`
		Grade    int      `json:"grade"`
		TopicIDs []string `json:"topic_ids" binding:"required,min=1,max=200"`
		Count    int      `json:"count"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请选择要更新的知识点（1-200 个）")
		return
	}
	if in.Subject == "" {
		in.Subject = "math"
	}
	if in.Grade < 1 {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "grade 无效")
		return
	}
	job, err := service.StartDiagnoseBankRefresh(h.db, h.aiMgr, h.logger, in.Subject, in.Grade, in.TopicIDs, in.Count)
	if err != nil {
		fail(c, http.StatusConflict, CodeInvalidParam, err.Error())
		return
	}
	c.JSON(http.StatusOK, job)
}

// bankRefreshStatus 题库更新任务进度。
func (h *diagnoseHandler) bankRefreshStatus(c *gin.Context) {
	c.JSON(http.StatusOK, service.GetDiagnoseBankRefresh())
}
