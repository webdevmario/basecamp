import { describe, expect, it } from "vitest";
import { backupSummary, claudeCount, splitSkills } from "../ClaudeView";

describe("backupSummary", () => {
  it("puts secrets first, then pending files, then all saved", () => {
    expect(backupSummary({ repoReady: true, blocked: 1, pending: 3 })).toEqual({
      tone: "error",
      text: "1 file not saved: it looks like a secret",
    });
    expect(backupSummary({ repoReady: true, blocked: 0, pending: 2 }).text).toBe(
      "2 files wait for the next save",
    );
    expect(backupSummary({ repoReady: true, blocked: 0, pending: 0 }).tone).toBe("success");
  });
  it("says when there is no backup repo", () => {
    expect(backupSummary({ repoReady: false, pending: 5 }).tone).toBe("warning");
    expect(backupSummary(undefined).tone).toBe("neutral");
  });
});

describe("claudeCount", () => {
  it("counts only files the backup refuses", () => {
    expect(claudeCount({ data: { backup: { blocked: 2, pending: 9 } } })).toEqual({ n: 2, tone: "error" });
    expect(claudeCount({ data: { backup: { blocked: 0, pending: 9 } } })).toBeNull();
    expect(claudeCount({ data: null })).toBeNull();
  });
});

describe("splitSkills", () => {
  it("keeps an added skill with the custom ones even when it comes from claude.ai", () => {
    const { custom, defaults } = splitSkills([
      { name: "pickup" },
      { name: "pdf", synced: true, default: true },
      { name: "lessons", synced: true },
    ]);
    expect(custom.map((s) => s.name)).toEqual(["lessons", "pickup"]);
    expect(defaults.map((s) => s.name)).toEqual(["pdf"]);
    expect(splitSkills(undefined)).toEqual({ custom: [], defaults: [] });
  });
});
