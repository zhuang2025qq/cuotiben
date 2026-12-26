package api

import (
	"database/sql"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/config"
	"cuotiben/internal/ima"
	"cuotiben/internal/service"
)

// RegisterIMA 注册 IMA 云资料库配置与双向同步接口。
// 配置持久化在 config.yaml 的 ima 段（与 AI 配置同一文件，密钥仅保存在本机）。
func RegisterIMA(r *gin.Engine, db *sql.DB, cfgPath string) {
	g := r.Group("/api/v1/ima")

	// GET /config 读取配置（API Key 脱敏返回）。
	g.GET("/config", func(c *gin.Context) {
		fc, err := config.LoadFileConfig(cfgPath)
		if err != nil {
			failErr(c, err)
			return
		}
		sec := fc.IMA
		c.JSON(http.StatusOK, gin.H{
			"client_id":         sec.ClientID,
			"api_key":           maskKey(sec.APIKey),
			"knowledge_base_id": sec.KnowledgeBaseID,
			"note_folder":       sec.NoteFolder,
			"configured":        sec.ClientID != "" && sec.APIKey != "",
		})
	})

	// PUT /config 保存配置；api_key 传空表示沿用已保存的 Key。
	g.PUT("/config", func(c *gin.Context) {
		var req struct {
			ClientID        string `json:"client_id"`
			APIKey          string `json:"api_key"`
			KnowledgeBaseID string `json:"knowledge_base_id"`
			NoteFolder      string `json:"note_folder"`
		}
		if err := c.ShouldBindJSON(&req); err != nil {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
			return
		}
		req.ClientID = strings.TrimSpace(req.ClientID)
		req.APIKey = strings.TrimSpace(req.APIKey)
		req.KnowledgeBaseID = strings.TrimSpace(req.KnowledgeBaseID)
		req.NoteFolder = strings.TrimSpace(req.NoteFolder)

		fc, err := config.LoadFileConfig(cfgPath)
		if err != nil {
			failErr(c, err)
			return
		}
		if req.APIKey == "" {
			req.APIKey = fc.IMA.APIKey
		}
		if req.ClientID == "" || req.APIKey == "" {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "Client ID 与 API Key 不能为空")
			return
		}
		if req.NoteFolder == "" {
			req.NoteFolder = "错题本"
		}
		if err := config.UpdateFileConfig(cfgPath, func(fc *config.FileConfig) {
			fc.IMA = config.ImaSection{
				ClientID:        req.ClientID,
				APIKey:          req.APIKey,
				KnowledgeBaseID: req.KnowledgeBaseID,
				NoteFolder:      req.NoteFolder,
			}
		}); err != nil {
			failErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"updated": true})
	})

	// POST /test 测试连通性，成功时返回可写入的知识库列表（供前端选择资料知识库）。
	g.POST("/test", func(c *gin.Context) {
		sec, err := loadImaSection(cfgPath)
		if err != nil {
			failErr(c, err)
			return
		}
		if sec.ClientID == "" || sec.APIKey == "" {
			c.JSON(http.StatusOK, gin.H{"ok": false, "error": "请先保存 Client ID 与 API Key"})
			return
		}
		kbs, kerr := ima.NewClient(sec.ClientID, sec.APIKey).ListAddableKnowledgeBases(c.Request.Context())
		if kerr != nil {
			c.JSON(http.StatusOK, gin.H{"ok": false, "error": kerr.Error()})
			return
		}
		c.JSON(http.StatusOK, gin.H{"ok": true, "knowledge_bases": kbs})
	})

	// POST /sync/outbound 出站同步：错题本学习报告 → IMA 笔记。
	g.POST("/sync/outbound", func(c *gin.Context) {
		sec, err := loadImaSection(cfgPath)
		if err != nil {
			failErr(c, err)
			return
		}
		if sec.ClientID == "" || sec.APIKey == "" {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "请先完成 IMA 配置（Client ID 与 API Key）")
			return
		}
		var req struct {
			NoteFolder string `json:"note_folder"`
		}
		if c.Request.ContentLength > 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
				return
			}
		}
		folder := strings.TrimSpace(req.NoteFolder)
		if folder == "" {
			folder = sec.NoteFolder
		}
		client := ima.NewClient(sec.ClientID, sec.APIKey)
		res, serr := service.SyncOutbound(c.Request.Context(), db, client, folder)
		if serr != nil {
			fail(c, http.StatusBadGateway, CodeInternal, "同步失败: "+serr.Error())
			return
		}
		c.JSON(http.StatusOK, res)
	})

	// POST /sync/inbound 入站同步：按关键词从指定知识库拉取资料到本地缓存。
	g.POST("/sync/inbound", func(c *gin.Context) {
		sec, err := loadImaSection(cfgPath)
		if err != nil {
			failErr(c, err)
			return
		}
		if sec.ClientID == "" || sec.APIKey == "" {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "请先完成 IMA 配置（Client ID 与 API Key）")
			return
		}
		var req struct {
			Keywords        []string `json:"keywords"`
			KnowledgeBaseID string   `json:"knowledge_base_id"`
		}
		if c.Request.ContentLength > 0 {
			if err := c.ShouldBindJSON(&req); err != nil {
				fail(c, http.StatusBadRequest, CodeInvalidParam, "请求体格式错误: "+err.Error())
				return
			}
		}
		kbID := strings.TrimSpace(req.KnowledgeBaseID)
		if kbID == "" {
			kbID = sec.KnowledgeBaseID
		}
		if kbID == "" {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "请先在配置中填写资料知识库 ID")
			return
		}
		client := ima.NewClient(sec.ClientID, sec.APIKey)
		res, serr := service.SyncInbound(c.Request.Context(), db, client, kbID, req.Keywords)
		if serr != nil {
			fail(c, http.StatusBadGateway, CodeInternal, "同步失败: "+serr.Error())
			return
		}
		c.JSON(http.StatusOK, res)
	})

	// GET /status 已缓存资料与同步历史。
	g.GET("/status", func(c *gin.Context) {
		ctx := c.Request.Context()
		count, err := service.CountImaKnowledge(ctx, db)
		if err != nil {
			failErr(c, err)
			return
		}
		items, err := service.ListImaKnowledge(ctx, db, 50)
		if err != nil {
			failErr(c, err)
			return
		}
		logs, err := service.ListImaSyncLogs(ctx, db, 10)
		if err != nil {
			failErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"knowledge_count": count,
			"knowledge":       items,
			"logs":            logs,
		})
	})
}

// loadImaSection 读取配置文件中的 ima 段。
func loadImaSection(cfgPath string) (config.ImaSection, error) {
	fc, err := config.LoadFileConfig(cfgPath)
	if err != nil {
		return config.ImaSection{}, err
	}
	return fc.IMA, nil
}
