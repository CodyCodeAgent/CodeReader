package main

import (
	"context"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func put(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) (*app, []repo) {
	t.Helper()
	hub := t.TempDir()
	put(t, hub+"/services/shop/gone.go", "package shop\nfunc Deleted(){}")
	put(t, hub+"/services/common/go.mod", "module demo/common")
	put(t, hub+"/services/common/main.go", "package common\nfunc Outside(){}")
	put(t, hub+"/worktrees/当前 需求/services/shared/go.mod", "module demo/common")
	put(t, hub+"/worktrees/当前 需求/services/shared/main.go", "package common\nfunc Helper(){}")
	put(t, hub+"/worktrees/另一个/services/shop/other.go", "package shop\nfunc Other(){}")
	put(t, hub+"/worktrees/另一个/services/c/main.go", "package c")
	put(t, hub+"/worktrees/当前 需求/legacy/go.mod", "module demo/legacy")
	d := hub + "/worktrees/当前 需求/services/shop/"
	put(t, d+"go.mod", "module demo/shop")
	put(t, d+"handler.go", `package shop
import (
 "demo/shop/worker"
 alias "demo/common"
)
type Service struct{ w *worker.Agent }
func(s *Service) Run(){
 s.w.Run()
 alias.Helper()
}
`)
	put(t, d+"worker/a.go", "package worker\ntype Agent struct{}\nfunc(a *Agent) Run(){}\n")
	put(t, d+"kitex_gen/c.go", "package generated\nfunc Run(){}")
	put(t, d+"node_modules/a.go", "package ignore\nfunc Run(){}")
	put(t, d+".env", "secret")
	put(t, d+".hidden/x.go", "package secret")
	if err := os.Symlink(hub+"/services/common", d+"leak"); err != nil {
		t.Fatal(err)
	}
	c := catalog{root: hub, layout: "services"}
	repos, err := c.repos(filepath.Base(hub), "当前 需求", "")
	if err != nil {
		t.Fatal(err)
	}
	rg, err := exec.LookPath("rg")
	if err != nil {
		t.Fatal(err)
	}
	db, err := openCache(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &app{catalog: c, rg: rg, db: db, workers: make(chan struct{}, 2)}, repos
}

func TestWorkspaceAndGuards(t *testing.T) {
	a, repos := fixture(t)
	if len(repos) != 3 || repos[0].Name != "legacy" || repos[2].Name != "shop" || repos[1].Name != "shared" {
		t.Fatal(repos)
	}
	r := repos[2]
	if _, err := r.read("handler.go"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"gone.go", "other.go", "leak/main.go", "../a.go", ".hidden/x.go", "/etc/passwd", "node_modules/a.go", ".env", "handler.go/../handler.go"} {
		if _, err := r.read(p); err == nil {
			t.Error(p)
		}
	}
	if _, err := a.repos("..", "", ""); err == nil {
		t.Error("workspace escaped")
	}
	if _, err := a.repos("missing", "", ""); err == nil {
		t.Error("missing workspace selected baseline")
	}
	rs, _ := a.repos(filepath.Base(a.root), "", "")
	if len(rs) != 2 || rs[1].Name != "shop" {
		t.Error(rs)
	}
	for _, tc := range []struct {
		host, method, header string
		code                 int
	}{
		{"localhost:8787", "GET", "1", 200}, {"bad.example", "GET", "1", 403}, {"localhost", "POST", "1", 403}, {"localhost", "GET", "", 403},
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, "http://"+tc.host+"/api/workspace", nil)
		req.Header.Set("X-Reader", tc.header)
		a.handler().ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Error(tc, w.Code)
		}
	}
}

func TestLiveSearch(t *testing.T) {
	a, repos := fixture(t)
	s := search{Repos: repos, Current: repos[2], Path: "handler.go"}
	check := func(mode, q string, line, n int, want string) {
		t.Helper()
		s.Mode, s.Q, s.Line = mode, q, line
		got, err := a.find(context.Background(), s)
		if err != nil || len(got.Items) != n || n > 0 && got.Items[0].Path != want {
			t.Fatalf("%s %s: %+v %v", mode, q, got, err)
		}
	}
	check("file", "gone.go", 0, 0, "")
	check("file", "main.go", 0, 1, "main.go")
	check("symbol", "Run", 0, 2, "handler.go")
	check("definition", "Run", 8, 1, "worker/a.go")
	check("definition", "Helper", 9, 1, "main.go")
	check("definition", "Run", 1, 2, "handler.go")
	check("ref", "Run", 0, 3, "handler.go")
	check("text", "--help", 0, 0, "")
	check("text", "secret", 0, 0, "")
	check("text", "alias.Helper", 0, 1, "handler.go")
	s.Generated = true
	check("symbol", "Run", 0, 3, "handler.go")
	s.Generated = false
	put(t, repos[2].dir+"/worker/a.go", "package worker\nfunc NewFn(){}")
	check("symbol", "Run", 0, 1, "handler.go")
	check("symbol", "newfn", 0, 1, "worker/a.go")
	s.Regex = true
	check("text", `alias\.H[a-z]+`, 0, 1, "handler.go")
}

func TestChanges(t *testing.T) {
	_, rs := fixture(t)
	r := rs[2]
	git := func(args ...string) {
		cmd := exec.Command("git", args...)
		cmd.Dir = r.dir
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s, %v", b, err)
		}
	}
	git("init", "-q")
	git("add", "handler.go")
	git("-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "test")
	put(t, r.dir+"/handler.go", "package shop\n// updated")
	put(t, r.dir+"/new file.go", "package added")
	ctx := context.Background()
	items, err := r.changes(ctx)
	if err != nil || len(items) < 2 {
		t.Fatal(items, err)
	}
	for path, sub := range map[string]string{"handler.go": "+// updated", "new file.go": "+package added"} {
		out, err := r.diff(ctx, path)
		if err != nil || !strings.Contains(out, sub) {
			t.Fatal(path, out, err)
		}
	}
}

func TestPackageBoundary(t *testing.T) {
	a, repos := fixture(t)
	r := repos[2]
	put(t, r.dir+"/worker/other/decoy.go", "package other\ntype Agent struct{}\nfunc (a Agent) Run(){}")
	put(t, r.dir+"/sample.go", "package shop\nimport \"external.invalid/missing\"\nfunc unknown(){ missing.Helper() }\n")
	for _, tc := range []struct {
		path, name string
		line, want int
	}{
		{"handler.go", "Run", 8, 1},
		{"sample.go", "Helper", 3, 0},
	} {
		got, err := a.find(context.Background(), search{Mode: "definition", Q: tc.name, Line: tc.line, Path: tc.path, Current: r, Repos: repos})
		if err != nil || len(got.Items) != tc.want || tc.want > 0 && got.Items[0].Path != "worker/a.go" {
			t.Fatal(tc, got, err)
		}
	}
	for _, r := range repos {
		items, err := a.repos(filepath.Base(a.root), "当前 需求", r.Name)
		if err != nil || len(items) != 1 || items[0] != r {
			t.Fatal(items, err)
		}
	}
}
