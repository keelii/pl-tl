package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// setupTestRoot 创建临时项目结构：pages/ + templates/。
func setupTestRoot(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestInheritanceAndInclude(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"templates/layouts/base.html": "BASE[head:{% block head %}{% endblock %}][body:{% block content %}{% endblock %}]",
		"templates/partials/hi.html":  "HI({{ who }})",
		"pages/index.html":            `{% extends "layouts/base.html" %}{% block content %}PAGE:{% include "partials/hi.html" %}{% endblock %}`,
	})
	e, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.render("pages/index.html", map[string]any{"who": "PL-TL"})
	if err != nil {
		t.Fatal(err)
	}
	if want := "BASE[head:][body:PAGE:HI(PL-TL)]"; out != want {
		t.Fatalf("继承/include 输出错误:\n got: %s\nwant: %s", out, want)
	}
}

func TestAutoEscape(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `<p>{{ evil }}</p>`,
	})
	e, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 方案 §8.5：三类注入输入必须被转义
	for _, evil := range []string{
		`<script>alert(1)</script>`,
		`" onmouseover="alert(1)`,
		`</script><script>alert(1)</script>`,
	} {
		out, err := e.render("pages/x.html", map[string]any{"evil": evil})
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "<script>") {
			t.Fatalf("自动转义失效：%q 原样出现在输出中", evil)
		}
	}
}

func TestUIFilter(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `{{ "nav.home" | t }} / {{ "nav.missing" | t }}`,
	})
	e, err := newEngine(root, map[string]any{"nav": map[string]any{"home": "首页"}})
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 命中 → 文案；缺失 → 返回 key（方案 §5.4：t() 不做回退检查）
	if want := "首页 / nav.missing"; out != want {
		t.Fatalf("t() 输出错误: %s", out)
	}
}

func TestAssetURL(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `{{ "css/style.css" | asset_url }}`,
	})
	e, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "/css/style.css" {
		t.Fatalf("asset_url 输出错误: %s", out)
	}
}

// 资源存在时必须带内容哈希版本号（缓存击穿用）；文件变化 → URL 变化。
func TestAssetURLVersioned(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"static/js/app.js": "console.log(1);",
		"pages/x.html":     `{{ "js/app.js" | asset_url }}`,
	})
	e, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, "/js/app.js?v=") || len(out) != len("/js/app.js?v=")+8 {
		t.Fatalf("asset_url 应带 8 位内容哈希: %q", out)
	}

	// 文件内容变化后哈希必须变化
	if err := os.WriteFile(filepath.Join(root, "static/js/app.js"), []byte("console.log(2);"), 0o644); err != nil {
		t.Fatal(err)
	}
	e2, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	out2, err := e2.render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out2 == out {
		t.Fatalf("内容变化后 URL 应变化: %q == %q", out, out2)
	}
}

func TestMissingVariable(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `{{ not_exist }}`,
	})
	e, err := newEngine(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 未定义变量按 MiniJinja 默认行为（空输出），不报错
	if _, err := e.render("pages/x.html", nil); err != nil {
		t.Fatalf("未定义变量不应报错: %v", err)
	}
}

func TestURLMapping(t *testing.T) {
	def := rule{locale: "zh-CN", defualt: true}
	en := rule{locale: "en-US", prefix: "/en-US"}

	cases := []struct {
		r    rule
		page string
		url  string
		out  string
	}{
		{def, "/", "/", "index.html"},
		{def, "/language/python/", "/language/python/", "language/python/index.html"},
		{en, "/", "/en-US/", "en-US/index.html"},
		{en, "/language/python/", "/en-US/language/python/", "en-US/language/python/index.html"},
	}
	for _, c := range cases {
		if got := urlPath(c.r, c.page); got != c.url {
			t.Errorf("urlPath(%s, %s) = %s, want %s", c.r.locale, c.page, got, c.url)
		}
		if got := outputPath(c.r, c.page); got != c.out {
			t.Errorf("outputPath(%s, %s) = %s, want %s", c.r.locale, c.page, got, c.out)
		}
	}
}

// 嵌套 key（如 "features/topics"）必须落在嵌套位置而非根层。
func TestTreeNestedKeys(t *testing.T) {
	s := &store{data: map[string]any{
		"index":            map[string]any{"site": "x"},
		"features/topics":  map[string]any{"id": "closure"},
		"languages/python": map[string]any{"id": "python"},
	}}
	tree := s.tree()
	if tree["index"].(map[string]any)["site"] != "x" {
		t.Fatal("index.site 丢失")
	}
	feats, ok := tree["features"].(map[string]any)
	if !ok {
		t.Fatalf("features 不是 map: %T", tree["features"])
	}
	if feats["topics"].(map[string]any)["id"] != "closure" {
		t.Fatalf("features.topics 错位: %v", tree)
	}
	if langs, ok := tree["languages"].(map[string]any); !ok || langs["python"] == nil {
		t.Fatalf("languages.python 错位: %v", tree)
	}
	// 旧 bug：根层不应残留末段 key
	for _, stray := range []string{"topics", "python"} {
		if _, exists := tree[stray]; exists {
			t.Fatalf("key %q 错落在根层: %v", stray, tree)
		}
	}
}

// 特性主题匹配（移植自 features.js buildEntries）：最早命中、片段合并、排序。
func TestTopicEntries(t *testing.T) {
	topic := map[string]any{
		"id":      "closure",
		"aliases": []any{"闭包", "closure", "lambdas"},
		"code": map[string]any{
			"erlang": map[string]any{"since": "R13B", "date": "2008-11", "lines": []any{"fun() -> ok end"}},
		},
	}
	langs := []any{
		map[string]any{"id": "erlang", "name": "Erlang", "color": "#a90533"},
		map[string]any{
			"id": "python", "name": "Python", "color": "#3776ab",
			"releases": []any{
				map[string]any{
					"version": "3.0", "date": "2008-12-03",
					"features": []any{map[string]any{"name": "Some Other Feature"}},
				},
				map[string]any{
					"version": "2.2", "date": "2001-12-21",
					"features": []any{map[string]any{"name": "Closures", "description": "desc"}},
				},
				map[string]any{
					"version": "2.0", "date": "2000-10-16",
					"features": []any{map[string]any{"name": "闭包 (Closures)"}},
				},
			},
		},
	}
	entries := topicEntries(topic, langs)
	if len(entries) != 2 {
		t.Fatalf("应有 2 条（python 数据命中 + erlang 片段），得到 %d", len(entries))
	}
	// 排序 + 最早命中：python 2000-10（2.0，非 2.2）在前，erlang 2008 片段在后
	if entries[0]["langId"] != "python" {
		t.Fatalf("首条应为 python: %v", entries[0]["langId"])
	}
	if entries[0]["version"] != "2.0" {
		t.Fatalf("python 应取最早命中版本 2.0: %v", entries[0]["version"])
	}
	if entries[1]["langId"] != "erlang" || entries[1]["code"] != "fun() -> ok end" {
		t.Fatalf("erlang 片段条目错误: %v", entries[1])
	}
	if entries[0]["href"] != "../language/python#v2.0" {
		t.Fatalf("href 应带版本锚点: %v", entries[0]["href"])
	}
}

// 别名匹配：ASCII 词边界、非 ASCII 子串——与 topics.js 行为一致。
func TestMatchAlias(t *testing.T) {
	aliases := []any{"闭包", "closure", "lambdas"}
	// 期望值经线上 topics.js 逐项核实（ASCII 严格词边界 + 非 ASCII 子串）
	cases := []struct {
		name string
		want bool
	}{
		{"closures", false},           // \bclosure\b 不命中 closures（e 与 s 间无边界）
		{"闭包 (Closures)", true},       // 中文别名子串命中
		{"lambda expressions", false}, // \blambdas\b 不命中单数 lambda
		{"Automatic Memory", false},   // 无关词不误伤
		{"closure expression", true},  // 词边界命中
		{"Closure Expression", true},  // 大小写不敏感
	}
	for _, c := range cases {
		if got := matchAlias(aliases, c.name); got != c.want {
			t.Errorf("matchAlias(%q) = %v, want %v", c.name, got, c.want)
		}
	}
}

// 动态页 [id]：按 locale 数据展开为具体路由。
func TestExpandPages(t *testing.T) {
	st := &store{data: map[string]any{
		"language/python":  map[string]any{"id": "python"},
		"language/rust":    map[string]any{"id": "rust"},
		"features/closure": map[string]any{"id": "closure"},
	}}
	pages := []page{
		{template: "pages/index.html", pagePath: "/"},
		{template: "pages/[locale]/language/[filename].html", pagePath: "/language/[filename]", dynamic: true},
		{template: "pages/[locale]/features/[filename].html", pagePath: "/features/[filename]", dynamic: true},
		// 中段占位符：/language/[id]/influence → /language/{python|rust}/influence
		{template: "pages/[locale]/language/[filename]/influence.html", pagePath: "/language/[filename]/influence", dynamic: true},
	}
	out := expandPages(pages, st)
	var paths []string
	for _, p := range out {
		paths = append(paths, p.pagePath)
	}
	want := []string{
		"/",
		"/features/closure",
		"/language/python",
		"/language/python/influence",
		"/language/rust",
		"/language/rust/influence",
	}
	if len(paths) != len(want) {
		t.Fatalf("展开结果: %v", paths)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("paths[%d] = %s, want %s（全部: %v）", i, paths[i], want[i], paths)
		}
	}
	// 模板名保留占位模板（渲染时按 pagePath 找数据）
	for _, p := range out {
		if p.pagePath == "/language/python" && p.template != "pages/[locale]/language/[filename].html" {
			t.Fatalf("模板名应保留: %s", p.template)
		}
	}
}

// [locale] 目录：pagePath 剥离该段（每 locale 各渲染一份），模板路径保留字面量。
func TestDiscoverLocaleDir(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/[locale]/index.html":               `HI`,
		"pages/[locale]/language/[filename].html": `LANG`,
		"pages/[locale]/language/index.html":      `LIST`,
	})
	pages, err := discoverPages(filepath.Join(root, "pages"))
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range pages {
		got[p.pagePath] = p.template
	}
	if got["/"] != "pages/[locale]/index.html" {
		t.Fatalf("首页 pagePath/template 错误: %v", got)
	}
	if got["/language/[filename]"] != "pages/[locale]/language/[filename].html" {
		t.Fatalf("动态页 pagePath/template 错误: %v", got)
	}
	if got["/language/"] != "pages/[locale]/language/index.html" {
		t.Fatalf("列表页 pagePath/template 错误: %v", got)
	}
	if len(pages) != 3 {
		t.Fatalf("页面数应为 3: %v", got)
	}
	// 动态标记：占位符文件、非 index
	for _, p := range pages {
		if p.template == "pages/[locale]/language/[filename].html" && !p.dynamic {
			t.Fatal("占位符模板应为动态页")
		}
	}
}

// 概念详情页：page.topic 取 data/{locale}/concepts/{id}.json；索引页无 Go 计算数据。
func TestAssembleContextConcepts(t *testing.T) {
	cfg := &Config{BaseURL: "https://example.com", DefaultLocale: "zh-CN"}
	r := rule{locale: "zh-CN", defualt: true}
	rules := []rule{r}
	st := &store{data: map[string]any{
		"index": map[string]any{"site": map[string]any{"title": "PL-TL"}},
		"concepts/type-system": map[string]any{"id": "type-system", "name": "类型系统"},
	}}

	// 详情页：page.topic 注入 concepts/{id}
	ctx := assembleContext(cfg, r, page{template: "pages/[locale]/concepts/[filename].html", pagePath: "/concepts/type-system"}, st, rules, nil)
	topic, _ := ctx["page"].(map[string]any)["topic"].(map[string]any)
	if topic == nil || topic["name"] != "类型系统" {
		t.Fatalf("概念详情页应注入 page.topic: %v", topic)
	}

	// 索引页：无 Go 计算数据（模板经 data.concepts 自取）
	ctxIdx := assembleContext(cfg, r, page{template: "pages/[locale]/concepts/index.html", pagePath: "/concepts/"}, st, rules, nil)
	if _, exists := ctxIdx["page"].(map[string]any)["topic"]; exists {
		t.Fatal("概念索引页不应有 page.topic")
	}
	// data 树含 concepts（模板自取路径）
	tree := ctx["data"].(map[string]any)
	if cs, ok := tree["concepts"].(map[string]any); !ok || cs["type-system"] == nil {
		t.Fatalf("data.concepts.type-system 应存在: %v", tree)
	}
}

// 影响脉络图谱：左弧=自身 influences（含站外幽灵），右弧=反向索引；中心为当前语言。
func TestInfluenceScene(t *testing.T) {
	st := &store{data: map[string]any{
		"language/typescript": map[string]any{
			"id": "typescript", "name": "TypeScript", "color": "#3178c6",
			"influences": []any{
				map[string]any{"id": "javascript", "relation": "extends", "note": "类型化超集"},
				map[string]any{"name": "Self", "relation": "inspired-by", "note": "原型"},
			},
		},
		"language/javascript": map[string]any{
			"id": "javascript", "name": "JavaScript", "color": "#f7df1e",
			"influences": []any{},
		},
	}}
	langs := []any{st.data["language/javascript"], st.data["language/typescript"]}

	sc := influenceScene(st, langs, "typescript")
	left := sc["left"].([]map[string]any)
	right := sc["right"].([]map[string]any)
	if len(left) != 2 || len(right) != 0 {
		t.Fatalf("TypeScript 左弧 2 右弧 0: %d/%d", len(left), len(right))
	}
	// 左弧第一条站内：链接与名称；第二条站外：无链接
	if left[0]["href"] != "/language/javascript" || left[0]["name"] != "JavaScript" {
		t.Fatalf("站内条目应带链接与名称: %v", left[0])
	}
	if _, hasHref := left[1]["href"]; hasHref {
		t.Fatalf("站外条目不应有链接: %v", left[1])
	}
	if left[1]["external"] != true {
		t.Fatalf("站外条目应标记 external: %v", left[1])
	}
	// 中心节点
	c := sc["center"].(map[string]any)
	if c["name"] != "TypeScript" || c["id"] != "typescript" {
		t.Fatalf("中心节点错误: %v", c)
	}
	// 坐标在 viewBox 内
	for _, n := range left {
		x, y := n["x"].(float64), n["y"].(float64)
		if x < 0 || x > sc["w"].(float64) || y < 0 || y > sc["h"].(float64) {
			t.Fatalf("左弧坐标越界: %v", n)
		}
	}
	// 左弧 x 应小于中心（左侧）
	if left[0]["x"].(float64) >= c["x"].(float64) {
		t.Fatalf("左弧应在中心左侧: %v vs %v", left[0]["x"], c["x"])
	}

	// 反向：JavaScript 被 TypeScript 引用 → 右弧 1 条
	scJS := influenceScene(st, langs, "javascript")
	r := scJS["right"].([]map[string]any)
	if len(r) != 1 || r[0]["name"] != "TypeScript" || r[0]["href"] != "/language/typescript" {
		t.Fatalf("JavaScript 右弧应含 TypeScript: %v", r)
	}
	// 确定性：两跑一致
	a := influenceScene(st, langs, "typescript")
	b := influenceScene(st, langs, "typescript")
	if fmt.Sprintf("%v", a) != fmt.Sprintf("%v", b) {
		t.Fatal("布局应确定性一致")
	}
}

// 全量影响力图谱：节点含站外幽灵、坐标有界、确定性两跑一致。
func TestInfluenceSceneAll(t *testing.T) {
	st := &store{data: map[string]any{
		"language/typescript": map[string]any{
			"id": "typescript", "name": "TypeScript", "color": "#3178c6", "born": float64(2012),
			"influences": []any{
				map[string]any{"id": "javascript", "relation": "extends"},
				map[string]any{"name": "Self", "relation": "inspired-by"},
			},
		},
		"language/javascript": map[string]any{
			"id": "javascript", "name": "JavaScript", "color": "#f7df1e", "born": float64(1995),
			"influences": []any{},
		},
	}}
	langs := []any{st.data["language/javascript"], st.data["language/typescript"]}
	sc := influenceSceneAll(st, langs)
	nodes := sc["nodes"].([]map[string]any)
	edges := sc["edges"].([]map[string]any)
	if len(nodes) != 3 { // ts, js, Self(ghost)
		t.Fatalf("应 3 节点: %v", nodes)
	}
	if len(edges) != 2 {
		t.Fatalf("应 2 边: %v", edges)
	}
	// 幽灵节点无 href；站内节点有 /language/ 绝对链接
	byID := map[string]map[string]any{}
	for _, n := range nodes {
		byID[n["id"].(string)] = n
	}
	if byID["ext:Self"]["href"] != "" {
		t.Fatalf("幽灵节点不应有链接: %v", byID["ext:Self"])
	}
	if byID["javascript"]["href"] != "/language/javascript" {
		t.Fatalf("站内节点链接: %v", byID["javascript"])
	}
	// 坐标有界
	W, H := sc["w"].(float64), sc["h"].(float64)
	for _, n := range nodes {
		x, y := n["x"].(float64), n["y"].(float64)
		if x < 0 || x > W || y < 0 || y > H {
			t.Fatalf("坐标越界: %v", n)
		}
	}
	// 边的路径 d 存在
	for _, e := range edges {
		if d, _ := e["d"].(string); len(d) < 10 {
			t.Fatalf("边路径异常: %v", e)
		}
	}
	// 确定性
	a := influenceSceneAll(st, langs)
	b := influenceSceneAll(st, langs)
	if fmt.Sprintf("%v", a) != fmt.Sprintf("%v", b) {
		t.Fatal("两跑应一致")
	}
}

// TIOBE 排名图场景：几何正确性与缺数据回退。
func TestTiobeScene(t *testing.T) {
	shared := map[string]any{
		"tiobe": map[string]any{
			"range": []any{"2001-06", "2001-12"},
			"languages": map[string]any{
				"python": []any{
					[]any{"2001-06", 11.0, 1.25},
					[]any{"2001-09", 8.0, 2.0},
					[]any{"2001-12", 3.0, 5.5},
				},
			},
		},
	}
	lang := map[string]any{"id": "python", "color": "#3572A5"}
	sc := tiobeScene(lang, shared)
	if sc == nil {
		t.Fatal("有数据语言不应返回 nil")
	}
	if !strings.Contains(sc["line"].(string), "M") || !strings.Contains(sc["line"].(string), "L") {
		t.Fatalf("折线路径异常: %v", sc["line"])
	}
	if !strings.HasPrefix(sc["area"].(string), "M") || !strings.HasSuffix(sc["area"].(string), "Z") {
		t.Fatalf("面积路径异常: %v", sc["area"])
	}
	if sc["endLabel"] != "#3 · 5.50%" {
		t.Fatalf("末端标注 = %v", sc["endLabel"])
	}
	// y 轴：排名 1 映射到 plotTop（rkPadTop）
	if yticks := sc["yticks"].([]map[string]any); yticks[0]["label"] != "1" {
		t.Fatalf("首个 y 刻度应为 1: %v", yticks[0])
	}
	if !strings.Contains(sc["geo"].(string), `"a":15`) {
		t.Fatalf("axisMax 应上取整到 15（maxRank 11）: %v", sc["geo"])
	}
	if !strings.Contains(sc["series"].(string), `"2001-09"`) {
		t.Fatalf("data-series 应含原始月份串: %v", sc["series"])
	}

	// 无数据语言 / 无 shared：均应回退 nil（模板整段省略）
	if tiobeScene(map[string]any{"id": "zig"}, shared) != nil {
		t.Fatal("无数据语言应返回 nil")
	}
	if tiobeScene(lang, nil) != nil {
		t.Fatal("shared 为 nil 应返回 nil")
	}
}
