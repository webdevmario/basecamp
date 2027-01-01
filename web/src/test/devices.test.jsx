import { renderToStaticMarkup } from "react-dom/server";
import { expect, test } from "vitest";
import DeviceHistory, { historyDays } from "../DeviceHistory";
import DevicesView, {
  DeviceDialog,
  deviceName,
  deviceNetwork,
  devicesCount,
  matchable,
  sortDevices,
  splitDevices,
} from "../DevicesView";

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
const dialog = (d, devices) =>
  renderToStaticMarkup(
    <DeviceDialog d={d} devices={devices} now={NOW} onClose={() => {}} onSaved={() => {}} />,
  );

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

test("devices are split into new, to check and yours, and one just named is with yours", () => {
  const list = [
    device("old"),
    device("mine", { mine: true }),
    device("new", { new: true, baseline: false }),
    device("named", { mine: true, baseline: false }),
  ];
  const ids = Object.fromEntries(Object.entries(splitDevices(list)).map(([k, v]) => [k, v.map((d) => d.id)]));
  expect(ids).toEqual({ joined: ["new"], check: ["old"], yours: ["mine", "named"] });
});

test("devices sort by address, name, last seen or newest", () => {
  const list = [
    device("1", { name: "TV", connected: false, lastSeen: "2026-01-03T10:00:00Z" }),
    device("2", { name: "Camera 10", firstSeen: "2026-01-04T10:00:00Z" }),
    device("3", { name: "camera 2", connected: false, lastSeen: "2026-01-04T10:00:00Z" }),
    device("4", { name: "Bridge" }),
  ];
  const ids = (sort) =>
    sortDevices(list, sort)
      .map((d) => d.id)
      .join("");
  expect(ids("address")).toBe("1234");
  expect(ids("name")).toBe("4321");
  expect(ids("seen")).toBe("2431");
  expect(ids("newest")).toBe("2134");
});

test("only groups with devices in them show, and an empty list to check says so", () => {
  const some = html(report([device("a")]));
  expect(some).toContain("Here since the first check");
  expect(some).not.toContain("Joined your network");
  expect(some).not.toContain('aria-label="Yours"');
  const none = html(report([device("a", { mine: true })]));
  expect(none).toContain("Every device is yours");
  expect(none).toContain('aria-label="Yours"');
});

test("the list leaves a named device's maker to its details", () => {
  const router = device("a", { kind: "router", mine: true, maker: "Example Networks" });
  expect(html(report([router]))).not.toContain("Example Networks");
  expect(dialog(router)).toContain("Example Networks");
  expect(html(report([device("a", { maker: "Example Networks" })]))).toContain("Example Networks device");
});

test("the hardware address and first seen are only in the details", () => {
  const list = html(report([device("a")]));
  expect(list).toContain("10.0.0.20");
  for (const text of ["00:00:5e:00:00:20", "First seen", "Jan 2, 2026"]) {
    expect(list).not.toContain(text);
    expect(dialog(device("a"))).toContain(text);
  }
});

test("the page shows hidden makers and devices that left", () => {
  const out = html(
    report([device("a", { private: true, new: true, baseline: false }), device("b", { connected: false })]),
  );
  expect(out).toContain("Hides its maker");
  expect(out).toContain("Joined your network");
  expect(out).toContain("Last seen");
  expect(out).toContain("1 on your network now");
});

test("the details show what a device says about itself, and leave out what isn't known", () => {
  const all = dialog(device("a", { called: "Example-TV", maker: "Example", page: true }));
  for (const text of ["On now", "Example-TV", "00:00:5e:00:00:20", 'href="http://10.0.0.20"'])
    expect(all).toContain(text);
  const few = dialog(device("a"));
  for (const label of ["Calls itself", "Maker", "Its own page"]) expect(few).not.toContain(label);
});

test("the list shows what an unnamed device calls itself", () => {
  expect(html(report([device("a", { called: "Example-TV" })]))).toContain("Calls itself Example-TV");
  expect(html(report([device("a", { called: "Example-TV", mine: true })]))).not.toContain("Calls itself");
});

test("the details explain what a device hides", () => {
  expect(dialog(device("a", { private: true }))).toContain("Hidden, as on most phones");
  expect(dialog(device("a", { extender: true, mac: "" }))).toContain("Hidden by your Wi-Fi extender");
  expect(dialog(device("a", { extender: true }))).not.toContain("Hidden");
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
  expect(dialog(device("a", { mine: true }))).toContain("Not mine");
  expect(dialog(device("a"))).not.toContain("Not mine");
  expect(dialog(device("a", { mine: true, kind: "router" }))).not.toContain("Not mine");
});

test("a device on now says which network it is on, and one that left keeps that in its details", () => {
  const phone = { network: "Example", band: "5 GHz" };
  expect(html(report([device("a", phone)]))).toContain("Example, 5 GHz");
  expect(html(report([device("a", { ...phone, connected: false })]))).not.toContain("5 GHz");
  expect(dialog(device("a", { ...phone, connected: false }))).toContain("Last network");
  expect(deviceNetwork(device("a", { wired: true }))).toBe("Wired");
  expect(deviceNetwork(device("a", { extender: true, mac: "" }))).toBe("Wi-Fi extender");
  expect(deviceNetwork(device("a"))).toBe("");
  expect(dialog(device("a"))).not.toContain("Network");
});

test("the page can check now and sort", () => {
  const out = html(report([device("a")]));
  expect(out).toContain("Check now");
  expect(out).toContain("Sort by name");
});

test("a device that isn't yours can be matched to one that is", () => {
  const list = [
    device("tv", { name: "TV", mine: true }),
    device("phone", { name: "Phone", mine: true }),
    device("router", { kind: "router", mine: true }),
    device("other", { name: "Neighbor" }),
  ];
  expect(matchable(list, device("a")).map((d) => d.id)).toEqual(["phone", "tv"]);
  expect(dialog(device("a"), list)).toContain("Is it one you already have?");
  expect(dialog(list[0], list)).not.toContain("Is it one you already have?");
  expect(dialog(device("a"), [device("a")])).not.toContain("Is it one you already have?");
});

test("a device with several addresses lists them, and all but the first can be separated", () => {
  const address = (id, ip, extra) => ({
    id,
    ip,
    mac: "",
    extender: false,
    connected: false,
    lastSeen: "2026-01-05T09:00:00Z",
    ...extra,
  });
  const first = address("a", "10.0.0.20");
  const out = dialog(
    device("a", { mine: true, addresses: [first, address("b", "10.0.0.40", { extender: true })] }),
  );
  expect(out).toContain('aria-label="Separate 10.0.0.40"');
  expect(out).not.toContain('aria-label="Separate 10.0.0.20"');
  expect(out).toContain("Wi-Fi extender");
  expect(dialog(device("a", { mine: true, addresses: [first] }))).not.toContain("Separate");
});

test("a device that gives no name shows the router's name for it, and its own name wins", () => {
  const unnamed = device("a", { routerName: "Example-Bike" });
  expect(html(report([unnamed]))).toContain("Your router calls it Example-Bike");
  expect(dialog(unnamed)).toContain("Example-Bike");
  const named = html(report([device("a", { routerName: "Example-Bike", called: "Bike" })]));
  expect(named).toContain("Calls itself Bike");
  expect(named).not.toContain("Example-Bike");
});

const stay = (from, to) => ({ from: new Date(from).toISOString(), to: new Date(to).toISOString() });

test("the history has a bar for each day the checks ran, with the time at home", () => {
  const now = new Date(2026, 0, 5, 18, 0).getTime();
  const checks = [stay(new Date(2026, 0, 3, 12, 0), now)];
  const stays = [stay(new Date(2026, 0, 4, 12, 0), new Date(2026, 0, 4, 18, 30))];
  const days = historyDays(stays, checks, now);
  expect(days.map((d) => [d.label, d.howLong])).toEqual([
    ["Today", "Not home"],
    ["Sun", "6 h 30 min"],
    ["Sat", "Not home"],
  ]);
  expect(days[1].home[0].left).toBe(50);
  expect(days[1].times).toBe("12:00 PM to 6:30 PM");
  expect(historyDays(checks, checks, now).map((d) => d.howLong)).toEqual(["All day", "All day", "All day"]);
  expect(historyDays(stays, [], now)).toEqual([]);
  const gap = [stay(checks[0].from, new Date(2026, 0, 4, 2, 0)), stay(new Date(2026, 0, 4, 9, 0), now)];
  const shown = (c) => renderToStaticMarkup(<DeviceHistory stays={stays} checks={c} now={now} />);
  expect(shown(gap)).toContain("basecamp wasn’t checking");
  expect(shown(checks)).not.toContain("basecamp wasn’t checking");
});

test("an unnamed device says which of yours it moves with", () => {
  const phone = device("p", { name: "Phone", mine: true });
  const watch = device("w", { name: "Watch", mine: true });
  const d = device("a", {
    with: [
      { id: "p", times: 4, of: 5 },
      { id: "gone", times: 4, of: 5 },
    ],
    turns: [],
  });
  expect(html(report([d, phone]))).toContain("Comes and goes with Phone<");
  expect(dialog(d, [d, phone])).toContain("Phone (4 of 5 times)");
  const turns = device("b", { with: d.with, turns: [{ id: "w", times: 3, of: 4 }] });
  expect(html(report([turns, phone, watch]))).toContain("Takes turns with Watch<");
  expect(dialog(turns, [turns, phone, watch])).toContain(
    "Watch (3 of 4 times). They could be the same device.",
  );
});

test("a device that wasn't home while basecamp kept history says when it was last here, without a chart", () => {
  const now = new Date(2026, 0, 5, 18, 0).getTime();
  const checks = [stay(new Date(2026, 0, 5, 10, 0), now)];
  const lastSeen = new Date(2026, 0, 4, 18, 28).toISOString();
  const shown = (stays) =>
    renderToStaticMarkup(<DeviceHistory stays={stays} checks={checks} lastSeen={lastSeen} now={now} />);
  expect(shown([])).toContain("Last here Sunday, Jan 4, 6:28 PM.");
  expect(shown([])).not.toContain("<li>");
  expect(shown(checks)).toContain("<li>");
  expect(shown(checks)).toContain("started keeping this history on Monday, Jan 5, at 10:00 AM.");
});
