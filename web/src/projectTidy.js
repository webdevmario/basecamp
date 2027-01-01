// What a repo on the Projects page has left over from finished work. basecamp removes the branches itself
// (POST /api/projects/tidy); the commands are for what it leaves to the user.

const sq = (s) => (/^[\w@%+=:,./~-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);

/** The branches a tidy-up removes, and how many worktrees whose folder is gone it forgets. */
export function leftovers(p) {
  return {
    branches: (p.branches || []).filter((b) => b.leftover).map((b) => b.name),
    worktrees: (p.worktrees || []).filter((w) => w.missing && !w.locked).length,
  };
}

/** The repos a tidy-up would change, with what it removes from each. */
export function toTidy(projects) {
  return projects
    .map((p) => ({ name: p.name, path: p.path, ...leftovers(p) }))
    .filter((p) => p.branches.length || p.worktrees);
}

const count = (n, one, many) => (n === 1 ? `1 ${one}` : `${n.toLocaleString("en-US")} ${many}`);

/** "12 branches and 1 missing worktree". */
export function tidyWords(branches, worktrees) {
  return [
    branches > 0 && count(branches, "branch", "branches"),
    worktrees > 0 && count(worktrees, "missing worktree", "missing worktrees"),
  ]
    .filter(Boolean)
    .join(" and ");
}

/** Terminal commands for the rest: clean worktrees on merged branches, and a main branch that is behind. */
export function restCommands(p) {
  if (!p.git) return [];
  const g = `git -C ${sq(p.path)}`;
  const merged = new Set((p.branches || []).filter((b) => b.merged).map((b) => b.name));
  const out = (p.worktrees || [])
    .filter((w) => !w.missing && !w.locked && w.changeCount === 0 && merged.has(w.branch))
    .map((w) => `${g} worktree remove ${sq(w.path)}`);
  if (p.behind > 0 && p.changeCount === 0 && p.branch === p.defaultBranch) out.push(`${g} pull --ff-only`);
  return out;
}

/** Asks basecamp to tidy one repo, or all of them without a path. */
export async function tidy(path) {
  const r = await fetch("/api/projects/tidy", {
    method: "POST",
    headers: { "X-Basecamp": "1", "Content-Type": "application/json" },
    body: JSON.stringify(path ? { path } : {}),
  });
  if (!r.ok) throw new Error(`The tidy-up didn’t run (basecamp answered ${r.status}). Try again.`);
  return r.json();
}
