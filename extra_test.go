package main

import (
	"crypto/sha256"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReadAPI(t *testing.T) {
	a, _ := fixture(t)
	handler := a.handler()
	get := func(route string, status int, dst any) {
		t.Helper()
		req := httptest.NewRequest("GET", "http://localhost/api/"+route+"&repo=shop&ws="+url.QueryEscape(filepath.Base(a.root))+"&worktree="+url.QueryEscape("当前 需求"), nil)
		req.Header.Set("X-Reader", "1")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: status %d, headers %v", route, w.Code, w.Header())
		}
		if dst != nil {
			if err := json.Unmarshal(w.Body.Bytes(), dst); err != nil {
				t.Fatal(err)
			}
		}
	}
	var tree struct{ Entries []entry }
	get("tree?path=worker", 200, &tree)
	if !slices.Equal(tree.Entries, []entry{{Name: "a.go"}}) {
		t.Fatal(tree)
	}
	var doc struct {
		Source  string
		Outline []symbol
	}
	get("file?path=handler.go", 200, &doc)
	if !strings.Contains(doc.Source, "s.w.Run()") || !slices.Contains(doc.Outline, symbol{Name: "Run", Kind: "method", Receiver: "Service", Line: 7, Column: 18}) {
		t.Fatal(doc)
	}
	var local, all results
	get("search?mode=symbol&q=Helper", 200, &local)
	get("search?mode=symbol&q=Helper&all=1", 200, &all)
	if len(local.Items) != 0 || len(all.Items) != 1 || all.Items[0].Repo != "shared" {
		t.Fatal(local, all)
	}
	for _, route := range []string{"file?path=gone.go", "tree?path=leak", "search?mode=text&q=%5B&regex=1", "diff?path=..%2Fother.go", "changes?"} {
		get(route, 400, nil)
	}
}

func TestOutlineSharedByContent(t *testing.T) {
	a, _ := fixture(t)
	src := []byte("package p\ntype Pair[A,B any] struct{}\nfunc (p *Pair[A,B]) Read() {}\n")
	// A cache created before declaration columns were recorded must be refreshed.
	digest := sha256.Sum256(src)
	if _, err := a.db.Exec("insert into outlines values (?, ?)", digest[:], `[{"Name":"Pair","Kind":"struct","Line":2}]`); err != nil {
		t.Fatal(err)
	}
	want := []symbol{{Name: "Pair", Kind: "struct", Line: 2, Column: 6}, {Name: "Read", Kind: "method", Receiver: "Pair", Line: 3, Column: 21}}
	for _, file := range []string{"first.go", "second.go"} {
		if got := a.outline(file, src); !slices.Equal(got, want) {
			t.Fatal(got)
		}
	}
	var count int
	if err := a.db.QueryRow("select count(*) from outlines").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if got := a.outline("first.go", []byte("package p\nconst Updated=1")); !slices.Equal(got, []symbol{{Name: "Updated", Kind: "const", Line: 2, Column: 7}}) {
		t.Fatal(got)
	}
	if got := a.outline("first.txt", src); len(got) != 0 {
		t.Fatal(got)
	}
}

func TestTextLimits(t *testing.T) {
	_, rs := fixture(t)
	r := rs[2]
	const name = "edge.txt"
	put(t, r.dir+"/"+name, strings.Repeat("a", maxFile))
	if b, err := r.read(name); err != nil || len(b) != maxFile {
		t.Fatal(len(b), err)
	}
	for _, invalid := range []string{strings.Repeat("a", maxFile+1), "a\x00b", "\xff"} {
		put(t, r.dir+"/"+name, invalid)
		if _, err := r.read(name); err != badFile {
			t.Fatalf("len=%d: %v", len(invalid), err)
		}
	}
}

func TestWorkspaceIsolation(t *testing.T) {
	a, _ := fixture(t)
	ws := url.QueryEscape(filepath.Base(a.root)) + "&worktree=" + url.QueryEscape("当前 需求")
	for _, route := range []string{
		"file?repo=common&path=main.go",
		"tree?repo=common&ws=" + ws,
		"search?repo=common&all=1&mode=text&q=Outside&ws=" + ws,
		"file?repo=common&path=main.go&ws=" + ws,
		"changes?repo=common&view=branch&ws=" + ws,
		"diff?repo=common&path=main.go&ws=" + ws,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "http://localhost/api/"+route, nil)
		req.Header.Set("X-Reader", "1")
		a.handler().ServeHTTP(w, req)
		if w.Code != 400 {
			t.Error(route, w.Code)
		}
	}
}
