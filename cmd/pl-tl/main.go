// pl-tl 是 PL-TL 站点的静态站点生成器（单文件实现：Go + MiniJinja-Go）。
//
// 命令：
//
//	pl-tl build [--root DIR] [--output DIR] [--base-url URL]
//	pl-tl serve [--root DIR] [--dir DIR] [--addr HOST:PORT]
//	pl-tl version
//	pl-tl help
//
// --root 指定 PL-TL 项目根目录（包含 data/、pages/、templates/、static/），
// 默认为当前工作目录。Go Module 位于 cmd/pl-tl/，从该目录运行源码时
// 需要传 --root ../..。
package main

import (
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/filters"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

// ------------------------------------------------------------
// =========================== 配置 ===========================
// ------------------------------------------------------------

// 配置来自项目根目录的 site.json；CLI 参数可覆盖部分字段。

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

// ------------------------------------------------------------
// ========================= 内容加载 =========================
// ------------------------------------------------------------

// 每个 locale 维护完整数据；JSON 解码为 map[string]any/[]any，
// 不建立业务 Struct、不做业务字段校验。

// Store 保存一个 locale 的完整数据。
// key 为相对 data/{locale}/ 的路径（不带扩展名），如 "languages/index"。
type Store struct {
	Locale string
	data   map[string]any
}

// LoadLocale 读取 localeDir 下全部 .json 文件（递归）。
// JSON 语法错误立即返回；不检查业务字段。
func LoadLocale(localeDir string) (*Store, error) {
	s := &Store{Locale: filepath.Base(localeDir), data: map[string]any{}}
	err := filepath.WalkDir(localeDir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".json") {
			return nil
		}
		rel, err := filepath.Rel(localeDir, path)
		if err != nil {
			return err
		}
		key := strings.TrimSuffix(filepath.ToSlash(rel), ".json")

		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		s.data[key] = v
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load locale %s: %w", localeDir, err)
	}
	return s, nil
}

// Get 按路径 key 返回该 locale 的数据副本。
// 页面模板通过上下文访问数据，不直接调用本方法（由 generator 组装）。
func (s *Store) Get(key string) any {
	return s.data[key]
}

// Data 返回该 locale 的全部数据（以 key 为根字段的 map）。
// 供页面上下文组装使用；key 中的 "/" 转为嵌套 map 便于模板访问
// （如 "languages/index" → data.languages.index）。
func (s *Store) Data() map[string]any {
	root := map[string]any{}
	for key, v := range s.data {
		parts := strings.Split(key, "/")
		cur := root
		for i, p := range parts {
			if i == len(parts)-1 {
				cur[p] = v
				break
			}
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
	}
	return root
}

// Keys 返回全部数据 key（排序后），用于构建确定性输出与调试。
func (s *Store) Keys() []string {
	keys := make([]string, 0, len(s.data))
	for k := range s.data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ------------------------------------------------------------
// ===================== i18n 与 URL 映射 =====================
// ------------------------------------------------------------

// 默认语言不加前缀；其他语言统一 /{locale}/ 前缀。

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

// ------------------------------------------------------------
// ========================= 模板引擎 =========================
// ------------------------------------------------------------

// MiniJinja 的初始化、模板加载与渲染全部收口于此包；
// 业务代码不直接依赖 MiniJinja 的具体类型。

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

// ------------------------------------------------------------
// =========================== SEO ===========================
// ------------------------------------------------------------

// Data 描述单个页面的 SEO 元信息。
type Data struct {
	Title       string
	Description string
	Canonical   string
	Image       string
	Locale      string // HTML lang 与 hreflang 标签
	Alternates  []Alternate
	JSONLD      any // 结构化数据（可为 nil）
}

// Alternate 是一个语言版本的页面 URL。
type Alternate struct {
	Locale string
	URL    string
}

// URL 入集项：一个最终出现在 sitemap 中的规范页面。
type URL struct {
	Loc string
	Alt []Alternate // 同页面的其他语言版本（含自身语言）
}

// SitemapURL XML 节点。
type sitemapURLSet struct {
	XMLName xml.Name         `xml:"urlset"`
	XMLNS   string           `xml:"xmlns,attr"`
	URLs    []sitemapURLNode `xml:"url"`
}

type sitemapURLNode struct {
	Loc        string                 `xml:"loc"`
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

// ------------------------------------------------------------
// ========================= 页面生成 =========================
// ------------------------------------------------------------

// Page 描述一个被发现的页面源文件（方案 §7.1）。
type Page struct {
	SourcePath string // 相对项目根目录，如 pages/language/python/index.html
	Template   string // 模板名（= SourcePath 相对 pages/）
	PagePath   string // 去掉 index.html 的 URL 路径，如 /language/python/
}

// BuildInput 汇聚构建所需。
type BuildInput struct {
	Config *Config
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
	var sitemapURLs []URL
	total := 0
	for _, rule := range rules {
		store, err := LoadLocale(cfg.Path("data", rule.Locale))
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

		engine, err := NewEngine(cfg.Root, ui, "")
		if err != nil {
			return nil, err
		}

		for _, page := range pages {
			outPath := filepath.Join(tmpDir, filepath.FromSlash(OutputPath(rule, page.PagePath)))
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
			sitemapURLs = append(sitemapURLs, URL{
				Loc: URLPath(rule, page.PagePath),
				Alt: alts[page.PagePath],
			})
		}
	}

	// Sitemap 与 robots
	if cfg.BaseURL != "" {
		sm, err := BuildSitemap(cfg.BaseURL, sitemapURLs)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "sitemap.xml"), sm, 0o644); err != nil {
			return nil, fmt.Errorf("write sitemap: %w", err)
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "robots.txt"), []byte(RobotsTxt(cfg.BaseURL, "/sitemap.xml")), 0o644); err != nil {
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
func resolveRules(cfg *Config) ([]Rule, error) {
	locales := cfg.Locales
	if discovered, err := Discover(cfg.Path("data")); err == nil && len(discovered) > 0 {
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
	return Rules(cfg.DefaultLocale, locales), nil
}

// alternatesFor 预计算每条页面路径在各语言的绝对 URL（hreflang 用）。
// 渲染某语言失败会让整个构建失败（方案 §6.3：渲染成功才进入 hreflang），
// 因此这里按全部页面预计算是安全的。
// alternatesFor 计算每条页面路径在各语言的 URL 路径（不带 baseURL；
// 模板与 sitemap 各自拼接绝对地址，全站共用本映射）。
func alternatesFor(rules []Rule, pages []Page) map[string][]Alternate {
	m := map[string][]Alternate{}
	for _, p := range pages {
		var alts []Alternate
		for _, r := range rules {
			alts = append(alts, Alternate{
				Locale: LocaleTag(r.Locale),
				URL:    URLPath(r, p.PagePath),
			})
		}
		m[p.PagePath] = alts
	}
	return m
}

// assembleContext 组装单页渲染上下文。
func assembleContext(cfg *Config, rule Rule, page Page, store *Store, alts []Alternate) map[string]any {
	locale := LocaleTag(rule.Locale)
	canonical := JoinBase(cfg.BaseURL, URLPath(rule, page.PagePath))
	var xdefault string
	for _, a := range alts {
		if a.Locale == LocaleTag(cfg.DefaultLocale) {
			xdefault = JoinBase(cfg.BaseURL, a.URL)
			break
		}
	}

	// SEO 数据全部为小写 key 的 map（模板可访问）+ 完整绝对 URL
	altMaps := make([]map[string]any, 0, len(alts))
	for _, a := range alts {
		altMaps = append(altMaps, map[string]any{
			"locale": a.Locale,
			"url":    JoinBase(cfg.BaseURL, a.URL),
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
func siteTitle(store *Store, page Page) string {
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
func pageDescription(store *Store, page Page) string {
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
func languagesList(store *Store) []any {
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
func buildTimeline(store *Store) map[string]any {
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

// ------------------------------------------------------------
// ========================= 预览服务 =========================
// ------------------------------------------------------------

// Serve 启动静态文件预览服务并阻塞直到出错。
// dir 指向 dist 产物目录；addr 如 127.0.0.1:8080。
func Serve(dir, addr string) error {
	if _, err := os.Stat(dir); err != nil {
		return fmt.Errorf("dist 不存在（先运行 build）: %w", err)
	}
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	shown := ln.(net.Listener).Addr().String()

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Clean(r.URL.Path)
		full := filepath.Join(dir, p)
		if fi, err := os.Stat(full); err == nil && fi.IsDir() {
			full = filepath.Join(full, "index.html")
		}
		if _, err := os.Stat(full); err != nil {
			// 目录形式 URL 去掉末尾斜杠重试（http.ServeMux 已处理）
			http.NotFound(w, r)
			return
		}
		switch strings.ToLower(filepath.Ext(full)) {
		case ".html":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		case ".css":
			w.Header().Set("Content-Type", "text/css; charset=utf-8")
		case ".js":
			w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
		case ".json":
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
		case ".svg":
			w.Header().Set("Content-Type", "image/svg+xml")
		}
		http.ServeFile(w, r, full)
	})

	fmt.Printf("预览服务: http://%s/（目录 %s，Ctrl+C 停止）\n", shown, dir)
	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.Serve(ln)
}

// ------------------------------------------------------------
// =========================== CLI ===========================
// ------------------------------------------------------------

// pl-tl 是 PL-TL 站点的静态站点生成器（方案：Go SSG + MiniJinja-Go）。
//
// 命令：
//
//	pl-tl build [--root DIR] [--output DIR] [--base-url URL]
//	pl-tl serve [--root DIR] [--dir DIR] [--addr HOST:PORT]
//	pl-tl version
//	pl-tl help
//
// --root 指定 PL-TL 项目根目录（包含 data/、pages/、templates/、static/），
// 默认为当前工作目录。Go Module 位于 cmd/pl-tl/，从该目录运行源码时
// 需要传 --root ../..。

var version = "0.1.0"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	switch args[0] {
	case "build":
		if err := cmdBuild(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "build: %v\n", err)
			os.Exit(1)
		}
	case "serve":
		if err := cmdServe(args[1:]); err != nil {
			fmt.Fprintf(os.Stderr, "serve: %v\n", err)
			os.Exit(1)
		}
	case "version":
		fmt.Printf("pl-tl %s\n", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", args[0])
		usage()
		os.Exit(2)
	}
}

func cmdBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	root := fs.String("root", ".", "项目根目录")
	output := fs.String("output", "", "输出目录（默认 {root}/dist）")
	baseURL := fs.String("base-url", "", "站点绝对地址（覆盖 site.json）")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	cfg, err := Load(rootAbs)
	if err != nil {
		return err
	}
	if *output != "" {
		if abs, err := filepath.Abs(*output); err == nil {
			cfg.Output = abs
		} else {
			cfg.Output = *output
		}
	}
	if *baseURL != "" {
		cfg.BaseURL = strings.TrimSuffix(*baseURL, "/")
	}

	out, err := Build(BuildInput{Config: cfg})
	if err != nil {
		return err
	}
	fmt.Printf("构建完成：%d 个页面 · %d 个语言（%s）→ %s\n",
		out.PageCount, len(out.Locales), strings.Join(out.Locales, ", "), cfg.Output)
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	root := fs.String("root", ".", "项目根目录")
	dir := fs.String("dir", "", "预览目录（默认 {root}/dist）")
	addr := fs.String("addr", "127.0.0.1:8080", "监听地址")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	serveDir := *dir
	if serveDir == "" {
		serveDir = filepath.Join(rootAbs, "dist")
	}
	return Serve(serveDir, *addr)
}

func usage() {
	fmt.Print(`pl-tl — PL-TL 静态站点生成器

用法:
  pl-tl build [--root DIR] [--output DIR] [--base-url URL]
  pl-tl serve [--root DIR] [--dir DIR] [--addr HOST:PORT]
  pl-tl version
  pl-tl help

参数:
  --root      PL-TL 项目根目录（含 data/ pages/ templates/ static/），默认当前目录
  --output    构建输出目录，默认 {root}/dist
  --base-url  站点绝对地址（覆盖 site.json），如 https://pl-tl.com
  --dir       serve 的预览目录，默认 {root}/dist
  --addr      serve 监听地址，默认 127.0.0.1:8080

示例（从 cmd/pl-tl/ 目录运行源码）:
  go run . build --root ../..
  go run . serve --root ../..
`)
}
