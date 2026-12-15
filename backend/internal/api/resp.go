package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
)

// 统一错误码。
const (
	CodeInvalidParam = "INVALID_PARAM"
	CodeNotFound     = "NOT_FOUND"
	CodeInternal     = "INTERNAL_ERROR"
	CodeAINotReady   = "AI_NOT_READY"
)

type errBody struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func fail(c *gin.Context, status int, code, message string) {
	c.JSON(status, errBody{Code: code, Message: message})
}

func failErr(c *gin.Context, err error) {
	switch {
	case errors.Is(err, errNotFound):
		fail(c, http.StatusNotFound, CodeNotFound, "资源不存在")
	default:
		fail(c, http.StatusInternalServerError, CodeInternal, err.Error())
	}
}

var errNotFound = errors.New("not found")
