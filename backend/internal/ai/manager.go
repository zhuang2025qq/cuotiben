package ai

import (
	"context"
	"database/sql"
	"sync"

	"cuotiben/internal/config"
)

// Manager 管理 AI Provider 实例与配置持久化。
// 配置唯一持久层是数据目录下的 config.yaml（界面「设置」页保存即写回该文件）；
// DB 中的旧配置在启动时一次性迁移到文件。
type Manager struct {
	mu      sync.RWMutex
	cfgPath string
	cfg     CloudConfig
	p       *CloudProvider
}

const cloudConfigKey = "ai_cloud_config"

// NewManager 从配置文件加载配置创建 Manager（已含 DB 旧配置迁移）。
func NewManager(cfgPath string, db *sql.DB) *Manager {
	m := &Manager{cfgPath: cfgPath}
	_, _ = config.MigrateAIConfigFromDB(cfgPath, db)
	fc, err := config.LoadFileConfig(cfgPath)
	if err != nil {
		return m
	}
	m.cfg = CloudConfig{
		BaseURL:    fc.AI.BaseURL,
		APIKey:     fc.AI.APIKey,
		Model:      fc.AI.Model,
		TimeoutSec: fc.AI.TimeoutSec,
		MaxRetries: fc.AI.MaxRetries,
	}
	if p, err := NewCloudProvider(m.cfg); err == nil {
		m.p = p
	}
	return m
}

// CloudConfig 返回当前配置（API Key 原样返回，仅本机使用）。
func (m *Manager) CloudConfig() CloudConfig {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.cfg
}

// IsConfigured 是否已配置可用。
func (m *Manager) IsConfigured() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.p != nil
}

// UpdateCloudConfig 更新配置文件并热重建 Provider。
// 持久化目标为 config.yaml 的 ai 段（保留 server 段不动）。
func (m *Manager) UpdateCloudConfig(cfg CloudConfig) error {
	cfg.normalize()
	if cfg.APIKey == "" {
		return ErrEmptyAPIKey
	}
	p, err := NewCloudProvider(cfg)
	if err != nil {
		return err
	}
	fc, err := config.LoadFileConfig(m.cfgPath)
	if err != nil {
		return err
	}
	fc.AI = config.AISection{
		BaseURL:    cfg.BaseURL,
		APIKey:     cfg.APIKey,
		Model:      cfg.Model,
		TimeoutSec: cfg.TimeoutSec,
		MaxRetries: cfg.MaxRetries,
	}
	if err := config.SaveFileConfig(m.cfgPath, fc); err != nil {
		return err
	}
	m.mu.Lock()
	m.cfg = cfg
	m.p = p
	m.mu.Unlock()
	return nil
}

// Provider 获取当前 Provider；未配置时返回 ErrNotConfigured。
func (m *Manager) Provider() (Provider, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.p == nil {
		return nil, ErrNotConfigured
	}
	return m.p, nil
}

// Test 测试当前配置连通性。
func (m *Manager) Test(ctx context.Context) error {
	m.mu.RLock()
	p := m.p
	m.mu.RUnlock()
	if p == nil {
		return ErrNotConfigured
	}
	return p.TestConnectivity(ctx)
}
