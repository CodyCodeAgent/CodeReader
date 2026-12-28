package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func TestWorkspaceRegistration(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	put(t, root+"/group/shop/main.go", "package shop")
	put(t, root+"/.hidden/file.go", "package skip")
	put(t, root+"/single.go", "package skip")
	if err := os.Symlink(t.TempDir(), root+"/alias"); err != nil {
		t.Fatal(err)
	}
	c, err := newCatalog(root, "manual")
	if err != nil {
		t.Fatal(err)
	}
	c.saved, err = openStore(c.root)
	if err != nil {
		t.Fatal(err)
	}
	a := app{catalog: c, workers: make(chan struct{}, 2)}
	h := a.handler()
	call := func(method, path, origin, body string, code int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://localhost/api/"+path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Reader", "1")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != code {
			t.Fatalf("%s %s status %d: %s", method, path, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	const from = "http://localhost"
	var dirs directoryList
	if err := json.Unmarshal([]byte(call("GET", "directories?path=.", from, "", 200)), &dirs); err != nil || !slices.Equal(dirs.Dirs, []string{"group"}) {
		t.Fatal(dirs, err)
	}
	call("GET", "directories?path=alias", from, "", 400)
	call("GET", "directories?path=..", from, "", 400)
	call("GET", "file?ws=group&repo=shop&path=main.go", from, "", 400)
	const data = `{"Name":"Demo","Path":"group/shop"}`
	call("POST", "workspace", "http://external.invalid", data, 403)
	call("POST", "file", from, data, 405)
	for _, invalid := range []string{`{"Name":"  ","Path":"group"}`, `{"Name":"..","Path":"group"}`, `{"Name":"test","Path":"group/../group"}`, `{"Name":"test","Path":"alias"}`, `{"Name":"test","Path":"/etc"}`, `{"Name":"test","Path":"single.go"}`, strings.Repeat("a", 9000)} {
		call("POST", "workspace", from, invalid, 400)
	}
	if len(c.spaces()) != 0 {
		t.Fatal("invalid request created a workspace")
	}
	call("POST", "workspace", from, data, 200)
	call("POST", "workspace", from, `{"Name":"demo","Path":"group"}`, 400)
	call("POST", "workspace", from, `{"Name":"Other","Path":"group/shop"}`, 400)
	if got := call("GET", "file?ws=Demo&repo=shop&path=main.go", from, "", 200); !strings.Contains(got, "package shop") {
		t.Fatal(got)
	}
	call("GET", "file?ws=Demo&repo=shop&worktree=other&path=main.go", from, "", 400)
	info, err := os.Stat(c.saved.file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal(info, err)
	}
	c.saved, err = openStore(c.root)
	if err != nil {
		t.Fatal(err)
	}
	if spaces := c.spaces(); len(spaces) != 1 || spaces[0].Name != "Demo" || spaces[0].Path != "group/shop" {
		t.Fatal(spaces)
	}
	other, err := openStore(t.TempDir())
	if err != nil || len(other.entries()) != 0 {
		t.Fatal(other, err)
	}
	if err := os.Rename(root+"/group", root+"/moved"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(root+"/moved", root+"/group"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.lookup("Demo"); err == nil {
		t.Fatal("saved path followed a symlink")
	}
}

func TestConcurrentWorkspaceCreation(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	root := t.TempDir()
	put(t, filepath.Join(root, "example", "main.go"), "package example")
	c, err := newCatalog(root, "manual")
	if err != nil {
		t.Fatal(err)
	}
	c.saved, err = openStore(root)
	if err != nil {
		t.Fatal(err)
	}
	var group sync.WaitGroup
	for i := 0; i < 8; i++ {
		group.Add(1)
		go func() {
			defer group.Done()
			c.register(registration{Name: "Example", Path: "example"})
			c.spaces()
		}()
	}
	group.Wait()
	if len(c.spaces()) != 1 {
		t.Fatal(c.spaces())
	}
}
