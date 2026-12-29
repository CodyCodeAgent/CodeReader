package main

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

type lineStats struct {
	Added, Removed int
	Binary         bool
}

type change struct {
	Path, Status string
	lineStats
}

type localChange struct {
	hit
	Stats *lineStats `json:",omitempty"`
}

type review struct {
	Base, MergeBase, Head string
	Warning               string
	Committed             []change
	Local                 []localChange
}

// Resolve only actual local refs. The branch's upstream generally tracks the
// feature itself, so using @{upstream} as a base would hide pushed commits.
func (r repo) comparison(ctx context.Context, requested string) (review, error) {
	v := review{Base: requested, Committed: []change{}}
	head, err := r.git(ctx, "rev-parse", "--verify", "HEAD")
	if err != nil {
		return v, errors.New("当前仓库还没有可用的 HEAD 提交")
	}
	v.Head = strings.TrimSpace(head)
	var refs []string
	if requested == "" {
		if name, err := r.git(ctx, "symbolic-ref", "-q", "refs/remotes/origin/HEAD"); err == nil {
			refs = append(refs, strings.TrimSpace(name))
		}
		refs = append(refs, "refs/remotes/origin/master", "refs/remotes/origin/main", "refs/heads/master", "refs/heads/main")
	} else {
		if len(requested) > 256 || strings.HasPrefix(requested, "-") || strings.ContainsAny(requested, "\x00\n\r") {
			return v, errors.New("目标分支名无效")
		}
		refs = []string{"refs/remotes/" + requested, "refs/heads/" + requested}
	}
	for _, ref := range refs {
		sha, err := r.git(ctx, "show-ref", "--verify", "--hash", ref)
		if err != nil {
			continue
		}
		v.Base = strings.TrimPrefix(strings.TrimPrefix(ref, "refs/remotes/"), "refs/heads/")
		base, err := r.git(ctx, "merge-base", strings.TrimSpace(sha), v.Head)
		if err != nil {
			return v, errors.New("找不到共同祖先，请检查分支或本地历史是否完整")
		}
		v.MergeBase = strings.TrimSpace(base)
		return v, nil
	}
	return v, errors.New("本地没有可用的目标分支，请指定分支或更新本地引用")
}

func (r repo) review(ctx context.Context, target string) (review, error) {
	local, err := r.changes(ctx)
	if err != nil {
		return review{}, err
	}
	v, err := r.comparison(ctx, target)
	v.Local = r.localStats(ctx, local, v.Head)
	if err == nil && v.MergeBase != v.Head {
		v.Committed, err = r.diffStats(ctx, v.MergeBase, v.Head)
	}
	// Never present a missing comparison as a clean branch or hide local edits.
	if err != nil {
		v.Warning = err.Error()
	}
	return v, nil
}

func (r repo) diffStats(ctx context.Context, revisions ...string) ([]change, error) {
	args := []string{"diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all", "--raw", "--numstat", "-z"}
	raw, err := r.git(ctx, append(append(args, revisions...), "--")...)
	if err != nil {
		return nil, err
	}
	return decodeChanges(raw)
}

// Read all tracked paths with one Git invocation. Status remains authoritative
// when statistics cannot be computed, including for conflicted files.
func (r repo) localStats(ctx context.Context, files []hit, head string) []localChange {
	tracked := map[string]*lineStats{}
	for _, file := range files {
		if head != "" && file.Text != "??" {
			rows, _ := r.diffStats(ctx, head)
			for i := range rows {
				tracked[rows[i].Path] = &rows[i].lineStats
			}
			break
		}
	}
	// Git does not count untracked files. Bound the total I/O for a checkout
	// containing large generated trees and leave unavailable statistics blank.
	budget := int64(maxGoFile)
	result := make([]localChange, 0, len(files))
	for _, f := range files {
		stats := tracked[f.Path]
		if stats == nil && (f.Text == "??" || head == "" && f.Text == "A") && budget > 0 && ctx.Err() == nil {
			stats = r.newFileStats(f.Path, &budget)
		}
		result = append(result, localChange{hit: f, Stats: stats})
	}
	return result
}

// With renames disabled Git emits one raw status/path pair per file, then
// numstat rows. NUL separators preserve spaces, tabs and non-ASCII names.
func decodeChanges(raw string) ([]change, error) {
	malformed := errors.New("Git 差异统计格式异常")
	statuses := map[string]string{}
	for strings.HasPrefix(raw, ":") {
		header, rest, ok := strings.Cut(raw, "\x00")
		if !ok {
			return nil, malformed
		}
		path, rest, ok := strings.Cut(rest, "\x00")
		fields := strings.Fields(header)
		if !ok || len(fields) != 5 {
			return nil, malformed
		}
		statuses[path] = fields[4]
		raw = rest
	}
	out := []change{}
	for _, row := range strings.Split(raw, "\x00") {
		if row == "" {
			continue
		}
		cols := strings.SplitN(row, "\t", 3)
		if len(cols) != 3 || statuses[cols[2]] == "" {
			return nil, malformed
		}
		path := cols[2]
		item := change{Path: path, Status: statuses[path]}
		delete(statuses, path)
		if !validSourcePath(path) {
			continue
		}
		item.Binary = cols[0] == "-" && cols[1] == "-"
		if !item.Binary {
			var e1, e2 error
			item.Added, e1 = strconv.Atoi(cols[0])
			item.Removed, e2 = strconv.Atoi(cols[1])
			if e1 != nil || e2 != nil {
				return nil, malformed
			}
		}
		out = append(out, item)
	}
	if len(statuses) > 0 {
		return nil, malformed
	}
	return out, nil
}

func (r repo) branchDiff(ctx context.Context, target, path, revision string) (string, review, error) {
	if !validSourcePath(path) {
		return "", review{}, badPath
	}
	v, err := r.comparison(ctx, target)
	if err != nil {
		return "", v, err
	}
	if revision != "" && revision != v.MergeBase+":"+v.Head {
		return "", v, errors.New("分支已更新，请刷新改动列表后再查看")
	}
	patch, err := r.git(ctx, "diff", "--no-ext-diff", "--no-textconv", "--no-renames", "--ignore-submodules=all", "--no-color", v.MergeBase, v.Head, "--", path)
	if err == nil && patch == "" {
		return "此文件没有已提交的分支改动", v, nil
	}
	return patch, v, err
}
