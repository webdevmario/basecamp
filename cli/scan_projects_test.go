package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseStatusHeader(t *testing.T) {
	cases := []struct {
		in               string
		branch, upstream string
		detached         bool
		ahead, behind    int
	}{
		{"## main...origin/main [ahead 1, behind 2]", "main", "origin/main", false, 1, 2},
		{"## main...origin/main", "main", "origin/main", false, 0, 0},
		{"## feature", "feature", "", false, 0, 0},
		{"## HEAD (no branch)", "", "", true, 0, 0},
		{"## No commits yet on main", "main", "", false, 0, 0},
		{"## main...origin/main [behind 4]", "main", "origin/main", false, 0, 4},
	}
	for _, c := range cases {
		h := parseStatusHeader(c.in)
		if h.branch != c.branch || h.upstream != c.upstream || h.detached != c.detached || h.ahead != c.ahead || h.behind != c.behind {
			t.Errorf("%q: got %+v", c.in, h)
		}
	}
}

func TestParseWorktrees(t *testing.T) {
	out := "worktree /r\nHEAD abc\nbranch refs/heads/main\n\nworktree /tmp/wt\nHEAD def\nbranch refs/heads/claude/x\nprunable gitdir file points to non-existent location\n\nworktree /tmp/lk\nHEAD 123\ndetached\nlocked"
	wts := parseWorktrees(out)
	if len(wts) != 3 || wts[1].Branch != "claude/x" || !wts[1].Missing || !wts[2].Locked || wts[2].Branch != "" {
		t.Fatalf("got %+v", wts)
	}
}

func TestCleanRemote(t *testing.T) {
	for in, want := range map[string]string{
		"https://github.com/me/app.git":          "me/app",
		"git@github.com:me/app.git":              "me/app",
		"https://user:tok@gitlab.com/me/app.git": "https://gitlab.com/me/app.git",
	} {
		if got := cleanRemote(in); got != want {
			t.Errorf("%s: got %s, want %s", in, got, want)
		}
	}
}

func TestPlural(t *testing.T) {
	if plural(1, "branch") != "1 branch" || plural(2, "branch") != "2 branches" || plural(3, "file") != "3 files" || plural(2, "stash") != "2 stashes" {
		t.Fatal("plural")
	}
}

// A real repo with a remote: uncommitted changes, a commit on no remote, a merged branch,
// a worktree with changes and one whose folder is gone, and a repo with no remote at all.
func TestBuildProjectsReport(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	root := filepath.Join(tmp, "projects")
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(p, s string) {
		t.Helper()
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	remote := filepath.Join(tmp, "remote.git")
	os.MkdirAll(remote, 0o755)
	run(remote, "init", "-q", "--bare", "-b", "main")

	app := filepath.Join(root, "app")
	os.MkdirAll(app, 0o755)
	run(app, "init", "-q", "-b", "main")
	write(filepath.Join(app, "a.txt"), "a")
	run(app, "add", ".")
	run(app, "commit", "-q", "-m", "first")
	run(app, "remote", "add", "origin", remote)
	run(app, "push", "-q", "-u", "origin", "main")
	// merged: a branch whose commit is on main
	run(app, "branch", "done")
	// a commit on a local branch only
	run(app, "checkout", "-q", "-b", "local-only")
	write(filepath.Join(app, "b.txt"), "b")
	run(app, "add", ".")
	run(app, "commit", "-q", "-m", "local")
	run(app, "checkout", "-q", "main")
	// worktrees: one with changes, one deleted
	wt := filepath.Join(tmp, "wt1")
	run(app, "worktree", "add", "-q", "-b", "wip", wt)
	write(filepath.Join(wt, "c.txt"), "c")
	gone := filepath.Join(tmp, "wt2")
	run(app, "worktree", "add", "-q", "-b", "old", gone)
	os.RemoveAll(gone)
	// uncommitted change in the main checkout
	write(filepath.Join(app, "a.txt"), "changed")

	lonely := filepath.Join(root, "lonely")
	os.MkdirAll(lonely, 0o755)
	run(lonely, "init", "-q", "-b", "main")
	write(filepath.Join(lonely, "x"), "x")
	run(lonely, "add", ".")
	run(lonely, "commit", "-q", "-m", "x")

	os.MkdirAll(filepath.Join(root, "notes"), 0o755)
	os.MkdirAll(filepath.Join(root, "clean"), 0o755)
	run(filepath.Join(root, "clean"), "init", "-q", "-b", "main")
	write(filepath.Join(root, "clean", "x"), "x")
	run(filepath.Join(root, "clean"), "add", ".")
	run(filepath.Join(root, "clean"), "commit", "-q", "-m", "x")
	os.MkdirAll(filepath.Join(root, "skipme"), 0o755)
	os.MkdirAll(filepath.Join(root, "scratch"), 0o755)

	data := filepath.Join(tmp, "data")
	write(filepath.Join(data, "projects-config.json"), `{"roots":["`+root+`"],"ignore":["skipme"],"localOnly":["clean","scratch"]}`)
	rep := buildProjectsReport(data)
	if len(rep.Errors) > 0 || !rep.Configured {
		t.Fatalf("errors %v configured %v", rep.Errors, rep.Configured)
	}
	byName := map[string]Project{}
	for _, p := range rep.Projects {
		byName[p.Name] = p
	}
	if _, ok := byName["skipme"]; ok || len(rep.Projects) != 5 {
		t.Fatalf("projects: %d %v", len(rep.Projects), byName)
	}
	kinds := func(p Project) string {
		var k []string
		for _, i := range p.Issues {
			k = append(k, i.Kind)
		}
		return strings.Join(k, ",")
	}
	a := byName["app"]
	if a.Status != "attention" || a.ChangeCount != 1 || a.Remote == "" || a.DefaultBranch != "main" {
		t.Fatalf("app: %+v", a)
	}
	if got := kinds(a); got != "uncommitted,unpushed,worktree-changes,merged,worktree-missing" {
		t.Errorf("app issues: %s (%v)", got, a.Issues)
	}
	for _, b := range a.Branches {
		switch b.Name {
		case "local-only":
			if b.Unpushed != 1 || b.Merged {
				t.Errorf("local-only: %+v", b)
			}
		case "done":
			if !b.Merged || b.Unpushed != 0 {
				t.Errorf("done: %+v", b)
			}
		}
	}
	if got := kinds(byName["lonely"]); got != "noremote" {
		t.Errorf("lonely: %s", got)
	}
	if n := byName["notes"]; n.Git || n.Status != "attention" {
		t.Errorf("notes: %+v", n)
	}
	if s := byName["scratch"]; s.Git || s.Status != "clean" || kinds(s) != "localonly" {
		t.Errorf("scratch (local only, not git): %+v", s)
	}
	if c := byName["clean"]; c.Status != "clean" || kinds(c) != "localonly" {
		t.Errorf("clean (local only): %+v", c)
	}
	// Sorted: attention first, by name
	if rep.Projects[0].Name != "app" {
		t.Errorf("order: %s first", rep.Projects[0].Name)
	}
}

func TestProjectsDefaultRootsQuiet(t *testing.T) {
	// No config and none of the default folders: no errors, no projects.
	t.Setenv("HOME", t.TempDir())
	rep := buildProjectsReport(t.TempDir())
	if rep.Configured || len(rep.Errors) > 0 || len(rep.Projects) != 0 {
		t.Fatalf("%+v", rep)
	}
}
