package main

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGeneratedDeclaration(t *testing.T) {
	a, repos := fixture(t)
	r := repos[2]
	put(t, r.dir+"/main.go", "package shop\nimport client \"demo/shop/kitex_gen/api\"\nvar x *client.Response\n")
	put(t, r.dir+"/.gitignore", "kitex_gen/\n")
	const path = "kitex_gen/api/schema.pb.go"
	put(t, r.dir+"/"+path, "package api\n/*"+strings.Repeat(" ", maxFile)+"*/\ntype Response struct{}\n")
	s := search{Mode: "definition", Q: "Response", Current: r, Repos: repos, Path: "main.go", Line: 3}
	got, err := a.find(context.Background(), s)
	if err != nil || len(got.Items) != 1 || got.Items[0].Path != path || got.Items[0].Line != 3 {
		t.Fatal(got, err)
	}
	s.Mode = "symbol"
	if got, err := a.find(context.Background(), s); err != nil || len(got.Items) != 0 {
		t.Fatal(got, err)
	}
}

func TestDependencyNavigation(t *testing.T) {
	a, repos := fixture(t)
	r := repos[2]
	a.goSources = goSources{cache: t.TempDir(), std: t.TempDir()}
	put(t, r.dir+"/go.mod", `module demo/shop
require (
 example.org/Foo v1.0.0
 example.org/Foo/sub v1.2.0
 example.org/other v1.0.0
 example.org/absent v0.1.0
 example.org/unsafe v1.0.0
)
replace example.org/Foo/sub => other.org/bar v1.3.0
replace example.org/other => ./internal/other
replace example.org/unsafe => ../shared
`)
	put(t, r.dir+"/main.go", `package shop
import (
 "context"
 alias "example.org/Foo/sub/api"
)
func Load(ctx context.Context) { alias.Fetch() }
`)
	put(t, a.std+"/context/context.go", "package context\ntype Context interface{}")
	put(t, a.cache+"/example.org/!foo@v1.0.0/foo.go", "package foo\nfunc Run(){}")
	put(t, a.cache+"/other.org/bar@v1.3.0/api/client.go", `package api
func Fetch(){ helper() }
func helper(){}
func (s Service) Fetch(){}
`)
	put(t, a.cache+"/example.org/absent@v0.2.0/other.go", "package other")
	put(t, r.dir+"/internal/other/data.go", "package other")
	put(t, r.dir+"/vendor/demo.org/pkg/x.go", "package pkg")
	if err := os.Symlink(r.dir, a.cache+"/example.org/!foo@v1.0.0/link"); err != nil {
		t.Fatal(err)
	}
	const dep = "example.org/Foo/sub/api"
	s := search{Mode: "definition", Q: "Fetch", Line: 6, Current: r, Repos: repos, Path: "main.go"}
	for _, tc := range []struct {
		q, path, from, want, filename string
		line                          int
	}{
		{"Fetch", "main.go", "", dep, "client.go", 6},
		{"Context", "main.go", "", "context", "context.go", 6},
		{"helper", "client.go", dep, dep, "client.go", 2},
	} {
		s.Q, s.Path, s.Dep, s.Line = tc.q, tc.path, tc.from, tc.line
		got, err := a.find(context.Background(), s)
		if err != nil || len(got.Items) != 1 || got.Items[0].Path != tc.filename || got.Items[0].Dep != tc.want || got.Items[0].Receiver != "" {
			t.Fatal(tc, got, err)
		}
	}
	for _, tc := range []struct {
		pkg, file string
		ok        bool
	}{
		{dep, "client.go", true},
		{"demo.org/pkg", "x.go", true},
		{"example.org/Foo", "foo.go", true},
		{"example.org/other", "data.go", true},
		{"example.org/unsafe", "main.go", false},
		{"example.org/absent", "other.go", false},
		{"example.org/Foo/link", "main.go", false},
		{"example.org/Foo@v1.0.0", "foo.go", false},
		{"example.org/Foo/../foo", "foo.go", false},
		{dep, "../client.go", false},
		{dep, "go.mod", false},
		{dep, "sub/file.go", false},
	} {
		q := url.Values{"ws": {filepath.Base(a.root)}, "worktree": {"当前 需求"}, "repo": {"shop"}, "dep": {tc.pkg}, "path": {tc.file}}
		req := httptest.NewRequest("GET", "http://localhost/api/file?"+q.Encode(), nil)
		req.Header.Set("X-Reader", "1")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, req)
		if (w.Code == 200) != tc.ok {
			t.Fatal(tc, w.Code, w.Body.String())
		}
		if tc.ok {
			var doc struct{ Source, Origin string }
			if json.Unmarshal(w.Body.Bytes(), &doc) != nil || doc.Origin == "" || !strings.Contains(doc.Source, "package ") {
				t.Fatal(doc)
			}
		}
	}
}
