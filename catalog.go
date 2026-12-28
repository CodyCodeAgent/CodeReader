package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// A workspace is identified by a name, never by a path supplied by the browser.
type catalog struct {
	root   string
	layout string
}

type workspace struct {
	Name, Path string
}

func newCatalog(root, layout string) (catalog, error) {
	dir, err := filepath.Abs(root)
	if err != nil || !isDir(dir) {
		return catalog{}, errors.New("请通过 -root 指定可读目录")
	}
	if layout == "auto" {
		switch {
		case isDir(filepath.Join(dir, "services")) && (isDir(filepath.Join(dir, "worktrees")) || !project(dir)):
			layout = "services"
		case project(dir):
			layout = "project"
		default:
			layout = "folders"
		}
	}
	switch layout {
	case "services":
		if !isDir(filepath.Join(dir, "services")) {
			return catalog{}, errors.New("缺少 services 目录")
		}
	case "folders", "project":
	default:
		return catalog{}, errors.New("未知目录布局，请使用 auto、project、folders 或 services")
	}
	return catalog{dir, layout}, nil
}

func project(dir string) bool {
	for _, name := range []string{".git", "go.mod", "package.json", "Cargo.toml", "pyproject.toml"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func (c catalog) parent() string {
	if c.layout == "services" {
		return filepath.Join(c.root, "worktrees")
	}
	return c.root
}

func (c catalog) spaces() []workspace {
	if c.layout == "project" {
		return []workspace{{filepath.Base(c.root), "."}}
	}
	spaces := []workspace{}
	if c.layout == "services" {
		spaces = append(spaces, workspace{"services", "services"})
	}
	parent := c.parent()
	if isDir(parent) {
		items, _ := os.ReadDir(parent)
		for _, item := range items {
			if !item.IsDir() || !visible(item.Name()) || c.layout == "services" && item.Name() == "services" {
				continue
			}
			rel, _ := filepath.Rel(c.root, filepath.Join(parent, item.Name()))
			spaces = append(spaces, workspace{item.Name(), rel})
		}
	}
	return spaces
}

func (c catalog) repos(ws, only string) ([]repo, error) {
	if ws == "" || (only != "" && !visible(only)) {
		return nil, badPath
	}
	found := map[string]repo{}
	add := func(name, dir string) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		found[name] = repo{Name: name, Git: err == nil, dir: dir}
	}
	// Empty submodule placeholders must not turn into browsable repositories.
	scan := func(parent string, projectsOnly bool, filter string) {
		if !isDir(parent) {
			return
		}
		names := []string{filter}
		if filter == "" {
			names = nil
			items, _ := os.ReadDir(parent)
			for _, e := range items {
				if e.IsDir() {
					names = append(names, e.Name())
				}
			}
		}
		for _, name := range names {
			dir := filepath.Join(parent, name)
			if !visible(name) || !isDir(dir) {
				continue
			}
			if projectsOnly {
				if name == "services" || !project(dir) {
					continue
				}
			} else {
				f, err := os.Open(dir)
				if err != nil {
					continue
				}
				_, err = f.Readdirnames(1)
				f.Close()
				if err != nil {
					continue
				}
			}
			add(name, dir)
		}
	}
	switch {
	case c.layout == "project":
		if ws != filepath.Base(c.root) || !isDir(c.root) {
			return nil, badPath
		}
		add(ws, c.root)
	case c.layout == "services" && ws == "services":
		scan(filepath.Join(c.root, "services"), false, only)
	default:
		parent := c.parent()
		dir := filepath.Join(parent, ws)
		if !visible(ws) || !isDir(parent) || !isDir(dir) {
			return nil, badPath
		}
		services := filepath.Join(dir, "services")
		if isDir(services) && (c.layout == "services" || !project(dir)) {
			scan(dir, true, only)
			scan(services, false, only)
		} else if project(dir) {
			add(ws, dir)
		} else {
			// A directory can group multiple sibling projects. Determine this
			// independently of 'only' so a filtered request cannot change roots.
			scan(dir, true, "")
			if len(found) == 0 {
				add(ws, dir)
			}
		}
	}
	out := []repo{}
	for _, r := range found {
		if only == "" || r.Name == only {
			out = append(out, r)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
