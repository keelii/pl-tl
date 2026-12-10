// Package template 封装 MiniJinja-Go 模板引擎（方案 §3.1、§8）。
// MiniJinja 的初始化、模板加载与渲染全部收口于此包；
// 业务代码不直接依赖 MiniJinja 的具体类型。
package template

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/filters"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

// Engine 是模板渲染的对外接口（避免业务代码依赖 MiniJinja 类型）。
type Engine struct {
	env  *minijinja.Environment
	ui   map[string]any // 当前 locale 的 UI 文案数据（用于 t() 过滤器）
	base string         // 静态资源 URL 前缀
}

// NewEngine 创建模板引擎。
// root 为项目根目录；模板从 {root}/pages 与 {root}/templates 读取（方案 §4.1）。
// ui 为当前 locale 的 UI 文案数据（data/{locale}/index.json 的 ui 字段）。
// assetBase 为静态资源 URL 前缀（站点根部署时为 ""）。
func NewEngine(root string, ui map[string]any, assetBase string) (*Engine, error) {
	env := minijinja.NewEnvironment()

	// 自定义 Loader：模板名 "pages/..." → {root}/pages/...；
	// 其他模板名 → {root}/templates/{name}（layouts、partials）。
	env.SetLoader(func(name string) (string, error) {
		var path string
		if strings.HasPrefix(name, "pages/") {
			path = filepath.Join(root, name)
		} else {
			path = filepath.Join(root, "templates", name)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return "", err // MiniJinja 视错误为模板不存在
		}
		return string(raw), nil
	})

	// HTML 自动转义：.html 模板一律启用（方案 §8.5）
	env.SetAutoEscapeFunc(func(name string) minijinja.AutoEscape {
		if strings.HasSuffix(name, ".html") {
			return minijinja.AutoEscapeHTML
		}
		return minijinja.AutoEscapeNone
	})

	e := &Engine{env: env, ui: ui, base: assetBase}

	// 少量通用过滤器（方案 §8.4）：t / date_format / asset_url / tojson
	env.AddFilter("t", e.filterT)
	env.AddFilter("date_format", func(state filters.State, val value.Value, args []value.Value, kwargs map[string]value.Value) (value.Value, error) {
		return val, nil // 第一版原样输出日期字符串（ISO），保持现状
	})
	env.AddFilter("asset_url", func(state filters.State, val value.Value, args []value.Value, kwargs map[string]value.Value) (value.Value, error) {
		s, ok := val.AsString()
		if !ok {
			return value.None(), fmt.Errorf("asset_url: not a string")
		}
		return value.FromSafeString(joinURL(e.base, s)), nil
	})

	return e, nil
}

// filterT：读取当前 locale 的 UI 文案（方案 §5.4）。
func (e *Engine) filterT(state filters.State, val value.Value, args []value.Value, kwargs map[string]value.Value) (value.Value, error) {
	key, ok := val.AsString()
	if !ok {
		return value.None(), fmt.Errorf("t: not a string")
	}
	return value.FromString(lookupUI(e.ui, key)), nil
}

// Render 渲染页面模板并返回 HTML 字符串。
// pageData 为页面上下文（含 page、data、ui 等键）。
func (e *Engine) Render(templateName string, pageData map[string]any) (string, error) {
	tmpl, err := e.env.GetTemplate(templateName)
	if err != nil {
		return "", fmt.Errorf("get template %s: %w", templateName, err)
	}
	out, err := tmpl.Render(pageData)
	if err != nil {
		return "", fmt.Errorf("render %s: %w", templateName, err)
	}
	return out, nil
}

// lookupUI 从 UI 文案 map 中按点分路径取字符串。
func lookupUI(ui map[string]any, key string) string {
	if ui == nil {
		return key
	}
	var cur any = ui
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return key
		}
		cur, ok = m[part]
		if !ok {
			return key
		}
	}
	if s, ok := cur.(string); ok {
		return s
	}
	return key
}

// joinURL 拼接资源 URL 前缀与路径。
func joinURL(base, p string) string {
	if base == "" {
		return "/" + strings.TrimPrefix(p, "/")
	}
	return "/" + strings.Trim(base, "/") + "/" + strings.TrimPrefix(p, "/")
}
