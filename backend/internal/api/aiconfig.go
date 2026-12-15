package api

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/ai"
)

// RegisterAIConfig 注册 AI 配置路由。
func RegisterAIConfig(r *gin.Engine, mgr *ai.Manager) {
	r.GET("/api/v1/ai/config", func(c *gin.Context) {
		cfg := mgr.CloudConfig()
		c.JSON(http.StatusOK, gin.H{
			"base_url":    cfg.BaseURL,
			"api_key":     maskKey(cfg.APIKey),
			"model":       cfg.Model,
			"timeout_sec": cfg.TimeoutSec,
			"max_retries": cfg.MaxRetries,
			"configured":  mgr.IsConfigured(),
		})
	})

	r.PUT("/api/v1/ai/config", func(c *gin.Context) {
		var cfg ai.CloudConfig
		if err := c.ShouldBindJSON(&cfg); err != nil {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
			return
		}
		// api_key 传空表示沿用已保存的 Key
		if cfg.APIKey == "" {
			cfg.APIKey = mgr.CloudConfig().APIKey
		}
		if err := mgr.UpdateCloudConfig(cfg); err != nil {
			if errors.Is(err, ai.ErrEmptyAPIKey) {
				fail(c, http.StatusBadRequest, CodeInvalidParam, err.Error())
				return
			}
			failErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"updated": true})
	})

	r.POST("/api/v1/ai/test", func(c *gin.Context) {
		if err := mgr.Test(c.Request.Context()); err != nil {
			c.JSON(http.StatusOK, gin.H{"ok": false, "error": err.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true})
	})
}

// maskKey API Key 脱敏展示。
func maskKey(key string) string {
	if key == "" {
		return ""
	}
	if len(key) <= 8 {
		return "****"
	}
	return key[:4] + "****" + key[len(key)-4:]
}
