// pl-tl 是 PL-TL 站点的静态站点生成器（Go + MiniJinja-Go，单文件实现）。
//
//	pl-tl build [--root DIR] [--output DIR] [--base-url URL]
//	pl-tl serve [--root DIR] [--addr HOST:PORT]
//	pl-tl version | help
//
// --root 指向 PL-TL 项目根目录（含 data/、pages/、templates/、static/），
// serve 为实时渲染预览（每个请求按当前磁盘状态渲染，无需先 build），
// 默认当前工作目录；从 cmd/pl-tl/ 运行源码时传 --root ../..。
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"flag"
	"fmt"
	"io/fs"
	"math"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	minijinja "github.com/mitsuhiko/minijinja/minijinja-go/v3"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/filters"
	"github.com/mitsuhiko/minijinja/minijinja-go/v3/value"
)

// ============================ 配置 ============================

// Config 站点构建配置（site.json）+ 运行期路径。
type Config struct {
	BaseURL       string   `json:"baseURL"`       // 站点绝对地址
	DefaultLocale string   `json:"defaultLocale"` // 无 URL 前缀的语言
	Locales       []string `json:"locales"`       // data/ 下的目录名

	Root   string `json:"-"` // 项目根目录
	Output string `json:"-"` // 输出目录（{root}/dist）
}

// loadConfig 读取 site.json；缺失时用默认（仅 zh-CN）。
func loadConfig(root string) (*Config, error) {
	cfg := &Config{Root: root, Output: filepath.Join(root, "dist"), DefaultLocale: "zh-CN"}
	raw, err := os.ReadFile(filepath.Join(root, "site.json"))
	if os.IsNotExist(err) {
		cfg.Locales = []string{"zh-CN"}
		return cfg, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(raw, cfg); err != nil {
		return nil, fmt.Errorf("parse site.json: %w", err)
	}
	if len(cfg.Locales) == 0 {
		cfg.Locales = []string{cfg.DefaultLocale}
	}
	return cfg, nil
}

// path 返回项目根目录下的子路径。
func (c *Config) path(elem ...string) string {
	return filepath.Join(append([]string{c.Root}, elem...)...)
}

// ============================ 内容 ============================

// store 保存一个 locale 的全部 JSON 数据。
// key 为相对 data/{locale}/ 的路径（如 "language/python"）。
// 不建业务 Struct、不做业务校验（方案 §5.5）。
type store struct {
	locale string
	data   map[string]any
	shared map[string]any // data/ 顶层（locale 无关）的 .json，key 为文件名（如 "tiobe"）
}

// loadLocale 递归读取 localeDir 下全部 .json；语法错误立即返回。
// 附带读取 data/ 顶层 .json（locale 无关数据，如 tiobe.json）存入 shared。
func loadLocale(localeDir string) (*store, error) {
	s := &store{locale: filepath.Base(localeDir), data: map[string]any{}}
	err := filepath.WalkDir(localeDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".json") {
			return err
		}
		rel, err := filepath.Rel(localeDir, path)
		if err != nil {
			return err
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return fmt.Errorf("read %s: %w", path, err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return fmt.Errorf("parse %s: %w", path, err)
		}
		s.data[strings.TrimSuffix(filepath.ToSlash(rel), ".json")] = v
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("load %s: %w", localeDir, err)
	}
	if shared, err := loadShared(filepath.Dir(localeDir)); err != nil {
		return nil, err
	} else {
		s.shared = shared
	}
	return s, nil
}

// loadShared 读取 data/ 顶层 .json（仅文件，目录是各 locale，不递归）。
func loadShared(dataDir string) (map[string]any, error) {
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", dataDir, err)
	}
	shared := map[string]any{}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dataDir, e.Name()))
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", e.Name(), err)
		}
		var v any
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, fmt.Errorf("parse %s: %w", e.Name(), err)
		}
		shared[strings.TrimSuffix(e.Name(), ".json")] = v
	}
	return shared, nil
}

// get 按路径 key 取数据。
func (s *store) get(key string) any { return s.data[key] }

// collection 返回 {dir}/ 下全部数据项（dir/*.json 逐文件聚合，按文件名排序）。
// 数据文件与其页面一一对应：data/{locale}/{dir}/{id}.json ↔ /{dir}/{id}/。
func (s *store) collection(dir string) []map[string]any {
	var items []map[string]any
	for _, key := range s.keys() {
		if !strings.HasPrefix(key, dir+"/") {
			continue
		}
		id := strings.TrimPrefix(key, dir+"/")
		if strings.Contains(id, "/") || id == "index" {
			continue
		}
		if m, ok := s.data[key].(map[string]any); ok {
			m["id"] = id // 文件名即 id，路由与链接统一以此为准
			items = append(items, m)
		}
	}
	return items
}

// topics 特性主题列表（features/*.json）。
func (s *store) topics() []map[string]any { return s.collection("features") }

// tree 返回嵌套 map 形式的全部数据（"language/python" → tree.language.python）。
func (s *store) tree() map[string]any {
	root := map[string]any{}
	for key, v := range s.data {
		parts := strings.Split(key, "/")
		cur := root
		for _, p := range parts[:len(parts)-1] {
			next, ok := cur[p].(map[string]any)
			if !ok {
				next = map[string]any{}
				cur[p] = next
			}
			cur = next
		}
		cur[parts[len(parts)-1]] = v
	}
	return root
}

// keys 排序后的全部数据 key（确定性遍历）。
func (s *store) keys() []string {
	keys := make([]string, 0, len(s.data))
	for k := range s.data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// ui 取 index.json 的 ui 字段（当前 locale 的界面文案）。
func (s *store) ui() map[string]any {
	if idx, ok := s.get("index").(map[string]any); ok {
		if u, ok := idx["ui"].(map[string]any); ok {
			return u
		}
	}
	return map[string]any{}
}

// languages 返回语言列表（language/*.json 逐文件聚合，按 born 排序）。
func (s *store) languages() []any {
	var langs []any
	for _, key := range s.keys() {
		if strings.HasPrefix(key, "language/") && key != "language/index" {
			if m, ok := s.data[key].(map[string]any); ok {
				langs = append(langs, m)
			}
		}
	}
	sort.SliceStable(langs, func(i, j int) bool {
		bi, _ := langs[i].(map[string]any)["born"].(float64)
		bj, _ := langs[j].(map[string]any)["born"].(float64)
		return bi < bj
	})
	return langs
}

// ======================= i18n 与 URL ========================

// rule 一种语言的 URL 规则：默认语言无前缀，其他为 /{locale}。
type rule struct {
	locale  string
	prefix  string // "" 或 "/en"
	defualt bool
}

// resolveRules 由 data/ 实际目录确定 locale 规则（默认语言必须存在）。
func resolveRules(cfg *Config) ([]rule, error) {
	entries, err := os.ReadDir(cfg.path("data"))
	if err != nil {
		return nil, fmt.Errorf("read data/: %w", err)
	}
	var locales []string
	for _, e := range entries {
		if e.IsDir() {
			locales = append(locales, e.Name())
		}
	}
	found := false
	for _, l := range locales {
		if l == cfg.DefaultLocale {
			found = true
		}
	}
	if !found {
		return nil, fmt.Errorf("defaultLocale %q 不在 data/ 目录中", cfg.DefaultLocale)
	}
	sort.Strings(locales)

	rules := make([]rule, len(locales))
	for i, l := range locales {
		rules[i] = rule{locale: l, defualt: l == cfg.DefaultLocale}
		if l != cfg.DefaultLocale {
			rules[i].prefix = "/" + l
		}
	}
	return rules, nil
}

// urlPath 页面路径 → 完整 URL 路径（全站唯一映射，方案 §7.3）。
func urlPath(r rule, pagePath string) string {
	return r.prefix + pagePath
}

// outputPath 页面路径 → 输出文件相对路径。
// URL 语义：尾斜杠 = 目录（→ {dir}/index.html），无尾斜杠 = 文件（→ {path}.html）。
func outputPath(r rule, pagePath string) string {
	clean := strings.Trim(pagePath, "/")
	if strings.HasSuffix(pagePath, "/") || clean == "" {
		if clean == "" {
			clean = "index.html"
		} else {
			clean += "/index.html"
		}
	} else {
		clean += ".html"
	}
	if r.prefix == "" {
		return clean
	}
	return strings.TrimPrefix(r.prefix, "/") + "/" + clean
}

// joinBase 站点绝对地址 + 路径。
func joinBase(baseURL, path string) string {
	return strings.TrimSuffix(baseURL, "/") + path
}

// ========================== 模板 ============================

// engine 封装 MiniJinja：模板从 {root}/pages 与 {root}/templates 读取。
type engine struct {
	env      *minijinja.Environment
	ui       map[string]any    // t() 过滤器读取的界面文案
	root     string            // 项目根（static/ 资源版本哈希用）
	versions map[string]string // 资源路径 → ?v=哈希（内容寻址缓存）
}

// assetVersion 返回资源的缓存版本参数（"?v=内容哈希前 8 位"）；文件缺失返回空串。
// 内容寻址：文件不变 URL 不变，文件变化 URL 必变——浏览器缓存不再吃旧资源。
func (e *engine) assetVersion(rel string) string {
	if v, ok := e.versions[rel]; ok {
		return v
	}
	q := ""
	if data, err := os.ReadFile(filepath.Join(e.root, "static", rel)); err == nil {
		sum := sha256.Sum256(data)
		q = "?v=" + hex.EncodeToString(sum[:4])
	}
	e.versions[rel] = q
	return q
}

// newEngine 创建模板引擎（自动转义 + t/asset_url 过滤器）。
func newEngine(root string, ui map[string]any) (*engine, error) {
	env := minijinja.NewEnvironment()
	env.SetLoader(func(name string) (string, error) {
		dir := "templates"
		if strings.HasPrefix(name, "pages/") {
			dir = "" // pages/ 前缀的模板直接相对项目根解析
		}
		raw, err := os.ReadFile(filepath.Join(root, dir, name))
		if err != nil {
			return "", err
		}
		return string(raw), nil
	})
	env.SetAutoEscapeFunc(func(name string) minijinja.AutoEscape {
		// .html 与含 .jinja 后缀的模板（如 timeline.svg.jinja）均按 HTML 转义
		if strings.HasSuffix(name, ".html") || strings.HasSuffix(name, ".jinja") {
			return minijinja.AutoEscapeHTML
		}
		return minijinja.AutoEscapeNone
	})

	e := &engine{env: env, ui: ui, root: root, versions: map[string]string{}}
	env.AddFilter("t", func(_ filters.State, val value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
		key, _ := val.AsString()
		return value.FromString(lookupUI(ui, key)), nil
	})
	env.AddFilter("asset_url", func(_ filters.State, val value.Value, _ []value.Value, _ map[string]value.Value) (value.Value, error) {
		s, ok := val.AsString()
		if !ok {
			return value.None(), fmt.Errorf("asset_url: not a string")
		}
		p := strings.TrimPrefix(s, "/")
		return value.FromSafeString("/" + p + e.assetVersion(p)), nil
	})
	return e, nil
}

// render 渲染页面模板，返回 HTML。
func (e *engine) render(templateName string, pageData map[string]any) (string, error) {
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

// lookupUI 按 "nav.home" 点分路径取 UI 文案；缺失返回 key。
func lookupUI(ui map[string]any, key string) string {
	var cur any = ui
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return key
		}
		if cur, ok = m[part]; !ok {
			return key
		}
	}
	if s, ok := cur.(string); ok {
		return s
	}
	return key
}

// ============================ SEO ============================

// alternate 一个语言版本的页面 URL。
type alternate struct {
	Locale string `xml:"hreflang,attr"`
	Href   string `xml:"href,attr"`
}

type sitemapURLSet struct {
	XMLName    xml.Name     `xml:"urlset"`
	XMLNS      string       `xml:"xmlns,attr"`
	XMLNSXHTML string       `xml:"xmlns:xhtml,attr"` // xhtml:link 前缀的命名空间（缺失则 XML 无效）
	URLs       []sitemapURL `xml:"url"`
}

type sitemapURL struct {
	Loc        string      `xml:"loc"`
	Alternates []alternate `xml:"xhtml:link"`
}

// buildSitemap 生成 sitemap.xml（含各语言的 hreflang alternate）。
func buildSitemap(baseURL string, urls []sitemapURL) ([]byte, error) {
	sort.Slice(urls, func(i, j int) bool { return urls[i].Loc < urls[j].Loc })
	for i := range urls {
		urls[i].Loc = joinBase(baseURL, urls[i].Loc)
		sort.Slice(urls[i].Alternates, func(a, b int) bool {
			return urls[i].Alternates[a].Locale < urls[i].Alternates[b].Locale
		})
		for j := range urls[i].Alternates {
			urls[i].Alternates[j].Href = joinBase(baseURL, urls[i].Alternates[j].Href)
		}
	}
	out, err := xml.MarshalIndent(sitemapURLSet{
		XMLNS:      "http://www.sitemaps.org/schemas/sitemap/0.9",
		XMLNSXHTML: "http://www.w3.org/1999/xhtml",
		URLs:       urls,
	}, "", "  ")
	if err != nil {
		return nil, err
	}
	return append([]byte(xml.Header), append(out, '\n')...), nil
}

// ========================== 页面生成 =========================

// page 一个被发现的页面源文件；目录结构即路由（方案 §7.2）。
// dynamic 为 true 时 pagePath 含 [id] 占位段，构建时按 locale 数据展开。
type page struct {
	template string // 模板名（相对 pages/，含 "pages/" 前缀）
	pagePath string // URL 路径，如 /language/python/ 或 /language/[id]/
	dynamic  bool   // 含 [id] 段的动态页（每 locale 按数据展开）
}

// discoverPages 递归扫描 pages/ 下的 *.html.jinja 模板。
// 约定：文件名即路由——字面量名 = 字面量 URL（index → 所在目录的 / 尾斜杠地址）；
// [ 开头的名字 = 占位符（名字任意），按 data/{locale}/{同名目录}/ 的文件名展开；
// [locale] 目录 = 全 locale 共享模板（pagePath 剥离该段，每 locale 各渲染一份）。
func discoverPages(pagesDir string) ([]page, error) {
	var pages []page
	err := filepath.WalkDir(pagesDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), ".html") {
			return err
		}
		rel, err := filepath.Rel(pagesDir, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		base := strings.TrimSuffix(d.Name(), ".html")
		dir := strings.TrimSuffix(rel, d.Name()) // 含尾斜杠或为空

		// 剥离 [locale] 段（模板路径保留字面量）
		dir = strings.Replace(dir, "[locale]/", "", 1)

		// 占位符段可出现在文件名或目录名（如 language/[filename]/tiobe.html）
		dynamic := false
		for _, seg := range strings.Split(strings.TrimSuffix(dir, "/"), "/") {
			if strings.HasPrefix(seg, "[") {
				dynamic = true
				break
			}
		}
		if strings.HasPrefix(base, "[") {
			dynamic = true
		}

		p := page{template: "pages/" + rel, dynamic: dynamic}
		switch {
		case strings.HasPrefix(base, "["):
			// 占位符文件：目录名即数据目录，构建时展开为 /{dir}{id}（无尾斜杠）
			p.pagePath = "/" + strings.TrimSuffix(dir, "/") + "/" + base
		case base == "index":
			// 目录索引：/{dir}/ （尾斜杠）
			p.pagePath = "/" + dir
		default:
			// 字面量文件：/{dir}{name}
			p.pagePath = "/" + dir + base
		}
		pages = append(pages, p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("scan pages: %w", err)
	}
	if len(pages) == 0 {
		return nil, fmt.Errorf("pages/ 下没有模板")
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].pagePath < pages[j].pagePath })
	return pages, nil
}

// dynamicIDs 动态段 [id] 的取值：[id] 所在目录对应 data/{locale}/{dir}/ 下的文件名。
// 对应关系：pages/[locale]/{dir}/[id]/ ↔ data/{locale}/{dir}/{id}.json ↔ /{dir}/{id}/。
func dynamicIDs(st *store, dir string) []string {
	var ids []string
	for _, key := range st.keys() {
		if strings.HasPrefix(key, dir+"/") {
			if id := strings.TrimPrefix(key, dir+"/"); !strings.Contains(id, "/") && id != "index" {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

// expandPages 按当前 locale 数据把 [id] 动态页展开为具体页面。
// 占位符段可在路径任意位置（如 /language/[id]/tiobe）：其所在目录的数据
// 文件名替换该段，其余段原样保留（文件式 URL：无尾斜杠）。
func expandPages(pages []page, st *store) []page {
	out := make([]page, 0, len(pages))
	for _, p := range pages {
		if !p.dynamic {
			out = append(out, p)
			continue
		}
		segs := strings.Split(strings.TrimPrefix(p.pagePath, "/"), "/")
		idx := -1
		for i, s := range segs {
			if strings.HasPrefix(s, "[") {
				idx = i
				break
			}
		}
		if idx < 0 {
			continue // 无占位符段
		}
		dir := strings.Join(segs[:idx], "/")
		for _, id := range dynamicIDs(st, dir) {
			exp := make([]string, 0, len(segs))
			exp = append(exp, segs[:idx]...)
			exp = append(exp, id)
			exp = append(exp, segs[idx+1:]...)
			out = append(out, page{
				template: p.template,
				pagePath:  "/" + strings.Join(exp, "/"), // 文件式 URL：无尾斜杠
			})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pagePath < out[j].pagePath })
	return out
}

// skipPage 内容缺位的页面跳过生成：/language/{id}/influence（影响脉络 tab 子页）仅对
// 有 TIOBE 数据的语言生成——无数据的语言默认页即影响脉络、无 tab 栏，子页无意义。
// build（渲染与 sitemap）与 serve 共用，保证预览与产物一致。
func skipPage(st *store, p page) bool {
	segs := strings.Split(strings.Trim(p.pagePath, "/"), "/")
	if len(segs) != 3 || segs[0] != "language" || segs[2] != "influence" {
		return false
	}
	m, _ := st.get("language/" + segs[1]).(map[string]any)
	if m == nil {
		return true
	}
	return tiobeScene(m, st.shared) == nil
}

// build 执行完整构建（原子输出：临时目录全部成功后替换 dist，方案 §11.2）。
// 返回生成的页面数。
func build(cfg *Config) (int, error) {
	rules, err := resolveRules(cfg)
	if err != nil {
		return 0, err
	}
	pages, err := discoverPages(cfg.path("pages"))
	if err != nil {
		return 0, err
	}

	tmpDir, err := os.MkdirTemp(filepath.Dir(cfg.Output), ".dist-tmp-*")
	if err != nil {
		return 0, fmt.Errorf("create tmp dir: %w", err)
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmpDir)
		}
	}()

	total := 0
	var sitemap []sitemapURL
	for _, r := range rules {
		st, err := loadLocale(cfg.path("data", r.locale))
		if err != nil {
			return 0, err
		}
		eng, err := newEngine(cfg.Root, st.ui())
		if err != nil {
			return 0, err
		}
		// 动态页 [id] 按 locale 数据展开（不同 locale 可有不同的数据集）
		pages := expandPages(pages, st)

		for _, p := range pages {
			if skipPage(st, p) {
				continue // 无 TIOBE 数据的 tab 子页不生成
			}
			html, err := eng.render(p.template, assembleContext(cfg, r, p, st, rules, pages))
			if err != nil {
				return 0, fmt.Errorf("[%s] %s: %w", r.locale, p.pagePath, err)
			}
			outPath := filepath.Join(tmpDir, filepath.FromSlash(outputPath(r, p.pagePath)))
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				return 0, err
			}
			if err := os.WriteFile(outPath, []byte(html), 0o644); err != nil {
				return 0, err
			}
			total++
		}

		for _, p := range pages {
			if skipPage(st, p) {
				continue
			}
			sitemap = append(sitemap, sitemapURL{
				Loc:        urlPath(r, p.pagePath),
				Alternates: alternatesFor(rules, p),
			})
		}
	}

	// Sitemap 与 robots
	if cfg.BaseURL != "" {
		sm, err := buildSitemap(cfg.BaseURL, sitemap)
		if err != nil {
			return 0, err
		}
		if err := os.WriteFile(filepath.Join(tmpDir, "sitemap.xml"), sm, 0o644); err != nil {
			return 0, err
		}
		robots := "User-agent: *\nAllow: /\nSitemap: " + joinBase(cfg.BaseURL, "/sitemap.xml") + "\n"
		if err := os.WriteFile(filepath.Join(tmpDir, "robots.txt"), []byte(robots), 0o644); err != nil {
			return 0, err
		}
	}

	if err := copyDir(cfg.path("static"), tmpDir); err != nil {
		return 0, err
	}
	if err := swapDir(tmpDir, cfg.Output); err != nil {
		return 0, err
	}
	ok = true
	return total, nil
}

// defaultRule 返回默认语言（无 URL 前缀）的规则。
func defaultRule(rules []rule) rule {
	for _, r := range rules {
		if r.prefix == "" {
			return r
		}
	}
	return rules[len(rules)-1]
}

// alternatesFor 一条页面在各语言的 URL（hreflang 用）。
func alternatesFor(rules []rule, p page) []alternate {
	alts := make([]alternate, len(rules))
	for i, r := range rules {
		alts[i] = alternate{Locale: r.locale, Href: urlPath(r, p.pagePath)}
	}
	return alts
}

// assembleContext 组装单页渲染上下文。
func assembleContext(cfg *Config, r rule, p page, st *store, rules []rule, pages []page) map[string]any {
	// SEO：canonical 指向自身，alternates 覆盖全部语言，x-default 指向默认语言
	alts := alternatesFor(rules, p)
	var xdefault string
	for _, a := range alts {
		if a.Locale == cfg.DefaultLocale {
			xdefault = a.Href
		}
	}
	altMaps := make([]map[string]any, len(alts))
	for i, a := range alts {
		altMaps[i] = map[string]any{"locale": a.Locale, "url": joinBase(cfg.BaseURL, a.Href), "path": a.Href}
	}

	site := map[string]any{}
	if idx, ok := st.get("index").(map[string]any); ok {
		if s, ok := idx["site"].(map[string]any); ok {
			site = s
		}
	}

	pageCtx := map[string]any{
		"path":   p.pagePath,
		"locale": r.locale,
		"ui":     st.ui(),
		"seo": map[string]any{
			"title":       site["title"],
			"description": site["description"],
			"canonical":   joinBase(cfg.BaseURL, urlPath(r, p.pagePath)),
			"alternates":  altMaps,
			"xdefault":    joinBase(cfg.BaseURL, xdefault),
		},
	}

	// 按页面类型补充数据
	langs := st.languages()
	switch {
	case p.pagePath == "/":
		// 首页 SVG 首屏 SSR（数据随泳道 data-* 属性注入 DOM；JS 从 DOM 提取后交互）
		pageCtx["scene"] = timelineScene(langs)
		pageCtx["timelineChips"] = timelineChips(langs, st.ui())
		pageCtx["timelineStats"] = map[string]any{"langs": len(langs), "releases": countReleases(langs), "events": countEvents(langs)}
	case p.pagePath == "/language/":
		pageCtx["languages"] = langs
		// 全量影响力图谱（构建期确定性力导向；38 节点 44 边）
		pageCtx["influenceAll"] = influenceSceneAll(st, langs)
	case strings.HasPrefix(p.pagePath, "/language/"):
		segs := strings.Split(strings.Trim(p.pagePath, "/"), "/")
		id := segs[1]
		tab := ""
		if len(segs) > 2 {
			tab = segs[2] // 图表 tab 子页（/language/{id}/tiobe）；默认页无第三段
		}
		if m, _ := st.get("language/" + id).(map[string]any); m != nil {
			pageCtx["language"] = m
			// 特性模块：主题 chips 与「查看对比」链接（SSR，替代 detail.js 匹配）
			pageCtx["topicChips"] = langTopicChips(st.topics(), m)
			pageCtx["featureLinks"] = langFeatureLinks(st.topics(), m)
			// 相关概念 chips：语言命中的特性主题 → concept 归属去重（数据派生，无业务逻辑）
			pageCtx["conceptChips"] = langConceptChips(st, langTopicChips(st.topics(), m))
			// 影响脉络图谱：当前语言居中的局部关系图（左=受影响于，右=影响了；坐标决策归 Go）
			pageCtx["influence"] = influenceScene(st, langs, id)
			// TIOBE 排名图（无数据为 nil，模板整段省略）
			tiobe := tiobeScene(m, st.shared)
			pageCtx["tiobe"] = tiobe
			pageCtx["hasTiobe"] = tiobe != nil
			pageCtx["chartTab"] = tab
		}
		pageCtx["langList"] = idNameList(langs)
	case strings.HasPrefix(p.pagePath, "/features/"):
		if p.pagePath == "/features/" {
			// 索引页：主题卡片（含各语言命中数）
			cards := make([]map[string]any, 0)
			for _, t := range st.topics() {
				cards = append(cards, topicCard(t, len(topicEntries(t, langs))))
			}
			pageCtx["topicCards"] = cards
		} else {
			// 详情页：data/{locale}/features/{id}.json + 各语言引入条目
			topic, _ := st.get("features/" + pathID(p.pagePath)).(map[string]any)
			if topic != nil {
				pageCtx["topic"] = topic
				pageCtx["topicEntries"] = topicEntries(topic, langs)
			}
		}
	case p.pagePath == "/concepts/":
		// 概念索引页：卡片由模板经 data.concepts + ui.conceptOrder 自取（无 Go 计算）
	case strings.HasPrefix(p.pagePath, "/concepts/"):
		// 概念详情页：data/{locale}/concepts/{id}.json（纯策展内容，无跨语言匹配）
		topic, _ := st.get("concepts/" + pathID(p.pagePath)).(map[string]any)
		if topic != nil {
			pageCtx["topic"] = topic
		}
	}

	return map[string]any{
		"page":            pageCtx,
		"data":            st.tree(),
		"ui":              st.ui(),
		"baseUrl":         cfg.BaseURL,
		"alternates":      alts,
		"isDefaultLocale": r.defualt,
	}
}

// pathID 从页面路径取末段 id（如 "/language/python" → "python"）。
func pathID(pagePath string) string {
	seg := strings.Split(strings.Trim(pagePath, "/"), "/")
	return seg[len(seg)-1]
}

// idNameList 语言列表的 {id, name} 轻量形式（切换器用）。
func idNameList(langs []any) []map[string]any {
	out := make([]map[string]any, 0, len(langs))
	for _, l := range langs {
		if m, _ := l.(map[string]any); m != nil {
			out = append(out, map[string]any{"id": m["id"], "name": m["name"]})
		}
	}
	return out
}

// ======================= 特性主题匹配（SSR） ========================

// langTopicChips 语言详情页的主题 chips：主题在该语言有代码片段，或任一版本的
// 特性名命中主题别名（与 detail.js renderTopicNavChips 逻辑一致）。
func langTopicChips(topics []map[string]any, lang map[string]any) []map[string]any {
	var out []map[string]any
	for _, topic := range topics {
		if !langHasTopic(topic, lang) {
			continue
		}
		out = append(out, map[string]any{
			"id": topic["id"], "name": topic["name"], "summary": topic["summary"],
		})
	}
	return out
}

// langConceptChips 语言详情页的相关概念 chips：语言命中的特性主题按 concept
// 字段归并去重，按 ui.conceptOrder 排序（语言 → 概念层的上行路径）。
func langConceptChips(st *store, chips []map[string]any) []map[string]any {
	order := map[string]int{}
	if seq, ok := st.ui()["conceptOrder"].([]any); ok {
		for i, v := range seq {
			if id, _ := v.(string); id != "" {
				order[id] = i
			}
		}
	}
	byID := map[string]map[string]any{}
	for _, c := range chips {
		id, _ := c["id"].(string)
		if id == "" {
			continue
		}
		topic, _ := st.get("features/" + id).(map[string]any)
		if topic == nil {
			continue
		}
		cid, _ := topic["concept"].(string)
		if cid == "" {
			continue
		}
		if _, dup := byID[cid]; dup {
			continue
		}
		if concept, _ := st.get("concepts/" + cid).(map[string]any); concept != nil {
			byID[cid] = map[string]any{
				"id": cid, "name": concept["name"], "summary": concept["summary"],
			}
		}
	}
	out := make([]map[string]any, 0, len(byID))
	for cid, chip := range byID {
		out = append(out, map[string]any{"cid": cid, "chip": chip, "ord": order[cid] + len(order)})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i]["ord"].(int) < out[j]["ord"].(int) })
	chipsOut := make([]map[string]any, 0, len(out))
	for _, o := range out {
		chipsOut = append(chipsOut, o["chip"].(map[string]any))
	}
	return chipsOut
}

// influenceScene 语言详情页的影响脉络图谱数据：当前语言居中，左弧为受影响于
// （含站外幽灵源头），右弧为影响了（全语言反向索引派生）。只做坐标决策，
// 标记输出归模板（partials/influence.svg.jinja）。
func influenceScene(st *store, langs []any, langID string) map[string]any {
	langName := func(lid string) string {
		for _, l := range langs {
			if m, _ := l.(map[string]any); m != nil && m["id"] == lid {
				n, _ := m["name"].(string)
				return n
			}
		}
		return ""
	}
	langColor := func(lid string) string {
		for _, l := range langs {
			if m, _ := l.(map[string]any); m != nil && m["id"] == lid {
				n, _ := m["color"].(string)
				return n
			}
		}
		return ""
	}
	// 站内/站外统一节点：id（站内）或 name（站外）
	type node struct {
		ID, Name, Color, Href string
		External               bool
	}
	// 左：自身 influences（受影响于）
	var left []map[string]any
	self, _ := st.get("language/" + langID).(map[string]any)
	if list, _ := self["influences"].([]any); list != nil {
		for _, item := range list {
			src, _ := item.(map[string]any)
			if src == nil {
				continue
			}
			n := map[string]any{"relation": src["relation"], "note": src["note"]}
			if id, _ := src["id"].(string); id != "" {
				n["id"], n["name"] = id, langName(id)
				n["href"], n["color"] = "/language/"+id, langColor(id)
			} else if name, _ := src["name"].(string); name != "" {
				n["id"], n["name"], n["external"] = "ext:"+name, name, true
			} else {
				continue
			}
			left = append(left, n)
		}
	}
	// 右：反向索引（谁引用了本语言；只含站内条目）
	var right []map[string]any
	for _, l := range langs {
		m, _ := l.(map[string]any)
		if m == nil || m["id"] == langID {
			continue
		}
		list, _ := m["influences"].([]any)
		for _, item := range list {
			src, _ := item.(map[string]any)
			if src == nil {
				continue
			}
			if ref, _ := src["id"].(string); ref == langID {
				right = append(right, map[string]any{
					"id": m["id"], "name": m["name"], "color": m["color"],
					"href": "/language/" + m["id"].(string),
					"relation": src["relation"], "note": src["note"],
				})
			}
		}
	}
	// ---- 弧形布局：中心 + 左右半圆（确定性，数据序） ----
	const W, H = 780.0, 470.0
	cx, cy := W/2, H/2
	R := 180.0
	if n := len(left) + len(right); n > 10 {
		R = 205.0
	}
	nodeOf := func(n map[string]any, side int, i, count int, deg int) map[string]any {
		r := 7.0 + float64(deg)*1.3
		if r > 14 {
			r = 14
		}
		if ext, _ := n["external"].(bool); ext && r > 9 {
			r = 9
		}
		// 左弧 θ∈(π/2+δ, 3π/2-δ) 自上而下，右弧对称镜像；δ 留出中轴避让
		t := 0.5
		if count > 1 {
			t = float64(i) / float64(count-1)
		}
		t = 0.08 + t*0.84
		var x, y float64
		if side < 0 { // 左
			theta := math.Pi/2 + t*math.Pi
			x, y = cx+R*math.Cos(theta), cy+R*math.Sin(theta)
		} else { // 右：镜像（时间自左向右流）
			theta := math.Pi/2 - t*math.Pi
			x, y = cx+R*math.Cos(theta), cy+R*math.Sin(theta)
		}
		n["x"], n["y"], n["r"] = x, y, r
		return n
	}
	// 度数（全站连接数）供节点大小
	deg := map[string]int{}
	for _, l := range langs {
		if m, _ := l.(map[string]any); m != nil {
			if list, _ := m["influences"].([]any); list != nil {
				for _, item := range list {
					if src, _ := item.(map[string]any); src != nil {
						if id, _ := src["id"].(string); id != "" {
							deg[id]++
						}
						if id, _ := src["id"].(string); id == langID {
							deg[langID]++
						}
					}
				}
			}
		}
	}
	for i, n := range left {
		nodeOf(n, -1, i, len(left), deg[idOf(n)])
	}
	for i, n := range right {
		nodeOf(n, 1, i, len(right), deg[idOf(n)])
	}
	centerR := 17.0
	// 边端点裁剪到圆缘外 7px（箭头落点不被节点遮挡；坐标决策归 Go）
	// 左弧边：节点圆缘 → 中心圆缘；右弧边：中心圆缘 → 节点圆缘
	trim := func(fromX, fromY, toX, toY, keepR float64) (float64, float64) {
		dx, dy := toX-fromX, toY-fromY
		d := math.Max(math.Hypot(dx, dy), 0.01)
		return toX - dx/d*(keepR+7), toY - dy/d*(keepR+7)
	}
	for _, n := range left {
		x, y := n["x"].(float64), n["y"].(float64)
		r := n["r"].(float64)
		// 起点在节点圆缘、终点在中心圆缘
		sx, sy := trim(cx, cy, x, y, r)
		ax, ay := trim(x, y, cx, cy, centerR)
		n["sx"], n["sy"], n["ax"], n["ay"] = sx, sy, ax, ay
	}
	for _, n := range right {
		x, y := n["x"].(float64), n["y"].(float64)
		r := n["r"].(float64)
		sx, sy := trim(x, y, cx, cy, centerR)
		ax, ay := trim(cx, cy, x, y, r)
		n["sx"], n["sy"], n["ax"], n["ay"] = sx, sy, ax, ay
	}
	center := map[string]any{
		"id": langID, "name": langName(langID), "color": langColor(langID),
		"x": cx, "y": cy, "r": 17.0, "deg": deg[langID],
	}
	return map[string]any{
		"w": W, "h": H, "cx": cx, "cy": cy, "center": center,
		"left": left, "right": right, "hasContent": len(left) > 0 || len(right) > 0,
	}
}

func idOf(n map[string]any) string {
	if id, _ := n["id"].(string); id != "" {
		return id
	}
	return ""
}

// influenceAllNode 全量影响力图的节点/边中间结构（/language/ 索引页）。
type influenceAllNode struct {
	ID, Name, Color, Href string
	External              bool
	Born                  int
	R, X, Y, Vx, Vy       float64
	In, Out              int
}

// influenceSceneAll 全量影响力图谱：全部语言 + 站外源头幽灵节点 + 44 条影响边，
// 构建期力导向布局（确定性：born 定初始 x、fnv 哈希定 y、排序遍历禁 map 顺序）。
// 曲线路径 d 与端点裁剪在 Go 内完成——坐标决策归 Go，标记输出归模板。
func influenceSceneAll(st *store, langs []any) map[string]any {
	nodes := map[string]*influenceAllNode{}
	var order []string
	var edges [][2]string
	var rels []string

	add := func(n *influenceAllNode) {
		if _, ok := nodes[n.ID]; !ok {
			nodes[n.ID] = n
			order = append(order, n.ID)
		}
	}
	for _, l := range langs {
		m, _ := l.(map[string]any)
		if m == nil {
			continue
		}
		id, _ := m["id"].(string)
		name, _ := m["name"].(string)
		color, _ := m["color"].(string)
		born, _ := m["born"].(float64)
		add(&influenceAllNode{ID: id, Name: name, Color: color, Born: int(born), Href: "/language/" + id})
	}
	// 站外源头（数据序确定性：按语言 id 排序后遍历其 influences）
	sortedLangs := make([]map[string]any, 0, len(langs))
	for _, l := range langs {
		if m, _ := l.(map[string]any); m != nil {
			sortedLangs = append(sortedLangs, m)
		}
	}
	sort.SliceStable(sortedLangs, func(i, j int) bool {
		a, _ := sortedLangs[i]["id"].(string)
		b, _ := sortedLangs[j]["id"].(string)
		return a < b
	})
	for _, m := range sortedLangs {
		lid, _ := m["id"].(string)
		list, _ := m["influences"].([]any)
		for _, item := range list {
			src, _ := item.(map[string]any)
			if src == nil {
				continue
			}
			rel, _ := src["relation"].(string)
			if id, _ := src["id"].(string); id != "" {
				if _, ok := nodes[id]; ok {
					edges = append(edges, [2]string{id, lid})
					rels = append(rels, rel)
					continue
				}
			}
			if name, _ := src["name"].(string); name != "" {
				gid := "ext:" + name
				if _, ok := nodes[gid]; !ok {
					add(&influenceAllNode{ID: gid, Name: name, Color: "", External: true, Born: extBorn(name)})
				}
				edges = append(edges, [2]string{gid, lid})
				rels = append(rels, rel)
			}
		}
	}
	for _, e := range edges {
		nodes[e[0]].Out++
		nodes[e[1]].In++
	}

	// ---- 确定性力导向（viewBox 适配 860px 内容容器） ----
	const W, H = 820.0, 1050.0
	minBorn, maxBorn := math.Inf(1), math.Inf(-1)
	for _, id := range order {
		b := float64(nodes[id].Born)
		if b < minBorn {
			minBorn = b
		}
		if b > maxBorn {
			maxBorn = b
		}
	}
	span := maxBorn - minBorn
	if span == 0 {
		span = 1
	}
	for _, id := range order {
		n := nodes[id]
		t := (float64(n.Born) - minBorn) / span
		n.X = 56 + t*(W-112)
		n.Y = H * (0.16 + 0.66*rand01(n.ID))
		n.R = 7 + float64(n.In+n.Out)*1.1
		if n.R > 19 {
			n.R = 19
		}
		if n.External && n.R > 10 {
			n.R = 10
		}
	}
	const kRep = 130000.0
	const kSpring = 0.05
	const kCenter = 0.004
	const L = 120.0
	for it := 0; it < 600; it++ {
		temp := 1 - float64(it)/600
		fx := map[string]float64{}
		fy := map[string]float64{}
		for i := 0; i < len(order); i++ {
			for j := i + 1; j < len(order); j++ {
				a, b := nodes[order[i]], nodes[order[j]]
				dx, dy := b.X-a.X, b.Y-a.Y
				d2 := math.Max(dx*dx+dy*dy, 1)
				d := math.Sqrt(d2)
				f := math.Min(kRep/d2, 40)
				ux, uy := dx/d, dy/d
				fx[a.ID] -= ux * f
				fy[a.ID] -= uy * f
				fx[b.ID] += ux * f
				fy[b.ID] += uy * f
			}
		}
		for k, e := range edges {
			a, b := nodes[e[0]], nodes[e[1]]
			dx, dy := b.X-a.X, b.Y-a.Y
			d := math.Max(math.Hypot(dx, dy), 0.01)
			f := kSpring * (d - L)
			ux, uy := dx/d, dy/d
			fx[a.ID] += ux * f
			fy[a.ID] += uy * f
			fx[b.ID] -= ux * f
			fy[b.ID] -= uy * f
			_ = k
		}
		for _, id := range order {
			n := nodes[id]
			fx[id] += (W/2 - n.X) * kCenter
			fy[id] += (H/2 - n.Y) * kCenter
		}
		for _, id := range order {
			n := nodes[id]
			n.Vx = (n.Vx + fx[id]) * 0.82
			n.Vy = (n.Vy + fy[id]) * 0.82
			n.X += n.Vx * temp
			n.Y += n.Vy * temp
			m := n.R + 20
			n.X = math.Min(math.Max(n.X, m), W-m)
			n.Y = math.Min(math.Max(n.Y, m), H-m-12)
		}
	}

	// ---- 输出：节点（数据序）与边（曲线 d + 端点裁剪 + 箭头留白） ----
	outNodes := make([]map[string]any, 0, len(order))
	for _, id := range order {
		n := nodes[id]
		outNodes = append(outNodes, map[string]any{
			"id": id, "name": n.Name, "color": n.Color, "href": n.Href,
			"external": n.External, "x": n.X, "y": n.Y, "r": n.R, "in": n.In, "out": n.Out,
		})
	}
	outEdges := make([]map[string]any, 0, len(edges))
	for k, e := range edges {
		a, b := nodes[e[0]], nodes[e[1]]
		dx, dy := b.X-a.X, b.Y-a.Y
		l := math.Max(math.Hypot(dx, dy), 0.01)
		nx, ny := -dy/l, dx/l
		bend := 0.13 * l
		if k%2 == 1 {
			bend = -bend
		}
		cx := (a.X+b.X)/2 + nx*bend
		cy := (a.Y+b.Y)/2 + ny*bend
		// 起止裁剪到圆缘外（沿曲线方向）
		trimQ := func(fromX, fromY, qX, qY, toX, toY, keepR float64) (float64, float64) {
			// 曲线在 t≈1 处方向：Q→T
			ux, uy := toX-qX, toY-qY
			ul := math.Max(math.Hypot(ux, uy), 0.01)
			return toX - ux/ul*(keepR+7), toY - uy/ul*(keepR+7)
		}
		sx, sy := trimQ(a.X, a.Y, cx, cy, b.X, b.Y, 0)
		sx2, sy2 := b.X-sx, b.Y-sy
		sl := math.Max(math.Hypot(sx2, sy2), 0.01)
		sx, sy = b.X-sx2/sl*(a.R+7), b.Y-sy2/sl*(a.R+7)
		ex, ey := trimQ(a.X, a.Y, cx, cy, b.X, b.Y, b.R)
		d := fmt.Sprintf("M%.1f,%.1f Q%.1f,%.1f %.1f,%.1f", sx, sy, cx, cy, ex, ey)
		outEdges = append(outEdges, map[string]any{
			"from": e[0], "to": e[1], "rel": rels[k], "d": d,
		})
	}
	return map[string]any{"w": W, "h": H, "nodes": outNodes, "edges": outEdges}
}

// extBorn 站外源头的虚拟诞生年（仅作布局初值，谱系史公认年代）。
func extBorn(name string) int {
	switch name {
	case "Lisp":
		return 1958
	case "B/BCPL":
		return 1967
	case "Simula":
		return 1967
	case "Oberon/Pascal":
		return 1970
	case "ML":
		return 1973
	case "Scheme":
		return 1975
	case "S":
		return 1976
	case "awk/sed":
		return 1977
	case "Smalltalk":
		return 1980
	case "ABC":
		return 1980
	case "Miranda":
		return 1985
	case "Erlang":
		return 1986
	case "Self":
		return 1987
	}
	return 1975
}

func rand01(s string) float64 { return float64(fnvHash(s)%10000) / 10000 }

func fnvHash(s string) uint32 {
	h := uint32(2166136261)
	for _, c := range s {
		h ^= uint32(c)
		h *= 16777619
	}
	return h
}

func langHasTopic(topic map[string]any, lang map[string]any) bool {
	code, _ := topic["code"].(map[string]any)
	langID, _ := lang["id"].(string)
	if _, ok := code[langID]; ok {
		return true
	}
	releases, _ := lang["releases"].([]any)
	for _, r := range releases {
		for _, f := range relFeatureNames(mustMap(r)) {
			if matchAlias(topic["aliases"], f["name"]) {
				return true
			}
		}
	}
	return false
}

// langFeatureLinks 特性名 → 主题 id（「查看对比」链接；每名取首个命中主题，
// 与 detail.js linkFeatureItems 一致）。模板按 f.name 查表。
func langFeatureLinks(topics []map[string]any, lang map[string]any) map[string]any {
	links := map[string]any{}
	releases, _ := lang["releases"].([]any)
	for _, r := range releases {
		for _, f := range relFeatureNames(mustMap(r)) {
			name, _ := f["name"].(string)
			if name == "" {
				continue
			}
			if _, done := links[name]; done {
				continue
			}
			for _, topic := range topics {
				if matchAlias(topic["aliases"], name) {
					links[name] = topic["id"]
					break
				}
			}
		}
	}
	return links
}

func mustMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	if m == nil {
		return map[string]any{}
	}
	return m
}

// ======================= 首页时间轴首屏（SSR） ========================

// timeline.js render() 的数据准备：默认视图（fitAll 聚焦版本区间）、全语言泳道、
// 标称宽度 1280。仅计算几何（坐标/裁剪/标签避让），SVG 标记由模板 timeline.svg.jinja 输出；
// JS 加载后按实际像素宽重渲染替换，此标记服务 SEO 与无 JS 场景。
const (
	tlLabelW    = 132
	tlLaneH     = 58 // 泳道高：需容纳线下两档事件标记及其标签（第二档标签底 ≈ cy+39），并避开下条泳道版本标签（顶 ≈ cy+LANE_H-16.5）；46 时二者叠字
	tlDotR      = 5.5
	tlPeopleDY  = 11.5
	tlPadTop    = 34
	tlPadRight  = 36
	tlPadBottom = 22
	tlPadLeft   = 18
	tlW         = 1280 // 标称宽度：SVG 经 viewBox 缩放到容器
)

// timelineScene 计算首页时间轴的场景数据（模板渲染用纯数据，无标记字符串）。
func timelineScene(langs []any) map[string]any {
	relMin, relMax := math.Inf(1), math.Inf(-1)
	for _, l := range langs {
		lang := mustMap(l)
		for _, r := range mustSlice(lang["releases"]) {
			if y := yearFrac(mustMap(r)["date"]); y < relMin {
				relMin = y
			} else if y > relMax {
				relMax = y
			}
		}
	}
	// fitAll：默认聚焦版本发布时间线
	pad := math.Max((relMax-relMin)*0.02, 0.5)
	start, end := relMin-pad, relMax+pad
	span := end - start
	plotLeft := float64(tlLabelW + tlPadLeft)
	plotRight := float64(tlW - tlPadRight)
	yearToX := func(y float64) float64 { return plotLeft + (y-start)/span*(plotRight-plotLeft) }

	// 刻度（含标签避让，与 computeTicks 一致）
	step := 1 / 12.0
	switch {
	case span > 1.4:
		step = 1
	case span > 0.7:
		step = 0.25
	}
	var ticks []map[string]any
	lastLabelX := math.Inf(-1)
	for i := int(math.Ceil(start/step - 1e-9)); i <= int(math.Floor(end/step+1e-9)); i++ {
		t := float64(i) * step
		x := yearToX(t)
		if x < plotLeft-0.5 || x > plotRight+0.5 {
			continue
		}
		tick := map[string]any{"x": fmt.Sprintf("%.1f", x), "y1": fmt.Sprintf("%d", tlPadTop-10), "hasLabel": false}
		isDecade := math.Mod(t, 10) == 0
		gap := 32.0
		if isDecade {
			gap = 26
		}
		if x-lastLabelX >= gap {
			lastLabelX = x
			y := int(math.Floor(t + 1e-9))
			label := strconv.Itoa(y)
			if step < 1 {
				m := int(math.Round((t-float64(y))*12)) + 1
				label = fmt.Sprintf("%d-%02d", y, m)
			}
			tick["hasLabel"] = true
			tick["label"] = label
		}
		ticks = append(ticks, tick)
	}

	// 泳道：语言数据 + 每个可视元素的坐标（模板只做循环与属性输出）
	var lanes []map[string]any
	for i, l := range langs {
		lang := mustMap(l)
		cy := float64(tlPadTop + i*tlLaneH + tlLaneH/2)
		f := fmt.Sprintf("%.1f", cy)
		lane := map[string]any{
			"lang": lang,
			"cy":   f, "sepY": fmt.Sprintf("%.1f", cy-tlLaneH/2),
			"labelY": fmt.Sprintf("%.1f", cy+4), "labelCY": f,
			"plotLeft": fmt.Sprintf("%.1f", plotLeft), "plotRight": fmt.Sprintf("%.1f", plotRight),
			"categories": strings.Join(strSlice(mustSlice(lang["categories"])), ","),
			"ext":        strings.Join(strSlice(mustSlice(lang["ext"])), ","),
		}

		// 版本圆点 + 版本号标签（相邻重叠时省略）；data-* 供 JS tooltip/跳转
		var dots []map[string]any
		lastLabelRight := plotLeft - 4
		for _, r := range mustSlice(lang["releases"]) {
			rel := mustMap(r)
			y := yearFrac(rel["date"])
			if y >= 10000 {
				continue
			}
			px := yearToX(y)
			if px < plotLeft-tlDotR || px > plotRight+tlDotR {
				continue
			}
			version, _ := rel["version"].(string)
			tag, _ := rel["tag"].(string)
			dot := map[string]any{
				"x": fmt.Sprintf("%.1f", px), "labelY": fmt.Sprintf("%.1f", cy-tlDotR-3.5),
				"version": version, "tag": tag,
				"date": str(rel["date"]), "showLabel": false,
			}
			half := (float64(len(version))*5.6 + boolLen(tag)*6 + 6) / 2
			if px-half > lastLabelRight+4 && px+half < plotRight-4 {
				lastLabelRight = px + half
				dot["showLabel"] = true
			}
			dots = append(dots, dot)
		}
		lane["dots"] = dots

		// 创始人纪念点 ◇/◆（泳道线下方）。
		// 标记不做 x 裁剪：DOM 是 JS 的唯一数据源，裁掉即丢失（缩放到早期历史时需要）；
		// 默认视图下画布外的由 SVG viewBox 物理裁掉，无 JS 视觉不受影响。
		var people []map[string]any
		for _, p := range mustSlice(lang["people"]) {
			person := mustMap(p)
			for _, kind := range []string{"born", "died"} {
				date, _ := person[kind].(string)
				if date == "" {
					continue
				}
				px := yearToX(yearFrac(date))
				sv := 4.6
				people = append(people, map[string]any{
					"d": fmt.Sprintf("M %.1f %.1f L %.1f %.1f L %.1f %.1f L %.1f %.1f Z",
						px, cy+tlPeopleDY-sv, px+sv, cy+tlPeopleDY, px, cy+tlPeopleDY+sv, px-sv, cy+tlPeopleDY),
					"kind": kind,
					"name": str(person["name"]), "born": str(person["born"]), "died": str(person["died"]),
				})
			}
		}
		lane["people"] = people

		// 起源事件 ✦（泳道线上方）：预生成五角星路径点（同上，不做 x 裁剪）
		var origins []map[string]any
		for _, o := range mustSlice(lang["origins"]) {
			origin := mustMap(o)
			date, _ := origin["date"].(string)
			if date == "" {
				continue
			}
			px := yearToX(yearFrac(date))
			var pts []string
			for k := 0; k < 10; k++ {
				r := 5.2
				if k%2 == 1 {
					r = 2.2
				}
				a := -math.Pi/2 + float64(k)*math.Pi/5
				pts = append(pts, fmt.Sprintf("%.2f,%.2f", px+r*math.Cos(a), (cy-tlPeopleDY)+r*math.Sin(a)))
			}
			origins = append(origins, map[string]any{
				"path": "M " + strings.Join(pts, " L ") + " Z",
				"date": date, "text": str(origin["text"]),
			})
		}
		lane["origins"] = origins

		// 历史事件 ▲ / 标志性软件 ■（泳道线下方，与创始人 ◇ 异形共层、错开版本标签）；
		// 相邻过近的事件向下错开一档避免叠影；标题短标签放标记下方（简单介绍），
		// 与相邻标签/下一事件图标避让，放不下时省略（与 timeline.js render 同规则）
		type evEntry struct {
			x  float64
			ev map[string]any
		}
		var evs []evEntry
		for _, e := range mustSlice(lang["events"]) {
			ev := mustMap(e)
			if date, _ := ev["date"].(string); date == "" {
				continue
			}
			evs = append(evs, evEntry{yearToX(yearFrac(str(ev["date"]))), ev})
		}
		var events []map[string]any
		// 档位错开（与 timeline.js 同规则）：标记宽 12px，找第一个距上次 ≥10px 的档
		// （允许轻微贴边）；最多两档——第三档会侵入下条泳道，宁可贴回第二档
		var evLastX [2]float64 = [2]float64{math.Inf(-1), math.Inf(-1)}
		lastEvLabelRight := plotLeft - 4
		for i, en := range evs {
			slot := 0
			for slot < 2 && en.x-evLastX[slot] < 10 {
				slot++
			}
			if slot > 1 {
				slot = 1
			}
			evLastX[slot] = en.x
			near := i > 0 && en.x-evs[i-1].x < 16
			y := cy + tlPeopleDY + float64(slot)*12
			typ, _ := en.ev["type"].(string)
			soft := typ == "software"
			var path string
			if soft { // 空心方块 ■（标志性软件）：边长 ≈ 9.8，与版本圆点（r5.5）等面积，视觉等大
				s := 4.9
				path = fmt.Sprintf("M %.1f %.1f L %.1f %.1f L %.1f %.1f L %.1f %.1f Z",
					en.x-s, y-s, en.x+s, y-s, en.x+s, y+s, en.x-s, y+s)
			} else { // 里程碑三角 ▲（历史事件）：宽 11 与圆点直径一致
				sv := 5.5
				path = fmt.Sprintf("M %.1f %.1f L %.1f %.1f L %.1f %.1f Z",
					en.x, y-sv, en.x+sv, y+sv*0.8, en.x-sv, y+sv*0.8)
			}
			labelBase := 4.4 // 标记底边到中心的偏移（三角 0.8 倍）
			if soft {
				labelBase = 4.9
			}
			m := map[string]any{
				"path":   path,
				"type":   typ,
				"x":      fmt.Sprintf("%.1f", en.x),
				"labelY": fmt.Sprintf("%.1f", y+labelBase+7.5),
				"date":   str(en.ev["date"]), "title": str(en.ev["title"]), "text": str(en.ev["text"]),
				"showLabel": false,
			}
			if title := str(en.ev["title"]); !near && title != "" {
				half := evTextWidth(title)/2 + 6
				nextX := math.Inf(1)
				if i+1 < len(evs) {
					nextX = evs[i+1].x
				}
				if en.x-half > lastEvLabelRight+4 && en.x+half < plotRight-4 && nextX-en.x > half+8 {
					m["showLabel"] = true
					lastEvLabelRight = en.x + half
				}
			}
			events = append(events, m)
		}
		lane["events"] = events
		lanes = append(lanes, lane)
	}

	H := tlPadTop + len(langs)*tlLaneH + tlPadBottom
	return map[string]any{
		"width": tlW, "height": H,
		"ticks": ticks, "lanes": lanes,
		"gridBottom": H - tlPadBottom,
	}
}

// ======================= 语言详情页 TIOBE 排名图（SSR） ========================

const (
	rkW         = 820 // 标称宽度：SVG 经 viewBox 缩放到容器
	rkH         = 240
	rkPadTop    = 14
	rkPadRight  = 8 // 右侧仅留末端点半径余量，数据线顶到 SVG 边缘不留空白
	rkPadBottom = 24
	rkPadLeft   = 34
)

// rkMonthIdx "2001-06" → 整数月份序号（year*12+month-1），月度均匀映射 x 用。
func rkMonthIdx(s string) int {
	var y, m int
	if _, err := fmt.Sscanf(s, "%d-%d", &y, &m); err != nil || m < 1 || m > 12 {
		return y * 12
	}
	return y*12 + m - 1
}

// evTextWidth 事件标题宽度估算（CJK 全角≈字号 9.5，其余≈0.6 倍），标签避让用，
// 与 timeline.js evTextWidth 同规则。
func evTextWidth(s string) float64 {
	w := 0.0
	for _, r := range s {
		if r > 0x2E7F {
			w += 9.5
		} else {
			w += 5.6
		}
	}
	return w
}

// tiobeScene 语言详情页「TIOBE 排名」折线图：Go 只准备几何（坐标/刻度/路径串），
// SVG 标记由模板 rank.svg.jinja 输出；rank-chart.js 读 data-* 做悬停十字线。
// 数据：data/tiobe.json（locale 无关，loadLocale 附带读入 store.shared）。
// 返回 nil 表示该语言无数据（模板整段省略）。
func tiobeScene(lang map[string]any, shared map[string]any) map[string]any {
	id, _ := lang["id"].(string)
	tiobe, _ := shared["tiobe"].(map[string]any)
	langs, _ := tiobe["languages"].(map[string]any)
	raw, _ := langs[id].([]any)
	if len(raw) < 2 {
		return nil
	}

	type rkPt struct {
		idx, rank int
		rating    float64
	}
	var pts []rkPt
	maxRank := 1
	for _, e := range raw {
		a, _ := e.([]any)
		if len(a) != 3 {
			continue
		}
		rank, _ := a[1].(float64)
		rating, _ := a[2].(float64)
		pts = append(pts, rkPt{rkMonthIdx(str(a[0])), int(rank), rating})
		if int(rank) > maxRank {
			maxRank = int(rank)
		}
	}
	if len(pts) < 2 {
		return nil
	}

	// x 域：数据文件 range（跨语言一致，语言入榜起点自然呈现）
	start, end := pts[0].idx, pts[len(pts)-1].idx
	if rng, _ := tiobe["range"].([]any); len(rng) == 2 {
		start, end = rkMonthIdx(str(rng[0])), rkMonthIdx(str(rng[1]))
	}
	// y 域：排名 1 在顶部；上限取整到 5（至少 10），留出读数余量
	axisMax := 5 * ((maxRank + 4) / 5)
	if axisMax < 10 {
		axisMax = 10
	}

	plotLeft, plotRight := float64(rkPadLeft), float64(rkW-rkPadRight)
	plotTop, plotBottom := float64(rkPadTop), float64(rkH-rkPadBottom)
	xAt := func(idx int) float64 {
		return plotLeft + float64(idx-start)/float64(end-start)*(plotRight-plotLeft)
	}
	yAt := func(rank int) float64 {
		return plotTop + float64(rank-1)/float64(axisMax-1)*(plotBottom-plotTop)
	}

	// 折线与面积路径（面积填到 plotBottom，视觉锚定）
	var line strings.Builder
	for i, p := range pts {
		if i == 0 {
			fmt.Fprintf(&line, "M%.1f,%.1f", xAt(p.idx), yAt(p.rank))
		} else {
			fmt.Fprintf(&line, " L%.1f,%.1f", xAt(p.idx), yAt(p.rank))
		}
	}
	area := fmt.Sprintf("M%.1f,%.1f L", plotLeft, plotBottom) + line.String()[1:] +
		fmt.Sprintf(" L%.1f,%.1f Z", xAt(pts[len(pts)-1].idx), plotBottom)

	// x 刻度：整 5 年（1 月对齐）；y 刻度：1 与 5 的倍数
	var ticks []map[string]any
	for y := (start/12 + 4) / 5 * 5; y <= end/12; y += 5 {
		if y%5 != 0 || y*12 < start {
			continue
		}
		ticks = append(ticks, map[string]any{"x": xAt(y * 12), "label": strconv.Itoa(y)})
	}
	var yticks []map[string]any
	for r := 1; r <= axisMax; r++ {
		if r != 1 && r%5 != 0 {
			continue
		}
		yticks = append(yticks, map[string]any{"y": yAt(r), "label": strconv.Itoa(r)})
	}

	// 末端标注：当前排名与评分；贴顶时放到点下方避让
	last := pts[len(pts)-1]
	lastX, lastY := xAt(last.idx), yAt(last.rank)
	labelY := lastY - 9
	if lastY < plotTop+30 {
		labelY = lastY + 18
	}
	seriesJSON, _ := json.Marshal(raw) // 原始 [[月,排名,评分]…] 供 JS 十字线
	geo := fmt.Sprintf(`{"l":%d,"r":%d,"t":%d,"b":%d,"s":%d,"e":%d,"a":%d}`,
		rkPadLeft, rkW-rkPadRight, rkPadTop, rkH-rkPadBottom, start, end, axisMax)

	// 数值型坐标（模板直接参与算术与输出）
	return map[string]any{
		"w": rkW, "h": rkH,
		"plotLeft": plotLeft, "plotRight": plotRight, "plotTop": plotTop, "plotBottom": plotBottom,
		"ticks": ticks, "yticks": yticks,
		"line": line.String(), "area": area,
		"lastX": lastX, "lastY": lastY, "lastLabelY": labelY,
		"endLabel": fmt.Sprintf("#%d · %.2f%%", last.rank, last.rating),
		"series":   string(seriesJSON), "geo": geo,
	}
}

// timelineChips 首页筛选 chips：类别按 UI 字典 chipOrder 排序，未列出的按出现顺序殿后。
// 首个 chip 固定为「全部」（chipOrder[0]，缺失时退化为数据首类别，不 panic）。
func timelineChips(langs []any, ui map[string]any) []map[string]any {
	seen := []string{}
	has := map[string]bool{}
	for _, l := range langs {
		for _, c := range mustSlice(mustMap(l)["categories"]) {
			s, _ := c.(string)
			if s != "" && !has[s] {
				has[s] = true
				seen = append(seen, s)
			}
		}
	}
	order, _ := ui["chipOrder"].([]any)
	idx := func(c string) int {
		for i, o := range order {
			if s, _ := o.(string); s == c {
				return i
			}
		}
		return len(order)
	}
	sort.SliceStable(seen, func(i, j int) bool { return idx(seen[i]) < idx(seen[j]) })

	first := "All"
	if o, _ := order[0].(string); o != "" {
		first = o
	} else if len(seen) > 0 {
		first = seen[0]
	}
	out := []map[string]any{{"name": first, "active": true}}
	for _, c := range seen {
		out = append(out, map[string]any{"name": c, "active": false})
	}
	return out
}

func countReleases(langs []any) int {
	n := 0
	for _, l := range langs {
		n += len(mustSlice(mustMap(l)["releases"]))
	}
	return n
}

// countEvents 首页统计的事件数（历史事件 ▲ + 标志性软件 ■）。
func countEvents(langs []any) int {
	n := 0
	for _, l := range langs {
		n += len(mustSlice(mustMap(l)["events"]))
	}
	return n
}

func mustSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

func boolLen(s string) float64 {
	if s == "" {
		return 0
	}
	return float64(len(s))
}

func str(v any) string {
	s, _ := v.(string)
	return s
}

// strSlice []any → []string（跳过非字符串项）。
func strSlice(arr []any) []string {
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if s, ok := v.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// topicCard 索引页卡片字段（模板直接拼 HTML）。
func topicCard(topic map[string]any, count int) map[string]any {
	return map[string]any{
		"id":      topic["id"],
		"name":    topic["name"],
		"nameEn":  topic["nameEn"],
		"summary": topic["summary"],
		"concept": topic["concept"],
		"count":   count,
		"href":    topic["id"],
	}
}

// topicEntries 计算某主题在各语言的引入条目（移植自 features.js buildEntries）：
// 1) 数据匹配——特性名命中主题别名时，取该语言最早引入的版本；
// 2) 片段条目——补充无数据匹配的语言，或数据匹配较晚时以片段的引入时间为准；
// 按引入时间升序，语言 id 决胜保证确定性。
func topicEntries(topic map[string]any, langs []any) []map[string]any {
	byLang := map[string]map[string]any{}
	order := []string{} // 记录首次出现顺序，避免 map 遍历不确定

	// 1) 数据匹配
	for _, l := range langs {
		lang, _ := l.(map[string]any)
		if lang == nil || lang["releases"] == nil {
			continue
		}
		releases, _ := lang["releases"].([]any)
		for _, r := range releases {
			rel, _ := r.(map[string]any)
			if rel == nil {
				continue
			}
			for _, f := range relFeatureNames(rel) {
				if !matchAlias(topic["aliases"], f["name"]) {
					continue
				}
				langID, _ := lang["id"].(string)
				e := entry(lang, rel["version"], rel["date"], f["name"], f["description"])
				if old, ok := byLang[langID]; !ok || yearFrac(e["date"]) < yearFrac(old["date"]) {
					if !ok {
						order = append(order, langID)
					}
					byLang[langID] = e
				}
			}
		}
	}

	// 2) 片段条目
	code, _ := topic["code"].(map[string]any)
	for _, langID := range sortedKeys(code) {
		c, _ := code[langID].(map[string]any)
		if c == nil {
			continue
		}
		var lang map[string]any
		for _, l := range langs {
			if m, _ := l.(map[string]any); m != nil && m["id"] == langID {
				lang = m
			}
		}
		if lang == nil {
			continue
		}
		if old, ok := byLang[langID]; ok {
			if yearFrac(c["date"]) < yearFrac(old["date"]) {
				e := entry(lang, c["since"], c["date"], nil, nil)
				e["code"], e["verified"] = joinLines(c["lines"]), c["verified"]
				byLang[langID] = e
			} else {
				old["code"], old["verified"] = joinLines(c["lines"]), c["verified"]
			}
		} else {
			e := entry(lang, c["since"], c["date"], nil, nil)
			e["code"], e["verified"] = joinLines(c["lines"]), c["verified"]
			byLang[langID] = e
			order = append(order, langID)
		}
	}

	out := make([]map[string]any, 0, len(order))
	for _, id := range order {
		out = append(out, byLang[id])
	}
	sort.SliceStable(out, func(i, j int) bool {
		yi, yj := yearFrac(out[i]["date"]), yearFrac(out[j]["date"])
		if yi != yj {
			return yi < yj
		}
		si, _ := out[i]["langId"].(string)
		sj, _ := out[j]["langId"].(string)
		return si < sj
	})
	return out
}

// entry 构造单条引入记录；version 非空时链接带版本锚点。
func entry(lang any, version, date, featureName, description any) map[string]any {
	m, _ := lang.(map[string]any)
	if m == nil {
		m = map[string]any{}
	}
	v, _ := version.(string)
	langID, _ := m["id"].(string)
	name, _ := m["name"].(string)
	color, _ := m["color"].(string)
	href := "../language/" + langID
	if v != "" {
		href += "#v" + v
	}
	return map[string]any{
		"langId": langID, "langName": name, "color": color,
		"version": v, "date": date,
		"featureName": featureName, "description": description,
		"code": nil, "verified": nil, "href": href,
	}
}

// relFeatureNames 安全取 release 的 features 数组元素。
func relFeatureNames(rel map[string]any) []map[string]any {
	fs, _ := rel["features"].([]any)
	out := make([]map[string]any, 0, len(fs))
	for _, f := range fs {
		if m, _ := f.(map[string]any); m != nil {
			out = append(out, m)
		}
	}
	return out
}

// matchAlias 特性名是否命中主题别名：纯 ASCII 别名按词边界匹配（避免 auto 误伤
// automatic），含非 ASCII（如中文）按子串匹配——与 topics.js 行为一致。
func matchAlias(aliases, featureName any) bool {
	name := strings.ToLower(fmt.Sprintf("%v", featureName))
	list, _ := aliases.([]any)
	for _, a := range list {
		alias := strings.ToLower(fmt.Sprintf("%v", a))
		if alias == "" {
			continue
		}
		if isASCII(alias) {
			if re, err := regexp.Compile(`\b` + regexp.QuoteMeta(alias) + `\b`); err == nil && re.MatchString(name) {
				return true
			}
		} else if strings.Contains(name, alias) {
			return true
		}
	}
	return false
}

func isASCII(s string) bool {
	for _, r := range s {
		if r >= 0x80 {
			return false
		}
	}
	return true
}

// joinLines 代码片段行数组拼为单串（模板 <pre><code> 用）。
func joinLines(lines any) string {
	arr, _ := lines.([]any)
	out := make([]string, 0, len(arr))
	for _, l := range arr {
		out = append(out, fmt.Sprintf("%v", l))
	}
	return strings.Join(out, "\n")
}

// yearFrac "1996-12-25" → 1996.97…（月日折算小数），解析失败返回 9999（排最后）。
func yearFrac(date any) float64 {
	s, _ := date.(string)
	parts := strings.Split(s, "-")
	y, err := strconv.Atoi(parts[0])
	if err != nil {
		return 9999
	}
	m, d := 1, 1
	if len(parts) > 1 {
		if v, err := strconv.Atoi(parts[1]); err == nil {
			m = v
		}
	}
	if len(parts) > 2 {
		if v, err := strconv.Atoi(parts[2]); err == nil {
			d = v
		}
	}
	return float64(y) + float64(m-1)/12 + float64(d-1)/365.25
}

// sortedKeys map 键排序（确定性遍历）。
func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// copyDir 递归复制目录（src 不存在时跳过）。
func copyDir(src, dst string) error {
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
		return os.WriteFile(target, raw, 0o644)
	})
}

// swapDir 用新目录替换旧目录（带回滚）。
func swapDir(tmpDir, outputDir string) error {
	old := outputDir + "-old"
	_ = os.RemoveAll(old)
	if _, err := os.Stat(outputDir); err == nil {
		if err := os.Rename(outputDir, old); err != nil {
			return fmt.Errorf("backup old dist: %w", err)
		}
	}
	if err := os.Rename(tmpDir, outputDir); err != nil {
		if _, statErr := os.Stat(old); statErr == nil {
			_ = os.Rename(old, outputDir) // 回滚
		}
		return fmt.Errorf("publish dist: %w", err)
	}
	return os.RemoveAll(old)
}

// ========================== 预览 ============================

// serve 启动动态预览并阻塞：每个请求实时渲染（改数据/模板即时生效，无需先 build）。
func serve(cfg *Config, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	fmt.Printf("动态预览: http://%s/（实时渲染，Ctrl+C 停止）\n", ln.Addr())

	// 每个请求重新加载：数据/模板/页面发现全部按当前磁盘状态渲染
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rules, err := resolveRules(cfg)
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		// locale = URL 前缀对应的规则；默认语言（无前缀）规则兜底
		rl := defaultRule(rules)
		clean := "/" + strings.Trim(r.URL.Path, "/")
		for _, cand := range rules {
			if cand.prefix == "" {
				continue
			}
			if clean == cand.prefix {
				clean = "/"
			} else if strings.HasPrefix(clean, cand.prefix+"/") {
				clean = strings.TrimPrefix(clean, cand.prefix)
			} else {
				continue
			}
			rl = cand
			break
		}
		// 页面匹配口径：目录型 pagePath 带尾斜杠（/language/），URL 两种写法都接受
		cleanDir := clean + "/"

		// 静态资源（css/js/images）优先按文件直出
		if _, err := os.Stat(filepath.Join(cfg.path("static"), strings.TrimPrefix(r.URL.Path, "/"))); err == nil && !strings.HasSuffix(r.URL.Path, "/") && filepath.Ext(r.URL.Path) != "" {
			http.ServeFile(w, r, filepath.Join(cfg.path("static"), strings.TrimPrefix(r.URL.Path, "/")))
			return
		}

		// 页面：发现全部模板 → 当前 locale 展开动态段 → 匹配 URL
		pages, err := discoverPages(cfg.path("pages"))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		st, err := loadLocale(cfg.path("data", rl.locale))
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		eng, err := newEngine(cfg.Root, st.ui())
		if err != nil {
			http.Error(w, err.Error(), 500)
			return
		}
		expanded := expandPages(pages, st)
		for _, p := range expanded {
			if skipPage(st, p) {
				continue
			}
			if p.pagePath == clean || p.pagePath == cleanDir {
				html, err := eng.render(p.template, assembleContext(cfg, rl, p, st, rules, expanded))
				if err != nil {
					http.Error(w, fmt.Sprintf("render %s: %v", p.pagePath, err), 500)
					return
				}
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.Write([]byte(html))
				return
			}
		}
		http.NotFound(w, r)
	})

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}
	return srv.Serve(ln)
}

// ============================ CLI ============================

var version = "0.1.0"

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
		os.Exit(2)
	}
	var err error
	switch args[0] {
	case "build":
		err = cmdBuild(args[1:])
	case "serve":
		err = cmdServe(args[1:])
	case "version":
		fmt.Printf("pl-tl %s\n", version)
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "未知命令 %q\n\n", args[0])
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "%s: %v\n", args[0], err)
		os.Exit(1)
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
	cfg, err := loadConfig(rootAbs)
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

	total, err := build(cfg)
	if err != nil {
		return err
	}
	fmt.Printf("构建完成：%d 个页面 → %s\n", total, cfg.Output)
	return nil
}

func cmdServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	root := fs.String("root", ".", "项目根目录")
	addr := fs.String("addr", "127.0.0.1:8080", "监听地址")
	if err := fs.Parse(args); err != nil {
		return err
	}

	rootAbs, err := filepath.Abs(*root)
	if err != nil {
		return err
	}
	cfg, err := loadConfig(rootAbs)
	if err != nil {
		return err
	}
	return serve(cfg, *addr)
}

func usage() {
	fmt.Print(`pl-tl — PL-TL 静态站点生成器

用法:
  pl-tl build [--root DIR] [--output DIR] [--base-url URL]
  pl-tl serve [--root DIR] [--addr HOST:PORT]
  pl-tl version
  pl-tl help

参数:
  --root      PL-TL 项目根目录（含 data/ pages/ templates/ static/），默认当前目录
  --output    构建输出目录，默认 {root}/dist
  --base-url  站点绝对地址（覆盖 site.json），如 https://pl-tl.com
  --addr      serve 监听地址，默认 127.0.0.1:8080

示例（从 cmd/pl-tl/ 目录运行源码）:
  go run . build --root ../..
  go run . serve --root ../..
`)
}
