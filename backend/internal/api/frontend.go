package api

import (
	"io/fs"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"cuotiben/web"
)

// RegisterFrontend 托管前端 SPA 静态资源。
// 命中 /api 的请求交给后续 API 路由；其余请求从嵌入的 dist 提供，
// 未命中的路径回退到 index.html（SPA history 模式）。
func RegisterFrontend(r *gin.Engine) {
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		r.NoRoute(func(c *gin.Context) {
			c.String(http.StatusInternalServerError, "frontend assets missing")
		})
		return
	}
	fileServer := http.FileServer(http.FS(dist))

	r.NoRoute(func(c *gin.Context) {
		path := c.Request.URL.Path
		if strings.HasPrefix(path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"code": "NOT_FOUND", "message": path})
			return
		}
		// 尝试直接命中静态文件
		if path != "/" {
			if f, err := dist.Open(strings.TrimPrefix(path, "/")); err == nil {
				f.Close()
				fileServer.ServeHTTP(c.Writer, c.Request)
				return
			}
		}
		// SPA 回退到 index.html
		c.Request.URL.Path = "/"
		fileServer.ServeHTTP(c.Writer, c.Request)
	})
}
