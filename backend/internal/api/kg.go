package api

import (
	"context"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/kg"
)

// RegisterKG 注册知识图谱路由。
func RegisterKG(r *gin.Engine, kgSvc *kg.Service, importer *kg.Importer) {
	h := &kgHandler{svc: kgSvc, importer: importer}

	r.GET("/api/v1/kg/subjects", h.subjects)
	r.GET("/api/v1/kg/map", h.knowledgeMap)
	r.GET("/api/v1/kg/topics", h.topics)
	r.GET("/api/v1/kg/topics/:id", h.topicDetail)
	r.GET("/api/v1/kg/topics/:id/backtrace", h.backtrace)
	r.GET("/api/v1/kg/weakness", h.weakness)
	r.POST("/api/v1/kg/import", h.reimport)
}

type kgHandler struct {
	svc      *kg.Service
	importer *kg.Importer
}

// subjects 学科概览。
func (h *kgHandler) subjects(c *gin.Context) {
	list, err := h.svc.Summaries(c.Request.Context())
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"subjects": list,
		"loaded":   h.svc.Engine().Loaded(),
		"topics":   h.svc.Engine().Count(),
	})
}

// knowledgeMap 体系化知识图谱：领域 → 学期 → 单元 → 知识点。
func (h *kgHandler) knowledgeMap(c *gin.Context) {
	subject := c.DefaultQuery("subject", "math")
	grade := atoiDefault(c.Query("grade"), 0)
	if grade <= 0 {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "缺少年级参数")
		return
	}
	domains, err := h.svc.KnowledgeMap(c.Request.Context(), subject, grade)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"domains": domains})
}

// topics 列表/搜索知识点。
func (h *kgHandler) topics(c *gin.Context) {
	p := kg.ListTopicsParams{
		Subject:  c.Query("subject"),
		Grade:    atoiDefault(c.Query("grade"), 0),
		Keyword:  c.Query("keyword"),
		Page:     atoiDefault(c.Query("page"), 1),
		PageSize: atoiDefault(c.Query("page_size"), 20),
	}
	items, total, err := h.svc.ListTopics(c.Request.Context(), p)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total, "page": p.Page, "page_size": p.PageSize})
}

// topicDetail 知识点详情。
func (h *kgHandler) topicDetail(c *gin.Context) {
	d, err := h.svc.TopicDetail(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, http.StatusNotFound, CodeNotFound, "知识点不存在")
		return
	}
	c.JSON(http.StatusOK, d)
}

// backtrace 先修回溯：查询参数 topics（逗号分隔多 id）或 question_id（取其 target 知识点）。
func (h *kgHandler) backtrace(c *gin.Context) {
	ctx := c.Request.Context()
	var topicIDs []string
	if qid := c.Query("question_id"); qid != "" {
		targets, _, err := h.svc.QuestionTopicIDs(ctx, qid)
		if err != nil {
			failErr(c, err)
			return
		}
		topicIDs = targets
	} else if ids := c.Query("topics"); ids != "" {
		for _, id := range splitComma(ids) {
			topicIDs = append(topicIDs, id)
		}
	} else {
		topicIDs = []string{c.Param("id")}
	}

	roots, err := h.svc.BacktraceForTopics(ctx, topicIDs, atoiDefault(c.Query("depth"), 3))
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"roots": roots})
}

// weakness 薄弱知识点看板。
func (h *kgHandler) weakness(c *gin.Context) {
	items, err := h.svc.WeaknessBoard(c.Request.Context())
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items})
}

// reimport 重新导入内置图谱数据（数据文件升级后使用）。
func (h *kgHandler) reimport(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 60_000_000_000)
	defer cancel()
	results, err := h.importer.EnsureImported(ctx)
	if err != nil {
		failErr(c, err)
		return
	}
	if err := h.svc.Engine().Load(ctx); err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"results": results, "topics": h.svc.Engine().Count()})
}

func splitComma(s string) []string {
	var out []string
	start := 0
	for i := 0; i <= len(s); i++ {
		if i == len(s) || s[i] == ',' {
			part := s[start:i]
			if part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	return out
}
