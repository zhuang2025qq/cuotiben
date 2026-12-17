package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/service"
)

// RegisterPaper 注册组卷与打印路由。
func RegisterPaper(r *gin.Engine, db *sql.DB) {
	h := &paperHandler{db: db}

	r.POST("/api/v1/papers", h.create)
	r.GET("/api/v1/papers", h.list)
	r.GET("/api/v1/papers/:id", h.get)
	r.DELETE("/api/v1/papers/:id", h.remove)
	r.POST("/api/v1/papers/:id/results", h.results)
}

type paperHandler struct {
	db *sql.DB
}

// create 组卷（指定题目或条件随机抽题）。
func (h *paperHandler) create(c *gin.Context) {
	var in service.PaperCreateInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
		return
	}
	p, err := service.CreatePaper(h.db, in)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusCreated, p)
}

// list 试卷列表。
func (h *paperHandler) list(c *gin.Context) {
	items, err := service.ListPapers(h.db, atoiDefault(c.Query("limit"), 20))
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": len(items)})
}

// get 试卷详情。
func (h *paperHandler) get(c *gin.Context) {
	p, err := service.GetPaper(h.db, c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "试卷不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, p)
}

// remove 删除试卷。
func (h *paperHandler) remove(c *gin.Context) {
	err := service.DeletePaper(h.db, c.Param("id"))
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "试卷不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"deleted": true})
}

// results 回填试卷作答结果。
func (h *paperHandler) results(c *gin.Context) {
	var in struct {
		Answers []service.PaperAnswerInput `json:"answers" binding:"required"`
	}
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: answers 必填")
		return
	}
	sum, err := service.RecordPaperResults(h.db, c.Param("id"), in.Answers)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "试卷不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, sum)
}
