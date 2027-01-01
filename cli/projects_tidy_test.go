package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type tidyRepo struct {
	t    *testing.T
	tmp  string
	data string
	app  string
}

// newTidyRepo makes a real repo "app" with a remote, in a project folder of its own.
func newTidyRepo(t *testing.T) *tidyRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	tmp := t.TempDir()
	r := &tidyRepo{t: t, tmp: tmp, data: filepath.Join(tmp, "data"), app: filepath.Join(tmp, "projects", "app")}
	remote := filepath.Join(tmp, "remote.git")
	for _, dir := range []string{r.data, r.app, remote} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	cfg, _ := json.Marshal(ProjectsConfig{Roots: []string{filepath.Join(tmp, "projects")}})
	if err := os.WriteFile(projectsConfigPath(r.data), cfg, 0o644); err != nil {
		t.Fatal(err)
	}
	r.git(remote, "init", "-q", "--bare", "-b", "main")
	r.git(r.app, "init", "-q", "-b", "main")
	r.commit(r.app, "first")
	r.git(r.app, "remote", "add", "origin", remote)
	r.git(r.app, "push", "-q", "-u", "origin", "main")
	return r
}

func (r *tidyRepo) git(dir string, args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t", "GIT_CONFIG_GLOBAL=/dev/null")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *tidyRepo) commit(dir, name string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git(dir, "add", ".")
	r.git(dir, "commit", "-q", "-m", name)
}

// branch makes a branch with one commit of its own and goes back to main.
func (r *tidyRepo) branch(name string) {
	r.t.Helper()
	r.git(r.app, "checkout", "-q", "-b", name)
	r.commit(r.app, name)
	r.git(r.app, "checkout", "-q", "main")
}

func (r *tidyRepo) branches() []string {
	return strings.Fields(r.git(r.app, "for-each-ref", "--format=%(refname:short)", "refs/heads"))
}

func (r *tidyRepo) tidy(body string, header bool) (int, TidyResult) {
	r.t.Helper()
	mux := http.NewServeMux()
	registerProjectsRoutes(mux, r.data)
	req := httptest.NewRequest("POST", "/api/projects/tidy", strings.NewReader(body))
	if header {
		req.Header.Set("X-Basecamp", "1")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, req)
	var res TidyResult
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil {
			r.t.Fatal(err)
		}
	}
	return w.Code, res
}

func TestTidyRemovesOnlyFinishedBranches(t *testing.T) {
	r := newTidyRepo(t)
	// On main, one of them never pushed under its own name.
	r.branch("merged")
	r.git(r.app, "merge", "-q", "--no-ff", "-m", "merge", "merged")
	r.git(r.app, "push", "-q")
	// Merged here, but main itself isn't pushed yet, so its commit is only on this Mac.
	r.branch("merged-not-pushed")
	r.git(r.app, "merge", "-q", "--no-ff", "-m", "merge 2", "merged-not-pushed")
	// Deleted on the remote: one whose commit is on another remote branch, one whose commit is nowhere else.
	for _, name := range []string{"gone-safe", "gone-work"} {
		r.branch(name)
		r.git(r.app, "push", "-q", "-u", "origin", name)
	}
	r.git(r.app, "push", "-q", "origin", "gone-safe:kept")
	r.git(r.app, "push", "-q", "origin", "--delete", "gone-safe", "gone-work")
	r.branch("local-work")
	// Checked out in worktrees: in use, and folder gone.
	r.git(r.app, "worktree", "add", "-q", "-b", "in-use", filepath.Join(r.tmp, "in-use"), "origin/main")
	r.git(r.app, "worktree", "add", "-q", "-b", "folder-gone", filepath.Join(r.tmp, "folder-gone"), "origin/main")
	if err := os.RemoveAll(filepath.Join(r.tmp, "folder-gone")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.app, "draft"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	was := r.git(r.app, "rev-parse", "--short", "merged")

	code, res := r.tidy(`{"path":"`+r.app+`"}`, true)
	if code != http.StatusOK || len(res.Failed) > 0 {
		t.Fatalf("%d %+v", code, res)
	}
	var removed []string
	for _, b := range res.Removed {
		removed = append(removed, b.Branch)
		if b.Branch == "merged" && b.Was != was {
			t.Errorf("merged was %s, got %s", was, b.Was)
		}
	}
	slices.Sort(removed)
	if want := []string{"folder-gone", "gone-safe", "merged"}; !slices.Equal(removed, want) {
		t.Errorf("removed %v, want %v", removed, want)
	}
	if want := []string{"gone-work", "in-use", "local-work", "main", "merged-not-pushed"}; !slices.Equal(r.branches(), want) {
		t.Errorf("left %v, want %v", r.branches(), want)
	}
	if !fileExists(filepath.Join(r.app, "draft")) || !fileExists(filepath.Join(r.tmp, "in-use", "first")) {
		t.Error("files must stay")
	}
	if _, res = r.tidy(`{}`, true); len(res.Removed)+len(res.Failed) > 0 {
		t.Errorf("a second time finds nothing, got %+v", res)
	}
}

func TestTidyRequests(t *testing.T) {
	r := newTidyRepo(t)
	r.git(r.app, "branch", "done")
	for _, c := range []struct {
		body   string
		header bool
		want   int
	}{
		{`{}`, false, http.StatusForbidden},
		{`nope`, true, http.StatusBadRequest},
		{`{"path":"` + r.tmp + `"}`, true, http.StatusNotFound},
	} {
		if code, _ := r.tidy(c.body, c.header); code != c.want {
			t.Errorf("%s: got %d, want %d", c.body, code, c.want)
		}
	}
	if !slices.Contains(r.branches(), "done") {
		t.Error("a refused request must not remove anything")
	}
}

func TestLeftover(t *testing.T) {
	merged, gone := ProjectBranch{Name: "b", Merged: true}, ProjectBranch{Name: "b", Gone: true}
	for _, c := range []struct {
		why    string
		b      ProjectBranch
		def    string
		remote remoteCheck
		want   bool
	}{
		{"merged and pushed", merged, "main", remoteChecked, true},
		{"merged, and there is no remote", merged, "main", remoteNone, true},
		{"git couldn't say what is pushed", merged, "main", remoteUnknown, false},
		{"the default branch", merged, "b", remoteChecked, false},
		{"gone and pushed", gone, "main", remoteChecked, true},
		{"gone says nothing without a remote", gone, "main", remoteNone, false},
		{"gone, and git couldn't say", gone, "main", remoteUnknown, false},
	} {
		if got := leftover(c.b, c.def, c.remote); got != c.want {
			t.Errorf("%s: got %v", c.why, got)
		}
	}
}

// A branch can track another local branch. Removing that one makes this one look deleted on a remote.
func TestTidyKeepsWorkWithoutARemote(t *testing.T) {
	r := newTidyRepo(t)
	r.git(r.app, "remote", "remove", "origin")
	r.git(r.app, "branch", "base")
	r.git(r.app, "checkout", "-q", "-b", "work", "--track", "base")
	r.commit(r.app, "work")
	r.git(r.app, "checkout", "-q", "main")
	for range 2 {
		r.tidy(`{}`, true)
	}
	if want := []string{"main", "work"}; !slices.Equal(r.branches(), want) {
		t.Errorf("left %v, want %v", r.branches(), want)
	}
}

func TestTidyCountsForgottenWorktrees(t *testing.T) {
	r := newTidyRepo(t)
	dir := filepath.Join(r.tmp, "gone")
	r.git(r.app, "worktree", "add", "-q", "--detach", dir)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	if _, res := r.tidy(`{}`, true); res.Worktrees != 1 || len(res.Removed) != 0 {
		t.Errorf("got %+v", res)
	}
}

func TestTidyKeepsCommitsOfAMissingWorktree(t *testing.T) {
	r := newTidyRepo(t)
	dir, other := filepath.Join(r.tmp, "gone"), filepath.Join(r.tmp, "other")
	r.git(r.app, "worktree", "add", "-q", "--detach", dir)
	r.git(r.app, "worktree", "add", "-q", "-b", "finished", other)
	r.commit(dir, "only-here")
	for _, d := range []string{dir, other} {
		if err := os.RemoveAll(d); err != nil {
			t.Fatal(err)
		}
	}
	_, res := r.tidy(`{}`, true)
	if res.Worktrees != 0 || len(res.Removed) != 0 || len(res.Failed) != 0 {
		t.Errorf("got %+v", res)
	}
	if out := r.git(r.app, "worktree", "list"); !strings.Contains(out, "gone") {
		t.Errorf("git forgot the worktree: %s", out)
	}
	if p := buildProjectsReport(r.data).Projects[0]; p.Status != "attention" {
		t.Errorf("commits on no branch need attention: %+v", p.Issues)
	}
}

func TestWorktreeBesideItsRepoIsListedOnce(t *testing.T) {
	r := newTidyRepo(t)
	beside := filepath.Join(r.tmp, "projects", "app-feature")
	r.git(r.app, "worktree", "add", "-q", "-b", "feature", beside)
	rep := buildProjectsReport(r.data)
	if len(rep.Projects) != 1 || rep.Projects[0].Name != "app" || len(rep.Projects[0].Worktrees) != 1 {
		t.Fatalf("got %+v", rep.Projects)
	}
	if p := rep.Projects[0]; p.Status != "clean" {
		t.Errorf("a worktree on a merged branch may be in use, so there is nothing to tidy: %+v", p.Issues)
	}
}
