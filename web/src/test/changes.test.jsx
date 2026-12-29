import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import ChangesView, { changeTitle, changesCount, reviewRows } from "../ChangesView";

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
  ...extra,
});
const html = (data, error = null) =>
  renderToStaticMarkup(<ChangesView changes={{ data, error, reload() {} }} now={NOW} />);

test("the sidebar counts only changes to review", () => {
  expect(changesCount({ data: report() })).toBeNull();
  expect(changesCount({ data: null })).toBeNull();
  expect(changesCount({ data: report({ changes: [off] }) })).toEqual({ n: 1, tone: "warning" });
});

test("accepted rows keep their place", () => {
  const [a, b, c] = ["a", "b", "c"].map((id) => item(id));
  expect(reviewRows([off, a, c], [b]).map((r) => r.id)).toEqual(["protection:firewall", "a", "b", "c"]);
  expect(reviewRows([a], [a])).toHaveLength(1);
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

test("a changed command shows both, a changed setting says so", () => {
  const out = html(
    report({
      changes: [
        item("a", { kind: "changed", was: "/opt/old", detail: "/opt/new" }),
        item("b", { kind: "changed", was: "/opt/same", detail: "/opt/same" }),
      ],
    }),
  );
  expect(out).toContain("/opt/old");
  expect(out).toContain("/opt/new");
  expect(out).toContain("Something else in it changed");
  expect(out).toContain("Accept all");
});

test("stopped and failed checks are shown", () => {
  expect(html(report({ checkedAt: "2026-01-05T08:00:00Z" }))).toContain("have stopped");
  expect(html(report({ errors: ["Couldn't check Firewall"] }))).toContain("check Firewall");
  expect(html(null, "The first check hasn't run yet.")).toContain("hasn&#x27;t run yet");
});
