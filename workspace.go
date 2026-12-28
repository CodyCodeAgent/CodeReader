package main

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"
)

const maxFile = 4 << 20
const maxGoFile = 16 << 20

var (
	badPath    = errors.New("路径不可用或文件已移除")
	badFile    = errors.New("仅支持 4 MiB 以内的 UTF-8 文本")
	extensions = "go,mod,sum,work,thrift,proto,sql,py,js,jsx,ts,tsx,mjs,cjs,vue,svelte,css,scss,less,html,xml,md,mdx,txt,yaml,yml,toml,json,jsonc,ini,conf,sh,bash,zsh,rs,java,kt,c,cc,cpp,h,hpp,rb,php,swift,lua,graphql,gradle,properties,scala"
	special    = "Makefile,Dockerfile,Jenkinsfile,BUILD"
	skipDirs   = "node_modules,vendor,dist,output,target,__pycache__,worktrees"
)

type repo struct {
	Name      string
	Git       bool
	dir, root string
}

type entry struct {
	Name string
	Dir  bool
}

func contains(csv, s string) bool {
	return s != "" && !strings.Contains(s, ",") && strings.Contains(","+csv+",", ","+s+",")
}
func visible(name string) bool {
	return name != "" && !strings.HasPrefix(name, ".") && !strings.ContainsAny(name, "/\\\x00\r\n") && !contains(skipDirs, name)
}
func source(name string) bool {
	b := filepath.Base(name)
	return visible(b) && (contains(special, b) || contains(extensions, strings.TrimPrefix(strings.ToLower(filepath.Ext(b)), ".")))
}
func isDir(p string) bool {
	info, err := os.Lstat(p)
	return err == nil && info.IsDir()
}

func validPath(file string) bool {
	if !fs.ValidPath(file) {
		return false
	}
	for _, part := range strings.Split(file, "/") {
		if !visible(part) {
			return false
		}
	}
	return true
}

func validSourcePath(path string) bool { return validPath(path) && source(path) }

func (r repo) open(path string, dir bool) (*os.File, error) {
	if path == "" && dir {
		path = "."
	} else if (dir && !validPath(path)) || (!dir && !validSourcePath(path)) {
		return nil, badPath
	}
	root, err := os.OpenRoot(r.dir)
	if err != nil {
		return nil, badPath
	}
	defer root.Close()
	var p string
	for _, part := range strings.Split(path, "/") {
		p = filepath.Join(p, part)
		s, err := root.Lstat(p)
		if err != nil || (!s.IsDir() && !s.Mode().IsRegular()) || (p == path && s.IsDir() != dir) {
			return nil, badPath
		}
	}
	f, err := root.Open(path)
	if err != nil {
		return nil, badPath
	}
	return f, nil
}

func (r repo) tree(path string) ([]entry, error) {
	d, err := r.open(path, true)
	if err != nil {
		return nil, err
	}
	defer d.Close()
	entries, err := d.ReadDir(-1)
	if err != nil {
		return nil, badPath
	}
	list := []entry{}
	for _, e := range entries {
		if visible(e.Name()) && (e.IsDir() || (e.Type().IsRegular() && source(e.Name()))) {
			list = append(list, entry{e.Name(), e.IsDir()})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Dir != list[j].Dir {
			return list[i].Dir
		}
		return list[i].Name < list[j].Name
	})
	return list, nil
}
func (r repo) read(path string) ([]byte, error) {
	f, err := r.open(path, false)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	limit := maxFile
	if strings.HasSuffix(path, ".go") {
		limit = maxGoFile
	}
	b, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if len(b) > limit && limit == maxGoFile {
		return nil, errors.New("Go 源码超过 16 MiB 限制")
	}
	if err != nil || len(b) > limit || !utf8.Valid(b) || bytes.IndexByte(b, 0) >= 0 {
		return nil, badFile
	}
	return b, nil
}
