package main

import (
	"context"
	"errors"
	"go/build"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
)

type goSources struct{ cache, std string }

// Ask the local toolchain for directories once, without running in a project,
// loading a module graph or selecting a different toolchain.
func localGoSources() goSources {
	cache, root := os.Getenv("GOMODCACHE"), os.Getenv("GOROOT")
	if cache == "" || root == "" {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, "go", "env", "GOMODCACHE", "GOROOT")
		cmd.Dir = string(filepath.Separator)
		cmd.Env = append(os.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off")
		if out, err := cmd.Output(); err == nil {
			if paths := strings.Split(strings.TrimSpace(string(out)), "\n"); len(paths) == 2 {
				cache, root = strings.TrimSpace(paths[0]), strings.TrimSpace(paths[1])
			}
		}
	}
	if dirs := filepath.SplitList(build.Default.GOPATH); cache == "" && len(dirs) > 0 {
		cache = filepath.Join(dirs[0], "pkg", "mod")
	}
	if root == "" {
		root = build.Default.GOROOT
	}
	if root != "" {
		root = filepath.Join(root, "src")
	}
	return goSources{cache, root}
}

var missingDep = errors.New("未找到依赖源码，请检查当前仓库的 go.mod、vendor 或开发机的 Go 模块缓存")

// Resolve only a package within a trusted source root. Never accept a module
// version, absolute directory or arbitrary relative file path from the client.
func packageRoot(r repo, root, rel string) (repo, bool) {
	if !filepath.IsAbs(root) || !filepath.IsLocal(rel) {
		return repo{}, false
	}
	for _, part := range strings.Split(filepath.Clean(rel), string(filepath.Separator)) {
		if part == "" || strings.HasPrefix(part, ".") {
			return repo{}, false
		}
		root = filepath.Join(root, part)
		if !isDir(root) {
			return repo{}, false
		}
	}
	return repo{Name: r.Name, dir: root, root: root}, true
}

func (g goSources) dependency(r repo, pkg string) (repo, string, error) {
	if !validPath(pkg) || module.CheckImportPath(pkg) != nil {
		return repo{}, "", badPath
	}
	first, _, _ := strings.Cut(pkg, "/")
	if !strings.Contains(first, ".") {
		if dep, ok := packageRoot(r, g.std, pkg); ok {
			return dep, "Go 标准库", nil
		}
	}
	if dep, ok := packageRoot(r, r.dir, "vendor/"+pkg); ok {
		return dep, "vendor", nil
	}
	data, err := r.read("go.mod")
	if err != nil {
		return repo{}, "", missingDep
	}
	mod, err := modfile.Parse("go.mod", data, nil)
	if err != nil {
		return repo{}, "", errors.New("无法解析当前仓库的 go.mod")
	}
	var required module.Version
	for _, req := range mod.Require {
		name := req.Mod.Path
		if (name == pkg || strings.HasPrefix(pkg, name+"/")) && len(name) > len(required.Path) {
			required = req.Mod
		}
	}
	if required.Path == "" {
		return repo{}, "", missingDep
	}
	target := required
	for _, rep := range mod.Replace {
		if rep.Old.Path != required.Path {
			continue
		}
		if rep.Old.Version == "" {
			target = rep.New
		}
		if rep.Old.Version == required.Version {
			target = rep.New
			break
		}
	}
	suffix := strings.TrimPrefix(pkg, required.Path)
	if target.Version == "" {
		// A local replacement cannot extend the checkout's read boundary.
		if filepath.IsLocal(target.Path) {
			folder := filepath.Clean(target.Path + suffix)
			if validPath(folder) {
				if dep, ok := packageRoot(r, r.dir, folder); ok {
					return dep, "本地 replace", nil
				}
			}
		}
		return repo{}, "", missingDep
	}
	name, err := module.EscapePath(target.Path)
	version, verr := module.EscapeVersion(target.Version)
	if err != nil || verr != nil || module.Check(target.Path, target.Version) != nil {
		return repo{}, "", badPath
	}
	dep, ok := packageRoot(r, g.cache, name+"@"+version+suffix)
	if !ok {
		return repo{}, "", errors.New("开发机未缓存 " + target.Path + "@" + target.Version + " 的对应包源码")
	}
	return dep, target.Path + "@" + target.Version, nil
}

func (g goSources) fileRepo(r repo, pkg, path string) (repo, string, error) {
	if pkg == "" {
		return r, "", nil
	}
	if filepath.Base(path) != path || !strings.HasSuffix(path, ".go") {
		return repo{}, "", badPath
	}
	return g.dependency(r, pkg)
}
