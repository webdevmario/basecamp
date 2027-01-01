import { describe, expect, it } from "vitest";
import { branchesToShow } from "../ProjectDetail";
import { restCommands, tidyWords, toTidy } from "../projectTidy";
import { projectsCount, summaryLine } from "../ProjectsView";

const repo = (over = {}) => ({
  name: "app",
  path: "/p/app",
  git: true,
  branch: "main",
  defaultBranch: "main",
  remote: "me/app",
  changeCount: 0,
  behind: 0,
  branches: [],
  worktrees: [],
  issues: [],
  ...over,
});

describe("toTidy", () => {
  it("lists only what the server says is left over, and skips tidy repos", () => {
    const branches = [
      { name: "main", current: true },
      { name: "done", merged: true, leftover: true },
      { name: "in-use", merged: true, worktree: "/tmp/in-use" },
    ];
    const worktrees = [
      { path: "/tmp/gone", missing: true, forget: true },
      { path: "/tmp/usb", missing: true, locked: true },
    ];
    expect(toTidy([repo(), repo({ name: "b", branches, worktrees })])).toEqual([
      { name: "b", path: "/p/app", branches: ["done"], worktrees: 1 },
    ]);
  });
  it("says it in words", () => {
    expect(tidyWords(1, 0)).toBe("1 branch");
    expect(tidyWords(34, 1)).toBe("34 branches and 1 missing worktree");
  });
});

describe("branchesToShow", () => {
  it("leaves out finished branches, and the default branch when nothing is up with it", () => {
    const names = (branches) => branchesToShow(repo({ branches })).map((b) => b.name);
    expect(names([{ name: "main" }, { name: "done", leftover: true }, { name: "wip", unpushed: 1 }])).toEqual(
      ["wip"],
    );
    expect(names([{ name: "main", unpushed: 2 }])).toEqual(["main"]);
    expect(names([{ name: "merged", merged: true, worktree: "/tmp/w" }])).toEqual([]);
  });
});

describe("restCommands", () => {
  it("removes clean worktrees on merged branches, never locked, changed or unmerged ones", () => {
    const branches = [
      { name: "a", merged: true },
      { name: "b", merged: false },
    ];
    const worktrees = [
      { path: "/tmp/my wt", branch: "a", changeCount: 0 },
      { path: "/tmp/b", branch: "b", changeCount: 0 },
      { path: "/tmp/changed", branch: "a", changeCount: 1 },
      { path: "/tmp/locked", branch: "a", changeCount: 0, locked: true },
      { path: "/tmp/gone", branch: "a", changeCount: 0, missing: true },
    ];
    expect(restCommands(repo({ branches, worktrees }))).toEqual([
      "git -C /p/app worktree remove '/tmp/my wt'",
    ]);
  });

  it("pulls only a clean default branch that is behind", () => {
    expect(restCommands(repo({ behind: 2 }))).toEqual(["git -C /p/app pull --ff-only"]);
    expect(restCommands(repo({ behind: 2, changeCount: 1 }))).toEqual([]);
    expect(restCommands(repo({ behind: 2, branch: "feature" }))).toEqual([]);
  });

  it("has nothing for a folder that is not a repo", () => {
    expect(restCommands({ git: false, path: "/p/x" })).toEqual([]);
  });
});

describe("summaryLine and projectsCount", () => {
  it("shows the first issue and how many more", () => {
    expect(summaryLine(repo({ issues: [{ text: "A" }, { text: "B" }] }))).toBe("A (+1 more)");
    expect(summaryLine(repo({ lastSubject: "Fix it" }))).toBe("Fix it");
  });
  it("counts repos that need attention", () => {
    expect(
      projectsCount({
        data: { projects: [{ status: "attention" }, { status: "tidy" }, { status: "attention" }] },
      }),
    ).toEqual({ n: 2, tone: "warning" });
    expect(projectsCount({ data: { projects: [{ status: "clean" }] } })).toBe(null);
    expect(projectsCount({ data: null })).toBe(null);
  });
});
