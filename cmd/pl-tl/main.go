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
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/keelii/pl-tl/cmd/pl-tl/config"
	"github.com/keelii/pl-tl/cmd/pl-tl/generator"
	"github.com/keelii/pl-tl/cmd/pl-tl/server"
)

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
	cfg, err := config.Load(rootAbs)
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

	out, err := generator.Build(generator.BuildInput{Config: cfg})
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
	return server.Serve(serveDir, *addr)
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
