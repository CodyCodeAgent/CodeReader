package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const commentPageSize = 50

// Comments belong to the workspace registry, never to the disposable symbol cache.
func openComments(registry string) (*sql.DB, error) {
	name := strings.TrimSuffix(registry, ".json") + ".comments.db"
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(name, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = f.Close(); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite3", (&url.URL{Scheme: "file", Path: name}).String()+"?_busy_timeout=3000")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS comments (
		id INTEGER PRIMARY KEY, workspace TEXT NOT NULL, directory TEXT NOT NULL,
		worktree TEXT NOT NULL, repo TEXT NOT NULL, repo_path TEXT NOT NULL, branch TEXT NOT NULL,
		path TEXT NOT NULL, status TEXT NOT NULL, detail TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS by_scope ON comments(workspace, directory, worktree, id);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// A named Git branch survives new commits. Detached checkouts are distinct
// per commit, and plain directories use the worktree and repository paths.
func (r repo) commentBranch(ctx context.Context) string {
	if !r.Git {
		return ""
	}
	if b, err := r.git(ctx, "symbolic-ref", "--quiet", "HEAD"); err == nil {
		return strings.TrimPrefix(strings.TrimSpace(b), "refs/heads/")
	}
	if sha, err := r.git(ctx, "rev-parse", "--verify", "HEAD"); err == nil {
		return "HEAD@" + strings.TrimSpace(sha)
	}
	return ""
}

type commentInput struct {
	Branch string `json:"branch"`
	View   string `json:"view"`
	Side   string `json:"side,omitempty"`
	Base   string `json:"base,omitempty"`
	Start  int    `json:"startLine"`
	End    int    `json:"endLine"`
	Code   string `json:"code"`
	Body   string `json:"body"`
}

type commentDetail struct {
	commentInput
	Head      string `json:"head,omitempty"`
	Revision  string `json:"revision"`
	CreatedAt string `json:"createdAt"`
}

type lineComment struct {
	ID        int64  `json:"id"`
	Workspace string `json:"ws"`
	Worktree  string `json:"worktree"`
	Repo      string `json:"repo"`
	RepoPath  string `json:"repoPath"`
	Path      string `json:"path"`
	Status    string `json:"status"`
	commentDetail
}

type commentPage struct {
	WorkspaceDir string        `json:"workspaceDir"`
	Items        []lineComment `json:"items"`
	NextAfter    int64         `json:"nextAfter,omitempty"`
}

func (r repo) repoPath() string {
	rel, _ := filepath.Rel(r.root, r.dir)
	return filepath.ToSlash(rel)
}

// Extract complete, one-based lines without splitting a potentially large file.
func selectedLines(text string, start, end int) (string, error) {
	if start < 1 || end < start || end-start >= 200 {
		return "", errors.New("请选择连续的 1 至 200 行代码")
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for i := 1; i < start; i++ {
		_, rest, found := strings.Cut(text, "\n")
		if !found {
			return "", errors.New("所选行超出文件范围")
		}
		text = rest
	}
	var out strings.Builder
	for i := start; i <= end; i++ {
		line, rest, found := strings.Cut(text, "\n")
		if text == "" || (!found && i < end) {
			return "", errors.New("所选行超出文件范围")
		}
		if i > start {
			out.WriteByte('\n')
		}
		if out.Len()+len(line) > 16<<10 {
			return "", errors.New("代码片段超过 16 KiB，请缩小范围")
		}
		out.WriteString(line)
		text = rest
	}
	return out.String(), nil
}

// Never use a client-supplied commit to read a Git object. Re-resolve both
// sides just as the reader does, and refuse a stale or mismatched selection.
func (r repo) anchor(ctx context.Context, path string, input commentInput) (commentDetail, error) {
	d := commentDetail{commentInput: input, Revision: "worktree", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	d.Body = strings.TrimSpace(d.Body)
	if d.Body == "" || utf8.RuneCountInString(d.Body) > 4000 {
		return d, errors.New("请输入 1 至 4000 个字符的评论")
	}
	if !validSourcePath(path) {
		return d, badPath
	}
	if r.Git {
		head, _ := r.git(ctx, "rev-parse", "--verify", "HEAD")
		d.Head = strings.TrimSpace(head)
	}
	switch {
	case d.View == "source" && d.Side == "" && d.Base == "":
	case d.View == "local" && r.Git && d.Base == "" && (d.Side == "a" || d.Side == "b"):
		if d.Side == "a" {
			if d.Head == "" {
				return d, badFile
			}
			d.Revision = d.Head
		}
	case d.View == "branch" && r.Git && (d.Side == "a" || d.Side == "b"):
		review, err := r.comparison(ctx, d.Base)
		if err != nil {
			return d, err
		}
		d.Base, d.Head, d.Revision = review.Base, review.Head, review.Head
		if d.Side == "a" {
			d.Revision = review.MergeBase
		}
	default:
		return d, errors.New("评论版本无效")
	}
	var text string
	if d.Revision == "worktree" {
		b, err := r.read(path)
		if err != nil {
			return d, err
		}
		text = string(b)
	} else {
		s, err := r.git(ctx, "cat-file", "blob", d.Revision+":"+path)
		if err != nil || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
			return d, badFile
		}
		text = s
	}
	snippet, err := selectedLines(text, d.Start, d.End)
	if err != nil {
		return d, err
	}
	if snippet != d.Code || r.commentBranch(ctx) != d.Branch || (r.Git && d.Branch == "") {
		return d, errors.New("分支或所选代码已变化，请刷新后重新选择")
	}
	return d, nil
}

func (a *app) commentsRequest(ctx context.Context, req *http.Request, ws workspace, repos []repo) (any, error) {
	if a.comments == nil {
		return nil, errors.New("评论存储不可用")
	}
	q := req.URL.Query()
	wt, name, path := q.Get("worktree"), q.Get("repo"), q.Get("path")
	byName := map[string]repo{}
	for _, r := range repos {
		byName[r.Name] = r
	}
	r, found := byName[name]
	if q.Get("dep") != "" || name != "" && !found || path != "" && !validSourcePath(path) {
		return nil, badPath
	}
	if req.Method == "GET" {
		if req.URL.Path != "/api/comments" {
			return nil, badPath
		}
		return a.listComments(ctx, ws, q, byName)
	}
	if !found {
		return nil, badPath
	}
	b, err := io.ReadAll(req.Body)
	if err != nil || !utf8.Valid(b) {
		return nil, errors.New("评论参数无效或内容太长")
	}
	if req.URL.Path == "/api/comments/status" {
		var update struct {
			ID             int64
			Status, Branch string
		}
		if json.Unmarshal(b, &update) != nil || update.ID < 1 || (update.Status != "open" && update.Status != "resolved") ||
			update.Branch != r.commentBranch(ctx) || (r.Git && update.Branch == "") {
			return nil, errors.New("分支或评论状态无效")
		}
		result, err := a.comments.ExecContext(ctx, `UPDATE comments SET status=? WHERE id=? AND workspace=? AND directory=? AND worktree=? AND repo=? AND repo_path=? AND branch=?`,
			update.Status, update.ID, ws.Name, ws.Path, wt, name, r.repoPath(), update.Branch)
		if err != nil {
			return nil, errors.New("更新评论失败")
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return nil, errors.New("当前分支没有这条评论")
		}
		return map[string]any{"id": update.ID, "status": update.Status}, nil
	}
	var input commentInput
	if json.Unmarshal(b, &input) != nil {
		return nil, errors.New("评论参数无效")
	}
	d, err := r.anchor(ctx, path, input)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(d)
	if err != nil {
		return nil, err
	}
	res, err := a.comments.ExecContext(ctx, `INSERT INTO comments(workspace,directory,worktree,repo,repo_path,branch,path,status,detail) VALUES(?,?,?,?,?,?,?,'open',?)`,
		ws.Name, ws.Path, wt, name, r.repoPath(), d.Branch, path, string(payload))
	if err != nil {
		return nil, errors.New("保存评论失败")
	}
	id, err := res.LastInsertId()
	return lineComment{ID: id, Workspace: ws.Name, Worktree: wt, Repo: name, RepoPath: r.repoPath(), Path: path, Status: "open", commentDetail: d}, err
}

func (a *app) listComments(ctx context.Context, ws workspace, q url.Values, repos map[string]repo) (commentPage, error) {
	page := commentPage{WorkspaceDir: ws.dir, Items: []lineComment{}}
	status := q.Get("status")
	if status == "" {
		status = "open"
	}
	if status != "open" && status != "resolved" && status != "all" {
		return page, errors.New("未知的评论状态")
	}
	var after int64
	if raw := q.Get("after"); raw != "" {
		var err error
		after, err = strconv.ParseInt(raw, 10, 64)
		if err != nil || after < 0 {
			return page, errors.New("无效的评论游标")
		}
	}
	query := `SELECT id,repo,repo_path,branch,path,status,detail FROM comments WHERE workspace=? AND directory=? AND worktree=? AND id>?`
	args := []any{ws.Name, ws.Path, q.Get("worktree"), after}
	for _, key := range []string{"repo", "branch", "path", "status"} {
		value := q.Get(key)
		if key == "status" {
			if status == "all" {
				continue
			}
			value = status
		}
		if value != "" {
			query += " AND " + key + "=?"
			args = append(args, value)
		}
	}
	rows, err := a.comments.QueryContext(ctx, query+" ORDER BY id", args...)
	if err != nil {
		return page, errors.New("读取评论失败")
	}
	defer rows.Close()
	// Only inspect Git for repositories with matching comments.
	branches := map[string]string{}
	for rows.Next() {
		item := lineComment{Workspace: ws.Name, Worktree: q.Get("worktree")}
		var branch, payload string
		if err := rows.Scan(&item.ID, &item.Repo, &item.RepoPath, &branch, &item.Path, &item.Status, &payload); err != nil {
			return page, err
		}
		r, ok := repos[item.Repo]
		if !ok || item.RepoPath != r.repoPath() {
			continue
		}
		if _, ok := branches[item.Repo]; !ok {
			branches[item.Repo] = r.commentBranch(ctx)
		}
		if (r.Git && branch == "") || branch != branches[item.Repo] {
			continue
		}
		if len(page.Items) == commentPageSize {
			page.NextAfter = page.Items[len(page.Items)-1].ID
			break
		}
		if err := json.Unmarshal([]byte(payload), &item.commentDetail); err != nil {
			return page, errors.New("无法解析已保存的评论")
		}
		page.Items = append(page.Items, item)
	}
	return page, rows.Err()
}
