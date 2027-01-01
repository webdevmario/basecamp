package main

// Tidying removes only what is left over from finished work: local branches whose every commit is on
// the default branch or on a remote, and git's memory of worktrees whose folder is gone. It never
// touches a file, a stash, a remote, or a branch that is checked out anywhere.
//
// Worktree folders stay: removing one also deletes the files git ignores in it (.env, local data), and
// a Claude session may still be using it. A new session's branch has no commits yet, so it looks merged.

// TidyResult is what a tidy-up did.
type TidyResult struct {
	Removed   []TidiedBranch `json:"removed"`
	Worktrees int            `json:"worktrees"` // forgotten, because their folder was gone
	Failed    []TidyFailure  `json:"failed"`
}

// TidiedBranch keeps the commit, so `git branch <name> <was>` brings the branch back.
type TidiedBranch struct {
	Project string `json:"project"`
	Branch  string `json:"branch"`
	Was     string `json:"was"`
}

type TidyFailure struct {
	Project string `json:"project"`
	What    string `json:"what"`
	Why     string `json:"why"`
}

// remoteCheck is what is known about a branch's commits being on a remote.
type remoteCheck int

const (
	remoteUnknown remoteCheck = iota // git couldn't say
	remoteNone                       // the repo has no remote
	remoteChecked                    // ProjectBranch.Unpushed is right
)

// leftover says whether a branch can go without losing a commit. Gone only counts when its commits were
// checked: a branch that tracked another local branch is gone too, and may hold the only copy.
func leftover(b ProjectBranch, defName string, remote remoteCheck) bool {
	if b.Current || b.Worktree != "" || b.Name == defName || remote == remoteUnknown || b.Unpushed > 0 {
		return false
	}
	return b.Merged || (b.Gone && remote == remoteChecked)
}

// markForgettable says which worktrees git may forget. Git's record of a worktree that is on no branch can
// be the only thing that still points at its commits. Git forgets all missing worktrees or none, so one
// like that keeps them all.
func markForgettable(dir string, wts []ProjectWorktree) {
	keep := false
	for i, wt := range wts {
		if wt.Missing && !wt.Locked && wt.Branch == "" {
			n, err := pgit(dir, "rev-list", "--count", wt.Commit, "--not", "--branches", "--tags", "--remotes")
			wts[i].Unsaved = err != nil || n != "0"
			keep = keep || wts[i].Unsaved
		}
	}
	for i, wt := range wts {
		wts[i].Forget = wt.Missing && !wt.Locked && !keep
	}
}

func tidyProject(p Project, res *TidyResult) {
	if !p.Git || p.Error != "" {
		return
	}
	fail := func(what string, err error) {
		res.Failed = append(res.Failed, TidyFailure{p.Name, what, err.Error()})
	}
	// Everything is read again here, so nothing that changed since the check is removed.
	forget := 0
	for _, wt := range listWorktrees(p.Path) {
		if wt.Forget {
			forget++
		}
	}
	if forget > 0 {
		if _, err := pgit(p.Path, "worktree", "prune"); err != nil {
			fail("worktrees", err)
		} else {
			res.Worktrees += forget
		}
	}
	remotes, err := pgit(p.Path, "remote")
	if err != nil {
		fail("branches", err)
		return
	}
	defName, defRef := defaultBranch(p.Path)
	for _, b := range listBranches(p.Path, defName, defRef, remotes != "", listWorktrees(p.Path)) {
		if !b.Leftover {
			continue
		}
		// -D because -d compares with the branch checked out here, not with the default branch on the
		// remote. Git still refuses a branch that is checked out in a worktree.
		if _, err := pgit(p.Path, "branch", "-D", "--", b.Name); err != nil {
			fail(b.Name, err)
			continue
		}
		res.Removed = append(res.Removed, TidiedBranch{p.Name, b.Name, b.Commit})
	}
}
