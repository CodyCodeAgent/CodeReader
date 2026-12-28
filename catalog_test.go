package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestCatalogLayouts(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "demo")
	put(t, dir+"/go.mod", "module demo")
	put(t, dir+"/main.go", "package main\nfunc Unique(){}")
	put(t, root+"/pair/a/package.json", "{}")
	put(t, root+"/pair/b/Cargo.toml", "")
	put(t, root+"/plain/index.html", "<title>demo</title>")
	put(t, root+"/.hidden/readme.md", "hidden")
	if err := os.Symlink(dir, root+"/link"); err != nil {
		t.Fatal(err)
	}
	c, err := newCatalog(root, "folders")
	if err != nil || c.layout != "folders" {
		t.Fatal(c, err)
	}
	if got := c.spaces(); len(got) != 3 || got[0].Name != "demo" || got[1].Name != "pair" || got[2].Name != "plain" {
		t.Fatal(got)
	}
	for ws, want := range map[string][]string{"pair": {"a", "b"}, "demo": {"demo"}, "plain": {"plain"}} {
		repos, err := c.repos(ws, "", "")
		if err != nil || len(repos) != len(want) {
			t.Fatal(ws, repos, err)
		}
		for i, name := range want {
			one, err := c.repos(ws, "", name)
			if err != nil || len(one) != 1 || one[0] != repos[i] || one[0].Name != name {
				t.Fatal(ws, name, one, err)
			}
		}
	}
	if rs, err := c.repos("pair", "", "pair"); err != nil || len(rs) != 0 {
		t.Fatal("unlisted parent accessible", rs, err)
	}
	for _, ws := range []string{"", ".", "..", "link", ".hidden", "pair/a", "/etc"} {
		if _, err := c.repos(ws, "", ""); err == nil {
			t.Error(ws)
		}
	}
	for _, layout := range []string{"services", "invalid"} {
		if _, err := newCatalog(dir, layout); err == nil {
			t.Error(layout)
		}
	}
	c, err = newCatalog(dir, "auto")
	if err != nil || c.layout != "project" || len(c.spaces()) != 1 || c.spaces()[0].Name != "demo" {
		t.Fatal(c, err)
	}
	if _, err := c.repos("pair", "", ""); err == nil {
		t.Error("unlisted workspace")
	}
	rs, err := c.repos("demo", "", "demo")
	if err != nil || len(rs) != 1 || rs[0].dir != dir {
		t.Fatal(rs, err)
	}
	rg, err := exec.LookPath("rg")
	if err != nil {
		t.Fatal(err)
	}
	a := app{catalog: c, rg: rg}
	for _, mode := range []string{"file", "text", "symbol"} {
		q := "Unique"
		if mode == "file" {
			q = "main.go"
		}
		got, err := a.find(context.Background(), search{Repos: rs, Current: rs[0], Mode: mode, Q: q})
		if err != nil || len(got.Items) != 1 || got.Items[0].Path != "main.go" {
			t.Fatal(mode, got, err)
		}
	}
}

func TestServiceCatalog(t *testing.T) {
	a, _ := fixture(t)
	c, err := newCatalog(a.root, "auto")
	if err != nil || c.layout != "services" {
		t.Fatal(c, err)
	}
	if spaces := c.spaces(); len(spaces) != 1 || !slices.Contains(spaces[0].worktrees(), "当前 需求") {
		t.Fatal(spaces)
	}
	// The selected checkout must not silently inherit repositories from the baseline.
	repos, err := c.spaces()[0].repos("当前 需求", "common")
	if err != nil || len(repos) != 0 {
		t.Fatal(repos, err)
	}
	rs, err := c.spaces()[0].repos("当前 需求", "")
	if err != nil || len(rs) != 3 {
		t.Fatal(rs, err)
	}
	got, err := a.find(context.Background(), search{Mode: "text", Q: "Outside", Current: rs[2], Repos: rs})
	if err != nil || len(got.Items) != 0 {
		t.Fatal(got, err)
	}
}

func TestOneWorkspaceForEntireCheckout(t *testing.T) {
	root := t.TempDir()
	put(t, root+"/services/demo/main.go", "package baseline")
	put(t, root+"/worktrees/feature/services/demo/main.go", "package feature")
	c, err := newCatalog(root, "auto")
	if err != nil {
		t.Fatal(err)
	}
	if spaces := c.spaces(); len(spaces) != 1 || spaces[0].Name != filepath.Base(root) {
		t.Fatalf("expected only the project root, got %v", spaces)
	}
}

func (c catalog) repos(name, worktree, only string) ([]repo, error) {
	w, err := c.lookup(name)
	if err != nil {
		return nil, err
	}
	return w.repos(worktree, only)
}
