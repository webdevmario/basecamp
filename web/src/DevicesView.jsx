import { Fragment, useEffect, useId, useRef, useState } from "react";
import { ExternalLink, RefreshCw } from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, Modal, PageHead, Section } from "./components";
import { timeAgo } from "./ConfigsView";
import DeviceHistory from "./DeviceHistory";
import { useReport } from "./useReport";

// Devices page: everything seen on the home network. Data comes from the 15-minute check
// (GET /api/devices, cli/devices.go). Naming a device only updates basecamp's own list; nothing on
// the network changes.

const STALE_MS = 45 * 60_000; // three missed checks

export function useDevices() {
  return useReport("/api/devices", {
    every: 60_000,
    missing: "The first check hasn't run yet. It runs every 15 minutes.",
  });
}

/** The sidebar count: devices not marked as yours, in the warning colour when one joined lately. */
export function devicesCount(devices) {
  const left = (devices.data?.devices || []).filter((d) => !d.mine);
  if (!left.length) return null;
  return { n: left.length, tone: left.some((d) => d.new) ? "warning" : "neutral" };
}

export function deviceName(d) {
  if (d.name) return d.name;
  if (d.kind === "this-mac") return "This Mac";
  if (d.kind === "router") return "Router";
  return d.maker ? `${d.maker} device` : "Unknown device";
}

/** The page's three groups: joined since the first check, there from the start and not yours yet, and yours. */
export function splitDevices(devices) {
  const left = devices.filter((d) => !d.mine);
  return {
    joined: left.filter((d) => !d.baseline),
    check: left.filter((d) => d.baseline),
    yours: devices.filter((d) => d.mine),
  };
}

const byName = (a, b) => deviceName(a).localeCompare(deviceName(b), "en", { numeric: true });

// The report comes in address order, and sorting keeps that order for ties.
const SORTS = {
  address: { label: "Sort by address", compare: () => 0 },
  name: { label: "Sort by name", compare: byName },
  seen: {
    label: "Sort by last seen",
    compare: (a, b) =>
      b.connected - a.connected || (a.connected ? 0 : Date.parse(b.lastSeen) - Date.parse(a.lastSeen)),
  },
  newest: {
    label: "Sort by newest",
    compare: (a, b) => Date.parse(b.firstSeen) - Date.parse(a.firstSeen),
  },
};

export function sortDevices(devices, sort) {
  return [...devices].sort(SORTS[sort].compare);
}

const SORT_KEY = "basecamp-devices-sort";

/** The chosen order, remembered in this browser. */
function useSort() {
  const [sort, setSort] = useState(() => {
    try {
      const kept = localStorage.getItem(SORT_KEY);
      return Object.hasOwn(SORTS, kept) ? kept : "address";
    } catch {
      return "address";
    }
  });
  const change = (next) => {
    setSort(next);
    try {
      localStorage.setItem(SORT_KEY, next);
    } catch {
      // localStorage full or unavailable: the order lasts for this visit
    }
  };
  return [sort, change];
}

const day = (iso) =>
  new Date(iso).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });

async function saveDevice(change) {
  const r = await fetch("/api/devices", {
    method: "PATCH",
    headers: { "X-Basecamp": "1", "Content-Type": "application/json" },
    body: JSON.stringify(change),
  });
  if (r.status === 409) throw new Error("This device just changed. Close this and open it again.");
  if (!r.ok) throw new Error(`That wasn't saved (basecamp answered ${r.status}). Try again.`);
}

const CHECK_FAILED = {
  409: "A check is already running. Give it a few seconds.",
  504: "The check is taking longer than usual. Look for com.basecamp-jobs on the Jobs page.",
};

/** Runs the 15-minute check now, and waits for it (5 to 10 seconds). */
async function checkDevices() {
  const r = await fetch("/api/devices/check", { method: "POST", headers: { "X-Basecamp": "1" } });
  if (!r.ok)
    throw new Error(CHECK_FAILED[r.status] || `The check didn't start (basecamp answered ${r.status}).`);
}

const LIST_HEAD = (
  <div className="dev-grid grid-head eyebrow list-head">
    <span>Device</span>
    <span>Status</span>
    <span>Address</span>
    <span />
  </div>
);

/** The user's devices in one of a device's lists of companions, by name, with how often they matched. */
function companions(list, devices, show = (name) => name) {
  return (list || [])
    .map((c) => [devices.find((o) => o.id === c.id), c])
    .filter(([o]) => o)
    .map(([o, c]) => show(deviceName(o), c))
    .join(", ");
}

const counted = (name, c) => `${name} (${c.times} of ${c.of} times)`;

function DeviceRow({ d, devices, now, onOpen }) {
  const name = deviceName(d);
  const network = deviceNetwork(d);
  const turns = companions(d.turns, devices);
  const comes = companions(d.with, devices);
  const about = [
    !d.mine && d.called && `Calls itself ${d.called}`,
    !d.mine && !d.called && d.routerName && `Your router calls it ${d.routerName}`,
    !d.mine && d.private && "Hides its maker",
    !d.mine && turns && `Takes turns with ${turns}`,
    !d.mine && !turns && comes && `Comes and goes with ${comes}`,
  ].filter(Boolean);
  return (
    <div className="dev-grid row">
      <div className="a-name">
        <div className="item-name">{name}</div>
        {about.length > 0 && <div className="weak tiny">{about.join(" · ")}</div>}
      </div>
      <div className="a-status">
        {d.connected ? (
          <Badge tone="success">On now</Badge>
        ) : (
          <Badge>Last seen {timeAgo(d.lastSeen, now)}</Badge>
        )}
        {d.connected && network && <div className="weak tiny">{network}</div>}
      </div>
      <div className="a-addr mono tiny">{d.ip}</div>
      <button
        id={`device-${d.id}`}
        className="a-act btn interactive"
        aria-label={`Details for ${name}, ${d.ip}`}
        onClick={onOpen}
      >
        Details
      </button>
    </div>
  );
}

/** The network a device is on: "Example, 5 GHz", "Wired" or "Wi-Fi extender". Empty when the router doesn't say. */
export function deviceNetwork(d) {
  if (d.extender) return "Wi-Fi extender";
  if (d.wired) return "Wired";
  return [d.network, d.band].filter(Boolean).join(", ");
}

/** What basecamp knows about a device, as [label, value]. What it hides says so; the rest is left out. */
function deviceFacts(d, devices, now) {
  const maker = d.maker || (d.private && "Hidden, as on most phones, tablets and laptops");
  const mac = d.mac ? <span className="mono">{d.mac}</span> : d.extender && "Hidden by your Wi-Fi extender";
  const turns = companions(d.turns, devices, counted);
  return [
    ["Status", d.connected ? "On now" : `Last seen ${timeAgo(d.lastSeen, now)}`],
    ["Calls itself", d.called && <span className="mono">{d.called}</span>],
    ["Router’s name", !d.called && d.routerName && <span className="mono">{d.routerName}</span>],
    ["Maker", maker],
    ["Home address", d.ip],
    ["Hardware address", mac],
    [d.connected ? "Network" : "Last network", deviceNetwork(d)],
    ["First seen", day(d.firstSeen)],
    ["Comes and goes with", companions(d.with, devices, counted)],
    ["Takes turns with", turns && `${turns}. They could be the same device.`],
    [
      "Its own page",
      d.page && (
        <a className="tap-link" href={`http://${d.ip}`} target="_blank" rel="noreferrer">
          Open {d.ip}
          <ExternalLink {...ICON_SM} style={{ marginLeft: "0.25rem", verticalAlign: "-0.125rem" }} />
        </a>
      ),
    ],
  ].filter(([, value]) => value);
}

/** Every address a device uses, when there are several. All but the first can be taken out again. */
function DeviceAddresses({ d, now, busy, onSeparate }) {
  if (!(d.addresses?.length > 1)) return null;
  return (
    <section className="dev-addresses" aria-label="Addresses">
      <h3 className="label">Addresses</h3>
      <p className="hint">These count as one device. Separate one that isn't.</p>
      <ul>
        {d.addresses.map((a) => (
          <li key={a.id}>
            <div>
              <div className="mono">{a.ip}</div>
              <div className="weak tiny">
                {a.connected ? "On now" : `Last seen ${timeAgo(a.lastSeen, now)}`}
                {a.extender && " · Wi-Fi extender"}
              </div>
            </div>
            {a.id !== d.id && (
              <button
                type="button"
                className="btn interactive"
                aria-label={`Separate ${a.ip}`}
                aria-busy={busy}
                onClick={() => onSeparate(a.id)}
              >
                Separate
              </button>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
}

/** The user's devices that another address can belong to, by name. */
export function matchable(devices, d) {
  return devices.filter((o) => o.mine && o.kind === "device" && o.id !== d.id).sort(byName);
}

export function DeviceDialog({ d, devices = [], checks, now, onClose, onSaved }) {
  const [name, setName] = useState(d.name);
  const [same, setSame] = useState("");
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(null);
  const input = useRef(null);
  const id = useId();
  const mine = d.mine || d.kind !== "device" ? [] : matchable(devices, d);

  /** Saves, then puts the focus on the row it is about. */
  const save = async (change, row = d.id) => {
    if (busy) return;
    setBusy(true);
    setFailed(null);
    try {
      await saveDevice({ id: d.id, ...change });
      await onSaved(row);
      onClose();
    } catch (err) {
      setFailed(err.message);
      setBusy(false);
    }
  };
  const submit = (e) => {
    e.preventDefault();
    if (same) return save({ sameAs: same }, same);
    if (name.trim()) return save({ name, mine: true });
    setFailed("Type a name first.");
    input.current.focus();
  };

  return (
    <Modal title={deviceName(d)} onClose={onClose}>
      <form className="modal-body" onSubmit={submit}>
        {failed && <Alert tone="error">{failed}</Alert>}
        <dl className="kv-grid dev-facts">
          {deviceFacts(d, devices, now).map(([label, value]) => (
            <Fragment key={label}>
              <dt className="weak">{label}</dt>
              <dd>{value}</dd>
            </Fragment>
          ))}
        </dl>
        {d.kind === "device" && (
          <DeviceHistory stays={d.stays} checks={checks} lastSeen={d.lastSeen} now={now} />
        )}
        <DeviceAddresses
          d={d}
          now={now}
          busy={busy}
          onSeparate={(address) => save({ id: address, sameAs: "" }, address)}
        />
        {mine.length > 0 && (
          <>
            <label className="label" htmlFor={`${id}-same`}>
              Is it one you already have?
            </label>
            <p className="hint" id={`${id}-same-hint`}>
              Phones and devices on your Wi-Fi extender can come back under another address.
            </p>
            <select
              id={`${id}-same`}
              className="select dev-same"
              aria-describedby={`${id}-same-hint`}
              value={same}
              onChange={(e) => setSame(e.target.value)}
            >
              <option value="">No, it's another device</option>
              {mine.map((o) => (
                <option key={o.id} value={o.id}>
                  {deviceName(o)}
                </option>
              ))}
            </select>
          </>
        )}
        {!same && (
          <>
            <label className="label" htmlFor={id}>
              Name
            </label>
            <p className="hint" id={`${id}-hint`}>
              What it is and where, such as Living room TV.{!d.mine && " Saving also marks it as yours."}
            </p>
            <input
              id={id}
              ref={input}
              className="input"
              aria-describedby={`${id}-hint`}
              autoComplete="off"
              maxLength={80}
              value={name}
              onChange={(e) => setName(e.target.value)}
              style={{ width: "100%", marginBottom: "1.5rem" }}
            />
          </>
        )}
        <div className="button-row">
          <button type="submit" className="btn btn-primary interactive" aria-busy={busy}>
            {same ? "Save match" : "Save name"}
          </button>
          <button type="button" className="btn interactive" onClick={onClose}>
            Cancel
          </button>
          {d.mine && d.kind === "device" && (
            <button
              type="button"
              className="btn btn-tertiary interactive"
              aria-busy={busy}
              onClick={() => save({ mine: false })}
            >
              Not mine
            </button>
          )}
        </div>
      </form>
    </Modal>
  );
}

function CheckProblems({ devices: { data, error }, checkFailed, now }) {
  // A check that ran and failed says so itself.
  const stale = data && !data.errors.length && now - Date.parse(data.checkedAt) > STALE_MS;
  return (
    <>
      {checkFailed && <Alert tone="error">{checkFailed}</Alert>}
      {error && <Alert tone={data ? "error" : "information"}>{error}</Alert>}
      {stale && (
        <Alert tone="warning">The checks have stopped. Look for com.basecamp-jobs on the Jobs page.</Alert>
      )}
      {data?.errors?.map((e) => (
        <Alert key={e} tone="warning">
          {e}.
        </Alert>
      ))}
    </>
  );
}

export default function DevicesView({ devices, now = Date.now() }) {
  const { data, error, reload } = devices;
  const [sort, setSort] = useSort();
  const [open, setOpen] = useState(null); // the device, and when the checks ran, from the same report
  const [checking, setChecking] = useState(false);
  const [checkFailed, setCheckFailed] = useState(null);

  // A saved device may be in another group now, or part of another row. The focus follows it there once the
  // dialog has closed (which hands it back to the row that opened it), without scrolling.
  const focusRow = useRef(null);
  useEffect(() => {
    if (open || !focusRow.current) return;
    document.getElementById(`device-${focusRow.current}`)?.focus({ preventScroll: true });
    focusRow.current = null;
  }, [open]);

  const checkNow = async () => {
    if (checking) return;
    setChecking(true);
    setCheckFailed(null);
    try {
      await checkDevices();
      await reload();
    } catch (err) {
      setCheckFailed(err.message);
    }
    setChecking(false);
  };

  const all = data?.devices || [];
  const { joined, check, yours } = splitDevices(sortDevices(all, sort));
  const here = all.filter((d) => d.connected).length;
  const group = (title, list, sub) =>
    list.length > 0 && (
      <Section title={title} count={list.length} sub={sub}>
        {LIST_HEAD}
        {list.map((d) => (
          <DeviceRow
            key={d.id}
            d={d}
            devices={all}
            now={now}
            onOpen={() => setOpen({ d, checks: data.checks })}
          />
        ))}
      </Section>
    );

  return (
    <>
      <div className="page">
        <PageHead
          title="Devices"
          loading={!data && !error}
          sub={
            data
              ? data.checkedAt && `Checked ${timeAgo(data.checkedAt, now)} · ${here} on your network now`
              : !error && "Reading the last check…"
          }
          actions={
            <>
              <select
                className="select dev-sort"
                aria-label="Sort devices"
                value={sort}
                onChange={(e) => setSort(e.target.value)}
              >
                {Object.entries(SORTS).map(([key, { label }]) => (
                  <option key={key} value={key}>
                    {label}
                  </option>
                ))}
              </select>
              <button className="btn interactive" onClick={checkNow} aria-busy={checking}>
                <RefreshCw {...ICON} className={checking ? "spin" : undefined} />
                Check now
              </button>
            </>
          }
        />
        <CheckProblems devices={devices} checkFailed={checkFailed} now={now} />
        {data?.checkedAt && (
          <div className="cl-col">
            {group("New", joined, "Joined your network since the first check. Name the ones you recognize.")}
            {group("To check", check, "Here since the first check. Name the ones you recognize.")}
            {!joined.length && !check.length && (
              <Section title="To check">
                <div className="empty">Every device is yours.</div>
              </Section>
            )}
            {group("Yours", yours)}
          </div>
        )}
      </div>
      {open && (
        <DeviceDialog
          key={open.d.id}
          d={open.d}
          devices={all}
          checks={open.checks}
          now={now}
          onClose={() => setOpen(null)}
          onSaved={async (row) => {
            focusRow.current = row;
            await reload();
          }}
        />
      )}
    </>
  );
}
