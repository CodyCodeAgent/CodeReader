package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBranchReview(t *testing.T) {
	hub := t.TempDir()
	dir := filepath.Join(hub, "worktrees", "需求", "services", "shop")
	file := filepath.Join(dir, "a b.thrift")
	put(t, file, "common\n")
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		b, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v %v: %s", args, err, b)
		}
		return strings.TrimSpace(string(b))
	}
	commit := func() {
		git("add", ".")
		git("-c", "user.name=test", "-c", "user.email=test@example.invalid", "-c", "commit.gpgsign=false", "commit", "-qm", "step")
	}
	git("init", "-q")
	put(t, filepath.Join(dir, "removed.go"), "old\n")
	commit()
	base := git("rev-parse", "HEAD")
	// The target moved after the feature branched, and differs from local master.
	put(t, filepath.Join(dir, "target.go"), "only on target\n")
	commit()
	git("update-ref", "refs/remotes/origin/release/next", "HEAD")
	git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/release/next")
	git("checkout", "-qb", "feat/one", base)
	put(t, file, "common\ncommitted\n")
	put(t, filepath.Join(dir, "new.go"), "new\n")
	put(t, filepath.Join(dir, ".hidden.go"), "hidden\n")
	if err := os.Remove(filepath.Join(dir, "removed.go")); err != nil {
		t.Fatal(err)
	}
	commit()
	git("update-ref", "refs/remotes/origin/feat/one", "HEAD")
	git("remote", "add", "origin", dir)
	git("branch", "--set-upstream-to=origin/feat/one", "feat/one")
	a := app{catalog: catalog{root: hub, layout: "services"}, workers: make(chan struct{}, 1)}
	get := func(endpoint string, code int, dst any) {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost/api/"+endpoint+"&repo=shop&ws="+filepath.Base(hub)+"&worktree=需求", nil)
		req.Header.Set("X-Reader", "1")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s status %d: %s", endpoint, w.Code, w.Body.String())
		}
		if dst != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
				t.Fatal(err)
			}
		}
	}
	var data struct {
		Base, MergeBase, Warning string
		Committed                []struct {
			Path, Status   string
			Added, Removed int
		}
		Local []localChange
	}
	const view = "changes?view=branch"
	get(view, 200, &data)
	if data.MergeBase != base || data.Base != "origin/release/next" || len(data.Committed) != 3 || len(data.Local) != 0 {
		t.Fatalf("expected committed changes on a clean branch: %+v", data)
	}
	rows := data.Committed
	if rows[0].Path != "a b.thrift" || rows[0].Added != 1 || rows[0].Status != "M" || rows[1].Status != "A" || rows[2].Status != "D" || rows[2].Removed != 1 {
		t.Fatal(rows)
	}
	put(t, file, "common\ncommitted\nstaged\n")
	git("add", "a b.thrift")
	put(t, file, "common\ncommitted\nstaged\nunstaged\n")
	put(t, filepath.Join(dir, "scratch.go"), "untracked\n")
	get(view, 200, &data)
	if len(data.Committed) != 3 || len(data.Local) != 2 {
		t.Fatal(data)
	}
	want := map[string]int{"a b.thrift": 2, "scratch.go": 1}
	for _, f := range data.Local {
		if want[f.Path] == 0 || f.Stats == nil || f.Stats.Added != want[f.Path] || f.Stats.Removed != 0 || f.Stats.Binary {
			t.Fatalf("unexpected local stats for %q: %+v", f.Path, f.Stats)
		}
	}
	var branch, local string
	get("diff?view=branch&base=origin/release/next&path=a%20b.thrift", 200, &branch)
	get("diff?path=a%20b.thrift", 200, &local)
	if !strings.Contains(branch, "+committed") || strings.Contains(branch, "staged") || strings.Contains(local, "+committed") || !strings.Contains(local, "+staged\n+unstaged") {
		t.Fatal(branch, local)
	}
	// The right side of a committed diff must exclude staged and unstaged
	// edits, even when the same path appears in both groups.
	for _, tc := range []struct{ query, before, after, target string }{
		{"view=branch&path=a%20b.thrift", "common\n", "common\ncommitted\n", data.Base},
		{"path=a%20b.thrift", "common\ncommitted\n", "common\ncommitted\nstaged\nunstaged\n", ""},
		{"view=branch&path=removed.go", "old\n", "", data.Base},
		{"view=branch&path=new.go", "", "new\n", data.Base},
		{"path=scratch.go", "", "untracked\n", ""},
	} {
		var doc diffDocument
		get("diff?split=1&"+tc.query, 200, &doc)
		if doc.Pair == nil || doc.Pair.Before != tc.before || doc.Pair.After != tc.after || doc.Pair.Base != tc.target || !strings.Contains(doc.Source, "@@") {
			t.Errorf("%s wrong split diff: %+v, %+v", tc.query, doc, doc.Pair)
		}
	}
	get("diff?split=1&view=branch&path=new.go&revision=stale", 400, nil)
	get("diff?split=1&path=../new.go", 400, nil)
	var same diffDocument
	get("diff?split=1&path=new.go", 200, &same)
	if same.Pair != nil || same.Source != "此文件与 HEAD 一致" {
		t.Fatal(same)
	}
	get(view+"&base=origin/feat/one", 200, &data)
	if data.Warning != "" || len(data.Committed) != 0 || len(data.Local) != 2 {
		t.Fatal(data)
	}
	get(view+"&base=does-not-exist", 200, &data)
	if data.Warning == "" || len(data.Local) != 2 {
		t.Fatal(data)
	}
	get("diff?view=branch&path=new.go&base=--help", 400, nil)
	get("diff?view=branch&path=../new.go", 400, nil)
	get("diff?view=bad&path=new.go", 400, nil)
	get("diff?view=branch&path=new.go&revision=stale", 400, nil)
	get("diff?view=branch&path=new.go&revision="+base+":"+git("rev-parse", "HEAD"), 200, &branch)
	if git("rev-parse", "--abbrev-ref", "HEAD") != "feat/one" {
		t.Fatal("branch switched")
	}
}

func TestBranchWithoutTarget(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command("git", "init", "-q", dir)
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	put(t, filepath.Join(dir, "new.go"), "package demo")
	r := repo{Name: "shop", dir: dir}
	data, err := r.review(context.Background(), "")
	if err != nil || len(data.Local) != 1 || data.Warning == "" || len(data.Committed) != 0 {
		t.Fatal(data, err)
	}
	if stats := data.Local[0].Stats; stats == nil || stats.Added != 1 {
		t.Fatalf("missing unterminated line in new file: %+v", stats)
	}
	if patch, err := r.diff(context.Background(), "new.go"); err != nil || !strings.Contains(patch, "+package demo") {
		t.Fatal(patch, err)
	}
}

func TestDecodeChanges(t *testing.T) {
	const row = ":100644 100644 7654321 1234567 M\x00a\tb.go\x00"
	items, err := decodeChanges(row + "-\t-\ta\tb.go\x00")
	if err != nil || len(items) != 1 || !items[0].Binary || items[0].Path != "a\tb.go" {
		t.Fatal(items, err)
	}
	for _, data := range []string{row, ":broken", row + "0\t1\tunknown.go\x00", row + "2\tbad\ta\tb.go\x00"} {
		if _, err := decodeChanges(data); err == nil {
			t.Error(data)
		}
	}
}
