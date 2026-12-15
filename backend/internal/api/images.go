package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/gin-gonic/gin"

	"cuotiben/internal/imgproc"
	"cuotiben/internal/platform"
)

// RegisterImages 提供 /images/* 静态图片服务（仅数据目录内文件，防路径穿越）
// 与 POST /api/v1/images/upload 通用图片上传（训练作答拍照等场景）。
func RegisterImages(r *gin.Engine) {
	r.GET("/images/*path", func(c *gin.Context) {
		rel := strings.TrimPrefix(c.Param("path"), "/")
		full, err := platform.ImageFullPath(rel)
		if err != nil {
			fail(c, http.StatusInternalServerError, CodeInternal, "图片目录不可用")
			return
		}
		if _, err := os.Stat(full); err != nil {
			fail(c, http.StatusNotFound, CodeNotFound, "图片不存在")
			return
		}
		switch strings.ToLower(filepath.Ext(full)) {
		case ".jpg", ".jpeg":
			c.Header("Content-Type", "image/jpeg")
		case ".png":
			c.Header("Content-Type", "image/png")
		default:
			c.Header("Content-Type", "application/octet-stream")
		}
		c.File(full)
	})

	// 通用图片上传：压缩保存，返回可直接访问的路径
	r.POST("/api/v1/images/upload", func(c *gin.Context) {
		fh, err := c.FormFile("image")
		if err != nil {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "缺少图片文件字段 image")
			return
		}
		if fh.Size > imgproc.MaxUploadBytes {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "图片超过 10MB 上限")
			return
		}
		f, err := fh.Open()
		if err != nil {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "读取上传文件失败")
			return
		}
		defer f.Close()
		raw, err := io.ReadAll(io.LimitReader(f, imgproc.MaxUploadBytes+1))
		if err != nil || len(raw) > imgproc.MaxUploadBytes {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "读取上传文件失败")
			return
		}
		// 压缩（自动转 JPEG，限制最长边）
		processed, err := imgproc.Process(raw)
		if err != nil {
			fail(c, http.StatusBadRequest, CodeInvalidParam, "图片格式不支持或已损坏")
			return
		}
		name, err := platform.SaveUpload(processed, ".jpg")
		if err != nil {
			failErr(c, err)
			return
		}
		c.JSON(http.StatusOK, gin.H{"name": name, "path": "/images/uploads/" + name})
	})
}
