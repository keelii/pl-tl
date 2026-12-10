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
	ui := map[string]any{"nav": map[string]any{"home": "首页"}}
	e, err := NewEngine(root, ui, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Render("pages/index.html", map[string]any{"who": "PL-TL"})
	if err != nil {
		t.Fatal(err)
	}
	want := "BASE[head:][body:PAGE:HI(PL-TL)]"
	if out != want {
		t.Fatalf("继承/include 输出错误:\n got: %s\nwant: %s", out, want)
	}
}

func TestAutoEscape(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `<p>{{ evil }}</p>`,
	})
	e, err := NewEngine(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	// 方案 §8.5：三类注入输入必须被转义
	for _, evil := range []string{
		`<script>alert(1)</script>`,
		`" onmouseover="alert(1)`,
		`</script><script>alert(1)</script>`,
	} {
		out, err := e.Render("pages/x.html", map[string]any{"evil": evil})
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
	ui := map[string]any{"nav": map[string]any{"home": "首页"}}
	e, err := NewEngine(root, ui, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	// 命中 → 文案；缺失 → 返回 key（方案 §5.4：t() 不做回退检查）
	if out != "首页 / nav.missing" {
		t.Fatalf("t() 输出错误: %s", out)
	}
}

func TestAssetURL(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `{{ "css/style.css" | asset_url }}`,
	})
	e, err := NewEngine(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	out, err := e.Render("pages/x.html", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "/css/style.css" {
		t.Fatalf("asset_url 输出错误: %s", out)
	}
}

func TestMissingVariable(t *testing.T) {
	root := setupTestRoot(t, map[string]string{
		"pages/x.html": `{{ not_exist }}`,
	})
	e, err := NewEngine(root, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	// 未定义变量按 MiniJinja 默认行为（空输出），不报错
	if _, err := e.Render("pages/x.html", nil); err != nil {
		t.Fatalf("未定义变量不应报错: %v", err)
	}
}

func TestURLPath(t *testing.T) {
	def := Rule{Locale: "zh-CN", Default: true}
	en := Rule{Locale: "en", Prefix: "/en"}

	cases := []struct {
		rule Rule
		page string
		want string
	}{
		{def, "/", "/"},
		{def, "/language/python/", "/language/python/"},
		{en, "/", "/en/"},
		{en, "/language/python/", "/en/language/python/"},
		{en, "/features/closure/", "/en/features/closure/"},
	}
	for _, c := range cases {
		if got := URLPath(c.rule, c.page); got != c.want {
			t.Errorf("URLPath(%s, %s) = %s, want %s", c.rule.Locale, c.page, got, c.want)
		}
	}
}

func TestOutputPath(t *testing.T) {
	def := Rule{Locale: "zh-CN", Default: true}
	en := Rule{Locale: "en", Prefix: "/en"}

	if got := OutputPath(def, "/language/python/"); got != "language/python/index.html" {
		t.Errorf("默认语言输出路径错误: %s", got)
	}
	if got := OutputPath(en, "/"); got != "en/index.html" {
		t.Errorf("英文根输出路径错误: %s", got)
	}
	if got := OutputPath(def, "/"); got != "index.html" {
		t.Errorf("默认根输出路径错误: %s", got)
	}
}

func TestRules(t *testing.T) {
	rules := Rules("zh-CN", []string{"zh-CN", "en"})
	if len(rules) != 2 {
		t.Fatalf("应有 2 条规则，得到 %d", len(rules))
	}
	// 排序后 en 在前
	if rules[0].Locale != "en" || rules[0].Prefix != "/en" {
		t.Errorf("en 规则错误: %+v", rules[0])
	}
	if rules[1].Locale != "zh-CN" || !rules[1].Default {
		t.Errorf("zh-CN 规则错误: %+v", rules[1])
	}
	// 默认语言缺失时自动追加
	rules = Rules("zh-CN", []string{"en"})
	if len(rules) != 2 {
		t.Fatalf("默认语言应自动追加，得到 %d 条", len(rules))
	}
}

func TestDiscover(t *testing.T) {
	dir := t.TempDir()
	for _, l := range []string{"zh-CN", "en"} {
		if err := os.MkdirAll(filepath.Join(dir, l), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// 非目录文件应被忽略
	if err := os.WriteFile(filepath.Join(dir, "stray.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	locales, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(locales) != 2 || locales[0] != "en" || locales[1] != "zh-CN" {
		t.Errorf("Discover 结果错误: %v", locales)
	}
}
