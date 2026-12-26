package config

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"github.com/goccy/go-yaml"
)

// ServerConfig 服务运行配置。
type ServerConfig struct {
	Port  int  `yaml:"port"`  // 0 = 自动从 18080 选取
	Debug bool `yaml:"debug"` // 调试模式
}

// AISection AI 配置（OpenAI 兼容协议：智谱 / DeepSeek / 通义 / Kimi 等均可）。
type AISection struct {
	BaseURL    string `yaml:"base_url"`
	APIKey     string `yaml:"api_key"`
	Model      string `yaml:"model"`
	TimeoutSec int    `yaml:"timeout_sec"`
	MaxRetries int    `yaml:"max_retries"`
}

// ImaSection 腾讯 IMA 云资料库配置（开放接口凭证与同步目标）。
type ImaSection struct {
	ClientID        string `yaml:"client_id"`
	APIKey          string `yaml:"api_key"`
	KnowledgeBaseID string `yaml:"knowledge_base_id"` // 入站拉取资料的知识库 ID
	NoteFolder      string `yaml:"note_folder"`       // 出站笔记写入的笔记本名称
}

// FileConfig config.yaml 根结构。
type FileConfig struct {
	Server ServerConfig `yaml:"server"`
	AI     AISection    `yaml:"ai"`
	IMA    ImaSection   `yaml:"ima"`
}

// 配置文件读改写互斥锁：AI 配置与 IMA 配置可能并发保存，避免后写覆盖先写。
var fileCfgMu sync.Mutex

// defaultFileConfig 返回默认配置（智谱 GLM，API Key 留空）。
func defaultFileConfig() *FileConfig {
	return &FileConfig{
		Server: ServerConfig{Port: 0, Debug: false},
		AI: AISection{
			BaseURL:    "https://open.bigmodel.cn/api/paas/v4",
			APIKey:     "",
			Model:      "glm-4.6v",
			TimeoutSec: 60,
			MaxRetries: 1,
		},
		IMA: ImaSection{NoteFolder: "错题本"},
	}
}

// configTemplate 配置文件模板（首次生成与每次保存都用它，注释永不丢失）。
// 注意值统一加引号，避免 API Key / URL 中特殊字符破坏 YAML 结构。
const configTemplate = `# AI错题本配置文件
# 可直接编辑本文件，也可在应用「设置」页修改（保存即写回本文件）；改完重启生效。

server:
  port: %d       # 0 = 自动从 18080 选取可用端口
  debug: %t  # 调试模式（更详细日志）

ai:
  # OpenAI 兼容协议：智谱 / DeepSeek / 通义千问 / Kimi / OpenAI 等均可
  base_url: "%s"
  api_key: "%s"
  model: "%s"
  timeout_sec: %d
  max_retries: %d

ima:
  # 腾讯 IMA 开放接口凭证（https://ima.qq.com/agent-interface 申请；密钥仅保存在本机）
  client_id: "%s"
  api_key: "%s"
  # 入站拉取资料的知识库 ID（留空表示不拉取资料）
  knowledge_base_id: "%s"
  # 出站错题总结笔记写入的笔记本名称
  note_folder: "%s"
`

// DefaultConfigPath 返回默认配置文件路径（数据目录下 config.yaml）。
func DefaultConfigPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "cuotiben", "config.yaml"), nil
}

// EnsureFileConfig 确保配置文件存在：不存在则生成默认模板。
// 返回是否新生成。
func EnsureFileConfig(path string) (bool, error) {
	if _, err := os.Stat(path); err == nil {
		return false, nil
	} else if !os.IsNotExist(err) {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return false, err
	}
	if err := SaveFileConfig(path, defaultFileConfig()); err != nil {
		return false, err
	}
	return true, nil
}

// LoadFileConfig 读取配置文件；不存在时返回默认配置（不写盘）。
func LoadFileConfig(path string) (*FileConfig, error) {
	raw, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return defaultFileConfig(), nil
	}
	if err != nil {
		return nil, err
	}
	fc := defaultFileConfig()
	if err := yaml.Unmarshal(raw, fc); err != nil {
		return nil, fmt.Errorf("解析配置文件 %s: %w", path, err)
	}
	return fc, nil
}

// SaveFileConfig 写配置文件。
// 用固定模板生成（保留注释说明），而非 yaml.Marshal——
// 用户手改或界面保存后文件始终带使用说明。
func SaveFileConfig(path string, fc *FileConfig) error {
	noteFolder := fc.IMA.NoteFolder
	if noteFolder == "" {
		noteFolder = "错题本"
	}
	out := fmt.Sprintf(configTemplate,
		fc.Server.Port, fc.Server.Debug,
		fc.AI.BaseURL, fc.AI.APIKey, fc.AI.Model,
		fc.AI.TimeoutSec, fc.AI.MaxRetries,
		fc.IMA.ClientID, fc.IMA.APIKey, fc.IMA.KnowledgeBaseID, noteFolder,
	)
	return atomicWrite(path, []byte(out))
}

// UpdateFileConfig 加锁读改写配置文件（mutate 内只改自己负责的段），避免并发保存互相覆盖。
func UpdateFileConfig(path string, mutate func(*FileConfig)) error {
	fileCfgMu.Lock()
	defer fileCfgMu.Unlock()
	fc, err := LoadFileConfig(path)
	if err != nil {
		return err
	}
	mutate(fc)
	return SaveFileConfig(path, fc)
}

// atomicWrite 原子写文件：写同目录临时文件后 rename 覆盖。
func atomicWrite(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName) // rename 成功后为 no-op
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, 0o600); err != nil { // 含 API Key，收紧权限
		return err
	}
	return os.Rename(tmpName, path)
}

// MigrateAIConfigFromDB 一次性迁移：旧版把 AI 配置存于 DB（app_config 表），
// 现统一存配置文件。仅当配置文件 api_key 为空且 DB 有旧配置时执行。
// 返回是否迁移。
func MigrateAIConfigFromDB(path string, db *sql.DB) (bool, error) {
	if db == nil {
		return false, nil
	}
	const key = "ai_cloud_config"
	var raw string
	err := db.QueryRow(`SELECT value FROM app_config WHERE key = ?`, key).Scan(&raw)
	if err == sql.ErrNoRows {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	fc, err := LoadFileConfig(path)
	if err != nil {
		return false, err
	}
	if fc.AI.APIKey != "" {
		// 文件已有配置，删除 DB 旧值避免双源
		if _, err := db.Exec(`DELETE FROM app_config WHERE key = ?`, key); err != nil {
			return false, err
		}
		return false, nil
	}
	// 旧值为 JSON（CloudConfig 同构）；JSON 是 YAML 子集，直接解析
	var old AISection
	if err := yaml.Unmarshal([]byte(raw), &old); err != nil {
		return false, err
	}
	if old.APIKey == "" {
		return false, nil
	}
	if old.BaseURL != "" {
		fc.AI.BaseURL = old.BaseURL
	}
	if old.Model != "" {
		fc.AI.Model = old.Model
	}
	if old.TimeoutSec > 0 {
		fc.AI.TimeoutSec = old.TimeoutSec
	}
	fc.AI.APIKey = old.APIKey
	fc.AI.MaxRetries = old.MaxRetries
	if err := SaveFileConfig(path, fc); err != nil {
		return false, err
	}
	if _, err := db.Exec(`DELETE FROM app_config WHERE key = ?`, key); err != nil {
		return false, err
	}
	return true, nil
}
