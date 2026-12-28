package main

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
)

// Code APIs accept only named workspaces. Directory browsing is confined to root.
type catalog struct {
	root   string
	layout string
	saved  *workspaceStore
}

type workspace struct {
	Name, Path, Layout string
	dir                string
}

func newCatalog(root, layout string) (catalog, error) {
	dir, err := filepath.Abs(root)
	if err != nil || !isDir(dir) {
		return catalog{}, errors.New("请通过 -root 指定可读目录")
	}
	if layout == "auto" {
		layout = detectLayout(dir)
		if layout == "group" {
			layout = "manual"
		}
	}
	switch layout {
	case "services":
		if !isDir(filepath.Join(dir, "services")) {
			return catalog{}, errors.New("缺少 services 目录")
		}
	case "folders", "project", "manual":
	default:
		return catalog{}, errors.New("未知目录布局，请使用 auto、manual、project、folders 或 services")
	}
	return catalog{root: dir, layout: layout}, nil
}

func project(dir string) bool {
	for _, name := range []string{".git", "go.mod", "package.json", "Cargo.toml", "pyproject.toml"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	return false
}

func detectLayout(dir string) string {
	if isDir(filepath.Join(dir, "services")) && (isDir(filepath.Join(dir, "worktrees")) || !project(dir)) {
		return "services"
	}
	if project(dir) {
		return "project"
	}
	return "group"
}

func (c catalog) space(name, rel, layout string) (workspace, error) {
	dir, err := c.directory(rel)
	if err != nil {
		return workspace{}, err
	}
	if layout == "" {
		layout = detectLayout(dir)
	}
	return workspace{Name: name, Path: rel, Layout: layout, dir: dir}, nil
}

func (c catalog) lookup(name string) (workspace, error) {
	if name == "" {
		return workspace{}, badPath
	}
	switch c.layout {
	case "folders":
		if visible(name) {
			if ws, err := c.space(name, name, ""); err == nil {
				return ws, nil
			}
		}
	case "services", "project":
		if name == filepath.Base(c.root) {
			return c.space(name, ".", c.layout)
		}
	}
	if c.saved != nil {
		if rel, ok := c.saved.lookup(name); ok {
			return c.space(name, rel, "")
		}
	}
	return workspace{}, badPath
}

func (c catalog) spaces() []workspace {
	out := []workspace{}
	if c.layout == "folders" {
		items, _ := os.ReadDir(c.root)
		for _, item := range items {
			if item.IsDir() && visible(item.Name()) {
				if ws, err := c.space(item.Name(), item.Name(), ""); err == nil {
					out = append(out, ws)
				}
			}
		}
	} else if c.layout != "manual" {
		if ws, err := c.lookup(filepath.Base(c.root)); err == nil {
			out = append(out, ws)
		}
	}
	if c.saved != nil {
		for _, entry := range c.saved.entries() {
			if ws, err := c.space(entry.Name, entry.Path, ""); err == nil {
				out = append(out, ws)
			}
		}
	}
	return out
}

func (c catalog) legacy(ws string) (workspace, string, error) {
	var project workspace
	for _, space := range c.spaces() {
		if space.Layout != "services" {
			continue
		}
		if project.Name != "" {
			return workspace{}, "", badPath
		}
		project = space
	}
	if project.Name == "" {
		return workspace{}, "", badPath
	}
	if ws == "services" {
		ws = ""
	}
	return project, ws, nil
}

func (w workspace) worktrees() []string {
	if w.Layout != "services" {
		return nil
	}
	root := filepath.Join(w.dir, "worktrees")
	names := []string{}
	if isDir(root) {
		items, _ := os.ReadDir(root)
		for _, e := range items {
			if e.IsDir() && visible(e.Name()) {
				names = append(names, e.Name())
			}
		}
	}
	return names
}

func (w workspace) repos(worktree, only string) ([]repo, error) {
	if !isDir(w.dir) || only != "" && !visible(only) {
		return nil, badPath
	}
	dir := w.dir
	if worktree != "" {
		parent := filepath.Join(dir, "worktrees")
		dir = filepath.Join(parent, worktree)
		if w.Layout != "services" || !visible(worktree) || !isDir(parent) || !isDir(dir) {
			return nil, badPath
		}
	}
	found := map[string]repo{}
	add := func(name, dir string) {
		_, err := os.Lstat(filepath.Join(dir, ".git"))
		found[name] = repo{Name: name, Git: err == nil, dir: dir, root: w.dir}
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
	case w.Layout == "services" && worktree == "":
		scan(filepath.Join(dir, "services"), false, only)
	case w.Layout == "services" && isDir(filepath.Join(dir, "services")):
		scan(dir, true, only)
		scan(filepath.Join(dir, "services"), false, only)
	case w.Layout == "project" || project(dir):
		add(filepath.Base(dir), dir)
	default:
		// Determine grouping independently of the requested repository.
		scan(dir, true, "")
		if len(found) == 0 {
			add(filepath.Base(dir), dir)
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
