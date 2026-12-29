package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"unicode/utf8"
)

func (r repo) git(ctx context.Context, args ...string) (string, error) {
	if _, err := os.Lstat(filepath.Join(r.dir, ".git")); err != nil {
		return "", errors.New("当前目录没有独立 Git 仓库")
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"--no-optional-locks", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "core.quotePath=false"}, args...)...)
	cmd.Dir = r.dir
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return "", errors.New("无法启动 Git")
	}
	b, err := io.ReadAll(io.LimitReader(out, maxFile+1))
	if err != nil || len(b) > maxFile {
		cancel()
		cmd.Wait()
		return "", badFile
	}
	if cmd.Wait() != nil {
		return "", errors.New("当前仓库无法读取 Git 信息")
	}
	return string(b), nil
}

func (r repo) changes(ctx context.Context) ([]hit, error) {
	raw, err := r.git(ctx, "-c", "status.renames=false", "status", "--porcelain=v1", "--ignore-submodules=all", "-z", "-uall")
	if err != nil {
		return nil, err
	}
	items := []hit{}
	for _, part := range strings.Split(raw, "\x00") {
		if len(part) < 4 {
			continue
		}
		path := part[3:]
		if !validSourcePath(path) {
			continue
		}
		items = append(items, hit{Repo: r.Name, Path: path, Text: strings.TrimSpace(part[:2])})
	}
	return items, nil
}

func (r repo) newFileStats(path string, budget *int64) *lineStats {
	f, err := r.open(path, false)
	if err != nil {
		return nil
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.Size() > *budget || info.Size() > maxFile {
		return nil
	}
	data, err := io.ReadAll(io.LimitReader(f, info.Size()+1))
	*budget -= int64(len(data))
	if err != nil || int64(len(data)) != info.Size() {
		return nil
	}
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return &lineStats{Binary: true}
	}
	added := bytes.Count(data, []byte{'\n'})
	if len(data) > 0 && data[len(data)-1] != '\n' {
		added++
	}
	return &lineStats{Added: added}
}

func (r repo) diff(ctx context.Context, path string) (string, error) {
	if !validSourcePath(path) {
		return "", badPath
	}
	out, err := r.git(ctx, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--no-color", "HEAD", "--", path)
	if out != "" {
		return out, err
	}
	// In a new repository HEAD may not exist yet. Only render a new
	// file when git confirms this exact path is untracked or added.
	status, statusErr := r.git(ctx, "-c", "status.renames=false", "status", "--porcelain=v1", "-z", "-uall", "--", path)
	if statusErr != nil {
		return "", statusErr
	}
	if len(status) < 4 || status[3:] != path+"\x00" || (status[:2] != "??" && status[0] != 'A') {
		if err != nil {
			return "", err
		}
		return "此文件与 HEAD 一致", nil
	}
	b, err := r.read(path)
	if err != nil {
		return "", err
	}
	if len(b) == 0 {
		return "新增空文件", nil
	}
	text := strings.TrimSuffix(string(b), "\n")
	header := "--- /dev/null\n+++ b/" + path + "\n@@ -0,0 +1," + strconv.Itoa(strings.Count(text, "\n")+1) + " @@\n"
	return header + "+" + strings.ReplaceAll(text, "\n", "\n+"), nil
}

// Use the same resolved commits as the patch. A blank Head denotes the
// worktree, which must go through the usual source and symlink checks.
type versions struct {
	Before, After string
	Base          string
}

type diffDocument struct {
	Source, Branch, Base string
	Pair                 *versions `json:",omitempty"`
}

func (r repo) diffVersions(ctx context.Context, path, patch string, rev review) diffDocument {
	doc := diffDocument{Source: patch}
	header, _, ok := strings.Cut(patch, "\n@@ -")
	if !ok || !validSourcePath(path) {
		return doc
	}
	// A small patch may describe a file too large to display in full.
	// Keep the original unified patch usable if either blob is unavailable.
	read := func(ref string) (string, error) {
		if ref == "" {
			b, err := r.read(path)
			return string(b), err
		}
		s, err := r.git(ctx, "cat-file", "blob", ref+":"+path)
		if err != nil || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return "", badFile
		}
		return s, nil
	}
	header = "\n" + header + "\n"
	pair := &versions{Base: rev.Base}
	var err error
	if !strings.Contains(header, "\n--- /dev/null\n") {
		if pair.Before, err = read(rev.MergeBase); err != nil {
			return doc
		}
	}
	if !strings.Contains(header, "\n+++ /dev/null\n") {
		if pair.After, err = read(rev.Head); err != nil {
			return doc
		}
	}
	doc.Pair = pair
	return doc
}
