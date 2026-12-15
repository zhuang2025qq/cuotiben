package api

import (
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/ai"
	"cuotiben/internal/config"
	"cuotiben/internal/kg"
)

type healthResponse struct {
	Status  string `json:"status"`
	DB      string `json:"db"`
	KG      string `json:"kg"`
	AI      string `json:"ai"`
	Version string `json:"version"`
}

// RegisterHealth 注册健康检查接口。
func RegisterHealth(r *gin.Engine, dbOK bool, aiMgr *ai.Manager, engine *kg.Engine) {
	r.GET("/api/v1/health", func(c *gin.Context) {
		resp := healthResponse{
			Status:  "ok",
			Version: config.Version,
		}
		if dbOK {
			resp.DB = "ok"
		} else {
			resp.DB = "unavailable"
			resp.Status = "degraded"
		}
		if engine != nil && engine.Loaded() {
			resp.KG = fmt.Sprintf("ok(%d)", engine.Count())
		} else {
			resp.KG = "not_loaded"
		}
		if aiMgr != nil && aiMgr.IsConfigured() {
			resp.AI = "ok"
		} else {
			resp.AI = "not_configured"
		}
		c.JSON(http.StatusOK, resp)
	})
}
