package main

// Tidying removes only what is left over from finished work: local branches whose every commit is on
// the default branch or on a remote, and git's memory of worktrees whose folder is gone. It never
// touches a file, a stash, a remote, or a branch that is checked out anywhere.
//
// Worktree folders stay: removing one also deletes the files git ignores in it (.env, local data), and
// a Claude session may still be using it. A new session's branch has no commits yet, so it looks merged.

// TidyResult is what a tidy-up did.
type TidyResult struct {
	Removed []TidiedBranch `json:"removed"`
	Failed  []TidyFailure  `json:"failed"`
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

// leftover says whether a branch can go without losing a commit. pushed is false when git couldn't say
// which commits are on a remote.
func leftover(b ProjectBranch, defName string, pushed bool) bool {
	if b.Current || b.Worktree != "" || b.Name == defName || !pushed || b.Unpushed > 0 {
		return false
	}
	return b.Merged || b.Gone
}

func tidyProject(p Project, res *TidyResult) {
	if !p.Git || p.Error != "" {
		return
	}
	fail := func(what string, err error) {
		res.Failed = append(res.Failed, TidyFailure{p.Name, what, err.Error()})
	}
	for _, wt := range p.Worktrees {
		if wt.Missing && !wt.Locked {
			if _, err := pgit(p.Path, "worktree", "prune"); err != nil {
				fail("worktrees", err)
			}
			break
		}
	}
	// Read again, so nothing that changed since the check is removed.
	defName, defRef := defaultBranch(p.Path)
	for _, b := range listBranches(p.Path, defName, defRef, p.Remote != "", listWorktrees(p.Path)) {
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
