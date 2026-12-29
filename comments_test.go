package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestLineComments(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "suite", "worktrees", "需求 1", "services", "shop")
	file := filepath.Join(dir, "demo.go")
	put(t, file, "package demo\n// old\n")
	for _, name := range []string{"suite/services/shop", "suite/worktrees/需求 2/services/shop", "suite/worktrees/需求 1/services/web", "other/worktrees/需求 1/services/shop", "other/services/shop"} {
		put(t, filepath.Join(root, name, "demo.go"), "package demo\n// old\n")
	}
	git := func(args ...string) string {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func() {
		git("add", ".")
		git("-c", "user.name=test", "-c", "user.email=test@example.invalid", "commit", "-qm", "step")
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	commit()
	base := git("rev-parse", "HEAD")
	git("checkout", "-qb", "feat/one")
	put(t, file, "package demo\n// new\n")
	commit()
	head := git("rev-parse", "HEAD")
	put(t, file, "package demo\r\n// draft\r\n")
	a := app{catalog: catalog{root: root, layout: "folders"}, workers: make(chan struct{}, 2)}
	cfg := filepath.Join(t.TempDir(), "private", "scope.json")
	reopen := func() {
		if a.comments != nil {
			a.comments.Close()
		}
		var err error
		a.comments, err = openComments(cfg)
		if err != nil {
			t.Fatal(err)
		}
	}
	reopen()
	defer func() { a.comments.Close() }()
	request := func(endpoint string, body any, want int, to any) {
		t.Helper()
		method := "GET"
		if body != nil {
			method = "POST"
		}
		data, _ := json.Marshal(body)
		req := httptest.NewRequest(method, "http://localhost/api/comments"+endpoint, bytes.NewReader(data))
		req.Header.Set("X-Reader", "1")
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", "http://localhost")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		if w.Code != want {
			t.Fatalf("%s: got %d, want %d: %s", endpoint, w.Code, want, w.Body.String())
		}
		if to != nil {
			if err := json.Unmarshal(w.Body.Bytes(), to); err != nil {
				t.Fatal(err)
			}
		}
	}
	const all = "?ws=suite&worktree=需求+1"
	const repoURL = all + "&repo=shop"
	const q = repoURL + "&path=demo.go"
	var first lineComment
	input := commentInput{View: "source", Branch: "feat/one", Start: 1, End: 2, Code: "package demo\n// draft", Body: "  请调整\n这里  "}
	request(q, input, 200, &first)
	if first.ID < 1 || first.Status != "open" || first.Body != "请调整\n这里" || first.Head != head || first.Revision != "worktree" || first.Code != input.Code || first.RepoPath != "worktrees/需求 1/services/shop" {
		t.Fatalf("%+v", first)
	}
	reopen()
	check := func(query string, n int) commentPage {
		t.Helper()
		var page commentPage
		request(query, nil, 200, &page)
		if page.Items == nil || len(page.Items) != n {
			t.Fatalf("%s: expected %d, got %+v", query, n, page)
		}
		return page
	}
	if saved := check(all, 1); saved.WorkspaceDir != filepath.Join(root, "suite") || saved.Items[0] != first {
		t.Fatal("comment changed after restart")
	}
	for _, query := range []string{"?ws=other&worktree=需求+1", "?ws=suite", "?ws=suite&worktree=需求+2", all + "&repo=web", repoURL + "&path=another.go", q + "&branch=main", q + "&status=resolved"} {
		check(query, 0)
	}
	for _, query := range []string{"", all + "&status=no", all + "&after=-1", all + "&repo=unknown", repoURL + "&path=../etc.go", q + "&dep=demo"} {
		request(query, nil, 400, nil)
	}
	for _, change := range []func(*commentInput){
		func(c *commentInput) { c.Code = "stale" },
		func(c *commentInput) { c.Body = "   " },
		func(c *commentInput) { c.Body = strings.Repeat("字", 4001) },
		func(c *commentInput) { c.Side = "a" },
		func(c *commentInput) { c.Start = 0 },
		func(c *commentInput) { c.End = 3 },
		func(c *commentInput) { c.End = 201 },
		func(c *commentInput) { c.Branch = "main" },
	} {
		bad := input
		change(&bad)
		request(q, bad, 400, nil)
	}
	request(repoURL+"&path=../demo.go", input, 400, nil)
	request(repoURL+"&path=.env", input, 400, nil)
	request(q+"&dep=external", input, 400, nil)
	status := map[string]any{"id": first.ID, "status": "resolved", "branch": input.Branch}
	git("checkout", "-qb", "feat/sibling")
	check(all, 0)
	request(q, input, 400, nil)
	request("/status"+repoURL, status, 400, nil)
	git("checkout", "-q", "feat/one")
	request("/status"+all+"&repo=web", status, 400, nil)
	request("/status"+repoURL, status, 200, nil)
	check(q, 0)
	check(all+"&status=resolved", 1)
	status["status"] = "open"
	request("/status"+repoURL, status, 200, nil)
	check(q, 1)
	for _, tc := range []struct{ view, side, base, code, rev string }{
		{"branch", "a", "main", "// old", base},
		{"branch", "b", "main", "// new", head},
		{"local", "a", "", "// new", head},
		{"local", "b", "", "// draft", "worktree"},
	} {
		var saved lineComment
		request(q, commentInput{View: tc.view, Side: tc.side, Base: tc.base, Branch: input.Branch, Start: 2, End: 2, Code: tc.code, Body: "check"}, 200, &saved)
		if saved.Revision != tc.rev || saved.Code != tc.code || saved.Side != tc.side {
			t.Fatal(saved)
		}
	}
	check(all, 5)
	if raw, err := os.ReadFile(file); err != nil || string(raw) != "package demo\r\n// draft\r\n" {
		t.Fatal("checkout modified")
	}
	put(t, file, "package demo\n// changed\n")
	commit()
	check(all, 5)
	request(q, input, 400, nil)
	for i := 0; i < commentPageSize; i++ {
		request(all+"&repo=web&path=demo.go", commentInput{View: "source", Start: 2, End: 2, Code: "// old", Body: "todo"}, 200, nil)
	}
	page := check(all, commentPageSize)
	if page.NextAfter != page.Items[len(page.Items)-1].ID {
		t.Fatal(page.NextAfter)
	}
	if check(all+"&after="+strconv.FormatInt(page.NextAfter, 10), 5).NextAfter != 0 {
		t.Fatal("unexpected continuation")
	}
}
