// Package config 读取站点构建配置。
// 配置来自项目根目录的 site.json；CLI 参数可覆盖部分字段。
package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// Config 描述构建过程所需的站点级配置。
// 字段不镜像业务 JSON 结构（方案 §5.5）。
type Config struct {
	// BaseURL 站点绝对地址，如 https://pl-tl.com
	BaseURL string `json:"baseURL"`
	// DefaultLocale 不带 URL 前缀的默认语言，如 zh-CN
	DefaultLocale string `json:"defaultLocale"`
	// Locales 支持的语言列表，对应 data/ 下的目录名
	Locales []string `json:"locales"`

	// 运行期字段（不来自 site.json）
	Root   string `json:"-"` // 项目根目录
	Output string `json:"-"` // 输出目录（默认 {root}/dist）
}

// Load 从项目根目录读取 site.json；root 必须指向 PL-TL 项目根。
// site.json 缺失时返回默认配置（仅 zh-CN）。
func Load(root string) (*Config, error) {
	cfg := &Config{
		Root:   root,
		Output: filepath.Join(root, "dist"),
	}
	raw, err := os.ReadFile(filepath.Join(root, "site.json"))
	if err != nil {
		if os.IsNotExist(err) {
			cfg.BaseURL = ""
			cfg.DefaultLocale = "zh-CN"
			cfg.Locales = []string{"zh-CN"}
			return cfg, nil
		}
		return nil, fmt.Errorf("read site.json: %w", err)
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse site.json: %w", err)
	}
	if cfg.DefaultLocale == "" {
		cfg.DefaultLocale = "zh-CN"
	}
	if len(cfg.Locales) == 0 {
		cfg.Locales = []string{cfg.DefaultLocale}
	}
	return cfg, nil
}

// Path 返回项目根目录下的子路径。
func (c *Config) Path(elem ...string) string {
	return filepath.Join(append([]string{c.Root}, elem...)...)
}
