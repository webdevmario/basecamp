import { describe, expect, it } from "vitest";
import { cleanupCommands, projectsCount, summaryLine } from "../ProjectsView";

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

describe("cleanupCommands", () => {
  it("deletes only merged or remote-backed branches, never the current one", () => {
    const cmds = cleanupCommands(
      repo({
        branches: [
          { name: "main", current: true, merged: false, unpushed: 0 },
          { name: "done", merged: true, unpushed: 0 },
          { name: "gone-but-pushed", gone: true, merged: false, unpushed: 0 },
          { name: "gone-with-work", gone: true, merged: false, unpushed: 2 },
          { name: "wip", merged: false, unpushed: 3 },
        ],
      }),
    );
    expect(cmds[0]).toBe("git -C /p/app branch -d done");
    expect(cmds[1]).toMatch(/^git -C \/p\/app branch -D gone-but-pushed /);
    expect(cmds.join("\n")).not.toMatch(/gone-with-work|wip/);
  });

  it("removes clean worktrees on merged branches and prunes missing ones", () => {
    const cmds = cleanupCommands(
      repo({
        branches: [
          { name: "a", merged: true, unpushed: 0 },
          { name: "b", merged: false, unpushed: 1 },
          { name: "c", merged: true, unpushed: 0 },
        ],
        worktrees: [
          { path: "/tmp/my wt", branch: "a", changeCount: 0 },
          { path: "/tmp/b", branch: "b", changeCount: 0 },
          { path: "/tmp/c", branch: "c", missing: true },
        ],
      }),
    );
    expect(cmds).toEqual([
      "git -C /p/app worktree remove '/tmp/my wt' && git -C /p/app branch -d a",
      "git -C /p/app worktree prune && git -C /p/app branch -d c",
    ]);
  });

  it("pulls only a clean default branch that is behind", () => {
    expect(cleanupCommands(repo({ behind: 2 }))).toEqual(["git -C /p/app pull --ff-only"]);
    expect(cleanupCommands(repo({ behind: 2, changeCount: 1 }))).toEqual([]);
    expect(cleanupCommands(repo({ behind: 2, branch: "feature" }))).toEqual([]);
  });

  it("has nothing for a folder that is not a repo", () => {
    expect(cleanupCommands({ git: false, path: "/p/x" })).toEqual([]);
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
