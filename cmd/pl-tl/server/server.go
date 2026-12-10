// Package server 提供构建产物的本地静态预览（方案 §14.1）。
package server

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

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
