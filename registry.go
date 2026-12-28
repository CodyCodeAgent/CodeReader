package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// Only names and relative paths are persisted. Each configured root has its
// own catalog, so changing -root cannot silently remap existing workspaces.
type registration struct {
	Name string
	Path string
}

type workspaceStore struct {
	mu   sync.RWMutex
	file string
	list []registration
}

func openStore(root string) (*workspaceStore, error) {
	config, err := os.UserConfigDir()
	if err != nil {
		return nil, err
	}
	key := sha256.Sum256([]byte(root))
	file := filepath.Join(config, "code-reader", fmt.Sprintf("workspaces-%x.json", key[:12]))
	s := &workspaceStore{file: file}
	data, err := os.ReadFile(file)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(data, &s.list); err != nil {
		return nil, fmt.Errorf("读取工作区配置 %s 失败: %w", file, err)
	}
	return s, nil
}

func (s *workspaceStore) entries() []registration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return slices.Clone(s.list)
}

func (s *workspaceStore) lookup(name string) (string, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, e := range s.list {
		if e.Name == name {
			return e.Path, true
		}
	}
	return "", false
}

func (s *workspaceStore) add(item registration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range s.list {
		if strings.EqualFold(e.Name, item.Name) {
			return errors.New("该工作区名称已存在")
		}
		if e.Path == item.Path {
			return errors.New("该目录已经添加为工作区")
		}
	}
	next := append(s.list, item)
	if err := s.save(next); err != nil {
		return errors.New("无法写入工作区配置，请检查配置目录权限")
	}
	s.list = next
	return nil
}

func (s *workspaceStore) save(items []registration) error {
	dir := filepath.Dir(s.file)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".workspaces-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	enc := json.NewEncoder(tmp)
	enc.SetIndent("", "  ")
	err = enc.Encode(items)
	closeErr := tmp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(tmp.Name(), s.file)
}

func browsable(name string) bool { return name == "worktrees" || visible(name) }

// Validate every component again when opening a saved workspace. A directory
// may have been moved or replaced with a symlink since registration.
func (c catalog) directory(rel string) (string, error) {
	dir := c.root
	if !isDir(dir) {
		return "", badPath
	}
	if rel == "." {
		return dir, nil
	}
	for _, part := range strings.Split(rel, "/") {
		if !browsable(part) {
			return "", badPath
		}
		dir = filepath.Join(dir, part)
		if !isDir(dir) {
			return "", badPath
		}
	}
	return dir, nil
}

type directoryList struct {
	Root string
	Dirs []string
}

func (c catalog) directories(rel string) (directoryList, error) {
	dir, err := c.directory(rel)
	if err != nil {
		return directoryList{}, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return directoryList{}, badPath
	}
	out := directoryList{Root: c.root, Dirs: []string{}}
	for _, e := range entries {
		if e.IsDir() && browsable(e.Name()) {
			out.Dirs = append(out.Dirs, e.Name())
		}
	}
	return out, nil
}

func (c catalog) register(item registration) (workspace, error) {
	item.Name = strings.TrimSpace(item.Name)
	if !visible(item.Name) || strings.IndexFunc(item.Name, unicode.IsControl) >= 0 || utf8.RuneCountInString(item.Name) > 80 {
		return workspace{}, errors.New("请输入 1 至 80 个字符的有效工作区名称，不含路径分隔符")
	}
	ws, err := c.space(item.Name, item.Path, "")
	if err != nil {
		return workspace{}, err
	}
	if c.saved == nil {
		return workspace{}, errors.New("工作区配置不可用")
	}
	for _, e := range c.spaces() {
		if strings.EqualFold(e.Name, item.Name) {
			return workspace{}, errors.New("该工作区名称已存在")
		}
		if e.dir == ws.dir {
			return workspace{}, errors.New("该目录已经添加为工作区")
		}
	}
	if err := c.saved.add(item); err != nil {
		return workspace{}, err
	}
	return ws, nil
}
