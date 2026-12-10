// Package seo 生成页面 SEO 元数据与全站 SEO 产物（方案 §9）。
package seo

import (
	"encoding/xml"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
)

// Data 描述单个页面的 SEO 元信息。
type Data struct {
	Title       string
	Description string
	Canonical   string
	Image       string
	Locale      string   // HTML lang 与 hreflang 标签
	Alternates  []Alternate
	JSONLD      any      // 结构化数据（可为 nil）
}

// Alternate 是一个语言版本的页面 URL。
type Alternate struct {
	Locale string
	URL    string
}

// URL 入集项：一个最终出现在 sitemap 中的规范页面。
type URL struct {
	Loc     string
	Alt     []Alternate // 同页面的其他语言版本（含自身语言）
}

// SitemapURL XML 节点。
type sitemapURLSet struct {
	XMLName xml.Name         `xml:"urlset"`
	XMLNS   string           `xml:"xmlns,attr"`
	URLs    []sitemapURLNode `xml:"url"`
}

type sitemapURLNode struct {
	Loc        string             `xml:"loc"`
	Alternates []sitemapAlternateNode `xml:"xhtml:link"`
}

type sitemapAlternateNode struct {
	Rel      string `xml:"rel,attr"`
	Hreflang string `xml:"hreflang,attr"`
	Href     string `xml:"href,attr"`
}

// BuildSitemap 生成 sitemap.xml 内容。
// baseURL 不得带末尾斜杠；urls 按页面的规范路径给出（如 /language/python/）。
func BuildSitemap(baseURL string, urls []URL) ([]byte, error) {
	sort.Slice(urls, func(i, j int) bool { return urls[i].Loc < urls[j].Loc })
	set := sitemapURLSet{
		XMLNS: "http://www.sitemaps.org/schemas/sitemap/0.9",
	}
	for _, u := range urls {
		node := sitemapURLNode{Loc: strings.TrimSuffix(baseURL, "/") + u.Loc}
		alts := append([]Alternate{}, u.Alt...)
		sort.Slice(alts, func(i, j int) bool { return alts[i].Locale < alts[j].Locale })
		for _, a := range alts {
			node.Alternates = append(node.Alternates, sitemapAlternateNode{
				Rel:      "alternate",
				Hreflang: a.Locale,
				Href:     strings.TrimSuffix(baseURL, "/") + a.URL,
			})
		}
		set.URLs = append(set.URLs, node)
	}
	out, err := xml.MarshalIndent(set, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("marshal sitemap: %w", err)
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// RobotsTxt 生成 robots.txt。
func RobotsTxt(baseURL, sitemapPath string) string {
	var b strings.Builder
	b.WriteString("User-agent: *\n")
	b.WriteString("Allow: /\n")
	b.WriteString("Sitemap: " + baseURL + sitemapPath + "\n")
	return b.String()
}

// JoinBase 拼接站点绝对地址与页面路径。
func JoinBase(baseURL, path string) string {
	return strings.TrimSuffix(baseURL, "/") + "/" + strings.TrimPrefix(path, "/")
}

// ensure filepath import used（OutputPath 帮助函数未来扩展时使用）
var _ = filepath.Join
