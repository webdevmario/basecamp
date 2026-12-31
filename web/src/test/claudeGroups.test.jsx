import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { claudeItems, firstSentence, hookMoment, hookName, mergeServers } from "../claudeGroups";
import ClaudeView from "../ClaudeView";

describe("firstSentence", () => {
  it("stops at the first sentence, not at a file name or an abbreviation", () => {
    expect(firstSentence("Save the work. Use when he says wrap up.")).toBe("Save the work");
    expect(firstSentence("Reads BOARD.md, e.g. for a project. Then acts.")).toBe(
      "Reads BOARD.md, e.g. for a project",
    );
    expect(firstSentence("No full stop")).toBe("No full stop");
    expect(firstSentence(undefined)).toBe("");
  });
});

describe("hooks", () => {
  it("are named after the script, or the program", () => {
    expect(hookName("python3 ~/.claude/hooks/guard.py")).toBe("guard.py");
    expect(hookName("/bin/sh -c 'tool start --quiet || true'")).toBe("tool");
    expect(hookName("/usr/local/bin/tool --x")).toBe("tool");
  });
  it("say when they run", () => {
    expect(hookMoment({ event: "PreToolUse", matcher: "Bash" })).toBe("Before Claude runs a command");
    expect(hookMoment({ event: "PostToolUse", matcher: "Edit" })).toBe("After Claude uses Edit");
    expect(hookMoment({ event: "PreToolUse" })).toBe("Before Claude uses a tool");
    expect(hookMoment({ event: "Stop" })).toBe("When Claude finishes");
    expect(hookMoment({ event: "SomethingNew" })).toBe("SomethingNew");
  });
});

it("lists a server set up in two apps once, with the backup state that needs attention", () => {
  const got = mergeServers([
    { name: "books", app: "Claude Code", command: "a", backup: "saved" },
    { name: "books", app: "Claude desktop", command: "a", backup: "pending" },
    { name: "books", app: "Claude desktop", command: "b", backup: "saved" },
  ]);
  expect(got.map((m) => [m.apps.length, m.backup])).toEqual([
    [2, "pending"],
    [1, "saved"],
  ]);
});

const DATA = {
  generatedAt: new Date().toISOString(),
  backup: { repoReady: true, saved: 3, pending: 0, blocked: 0, total: 3 },
  skills: [
    { name: "pickup", path: "p", description: "Pick up. More.", backup: "saved" },
    { name: "pdf", path: "d", synced: true, default: true, backup: "none" },
    { name: "lessons", path: "l", synced: true, backup: "none" },
  ],
  plugins: [
    { name: "tidy", kind: "plugin", enabled: true, source: "someone/tidy" },
    { name: "unused", kind: "marketplace" },
  ],
};
const page = (data, part) =>
  renderToStaticMarkup(
    <ClaudeView claude={{ data, error: null, loading: false, reload() {} }} part={part} />,
  );

describe("the pages", () => {
  it("keep an added skill with the custom ones even when it comes from claude.ai", () => {
    const { skills, defaults } = claudeItems(DATA);
    expect(skills.map((s) => s.name)).toEqual(["lessons", "pickup"]);
    expect(defaults.map((s) => s.name)).toEqual(["pdf"]);
  });
  it("list every group first, without the optional ones that are empty", () => {
    const html = page(DATA);
    expect(html).toContain('href="#claude/skills"');
    expect(html).toContain("lessons, pickup");
    expect(html).toMatch(/Plugins<span class="weak"> · 1</);
    expect(html).not.toContain("#claude/links");
    expect(html).not.toContain("alert");
  });
  it("show one group with a way back, and the list for a group that doesn't exist", () => {
    expect(page(DATA, "skills")).toContain('href="#claude"');
    expect(page(DATA, "skills")).toContain(">Skills</h1>");
    expect(page(DATA, "nothing")).toContain(">Claude</h1>");
  });
  it("say it at the top when the backup refuses a file", () => {
    const html = page({ ...DATA, backup: { repoReady: true, blocked: 1 } });
    expect(html).toContain("1 file not saved");
    expect(html).toContain('href="#configs"');
  });
  it("offer another try on a group page when the last check failed", () => {
    const claude = { data: DATA, error: "no answer", loading: false, reload() {} };
    const html = renderToStaticMarkup(<ClaudeView claude={claude} part="skills" />);
    expect(html).toContain("Check again");
    expect(html).toContain("pickup");
    expect(page(DATA, "skills")).not.toContain("Check again");
  });
  it("mark a group with something the backup refused, without counting rows as files", () => {
    const hook = { event: "Stop", command: "a.py", backup: "blocked" };
    expect(page({ ...DATA, hooks: [hook, hook] })).toContain("Not saved</span>");
  });
  it("open with nothing set up at all", () => {
    for (const part of [undefined, "skills", "hooks", "mcp", "plugins", "preferences", "settings", "links"])
      expect(page({ generatedAt: DATA.generatedAt }, part)).toContain("page-title");
  });
});
