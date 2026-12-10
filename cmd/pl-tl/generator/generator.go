// Package generator 扫描 pages/、组装页面上下文并驱动渲染与输出（方案 §7、§11.1）。
package generator

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/keelii/pl-tl/cmd/pl-tl/config"
	"github.com/keelii/pl-tl/cmd/pl-tl/content"
	"github.com/keelii/pl-tl/cmd/pl-tl/i18n"
	"github.com/keelii/pl-tl/cmd/pl-tl/seo"
	"github.com/keelii/pl-tl/cmd/pl-tl/template"
)

// Page 描述一个被发现的页面源文件（方案 §7.1）。
type Page struct {
	SourcePath string // 相对项目根目录，如 pages/language/python/index.html
	Template   string // 模板名（= SourcePath 相对 pages/）
	PagePath   string // 去掉 index.html 的 URL 路径，如 /language/python/
}

// BuildInput 汇聚构建所需。
type BuildInput struct {
	Config *config.Config
}

// Output 描述构建产物信息。
type Output struct {
	PageCount int
	Locales   []string
}

// DiscoverPages 递归扫描 pages/ 下的 index.html（方案 §7.2）。
// 目录结构严格映射 URL；不维护路由注册表。
func DiscoverPages(pagesDir string) ([]Page, error) {
	var pages []Page
	err := filepath.WalkDir(pagesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || d.Name() != "index.html" {
			return nil
		}
		rel, err := filepath.Rel(pagesDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		pagePath := "/" + strings.TrimSuffix(rel, "index.html")
		pages = append(pages, Page{
			SourcePath: path,
			Template:   "pages/" + rel,
			PagePath:   pagePath,
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan pages: %w", err)
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("pages/ 下没有发现任何 index.html")
	}
	// 确定性：稳定顺序（方案 §13.1）
	sort.Slice(pages, func(i, j int) bool { return pages[i].PagePath < pages[j].PagePath })
	return pages, nil
}

// Build 执行完整构建（方案 §11.1 流程）。
func Build(in BuildInput) (*Output, error) {
	cfg := in.Config
	rules, err := resolveRules(cfg)
	if err != nil {
		return nil, err
	}

	pagesDir := cfg.Path("pages")
	pages, err := DiscoverPages(pagesDir)
	if err != nil {
		return nil, err
	}

	// 原子输出：临时目录构建（方案 §11.2）
	tmpDir, err := os.MkdirTemp(filepath.Dir(cfg.Output), ".dist-tmp-*")
	if err != nil {
		return nil, fmt.Errorf("create tmp dir: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmpDir) // 失败时删除临时目录，保留旧 dist
		}
	}()

	// 每个 locale：加载数据 → 渲染全部页面
	var sitemapURLs []seo.URL
	total := 0
	for _, rule := range rules {
		store, err := content.Load(cfg.Path("data", rule.Locale))
		if err != nil {
			return nil, err
		}

		// UI 文案（data/{locale}/index.json 的 ui 字段）
		ui := map[string]any{}
		if idx, ok := store.Get("index").(map[string]any); ok {
			if u, ok := idx["ui"].(map[string]any); ok {
				ui = u
			}
		}

		// 页面间 hreflang：同一路径在所有 locale 的 URL（渲染成功后才加入，方案 §6.3）
		alts := alternatesFor(rules, pages)

		engine, err := template.NewEngine(cfg.Root, ui, "")
		if err != nil {
			return nil, err
		}

		for _, page := range pages {
			outPath := filepath.Join(tmpDir, filepath.FromSlash(i18n.OutputPath(rule, page.PagePath)))
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return nil, fmt.Errorf("mkdir %s: %w", outPath, err)
			}

			pageData := assembleContext(cfg, rule, page, store, alts[page.PagePath])
			html, err := engine.Render(page.Template, pageData)
			if err != nil {
				return nil, fmt.Errorf("[%s] %s: %w", rule.Locale, page.PagePath, err)
			}
			if err := os.WriteFile(outPath, []byte(html), 0o644); err != nil {
				return nil, fmt.Errorf("write %s: %w", outPath, err)
			}
			total++
		}

		// 收集 sitemap（每个 locale 的每页一条规范 URL + 全语言 alternates）
		for _, page := range pages {
			sitemapURLs = append(sitemapURLs, seo.URL{
				Loc: i18n.URLPath(rule, page.PagePath),
				Alt: alts[page.PagePath],
			})
		}
	}

	// Sitemap 与 robots
	if cfg.BaseURL != "" {
		sm, err := seo.BuildSitemap(cfg.BaseURL, sitemapURLs)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "sitemap.xml"), sm, 0o644); err != nil {
			return nil, fmt.Errorf("write sitemap: %w", err)
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "robots.txt"), []byte(seo.RobotsTxt(cfg.BaseURL, "/sitemap.xml")), 0o644); err != nil {
			return nil, fmt.Errorf("write robots: %w", err)
		}
	}

	// 复制静态资源（static/ → dist 根）
	if err := copyDir(cfg.Path("static"), tmpDir); err != nil {
		return nil, err
	}

	// 全部成功 → 替换旧产物（方案 §11.2）
	if err := swapDir(tmpDir, cfg.Output); err != nil {
		return nil, err
	}
	ok = true

	locales := make([]string, 0, len(rules))
	for _, r := range rules {
		locales = append(locales, r.Locale)
	}
	return &Output{PageCount: total, Locales: locales}, nil
}

// resolveRules 由 data/ 目录与配置确定 locale 规则。
func resolveRules(cfg *config.Config) ([]i18n.Rule, error) {
	locales := cfg.Locales
	if discovered, err := i18n.Discover(cfg.Path("data")); err == nil && len(discovered) > 0 {
		locales = discovered
	}
	// 默认语言必须在列表中
	if cfg.DefaultLocale != "" {
		found := false
		for _, l := range locales {
			if l == cfg.DefaultLocale {
				found = true
				break
			}
		}
		if !found {
			return nil, fmt.Errorf("defaultLocale %s 不在 data/ 目录中", cfg.DefaultLocale)
		}
	}
	return i18n.Rules(cfg.DefaultLocale, locales), nil
}

// alternatesFor 预计算每条页面路径在各语言的绝对 URL（hreflang 用）。
// 渲染某语言失败会让整个构建失败（方案 §6.3：渲染成功才进入 hreflang），
// 因此这里按全部页面预计算是安全的。
// alternatesFor 计算每条页面路径在各语言的 URL 路径（不带 baseURL；
// 模板与 sitemap 各自拼接绝对地址，全站共用本映射）。
func alternatesFor(rules []i18n.Rule, pages []Page) map[string][]seo.Alternate {
	m := map[string][]seo.Alternate{}
	for _, p := range pages {
		var alts []seo.Alternate
		for _, r := range rules {
			alts = append(alts, seo.Alternate{
				Locale: i18n.LocaleTag(r.Locale),
				URL:    i18n.URLPath(r, p.PagePath),
			})
		}
		m[p.PagePath] = alts
	}
	return m
}

// assembleContext 组装单页渲染上下文。
func assembleContext(cfg *config.Config, rule i18n.Rule, page Page, store *content.Store, alts []seo.Alternate) map[string]any {
	locale := i18n.LocaleTag(rule.Locale)
	canonical := seo.JoinBase(cfg.BaseURL, i18n.URLPath(rule, page.PagePath))
	var xdefault string
	for _, a := range alts {
		if a.Locale == i18n.LocaleTag(cfg.DefaultLocale) {
			xdefault = seo.JoinBase(cfg.BaseURL, a.URL)
			break
		}
	}

	// SEO 数据全部为小写 key 的 map（模板可访问）+ 完整绝对 URL
	altMaps := make([]map[string]any, 0, len(alts))
	for _, a := range alts {
		altMaps = append(altMaps, map[string]any{
			"locale": a.Locale,
			"url":   seo.JoinBase(cfg.BaseURL, a.URL),
		})
	}
	seoData := map[string]any{
		"title":       siteTitle(store, page),
		"description": pageDescription(store, page),
		"canonical":   canonical,
		"alternates":  altMaps,
		"xdefault":    xdefault,
	}

	ui := map[string]any{}
	if idx, ok := store.Get("index").(map[string]any); ok {
		if u, ok := idx["ui"].(map[string]any); ok {
			ui = u
		}
	}

	ctx := map[string]any{
		"page": map[string]any{
			"path":     page.PagePath,
			"locale":   locale,
			"template": page.Template,
			"seo":      seoData,
		},
		"data":            store.Data(),
		"ui":              ui,
		"baseUrl":         cfg.BaseURL,
		"alternates":      alts,
		"isDefaultLocale": rule.Default,
	}

	// 总览页专用：聚合时间线数据（语言列表 + 版本/人物/起源精简）
	if page.PagePath == "/" {
		ctx["page"].(map[string]any)["timeline"] = buildTimeline(store)
		ctx["page"].(map[string]any)["ui"] = ui
	}
	// 语言详情页专用
	if strings.HasPrefix(page.PagePath, "/language/") && page.PagePath != "/language/" {
		id := strings.Trim(strings.TrimPrefix(page.PagePath, "/language/"), "/")
		for _, l := range languagesList(store) {
			if m, _ := l.(map[string]any); m != nil && m["id"] == id {
				ctx["page"].(map[string]any)["language"] = m
			}
		}
		// 语言切换器需要全部语言 id/name（按 born 排序的轻量列表）
		switcher := make([]map[string]any, 0)
		for _, l := range languagesList(store) {
			if m, _ := l.(map[string]any); m != nil {
				switcher = append(switcher, map[string]any{"id": m["id"], "name": m["name"]})
			}
		}
		ctx["page"].(map[string]any)["langList"] = switcher
		ctx["page"].(map[string]any)["ui"] = ui
	}
	// 特性页专用
	if strings.HasPrefix(page.PagePath, "/features/") && page.PagePath != "/features/" {
		id := strings.Trim(strings.TrimPrefix(page.PagePath, "/features/"), "/")
		var allTopics []any
		if topics, ok := store.Get("features/topics").(map[string]any); ok {
			if items, ok := topics["topics"].([]any); ok {
				allTopics = items
				for _, t := range items {
					if m, _ := t.(map[string]any); m != nil && m["id"] == id {
						ctx["page"].(map[string]any)["topic"] = m
					}
				}
			}
		}
		_ = allTopics
		// 特性页需要全部语言数据（跨语言对比）
		switcher := make([]map[string]any, 0)
		langsData := make([]map[string]any, 0)
		for _, l := range languagesList(store) {
			if m, _ := l.(map[string]any); m != nil {
				switcher = append(switcher, map[string]any{"id": m["id"], "name": m["name"]})
				langsData = append(langsData, m)
			}
		}
		ctx["page"].(map[string]any)["langList"] = switcher
		ctx["page"].(map[string]any)["langsData"] = langsData
		ctx["page"].(map[string]any)["ui"] = ui
	}
	// 特性索引页
	if page.PagePath == "/features/" {
		switcher := make([]map[string]any, 0)
		langsData := make([]map[string]any, 0)
		for _, l := range languagesList(store) {
			if m, _ := l.(map[string]any); m != nil {
				switcher = append(switcher, map[string]any{"id": m["id"], "name": m["name"]})
				langsData = append(langsData, m)
			}
		}
		ctx["page"].(map[string]any)["langList"] = switcher
		ctx["page"].(map[string]any)["langsData"] = langsData
		ctx["page"].(map[string]any)["ui"] = ui
	}
	// 语言列表页（/language/）
	if page.PagePath == "/language/" {
		ctx["page"].(map[string]any)["languages"] = languagesList(store)
		ctx["page"].(map[string]any)["ui"] = ui
	}

	return ctx
}

// siteTitle 生成页面标题默认值。
func siteTitle(store *content.Store, page Page) string {
	siteName := "PL-TL"
	if idx, ok := store.Get("index").(map[string]any); ok {
		if s, ok := idx["site"].(map[string]any); ok {
			if t, ok := s["title"].(string); ok && t != "" {
				siteName = t
			}
		}
	}
	switch {
	case page.PagePath == "/":
		return siteName
	case strings.HasPrefix(page.PagePath, "/language/"):
		return siteName
	case strings.HasPrefix(page.PagePath, "/features/"):
		return siteName
	}
	return siteName
}

// pageDescription 生成描述默认值（页面模板可覆盖 block title）。
func pageDescription(store *content.Store, page Page) string {
	if idx, ok := store.Get("index").(map[string]any); ok {
		if s, ok := idx["site"].(map[string]any); ok {
			if d, ok := s["description"].(string); ok {
				return d
			}
		}
	}
	return ""
}

// languagesList 返回语言列表：优先 languages/index.json 的 items；
// 不存在时由 languages/*.json 每文件一项聚合，按 born 排序（方案 §13.1 稳定顺序）。
func languagesList(store *content.Store) []any {
	if li, ok := store.Get("languages/index").(map[string]any); ok {
		if items, ok := li["items"].([]any); ok {
			return items
		}
	}
	var langs []any
	for _, key := range store.Keys() {
		if !strings.HasPrefix(key, "languages/") || key == "languages/index" {
			continue
		}
		if v, ok := store.Get(key).(map[string]any); ok {
			langs = append(langs, v)
		}
	}
	sort.SliceStable(langs, func(i, j int) bool {
		mi, _ := langs[i].(map[string]any)
		mj, _ := langs[j].(map[string]any)
		if mi == nil || mj == nil {
			return false
		}
		bi, iok := mi["born"].(float64)
		bj, jok := mj["born"].(float64)
		if !iok || !jok {
			return false
		}
		return bi < bj
	})
	return langs
}

// buildTimeline 生成总览页所需的聚合时间线数据
// （语言元信息 + releases/people/origins 精简——与原 build-index.mjs 输出同构）。
func buildTimeline(store *content.Store) map[string]any {
	langs := languagesList(store)
	if langs == nil {
		return map[string]any{"languages": []any{}}
	}
	// 按诞生年排序（稳定）
	sort.SliceStable(langs, func(i, j int) bool {
		mi, _ := langs[i].(map[string]any)
		mj, _ := langs[j].(map[string]any)
		if mi == nil || mj == nil {
			return false
		}
		bi, iok := mi["born"].(float64)
		bj, jok := mj["born"].(float64)
		if !iok || !jok {
			return false
		}
		return bi < bj
	})
	return map[string]any{"languages": langs}
}

// copyDir 递归复制目录。
func copyDir(src, dst string) error {
	if _, err := os.Stat(src); os.IsNotExist(err) {
		return nil // static/ 不存在时跳过
	}
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		return os.WriteFile(target, raw, info.Mode().Perm())
	})
}

// swapDir 用新目录替换旧目录（跨平台安全替换）。
func swapDir(tmpDir, outputDir string) error {
	parent := filepath.Dir(outputDir)
	base := filepath.Base(outputDir)
	old := filepath.Join(parent, "."+base+"-old")
	_ = os.RemoveAll(old)
	if _, err := os.Stat(outputDir); err == nil {
		if err := os.Rename(outputDir, old); err != nil {
			return fmt.Errorf("backup old dist: %w", err)
		}
	}
	if err := os.Rename(tmpDir, outputDir); err != nil {
		// 回滚
		if _, statErr := os.Stat(old); statErr == nil {
			_ = os.Rename(old, outputDir)
		}
		return fmt.Errorf("publish dist: %w", err)
	}
	return os.RemoveAll(old)
}
