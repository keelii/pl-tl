// Package i18n 负责 locale 发现与 URL 前缀规则（方案 §6）。
// 默认语言不加前缀；其他语言统一 /{locale}/ 前缀。
package i18n

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// Rule 描述一种语言的 URL 前缀规则。
type Rule struct {
	Locale  string // 目录名，如 zh-CN、en
	Prefix  string // URL 前缀：默认语言为 ""，其他为 "/en" 等
	Default bool   // 是否默认语言
}

// Rules 按配置生成各语言的 URL 规则。
// locales 中每个值必须是 data/ 下真实存在的目录；
// defaultLocale 必须包含在 locales 中（若缺失则追加）。
func Rules(defaultLocale string, locales []string) []Rule {
	set := map[string]bool{}
	for _, l := range locales {
		set[l] = true
	}
	if !set[defaultLocale] {
		locales = append(append([]string{}, locales...), defaultLocale)
	}
	sort.Strings(locales)

	rules := make([]Rule, 0, len(locales))
	for _, l := range locales {
		r := Rule{Locale: l}
		if l == defaultLocale {
			r.Default = true
		} else {
			r.Prefix = "/" + l
		}
		rules = append(rules, r)
	}
	return rules
}

// Discover 从 data/ 目录实际存在的子目录中发现 locale。
// 返回排序后的 locale 目录名列表。
func Discover(dataDir string) ([]string, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("read data dir: %w", err)
	}
	var locales []string
	for _, e := range entries {
		if e.IsDir() {
			locales = append(locales, e.Name())
		}
	}
	sort.Strings(locales)
	return locales, nil
}

// URLPath 将页面路径映射为指定规则下的完整 URL 路径。
// pagePath 是去掉 index.html 的页面相对路径，如 "/language/python/"。
// URL 映射全站只经由本函数（方案 §7.3）。
func URLPath(r Rule, pagePath string) string {
	p := "/" + strings.TrimPrefix(strings.Trim(pagePath, "/"), "")
	if p == "/" {
		p = ""
	}
	return r.Prefix + p + "/"
}

// OutputPath 将页面路径映射为输出文件相对路径（含 index.html）。
func OutputPath(r Rule, pagePath string) string {
	clean := strings.Trim(pagePath, "/")
	if clean == "" {
		clean = "index.html"
	} else {
		clean = clean + "/index.html"
	}
	if r.Prefix == "" {
		return clean
	}
	return strings.TrimPrefix(r.Prefix, "/") + "/" + clean
}

// LocaleTag 返回适合 HTML lang 属性与 hreflang 的语言标签。
// 目录名本身就是合法 BCP-47 标签（zh-CN、en）。
func LocaleTag(locale string) string {
	return locale
}
