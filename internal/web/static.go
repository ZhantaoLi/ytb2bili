package web

import (
	"embed"
	"io/fs"
	"net/http"
	"path/filepath"
	"strings"
)

//go:embed bili-up-web/*
var staticFiles embed.FS

// GetStaticFS 返回嵌入的静态文件系统
func GetStaticFS() fs.FS {
	// 返回 bili-up-web 子目录
	sub, err := fs.Sub(staticFiles, "bili-up-web")
	if err != nil {
		panic("failed to create sub filesystem: " + err.Error())
	}
	return sub
}

// StaticFileHandler 创建一个处理静态文件的 HTTP 处理器
func StaticFileHandler() http.Handler {
	staticFS := GetStaticFS()
	return &staticHandler{fs: staticFS}
}

type staticHandler struct {
	fs fs.FS
}

func (h *staticHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(r.URL.Path, "/")

	// 如果路径为空，提供 index.html
	if path == "" {
		path = "index.html"
	}

	// 对于 SPA 路由，优先解析真实文件或目录 index.html，避免 embed.FS 因尾部斜杠报错回退到首页
	if !strings.HasPrefix(path, "api/") && !strings.HasPrefix(path, "_next/") {
		if info, err := fs.Stat(h.fs, path); err != nil {
			// 文件不存在：带后缀的静态资源直接返回 404，避免把 missing.js/favicon.ico 回退成 index.html
			dirIndex := path + "/index.html"
			htmlPath := path + ".html"
			if _, dirErr := fs.Stat(h.fs, dirIndex); dirErr == nil {
				path = dirIndex
			} else if strings.Contains(filepath.Base(path), ".") {
				http.NotFound(w, r)
				return
			} else if _, htmlErr := fs.Stat(h.fs, htmlPath); htmlErr == nil {
				path = htmlPath
			} else {
				path = "index.html"
			}
		} else if info.IsDir() {
			dirIndex := path + "/index.html"
			if _, dirErr := fs.Stat(h.fs, dirIndex); dirErr == nil {
				path = dirIndex
			} else {
				http.NotFound(w, r)
				return
			}
		}
	} else {
		// 对 _next/ 等静态资源先确认文件存在，避免提前写死 Content-Type 后返回 404
		if info, err := fs.Stat(h.fs, path); err != nil || info.IsDir() {
			http.NotFound(w, r)
			return
		}
	}

	// 设置正确的 Content-Type
	ext := filepath.Ext(path)
	switch ext {
	case ".html":
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case ".js":
		w.Header().Set("Content-Type", "application/javascript")
	case ".css":
		w.Header().Set("Content-Type", "text/css")
	case ".json":
		w.Header().Set("Content-Type", "application/json")
	case ".png":
		w.Header().Set("Content-Type", "image/png")
	case ".jpg", ".jpeg":
		w.Header().Set("Content-Type", "image/jpeg")
	case ".gif":
		w.Header().Set("Content-Type", "image/gif")
	case ".svg":
		w.Header().Set("Content-Type", "image/svg+xml")
	case ".ico":
		w.Header().Set("Content-Type", "image/x-icon")
	}

	// 将 index.html 映射为 "/" 或 "/<dir>/"，避免 http.FileServer 返回 301 重定向
	r2 := r.Clone(r.Context())
	cleanPath := strings.TrimPrefix(path, "/")
	if cleanPath == "index.html" {
		r2.URL.Path = "/"
	} else if strings.HasSuffix(cleanPath, "/index.html") {
		r2.URL.Path = "/" + strings.TrimSuffix(cleanPath, "index.html")
	} else {
		r2.URL.Path = "/" + cleanPath
	}
	http.FileServer(http.FS(h.fs)).ServeHTTP(w, r2)
}