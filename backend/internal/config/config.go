package config

import (
	"runtime"
)

// Version 应用版本号（构建时可用 -ldflags "-X cuotiben/internal/config.Version=x.y.z" 注入）。
var Version = "0.1.0-dev"

// Config 应用运行配置。
type Config struct {
	Port    int    `json:"port"`
	Open    bool   `json:"open"`
	Debug   bool   `json:"debug"`
	DataDir string `json:"data_dir"`
	OS      string `json:"os"`
	Arch    string `json:"arch"`
}

// Default 返回默认配置。
func Default() *Config {
	return &Config{
		Port:  0, // 0 表示自动选取
		Open:  false,
		Debug: false,
		OS:    runtime.GOOS,
		Arch:  runtime.GOARCH,
	}
}
