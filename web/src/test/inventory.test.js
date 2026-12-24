import { describe, expect, it } from "vitest";
import { assessCategory, filterInventory, globalHealth, readScan } from "../health";
import { jobsCount, jobsStale } from "../JobsView";

const categories = [
  {
    id: "versions",
    label: "Runtimes",
    items: [
      {
        name: "Node.js",
        detail: "22 via nvm",
        status: "current",
        versions: [{ version: "22", globals: ["@scope/tool@1"] }],
      },
    ],
  },
  {
    id: "services",
    label: "Services",
    items: [
      { name: "db", status: "failed", systemNote: "Check log" },
      { name: "task", status: "loaded" },
      { name: "missing", status: "unfamiliar" },
    ],
  },
  { id: "fonts", label: "Fonts", items: null },
];
const noteFor = (cat, name) => (cat === "services" && name === "task" ? "nightly copy" : "");

describe("inventory", () => {
  it("matches all search terms across fields and notes without modifying the scan", () => {
    expect(filterInventory(categories, "  NVM  @scope/tool ", false, noteFor)).toEqual([categories[0]]);
    expect(filterInventory(categories, "services COPY", false, noteFor)[0].items[0].name).toBe("task");
    expect(filterInventory(categories, "check log", true, noteFor)[0].items).toHaveLength(1);
    expect(filterInventory(categories, "copy", true, noteFor)).toEqual([]);
    expect(categories[1].items).toHaveLength(3);
  });

  it("counts exactly the flagged rows in the inventory score and filter", () => {
    expect(assessCategory(categories[1])).toMatchObject({ total: 3, issues: 2, score: 33 });
    expect(globalHealth(categories)).toBe(50);
    expect(filterInventory(categories, "", true, noteFor)[0].items.map((i) => i.name)).toEqual([
      "db",
      "missing",
    ]);
  });

  it("accepts null item lists and rejects damaged reports", () => {
    const report = { meta: { hostname: "mac" }, categories };
    expect(readScan(report)).toBe(report);
    expect(() => readScan({})).toThrow();
    expect(() => readScan({ ...report, categories: [{ ...categories[0], items: [null] }] })).toThrow();
    expect(() =>
      readScan({ ...report, categories: [{ ...categories[0], items: [{ name: "x", versions: [null] }] }] }),
    ).toThrow();
  });
});

describe("job summaries", () => {
  it("includes warnings alongside failures without double counting", () => {
    const jobs = [{ red: true, status: "failed" }, { status: "warning" }, { status: "ok" }];
    expect(jobsCount({ data: { jobs } })).toEqual({ n: 2, tone: "error" });
    expect(jobsCount({ data: { jobs: null } })).toBeNull();
  });
  it("flags missing and outdated check times", () => {
    expect(jobsStale({})).toBe(true);
    expect(jobsStale({ generatedAt: "2001-01-01T00:00:00Z" })).toBe(true);
    expect(jobsStale({ generatedAt: new Date().toISOString() })).toBe(false);
  });
});
