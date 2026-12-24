import { describe, expect, it } from "vitest";
import { percent, assessCategory, globalHealth } from "../health";
import { cleanNotes, applyNoteChanges, withLocalNotes } from "../notes";
import { splitPkg, generatePlaybook } from "../playbook";

describe("health scores", () => {
  it("rounds down, so an issue never shows 100", () => {
    expect(percent(299, 300)).toBe(99);
    expect(percent(0, 0)).toBe(100);
    const items = Array.from({ length: 300 }, (_, i) => ({ name: `x${i}`, status: i ? "active" : "stale" }));
    expect(assessCategory({ id: "x", items }).score).toBe(99);
    expect(globalHealth([{ items }])).toBe(99);
  });
});

describe("notes", () => {
  it("drops anything that is not a string note", () => {
    expect(cleanNotes(null)).toEqual({});
    expect(cleanNotes(["a"])).toEqual({});
    expect(cleanNotes({ a: "x", b: 3, c: "  " })).toEqual({ a: "x" });
  });
  it("applies changes, empty text deletes", () => {
    expect(applyNoteChanges({ a: "x", b: "y" }, { a: "", c: "z" })).toEqual({ b: "y", c: "z" });
  });
});

describe("notes written while the server was away", () => {
  it("adds them, and keeps both when each side has its own", () => {
    const server = { a: "old", same: "x", longer: "x and more" };
    const local = { a: "new", b: "only here", same: "x", longer: "x" };
    expect(withLocalNotes(server, local)).toEqual({ a: "old\n\nnew", b: "only here" });
    expect(withLocalNotes(server, {})).toEqual({});
  });
});

describe("playbook", () => {
  it("splits scoped and plain package names", () => {
    expect(splitPkg("@scope/pkg@1.2.0")).toEqual({ name: "@scope/pkg", version: "1.2.0" });
    expect(splitPkg("typescript@5.0.0")).toEqual({ name: "typescript", version: "5.0.0" });
    expect(splitPkg("nover")).toEqual({ name: "nover", version: "" });
  });
  it("loads brew, nvm and pyenv before using them", () => {
    const script = generatePlaybook({
      meta: { hostname: "mac", lastScan: "2026-12-11T00:00:00Z" },
      categories: [
        {
          id: "versions",
          items: [
            {
              name: "node",
              versionManager: "nvm",
              versions: [{ version: "22.1.0", globals: ["pnpm@9.0.0"] }],
            },
            {
              name: "python",
              versionManager: "pyenv",
              versions: [{ version: "3.12.1", globals: ["black@24.1"] }],
            },
          ],
        },
      ],
    });
    expect(script).toMatch(/shellenv/);
    const nvmLoad = script.indexOf('. "$NVM_DIR/nvm.sh"');
    expect(nvmLoad).toBeGreaterThan(-1);
    expect(nvmLoad).toBeLessThan(script.indexOf("nvm install 22.1.0"));
    expect(script.indexOf("pyenv init")).toBeLessThan(script.indexOf("pyenv shell 3.12.1"));
  });
});
