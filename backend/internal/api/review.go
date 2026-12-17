package api

import (
	"database/sql"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/service"
)

// RegisterReview 注册复习（三轮间隔重复）路由。
func RegisterReview(r *gin.Engine, db *sql.DB) {
	h := &reviewHandler{db: db}

	r.GET("/api/v1/review/due", h.due)
	r.POST("/api/v1/review/:id/answer", h.answer)
}

type reviewHandler struct {
	db *sql.DB
}

// due 今日待复习错题列表（到期时间 <= now）。
func (h *reviewHandler) due(c *gin.Context) {
	subject := c.Query("subject")
	grade := atoiDefault(c.Query("grade"), 0)
	limit := atoiDefault(c.Query("limit"), 50)

	items, total, err := service.ListDueReviews(h.db, subject, grade, limit)
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "total": total})
}

// answer 提交一次复习作答（对/错）。
func (h *reviewHandler) answer(c *gin.Context) {
	var in service.ReviewAnswerInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
		return
	}
	res, err := service.AnswerReview(h.db, c.Param("id"), in)
	if errors.Is(err, sql.ErrNoRows) {
		fail(c, http.StatusNotFound, CodeNotFound, "错题不存在")
		return
	}
	if err != nil {
		failErr(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}
