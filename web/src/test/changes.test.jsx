import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import { acceptedText, changeSummary, changeTitle, itemFacts, shorten, wordDiff } from "../changeText";
import ChangesView, { changesCount } from "../ChangesView";

const NOW = Date.parse("2026-01-05T10:00:00Z");
const item = (id, extra) => ({
  id,
  kind: "new",
  group: "startup",
  name: id,
  detail: "/opt/tool",
  fingerprint: "a",
  ...extra,
});
const off = {
  id: "protection:firewall",
  kind: "off",
  group: "protection",
  name: "Firewall",
  fingerprint: "t",
};
const report = (extra) => ({
  checkedAt: "2026-01-05T09:50:00Z",
  protections: [
    { id: "filevault", name: "FileVault", status: "on" },
    { id: "firewall", name: "Firewall", status: "off" },
    { id: "sip", name: "System Integrity Protection", status: "unknown" },
  ],
  changes: [],
  startup: 3,
  profiles: 1,
  errors: [],
  history: [],
  ...extra,
});
const html = (data, error = null) =>
  renderToStaticMarkup(<ChangesView changes={{ data, error, reload() {} }} now={NOW} />);

test("the sidebar counts only changes to review", () => {
  expect(changesCount({ data: report() })).toBeNull();
  expect(changesCount({ data: null })).toBeNull();
  expect(changesCount({ data: report({ changes: [off] }) })).toEqual({ n: 1, tone: "warning" });
});

test("what is read out says what was accepted", () => {
  expect(acceptedText([item("a")])).toBe("Accepted a.");
  expect(acceptedText([off])).toBe("Firewall stays off.");
  expect(acceptedText([item("a"), off])).toBe("Accepted 2 changes.");
});

test("titles say what kind of change it is", () => {
  expect(changeTitle(off)).toBe("Turned off");
  expect(changeTitle(item("a"))).toBe("New startup item");
  expect(changeTitle(item("a", { kind: "changed", group: "profile" }))).toBe("Changed configuration profile");
});

test("a quiet Mac shows protections and nothing to review", () => {
  const out = html(report());
  expect(out).toContain("Nothing new.");
  expect(out).toContain("Couldn&#x27;t check");
  expect(out).not.toContain("Accept all");
  expect(out).not.toContain("have stopped");
});

const marked = (parts) => parts.map((p) => (p.changed ? `[${p.text}]` : p.text)).join("");
const diff = (a, b) => {
  const d = wordDiff(a, b);
  return [marked(d.was), marked(d.now)];
};

test("only the words that changed are highlighted", () => {
  expect(diff("/opt/a --port 80 -v", "/opt/a --port 81 -v")).toEqual([
    "/opt/a --port [80] -v",
    "/opt/a --port [81] -v",
  ]);
  expect(diff("/opt/a", "/opt/a --new")).toEqual(["/opt/a", "/opt/a[ --new]"]);
  expect(diff("run /tmp/x.log", "run /var/logs/y.log")).toEqual([
    "run /[tmp/x.log]",
    "run /[var/logs/y.log]",
  ]);
  expect(diff("", "/opt/a")).toEqual(["", "[/opt/a]"]);
});

test("long parts that stayed the same are cut, never the changed ones", () => {
  const long = "word ".repeat(40);
  const { now } = wordDiff(`${long}a ${long}`, `${long}b ${long}`);
  const short = shorten(now);
  expect(short.map((p) => p.changed)).toEqual([false, true, false]);
  expect(short[0].text.startsWith("…")).toBe(true);
  expect(short[1].text).toBe("b");
  expect(short[2].text.endsWith("…")).toBe(true);
});

test("a changed setting is named, and the command is said to be the same", () => {
  const edits = [{ key: "StandardOutPath", kind: "changed", was: "/tmp/a.log", now: "/tmp/b.log" }];
  const c = item("a", { kind: "changed", edits });
  const out = html(report({ changes: [c, off] }));
  expect(out).toContain("Log file changed");
  expect(out).toContain("<del>a.log</del>");
  expect(out).toContain("<ins>b.log</ins>");
  expect(out).toContain("The command is the same.");
  expect(out).toContain("Accept all");
  expect(changeSummary(c)).toBe("Log file changed");
  expect(changeSummary(item("a"))).toBe("New startup item");
});

test("a hidden value is never shown as a difference", () => {
  const edits = [{ key: "EnvironmentVariables.X", kind: "changed", was: "•••", now: "•••", hidden: true }];
  const out = html(report({ changes: [item("a", { kind: "changed", edits })] }));
  expect(out).toContain("Environment variable X changed");
  expect(out).toContain("kept hidden");
  expect(out).not.toContain("•••");
});

test("a new item says when it runs and with which rights", () => {
  const c = item("a", {
    when: "at 03:00 daily",
    app: "Tool.app",
    rights: "The whole Mac, with full admin rights",
  });
  expect(itemFacts(c)).toBe("Runs at 03:00 daily. Opens something in Tool.app. Has full admin rights.");
  expect(itemFacts(item("b", { rights: "Your account" }))).toBe("");
});

test("the history offers Undo only where it works, and says why not", () => {
  const entry = (id, extra) => ({ at: "2026-01-05T09:55:00Z", change: item(id), ...extra });
  const out = html(report({ history: [entry("a"), entry("b", { kept: "No longer on this Mac" })] }));
  expect(out).toContain("Accepted 5 min ago");
  expect(out).toContain("Undo accepting a");
  expect(out).not.toContain("Undo accepting b");
  expect(out).toContain("no longer on this mac");
  expect(html(report())).not.toContain("History");
  const many = Array.from({ length: 7 }, (_, i) => entry(`n${i}`));
  expect(html(report({ history: many }))).toContain("Show all 7");
});

test("stopped and failed checks are shown", () => {
  expect(html(report({ checkedAt: "2026-01-05T08:00:00Z" }))).toContain("have stopped");
  expect(html(report({ errors: ["Couldn't check Firewall"] }))).toContain("check Firewall");
  expect(html(null, "The first check hasn't run yet.")).toContain("hasn&#x27;t run yet");
});
