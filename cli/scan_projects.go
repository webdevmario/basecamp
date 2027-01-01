package main

// Projects: the git repos under the project folders, and anything in them that exists only on
// this Mac (uncommitted changes, commits on no remote, repos with no remote at all) or is left
// over (merged branches, worktrees whose folder is gone, stashes).
//
// This check is read-only and offline (projects_tidy.go removes leftovers): it never fetches, so "behind" and "merged" are as of the repo's last
// fetch. Every git command runs with GIT_OPTIONAL_LOCKS=0, so a check never takes the index
// lock from a git command (or a Claude session) working in the same repo.
//
// The folders come from ~/.basecamp/projects-config.json:
//
//	{ "roots": ["~/Developer"], "ignore": ["old-thing"], "localOnly": ["private-notes"] }
//
// localOnly folders are kept off any remote on purpose: having no remote (or no git) is noted,
// not flagged, and doesn't count against the repo.
// Without one, it looks in ~/Developer, ~/Projects, ~/code and ~/src.

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type ProjectsConfig struct {
	Roots     []string `json:"roots"`
	Ignore    []string `json:"ignore,omitempty"`
	LocalOnly []string `json:"localOnly,omitempty"`
}

var defaultProjectRoots = []string{"~/Developer", "~/Projects", "~/code", "~/src"}

type ProjectsReport struct {
	GeneratedAt string    `json:"generatedAt"`
	Roots       []string  `json:"roots"`
	ConfigPath  string    `json:"configPath"`
	Configured  bool      `json:"configured"`
	Projects    []Project `json:"projects"`
	Errors      []string  `json:"errors,omitempty"`
}

type Project struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Git  bool   `json:"git"`

	Branch        string `json:"branch,omitempty"`
	Detached      bool   `json:"detached,omitempty"`
	DefaultBranch string `json:"defaultBranch,omitempty"`
	Remote        string `json:"remote,omitempty"`
	Upstream      string `json:"upstream,omitempty"`
	Ahead         int    `json:"ahead"`
	Behind        int    `json:"behind"`
	LastCommit    string `json:"lastCommit,omitempty"`
	LastSubject   string `json:"lastSubject,omitempty"`
	LastFetch     string `json:"lastFetch,omitempty"`

	ChangeCount int      `json:"changeCount"`
	Changes     []string `json:"changes,omitempty"` // git status --porcelain lines, first 40

	Branches  []ProjectBranch   `json:"branches,omitempty"`
	Worktrees []ProjectWorktree `json:"worktrees,omitempty"`
	Stashes   int               `json:"stashes"`

	Status string         `json:"status"` // attention, tidy, clean
	Issues []ProjectIssue `json:"issues,omitempty"`
	Error  string         `json:"error,omitempty"`
}

type ProjectBranch struct {
	Name       string `json:"name"`
	Current    bool   `json:"current,omitempty"`
	Upstream   string `json:"upstream,omitempty"`
	Gone       bool   `json:"gone,omitempty"` // its upstream was deleted (seen at the last fetch)
	Ahead      int    `json:"ahead"`
	Behind     int    `json:"behind"`
	Unpushed   int    `json:"unpushed"` // commits on no remote branch
	Merged     bool   `json:"merged,omitempty"`
	Worktree   string `json:"worktree,omitempty"` // checked out in this worktree
	LastCommit string `json:"lastCommit,omitempty"`
	Commit     string `json:"commit,omitempty"`   // where it points
	Leftover   bool   `json:"leftover,omitempty"` // can go without losing a commit (projects_tidy.go)
}

type ProjectWorktree struct {
	Path        string `json:"path"`
	Branch      string `json:"branch,omitempty"`
	Missing     bool   `json:"missing,omitempty"` // folder is gone; `git worktree prune` forgets it
	Locked      bool   `json:"locked,omitempty"`
	Commit      string `json:"commit,omitempty"`
	Unsaved     bool   `json:"unsaved,omitempty"` // missing, and its commit is on no branch, tag or remote
	Forget      bool   `json:"forget,omitempty"`  // a tidy-up makes git forget it (projects_tidy.go)
	ChangeCount int    `json:"changeCount"`
}

type ProjectIssue struct {
	Level string `json:"level"` // warning (work only on this Mac), information (tidy up)
	Kind  string `json:"kind"`
	Text  string `json:"text"`
}

func projectsConfigPath(dataDir string) string {
	return filepath.Join(expandHome(dataDir), "projects-config.json")
}

func loadProjectsConfig(path string) (ProjectsConfig, bool, error) {
	cfg := ProjectsConfig{}
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		cfg.Roots = defaultProjectRoots
		return cfg, false, nil
	}
	if err != nil {
		return cfg, false, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, false, fmt.Errorf("%s: %w", path, err)
	}
	if len(cfg.Roots) == 0 {
		cfg.Roots = defaultProjectRoots
	}
	return cfg, true, nil
}

// buildProjectsReport lists every folder directly under each root (and the root itself if it
// is a repo) and checks the repos in parallel.
func buildProjectsReport(dataDir string) ProjectsReport {
	cfgPath := projectsConfigPath(dataDir)
	rep := ProjectsReport{GeneratedAt: time.Now().Format(time.RFC3339), ConfigPath: cfgPath, Projects: []Project{}}
	cfg, configured, err := loadProjectsConfig(cfgPath)
	rep.Configured = configured
	if err != nil {
		rep.Errors = append(rep.Errors, err.Error())
		cfg.Roots = defaultProjectRoots
	}
	ignore, localOnly := map[string]bool{}, map[string]bool{}
	for _, n := range cfg.Ignore {
		ignore[n] = true
	}
	for _, n := range cfg.LocalOnly {
		localOnly[n] = true
	}

	var dirs []string
	seen := map[string]bool{}
	for _, root := range cfg.Roots {
		abs := expandHome(root)
		entries, err := os.ReadDir(abs)
		if err != nil {
			if configured || !errors.Is(err, fs.ErrNotExist) {
				rep.Errors = append(rep.Errors, fmt.Sprintf("%s: %s", root, describeReadErr(err)))
			}
			continue
		}
		rep.Roots = append(rep.Roots, root)
		if isGitDir(abs) {
			dirs = append(dirs, abs)
			seen[abs] = true
			continue
		}
		for _, e := range entries {
			name := e.Name()
			if !e.IsDir() || strings.HasPrefix(name, ".") || ignore[name] {
				continue
			}
			p := filepath.Join(abs, name)
			if !seen[p] {
				seen[p] = true
				dirs = append(dirs, p)
			}
		}
	}

	dirs = slices.DeleteFunc(dirs, func(d string) bool { return worktreeOfAnother(d, seen) })

	rep.Projects = make([]Project, len(dirs))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, d := range dirs {
		wg.Add(1)
		go func(i int, d string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			rep.Projects[i] = inspectProject(d, localOnly[filepath.Base(d)])
		}(i, d)
	}
	wg.Wait()

	order := map[string]int{"attention": 0, "tidy": 1, "clean": 2}
	sort.SliceStable(rep.Projects, func(a, b int) bool {
		pa, pb := rep.Projects[a], rep.Projects[b]
		if order[pa.Status] != order[pb.Status] {
			return order[pa.Status] < order[pb.Status]
		}
		return strings.ToLower(pa.Name) < strings.ToLower(pb.Name)
	})
	return rep
}

func describeReadErr(err error) string {
	if errors.Is(err, fs.ErrPermission) {
		return "no permission to read it (a background job needs Full Disk Access for some folders)"
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "folder not found"
	}
	return err.Error()
}

func isGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// worktreeOfAnother says whether dir is a worktree of another repo in the list. That repo shows it
// already, with the same branches.
func worktreeOfAnother(dir string, listed map[string]bool) bool {
	if info, err := os.Lstat(filepath.Join(dir, ".git")); err != nil || info.IsDir() {
		return false
	}
	common, err := pgit(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return false // listed, so its own check says what is wrong
	}
	main, err := os.Stat(filepath.Dir(common))
	if err != nil {
		return false
	}
	for other := range listed {
		if info, err := os.Stat(other); err == nil && other != dir && os.SameFile(main, info) {
			return true
		}
	}
	return false
}

const gitTimeout = 10 * time.Second

// pgit runs one read-only git command in dir. Output is returned untrimmed except for the
// final newline, since porcelain lines start with meaningful spaces.
func pgit(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	cmd.WaitDelay = 2 * time.Second
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(ee.Stderr)))
		}
		if ctx.Err() != nil {
			return "", fmt.Errorf("git %s: timed out", args[0])
		}
		return "", err
	}
	return strings.TrimRight(string(out), "\n"), nil
}

func gitLines(dir string, args ...string) []string {
	out, err := pgit(dir, args...)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func inspectProject(dir string, localOnly bool) Project {
	p := Project{Name: filepath.Base(dir), Path: dir}
	if !isGitDir(dir) {
		if localOnly {
			p.Issues = append(p.Issues, ProjectIssue{"information", "localonly", "Kept on this Mac on purpose (localOnly), not in git"})
			p.Status = "clean"
			return p
		}
		p.Issues = append(p.Issues, ProjectIssue{"warning", "nogit", "Not in git, so nothing here is backed up by a remote"})
		p.Status = "attention"
		return p
	}
	p.Git = true

	status, err := pgit(dir, "status", "--porcelain=v1", "--branch", "--untracked-files=normal")
	if err != nil {
		p.Error = err.Error()
		p.Status = "attention"
		p.Issues = append(p.Issues, ProjectIssue{"warning", "error", "git status failed: " + err.Error()})
		return p
	}
	lines := strings.Split(status, "\n")
	if len(lines) > 0 && strings.HasPrefix(lines[0], "## ") {
		h := parseStatusHeader(lines[0])
		p.Branch, p.Detached, p.Upstream, p.Ahead, p.Behind = h.branch, h.detached, h.upstream, h.ahead, h.behind
		lines = lines[1:]
	}
	for _, l := range lines {
		if l != "" {
			p.ChangeCount++
			if len(p.Changes) < 40 {
				p.Changes = append(p.Changes, l)
			}
		}
	}

	remoteList, err := pgit(dir, "remote")
	if err != nil {
		p.Error = err.Error()
		p.Status = "attention"
		p.Issues = append(p.Issues, ProjectIssue{"warning", "error", "git remote failed: " + err.Error()})
		return p
	}
	remotes := strings.Fields(remoteList)
	if len(remotes) > 0 {
		r := "origin"
		if !contains(remotes, "origin") {
			r = remotes[0]
		}
		if u, err := pgit(dir, "remote", "get-url", r); err == nil {
			p.Remote = cleanRemote(u)
		}
	}

	if out, err := pgit(dir, "log", "-1", "--format=%cI%x00%s"); err == nil && out != "" {
		parts := strings.SplitN(out, "\x00", 2)
		p.LastCommit = parts[0]
		if len(parts) > 1 {
			p.LastSubject = clip(parts[1], 120)
		}
	}
	if common, err := pgit(dir, "rev-parse", "--path-format=absolute", "--git-common-dir"); err == nil {
		if info, err := os.Stat(filepath.Join(common, "FETCH_HEAD")); err == nil {
			p.LastFetch = info.ModTime().Format(time.RFC3339)
		}
	}

	defRef := ""
	p.DefaultBranch, defRef = defaultBranch(dir)
	p.Worktrees = listWorktrees(dir)
	p.Branches = listBranches(dir, p.DefaultBranch, defRef, len(remotes) > 0, p.Worktrees)
	p.Stashes = len(gitLines(dir, "stash", "list", "--format=%gd"))

	p.Issues = projectIssues(p, len(remotes) > 0, localOnly)
	p.Status = "clean"
	for _, is := range p.Issues {
		if is.Kind == "localonly" || is.Kind == "worktree-merged" {
			continue // a fact: a worktree may still be in use, so it isn't something to tidy here
		}
		if is.Level == "warning" {
			p.Status = "attention"
			break
		}
		p.Status = "tidy"
	}
	return p
}

type statusHeader struct {
	branch, upstream string
	detached         bool
	ahead, behind    int
}

var trackRe = regexp.MustCompile(`(ahead|behind) (\d+)`)

// parseStatusHeader reads `git status --branch` porcelain's first line:
//
//	## main...origin/main [ahead 1, behind 2]
//	## main
//	## HEAD (no branch)
//	## No commits yet on main
func parseStatusHeader(line string) statusHeader {
	h := statusHeader{}
	s := strings.TrimPrefix(line, "## ")
	if strings.HasPrefix(s, "HEAD (no branch)") {
		h.detached = true
		return h
	}
	if rest, ok := strings.CutPrefix(s, "No commits yet on "); ok {
		h.branch = rest
		return h
	}
	if rest, ok := strings.CutPrefix(s, "Initial commit on "); ok {
		h.branch = rest
		return h
	}
	track := ""
	if i := strings.Index(s, " ["); i >= 0 {
		track = s[i+2:]
		s = s[:i]
	}
	if b, up, ok := strings.Cut(s, "..."); ok {
		h.branch, h.upstream = b, up
	} else {
		h.branch = s
	}
	h.ahead, h.behind = parseTrack(track)
	return h
}

// parseTrack reads "[ahead 1, behind 2]" (with or without the brackets).
func parseTrack(s string) (ahead, behind int) {
	for _, m := range trackRe.FindAllStringSubmatch(s, -1) {
		n, _ := strconv.Atoi(m[2])
		if m[1] == "ahead" {
			ahead = n
		} else {
			behind = n
		}
	}
	return
}

// defaultBranch is the branch merges are judged against: origin's HEAD, else main, else master.
// It returns the short name and the ref to compare with (origin/main when there is one).
func defaultBranch(dir string) (name, ref string) {
	if out, err := pgit(dir, "symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD"); err == nil && out != "" {
		_, name, _ = strings.Cut(out, "/")
		return name, out
	}
	for _, b := range []string{"main", "master"} {
		if _, err := pgit(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			if _, err := pgit(dir, "rev-parse", "--verify", "--quiet", "refs/remotes/origin/"+b); err == nil {
				return b, "origin/" + b
			}
			return b, b
		}
	}
	return "", ""
}

func listWorktrees(dir string) []ProjectWorktree {
	out, err := pgit(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}
	all := parseWorktrees(out)
	if len(all) <= 1 {
		return nil
	}
	// The first entry is the main checkout itself, already covered by the project.
	wts := all[1:]
	for i := range wts {
		if _, err := os.Stat(wts[i].Path); err != nil {
			wts[i].Missing = true
			continue
		}
		if out, err := pgit(wts[i].Path, "status", "--porcelain=v1", "--untracked-files=normal"); err == nil && out != "" {
			wts[i].ChangeCount = len(strings.Split(out, "\n"))
		}
	}
	markForgettable(dir, wts)
	return wts
}

func parseWorktrees(out string) []ProjectWorktree {
	var wts []ProjectWorktree
	for _, block := range strings.Split(out, "\n\n") {
		var wt ProjectWorktree
		for _, l := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(l, "worktree "):
				wt.Path = strings.TrimPrefix(l, "worktree ")
			case strings.HasPrefix(l, "HEAD "):
				wt.Commit = strings.TrimPrefix(l, "HEAD ")
			case strings.HasPrefix(l, "branch "):
				wt.Branch = strings.TrimPrefix(strings.TrimPrefix(l, "branch "), "refs/heads/")
			case strings.HasPrefix(l, "prunable"):
				wt.Missing = true
			case strings.HasPrefix(l, "locked"):
				wt.Locked = true
			}
		}
		if wt.Path != "" {
			wts = append(wts, wt)
		}
	}
	return wts
}

func listBranches(dir, defName, defRef string, hasRemote bool, wts []ProjectWorktree) []ProjectBranch {
	out, err := pgit(dir, "for-each-ref", "--format=%(refname:short)%00%(upstream:short)%00%(upstream:track)%00%(committerdate:iso-strict)%00%(HEAD)%00%(objectname:short)", "refs/heads")
	if err != nil || out == "" {
		return nil
	}
	merged := map[string]bool{}
	if defRef != "" {
		for _, b := range gitLines(dir, "branch", "--format=%(refname:short)", "--merged", defRef) {
			merged[b] = true
		}
	}
	inWorktree := map[string]string{}
	for _, wt := range wts {
		if wt.Branch != "" && !wt.Forget {
			inWorktree[wt.Branch] = wt.Path
		}
	}
	var branches []ProjectBranch
	for _, l := range strings.Split(out, "\n") {
		f := strings.Split(l, "\x00")
		if len(f) < 6 {
			continue
		}
		b := ProjectBranch{Name: f[0], Upstream: f[1], LastCommit: f[3], Current: f[4] == "*", Commit: f[5], Worktree: inWorktree[f[0]]}
		b.Gone = strings.Contains(f[2], "gone")
		b.Ahead, b.Behind = parseTrack(f[2])
		b.Merged = merged[b.Name] && b.Name != defName
		remote := remoteNone
		if hasRemote {
			n, err := pgit(dir, "rev-list", "--count", "refs/heads/"+b.Name, "--not", "--remotes")
			if err == nil {
				b.Unpushed, err = strconv.Atoi(strings.TrimSpace(n))
			}
			remote = remoteUnknown
			if err == nil {
				remote = remoteChecked
			}
		}
		b.Leftover = leftover(b, defName, remote)
		branches = append(branches, b)
	}
	// Default branch first, then the current one, then newest first.
	sort.SliceStable(branches, func(i, j int) bool {
		bi, bj := branches[i], branches[j]
		if (bi.Name == defName) != (bj.Name == defName) {
			return bi.Name == defName
		}
		if bi.Current != bj.Current {
			return bi.Current
		}
		return bi.LastCommit > bj.LastCommit
	})
	return branches
}

// projectIssues turns what was found into lines for the page: warnings for work that exists
// only on this Mac, information for things to tidy.
func projectIssues(p Project, hasRemote, localOnly bool) []ProjectIssue {
	var out []ProjectIssue
	add := func(level, kind, format string, a ...any) {
		out = append(out, ProjectIssue{level, kind, fmt.Sprintf(format, a...)})
	}
	if !hasRemote && localOnly {
		add("information", "localonly", "Kept on this Mac on purpose (localOnly), with no remote")
	} else if !hasRemote {
		add("warning", "noremote", "No remote, so every commit exists only on this Mac")
	}
	if p.ChangeCount > 0 {
		add("warning", "uncommitted", "%s not committed%s", plural(p.ChangeCount, "file"), onBranch(p.Branch))
	}
	if hasRemote {
		var unpushed []string
		total := 0
		for _, b := range p.Branches {
			if b.Unpushed > 0 {
				total += b.Unpushed
				unpushed = append(unpushed, b.Name)
			}
		}
		if total > 0 {
			add("warning", "unpushed", "%s on no remote (%s)", plural(total, "commit"), strings.Join(unpushed, ", "))
		}
	}
	var wtChanged, wtMissing, wtUnsaved []string
	for _, wt := range p.Worktrees {
		if wt.Unsaved {
			wtUnsaved = append(wtUnsaved, wt.Commit[:min(len(wt.Commit), 10)])
		} else if wt.Missing {
			wtMissing = append(wtMissing, filepath.Base(wt.Path))
		} else if wt.ChangeCount > 0 {
			wtChanged = append(wtChanged, fmt.Sprintf("%s (%s)", filepath.Base(wt.Path), plural(wt.ChangeCount, "file")))
		}
	}
	if len(wtChanged) > 0 {
		add("warning", "worktree-changes", "Uncommitted changes in %s: %s", plural(len(wtChanged), "worktree"), strings.Join(wtChanged, ", "))
	}
	if len(wtUnsaved) > 0 {
		add("warning", "worktree-unsaved", "%s whose folder is gone, with commits on no branch. To keep them, run git branch with a new name and the commit: %s", plural(len(wtUnsaved), "worktree"), strings.Join(wtUnsaved, ", "))
	}
	if p.Behind > 0 {
		add("information", "behind", "%s behind %s at the last fetch: pull", plural(p.Behind, "commit"), p.Upstream)
	}
	if p.Detached {
		add("information", "detached", "Not on a branch (detached HEAD)")
	}
	merges, gones := 0, 0
	for _, b := range p.Branches {
		if b.Leftover && b.Merged {
			merges++
		} else if b.Leftover {
			gones++
		}
	}
	if merges > 0 {
		add("information", "merged", "%s already merged", plural(merges, "branch"))
	}
	if gones > 0 {
		add("information", "gone", "%s deleted on the remote", plural(gones, "branch"))
	}
	var wtMerged []string
	merged := map[string]bool{}
	for _, b := range p.Branches {
		merged[b.Name] = b.Merged
	}
	for _, wt := range p.Worktrees {
		if !wt.Missing && wt.ChangeCount == 0 && merged[wt.Branch] {
			wtMerged = append(wtMerged, filepath.Base(wt.Path))
		}
	}
	if len(wtMerged) > 0 {
		add("information", "worktree-merged", "%s on merged branches", plural(len(wtMerged), "worktree"))
	}
	if len(wtMissing) > 0 {
		add("information", "worktree-missing", "%s whose folder is gone", plural(len(wtMissing), "worktree"))
	}
	if p.Stashes > 0 {
		add("information", "stash", "%s", plural(p.Stashes, "stash"))
	}
	return out
}

func onBranch(b string) string {
	if b == "" {
		return ""
	}
	return " on " + b
}

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	switch {
	case strings.HasSuffix(word, "sh"), strings.HasSuffix(word, "ch"):
		return fmt.Sprintf("%d %ses", n, word)
	}
	return fmt.Sprintf("%d %ss", n, word)
}

var remoteUserinfo = regexp.MustCompile(`^(https?://)[^@/]+@`)

// cleanRemote drops any credentials from a remote URL and shortens GitHub ones to owner/repo.
func cleanRemote(u string) string {
	u = remoteUserinfo.ReplaceAllString(strings.TrimSpace(u), "$1")
	for _, prefix := range []string{"https://github.com/", "git@github.com:", "ssh://git@github.com/"} {
		if rest, ok := strings.CutPrefix(u, prefix); ok {
			return strings.TrimSuffix(rest, ".git")
		}
	}
	return u
}

func runProjects(args []string) {
	fs := flag.NewFlagSet("projects", flag.ExitOnError)
	pretty := fs.Bool("pretty", false, "Pretty-print JSON")
	data := fs.String("data", defaultDataDir(), "Directory holding projects-config.json")
	fs.Parse(args)
	rep := buildProjectsReport(*data)
	enc := json.NewEncoder(os.Stdout)
	if *pretty {
		enc.SetIndent("", "  ")
	}
	enc.Encode(rep)
}
