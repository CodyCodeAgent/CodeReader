package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type hit struct {
	Repo, Path, Text string
	Dep              string `json:",omitempty"`
	symbol
	rank int
}
type results struct {
	Items   []hit
	Limited bool
	Note    string `json:",omitempty"`
}
type search struct {
	Mode, Q, Path, Dep, Side, Base     string
	Branch                             bool
	Current                            repo
	Repos                              []repo
	Line, Col                          int
	Generated, Regex, Exact, SkipTests bool
}

const maxResults = 150

var moduleLine = regexp.MustCompile(`(?m)^\s*module\s+"?([^"\s]+)`)

// Match the longest module prefix. Do not navigate an external dependency
// to an unrelated declaration with the same name elsewhere in the workspace.
func importedPackage(repos []repo, pkg string) (repo, string, bool) {
	var chosen repo
	var prefix string
	for _, r := range repos {
		mod, err := r.read("go.mod")
		if err != nil {
			continue
		}
		m := moduleLine.FindSubmatch(mod)
		if len(m) != 2 {
			continue
		}
		name := string(m[1])
		if len(name) > len(prefix) && (pkg == name || strings.HasPrefix(pkg, name+"/")) {
			chosen, prefix = r, name
		}
	}
	if prefix == "" {
		return repo{}, "", false
	}
	dir := strings.TrimPrefix(strings.TrimPrefix(pkg, prefix), "/")
	f, err := chosen.open(dir, true)
	if err != nil {
		return repo{}, "", false
	}
	f.Close()
	return chosen, dir, true
}

func (a *app) find(ctx context.Context, s search) (results, error) {
	res := results{Items: []hit{}}
	if s.Q == "" || len(s.Q) > 256 || strings.ContainsAny(s.Q, "\r\n\x00") {
		return res, errors.New("请输入 1 至 256 字节的单行搜索词")
	}
	symbols := s.Mode == "symbol" || s.Mode == "definition" || s.Mode == "calls"
	var target hint
	var packageDir string
	var dep string
	limit := maxFile
	if s.Generated {
		limit = maxGoFile
	}
	if s.Mode == "definition" {
		current, _, err := a.fileRepo(s.Current, s.Dep, s.Path)
		if err != nil {
			return res, err
		}
		src, err := current.definitionSource(ctx, s)
		if err != nil {
			return res, err
		}
		target = callHint(src, s.Q, s.Line, s.Col)
		if target.pkg != "" {
			r, dir, ok := importedPackage(s.Repos, target.pkg)
			if !ok {
				r, _, err = a.dependency(s.Current, target.pkg)
				if err != nil {
					if err == missingDep {
						res.Note = err.Error()
						return res, nil
					}
					return res, err
				}
				dep = target.pkg
				current = r
			}
			s.Repos = []repo{r}
			packageDir = dir
		} else {
			s.Repos = []repo{current}
			dep = s.Dep
		}
		if dep != "" {
			s.Current = current
		}
		if target.pkg == "" && dep == "" && (strings.Contains("/"+s.Path, "/kitex_gen/") || strings.HasSuffix(s.Path, ".pb.go") || strings.HasSuffix(s.Path, "_gen.go")) {
			packageDir = filepath.Dir(s.Path)
		}
		if target.pkg != "" || dep != "" || packageDir != "" {
			s.Generated = true
			limit = maxGoFile
		}
	}
	args := []string{"--no-config", "--no-ignore-parent", "--no-ignore-global", "--threads", "4", "--max-filesize", strconv.Itoa(limit)}
	if symbols {
		args = append(args, "-g", "*.go")
	} else {
		args = append(args, "--glob-case-insensitive", "-g", "*.{"+extensions+"}", "-g", "{"+special+"}")
	}
	for _, dir := range strings.Split(skipDirs, ",") {
		if dir == "worktrees" {
			continue
		} // The selected roots may themselves be below worktrees/.
		args = append(args, "-g", "!**/"+dir+"/**")
	}
	if !s.Generated {
		args = append(args, "-g", "!**/kitex_gen/**", "-g", "!**/*.pb.go", "-g", "!**/*_gen.go")
	}
	if s.Mode == "calls" && s.SkipTests {
		args = append(args, "-g", "!*_test.go")
	}
	switch s.Mode {
	case "file":
		args = append(args, "--files", "-0")
	case "symbol", "definition", "calls":
		args = append(args, "--files-with-matches", "-0")
	case "text", "ref":
		args = append(args, "--json")
	default:
		return res, errors.New("未知检索类型")
	}
	if s.Mode != "file" {
		if !s.Regex || s.Mode != "text" {
			args = append(args, "-F")
		}
		if s.Mode == "ref" || s.Mode == "calls" {
			args = append(args, "-w")
		}
		if s.Mode == "symbol" || (s.Mode == "text" && !s.Exact) {
			args = append(args, "-i")
		}
		args = append(args, "-e", s.Q)
	}
	if target.pkg != "" || dep != "" || packageDir != "" {
		args = append(args, "--max-depth", "1", "--no-ignore")
	}
	args = append(args, "--")
	roots := map[string]repo{}
	for _, r := range s.Repos {
		rel, err := filepath.Rel(s.Current.root, r.dir)
		if err != nil || !filepath.IsLocal(rel) {
			return res, badPath
		}
		args = append(args, filepath.Join(rel, packageDir))
		roots[rel] = r
	}
	if len(roots) == 0 {
		return res, nil
	}
	child, cancel := context.WithCancel(ctx)
	defer cancel()
	cmd := exec.CommandContext(child, a.rg, args...)
	cmd.Dir = s.Current.root
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return res, errors.New("无法启动 ripgrep")
	}
	scanner := bufio.NewScanner(pipe)
	scanner.Buffer(make([]byte, 65536), limit*3)
	if symbols || s.Mode == "file" {
		scanner.Split(splitZero)
	}
	count := 0
	sub := strings.ToLower(s.Q)
	for scanner.Scan() {
		if ctx.Err() != nil {
			break
		}
		var file, text string
		var line int
		if symbols || s.Mode == "file" {
			file = scanner.Text()
		} else {
			var event struct {
				Type string
				Data struct {
					Path, Lines struct{ Text string }
					Line_number int
					Submatches  []struct{ Start int }
				}
			}
			if json.Unmarshal(scanner.Bytes(), &event) != nil || event.Type != "match" {
				continue
			}
			data := event.Data
			file, line, text = data.Path.Text, data.Line_number, data.Lines.Text
			if len(data.Submatches) > 0 && len(text) > 420 {
				start := max(data.Submatches[0].Start-120, 0)
				text = text[start:min(len(text), start+420)]
			}
		}
		root := filepath.Dir(file)
		for root != "." && root != "/" && roots[root].Name == "" {
			root = filepath.Dir(root)
		}
		r, ok := roots[root]
		if !ok {
			continue
		}
		path := strings.TrimPrefix(file, root+"/")
		if !validSourcePath(path) {
			continue
		}
		h := hit{Repo: r.Name, Dep: dep, Path: path, Text: strings.TrimSpace(text), symbol: symbol{Line: line}}
		if r.Name == s.Current.Name {
			h.rank += 2
		}
		switch s.Mode {
		case "file":
			if !strings.Contains(strings.ToLower(path), sub) {
				continue
			}
			if strings.HasPrefix(strings.ToLower(filepath.Base(path)), sub) {
				h.rank += 4
			}
			res.Items = append(res.Items, h)
		case "definition", "symbol", "calls":
			if count >= 300 {
				res.Limited = true
				break
			}
			count++
			src, err := r.read(path)
			if err != nil {
				continue
			}
			if s.Mode == "calls" {
				res.Items = append(res.Items, callSites(src, s.Q, h, maxResults+1-len(res.Items))...)
				break
			}
			for _, sym := range a.outline(path, src) {
				if s.Mode == "definition" && sym.Name != s.Q || !strings.Contains(strings.ToLower(sym.Name), sub) {
					continue
				}
				cand := h
				cand.symbol = sym
				if strings.EqualFold(sym.Name, s.Q) {
					cand.rank += 5
				}
				if (target.receiver != "" || target.pkg != "") && sym.Receiver != target.receiver {
					continue
				}
				dir := filepath.Dir(path)
				if target.pkg == "" && dir == filepath.Dir(s.Path) {
					cand.rank += 4
				}
				if !strings.HasSuffix(path, "_test.go") {
					cand.rank++
				}
				res.Items = append(res.Items, cand)
			}
		default:
			res.Items = append(res.Items, h)
		}
		if res.Limited || len(res.Items) > maxResults {
			res.Limited = true
			break
		}
	}
	if res.Limited || scanner.Err() != nil {
		cancel()
	}
	err = cmd.Wait()
	if ctx.Err() != nil {
		return res, errors.New("搜索超时，请缩小范围")
	}
	if !res.Limited && (scanner.Err() != nil || err != nil && cmd.ProcessState.ExitCode() != 1) {
		return res, errors.New("搜索失败，请检查正则表达式或仓库路径")
	}
	sort.SliceStable(res.Items, func(i, j int) bool {
		l, r := res.Items[i], res.Items[j]
		if l.rank != r.rank {
			return l.rank > r.rank
		}
		if l.Repo != r.Repo {
			return l.Repo < r.Repo
		}
		if l.Path != r.Path {
			return l.Path < r.Path
		}
		return l.Line < r.Line
	})
	if len(res.Items) > maxResults {
		res.Items = res.Items[:maxResults]
	}
	return res, nil
}

func splitZero(b []byte, eof bool) (int, []byte, error) {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		return i + 1, b[:i], nil
	}
	if eof {
		return len(b), nil, nil
	}
	return 0, nil, nil
}

// Resolve the selector against the imports in the clicked revision. Only
// server-resolved commits may be used to read a historical file.
func (r repo) definitionSource(ctx context.Context, s search) ([]byte, error) {
	if s.Side == "" {
		return r.read(s.Path)
	}
	if s.Dep != "" || (s.Side != "a" && s.Side != "b") || !validSourcePath(s.Path) || !strings.HasSuffix(s.Path, ".go") {
		return nil, badPath
	}
	ref := "HEAD"
	if s.Branch {
		rev, err := r.comparison(ctx, s.Base)
		if err != nil {
			return nil, err
		}
		ref = rev.Head
		if s.Side == "a" {
			ref = rev.MergeBase
		}
	} else if s.Side == "b" {
		return r.read(s.Path)
	}
	src, err := r.git(ctx, "cat-file", "blob", ref+":"+s.Path)
	return []byte(src), err
}
