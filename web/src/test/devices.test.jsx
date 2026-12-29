import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import DevicesView, { DeviceDialog, deviceName, devicesCount, splitDevices } from "../DevicesView";

const NOW = Date.parse("2026-01-05T10:00:00Z");
const device = (id, extra) => ({
  id,
  kind: "device",
  name: "",
  mine: false,
  new: false,
  connected: true,
  mac: "00:00:5e:00:00:20",
  ip: "10.0.0.20",
  maker: "",
  private: false,
  firstSeen: "2026-01-02T10:00:00Z",
  lastSeen: "2026-01-05T09:50:00Z",
  baseline: true,
  ...extra,
});
const report = (devices, extra) => ({ checkedAt: "2026-01-05T09:50:00Z", devices, errors: [], ...extra });
const html = (data, error = null) =>
  renderToStaticMarkup(<DevicesView devices={{ data, error, reload() {} }} now={NOW} />);

test("the sidebar counts devices not marked as yours, and warns only about new ones", () => {
  expect(devicesCount({ data: null })).toBeNull();
  expect(devicesCount({ data: report([device("a", { mine: true })]) })).toBeNull();
  expect(devicesCount({ data: report([device("a")]) })).toEqual({ n: 1, tone: "neutral" });
  expect(devicesCount({ data: report([device("a"), device("b", { new: true })]) })).toEqual({
    n: 2,
    tone: "warning",
  });
});

test("a device is called by its name, then its kind, then its maker", () => {
  expect(deviceName(device("a", { name: "TV", maker: "Example" }))).toBe("TV");
  expect(deviceName(device("a", { kind: "router", maker: "Example" }))).toBe("Router");
  expect(deviceName(device("a", { maker: "Example" }))).toBe("Example device");
  expect(deviceName(device("a"))).toBe("Unknown device");
});

test("new devices come first, and one just named keeps its place", () => {
  const list = [
    device("old"),
    device("mine", { mine: true }),
    device("new", { new: true, baseline: false }),
    device("named", { mine: true, baseline: false }),
  ];
  const { check, yours } = splitDevices(list, ["named"]);
  expect(check.map((d) => d.id)).toEqual(["new", "named", "old"]);
  expect(yours.map((d) => d.id)).toEqual(["mine"]);
});

test("the page explains hidden makers and devices that left", () => {
  const out = html(
    report([device("a", { private: true, new: true, baseline: false }), device("b", { connected: false })]),
  );
  expect(out).toContain("hides its maker");
  expect(out).toContain("Joined");
  expect(out).toContain("Last seen");
  expect(out).toContain("1 on your network now");
});

test("stopped and failed checks are shown", () => {
  expect(html(report([], { checkedAt: "2026-01-05T08:00:00Z" }))).toContain("have stopped");
  expect(html(report([], { errors: ["Couldn't read the list"] }))).toContain("read the list");
  const blocked = html(
    report([], { checkedAt: "", errors: ["macOS isn't letting basecamp see your network"] }),
  );
  expect(blocked).toContain("letting basecamp see");
  expect(blocked).not.toContain("have stopped");
  expect(blocked).not.toContain("Every device is yours");
  expect(html(null, "The first check hasn't run yet.")).toContain("hasn&#x27;t run yet");
});

test("only a device marked as yours can be unmarked, never the router", () => {
  const dialog = (d) => renderToStaticMarkup(<DeviceDialog d={d} onClose={() => {}} onSaved={() => {}} />);
  expect(dialog(device("a", { mine: true }))).toContain("Not mine");
  expect(dialog(device("a"))).not.toContain("Not mine");
  expect(dialog(device("a", { mine: true, kind: "router" }))).not.toContain("Not mine");
});

test("a device behind an extender says so, and only shows a hardware address of its own", () => {
  const out = html(report([device("a", { extender: true, mac: "" })]));
  expect(out).toContain("Behind a Wi-Fi extender");
  expect(out).not.toContain("00:00:5e");
  expect(html(report([device("a", { extender: true })]))).toContain("Through a Wi-Fi extender");
  expect(out).toContain("Check now");
});
