package main

import (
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
	en := rule{locale: "en", prefix: "/en"}

	cases := []struct {
		r    rule
		page string
		url  string
		out  string
	}{
		{def, "/", "/", "index.html"},
		{def, "/language/python/", "/language/python/", "language/python/index.html"},
		{en, "/", "/en/", "en/index.html"},
		{en, "/language/python/", "/en/language/python/", "en/language/python/index.html"},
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
