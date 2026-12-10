package template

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
