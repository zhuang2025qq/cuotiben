package platform

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// DataDir 返回应用数据目录，跨平台一致：
//
//	macOS:  ~/Library/Application Support/cuotiben
//	Linux:  $XDG_DATA_HOME/cuotiben 或 ~/.local/share/cuotiben
//	Windows: %APPDATA%\cuotiben
func DataDir() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, "cuotiben")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// SubDir 在数据目录下创建并返回子目录。
func SubDir(name string) (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(base, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

// DBPath 返回 SQLite 数据库文件路径。
func DBPath() (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "data.db"), nil
}

// LogPath 返回日志文件路径。
func LogPath() (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "logs", "cuotiben.log"), nil
}

// PortLockPath 返回单实例锁文件路径。
func PortLockPath() (string, error) {
	base, err := DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "port.lock"), nil
}

// UploadsDir 临时上传目录（提取任务中间文件，确认入库时按需转存或删除）。
func UploadsDir() (string, error) {
	return SubDir("uploads")
}

// ImagesDir 正式图片目录（用户选择保留的原图）。
func ImagesDir() (string, error) {
	return SubDir("images")
}

// SaveUpload 保存上传的原始字节到 uploads，返回文件名。
func SaveUpload(data []byte, ext string) (string, error) {
	dir, err := UploadsDir()
	if err != nil {
		return "", err
	}
	if ext == "" {
		ext = ".jpg"
	}
	name := newID() + ext
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return "", err
	}
	return name, nil
}

// UploadPath 上传文件绝对路径。
func UploadPath(name string) (string, error) {
	dir, err := UploadsDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(name)), nil
}

// SaveImage 将字节保存到正式图片目录 images/yyyy/mm/，返回相对路径（存 DB）。
func SaveImage(data []byte) (string, error) {
	dir, err := ImagesDir()
	if err != nil {
		return "", err
	}
	now := time.Now()
	rel := filepath.Join(fmt.Sprintf("%04d", now.Year()), fmt.Sprintf("%02d", int(now.Month())), newID()+".jpg")
	full := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(full, data, 0o644); err != nil {
		return "", err
	}
	return rel, nil
}

// ImageFullPath 由相对路径取图片绝对路径（防穿越：只取 Base 内）。
func ImageFullPath(rel string) (string, error) {
	dir, err := ImagesDir()
	if err != nil {
		return "", err
	}
	clean := filepath.Clean("/" + rel) // 借助以 / 开头的 Clean 抵消 ..
	return filepath.Join(dir, clean), nil
}

// DeleteUpload 删除临时上传文件（忽略不存在）。
func DeleteUpload(name string) {
	if name == "" {
		return
	}
	p, err := UploadPath(name)
	if err != nil {
		return
	}
	_ = os.Remove(p)
}

// CleanupUploads 清理超过 maxAge 的临时上传文件（启动时调用）。
func CleanupUploads(maxAge time.Duration) {
	dir, err := UploadsDir()
	if err != nil {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func newID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
