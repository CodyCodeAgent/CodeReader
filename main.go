package main

import (
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

//go:embed public
var assets embed.FS

type app struct {
	goSources
	catalog
	rg       string
	db       *sql.DB
	comments *sql.DB
	workers  chan struct{}
}

func main() {
	root := flag.String("root", ".", "代码根目录")
	layout := flag.String("layout", "auto", "目录布局 auto / manual / project / folders / services")
	port := flag.Int("port", 8787, "本机监听端口")
	lanIP := flag.String("lan-ip", "", "额外监听的内网 IPv4 地址，须配置同机登录服务")
	authPort := flag.Int("auth-port", 0, "同机登录服务的端口")
	authCookie := flag.String("auth-cookie", "", "登录服务的会话 Cookie 名称")
	flag.Parse()
	lan, err := lanAccess(*lanIP, *authPort, *authCookie)
	if err != nil {
		log.Fatal(err)
	}
	c, err := newCatalog(*root, *layout)
	if err != nil {
		log.Fatal(err)
	}
	c.saved, err = openStore(c.root)
	if err != nil {
		log.Fatal(err)
	}
	rg, err := exec.LookPath("rg")
	if err != nil {
		log.Fatal("需要将 ripgrep (rg) 加入 PATH")
	}
	if _, err := fs.Stat(assets, "public/app.js"); err != nil {
		log.Fatal("请先通过 make build 打包前端")
	}
	a := &app{catalog: c, goSources: localGoSources(), rg: rg, workers: make(chan struct{}, 4)}
	a.comments, err = openComments(c.saved.file)
	if err != nil {
		log.Print("评论存储不可用，请检查配置目录权限: ", err)
	}
	if cache, err := os.UserCacheDir(); err == nil {
		base := filepath.Join(cache, "code-reader")
		if os.MkdirAll(base, 0700) == nil {
			a.db, err = openCache(filepath.Join(base, "symbols-v1.db"))
			if err != nil {
				log.Print("缓存不可用，改用即时解析")
			}
		}
	}
	if *port < 0 || *port > 65535 {
		log.Fatal("端口超出范围")
	}
	log.Fatal(a.serve(uint16(*port), lan))
}

func (a *app) handler() http.Handler {
	return a.readerHandler(access{})
}

func (a *app) readerHandler(rule access) http.Handler {
	files, _ := fs.Sub(assets, "public")
	web := http.FileServer(http.FS(files))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if !rule.allowed(r) {
			http.Error(w, "当前来源或访问地址未获允许，请使用 SSH 端口转发访问。", http.StatusForbidden)
			return
		}
		commentWrite := r.URL.Path == "/api/comments" || r.URL.Path == "/api/comments/status"
		create := r.Method == "POST" && (r.URL.Path == "/api/workspace" || commentWrite)
		if r.Method != "GET" && !create {
			http.Error(w, "只读服务", 405)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			web.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("X-Reader") != "1" || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "只允许阅读器访问", 403)
			return
		}
		if create {
			if r.Header.Get("Origin") != "http://"+r.Host || r.Header.Get("Content-Type") != "application/json" {
				http.Error(w, "请在当前阅读器页面提交", 403)
				return
			}
			limit := int64(8192)
			if commentWrite {
				limit = 128 << 10
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
		}
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		select {
		case a.workers <- struct{}{}:
			defer func() { <-a.workers }()
		case <-ctx.Done():
			http.Error(w, "服务繁忙", 503)
			return
		}
		if rule.address.IsValid() && !rule.authorize(w, r.WithContext(ctx)) {
			return
		}
		data, err := a.request(ctx, r)
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		json.NewEncoder(w).Encode(data)
	})
}

func (a *app) request(ctx context.Context, r *http.Request) (any, error) {
	q := r.URL.Query()
	action := strings.TrimPrefix(r.URL.Path, "/api/")
	if r.Method == "POST" && action == "workspace" {
		var item registration
		data, err := io.ReadAll(r.Body)
		if err != nil || json.Unmarshal(data, &item) != nil {
			return nil, errors.New("工作区参数无效")
		}
		return a.register(item)
	}
	if action == "directories" {
		return a.directories(q.Get("path"))
	}
	only := q.Get("repo")
	if action == "workspace" || action == "search" && (q.Get("all") == "1" || q.Get("mode") == "definition") {
		only = ""
	}
	ws := q.Get("ws")
	if action == "workspace" && ws == "" {
		return map[string]any{"Spaces": a.spaces()}, nil
	}
	space, err := a.lookup(ws)
	wt := q.Get("worktree")
	// Earlier bookmarks used the checkout name as ws. Only resolve these
	// during page initialization and when there is one unambiguous project.
	if err != nil && action == "workspace" && wt == "" && q.Get("legacy") == "1" {
		space, wt, err = a.legacy(ws)
	}
	if err != nil {
		return nil, err
	}
	repos, err := space.repos(wt, only)
	if err != nil {
		return nil, err
	}
	if action == "comments" || action == "comments/status" {
		return a.commentsRequest(ctx, r, space, repos)
	}
	if action == "workspace" {
		return map[string]any{"Name": space.Name, "Worktree": wt, "Worktrees": space.worktrees(), "Repos": repos}, nil
	}
	var current repo
	for _, item := range repos {
		if item.Name == q.Get("repo") {
			current = item
			break
		}
	}
	if current.Name == "" {
		return nil, badPath
	}
	path := q.Get("path")
	switch action {
	case "tree":
		items, err := current.tree(path)
		if err != nil {
			return nil, err
		}
		branch := ""
		if path == "" {
			branch, _ = current.git(ctx, "rev-parse", "--abbrev-ref", "HEAD")
		}
		return map[string]any{"Entries": items, "Branch": strings.TrimSpace(branch)}, nil
	case "file":
		r, origin, err := a.fileRepo(current, q.Get("dep"), path)
		if err != nil {
			return nil, err
		}
		b, err := r.read(path)
		if err != nil {
			return nil, err
		}
		return map[string]any{"Source": string(b), "Outline": a.outline(path, b), "Origin": origin, "Branch": current.commentBranch(ctx)}, nil
	case "search":
		line, _ := strconv.Atoi(q.Get("line"))
		col, _ := strconv.Atoi(q.Get("col"))
		mode := q.Get("mode")
		return a.find(ctx, search{
			Mode: mode, Q: q.Get("q"), Path: path, Current: current, Repos: repos,
			Dep: q.Get("dep"), Side: q.Get("side"), Branch: q.Get("view") == "branch", Base: q.Get("base"),
			Line: line, Col: col, SkipTests: q.Get("skipTests") == "1", Generated: q.Get("generated") == "1",
			Regex: q.Get("regex") == "1", Exact: q.Get("exact") == "1",
		})
	case "changes", "diff":
		var patch string
		rev := review{MergeBase: "HEAD"}
		switch q.Get("view") {
		case "branch":
			if action == "changes" {
				return current.review(ctx, q.Get("base"))
			}
			patch, rev, err = current.branchDiff(ctx, q.Get("base"), path, q.Get("revision"))
		case "":
			if action == "changes" {
				return current.changes(ctx)
			}
			patch, err = current.diff(ctx, path)
		default:
			return nil, errors.New("未知的比较范围")
		}
		if err != nil || (q.Get("split") != "1" && q.Get("format") != "document") {
			return patch, err
		}
		doc := diffDocument{Source: patch}
		if q.Get("split") == "1" {
			doc = current.diffVersions(ctx, path, patch, rev)
		}
		doc.Branch, doc.Base = current.commentBranch(ctx), rev.Base
		return doc, nil
	}
	return nil, errors.New("未知操作")
}
