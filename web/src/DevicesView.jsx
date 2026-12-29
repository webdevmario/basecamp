import { useId, useRef, useState } from "react";
import { RefreshCw } from "lucide-react";
import { Alert, Badge, ICON, Modal } from "./components";
import { Section } from "./ClaudeView";
import { timeAgo } from "./ConfigsView";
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

/** Devices saved on this visit stay where they were until the page is left. New ones come first. */
export function splitDevices(devices, saved) {
  const check = devices.filter((d) => !d.mine || saved.includes(d.id));
  return {
    check: [...check.filter((d) => !d.baseline), ...check.filter((d) => d.baseline)],
    yours: devices.filter((d) => !check.includes(d)),
  };
}

const day = (iso) =>
  new Date(iso).toLocaleDateString("en-US", { month: "short", day: "numeric", year: "numeric" });

async function saveDevice(change) {
  const r = await fetch("/api/devices", {
    method: "PATCH",
    headers: { "X-Basecamp": "1", "Content-Type": "application/json" },
    body: JSON.stringify(change),
  });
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

function DeviceRow({ d, now, onOpen }) {
  const name = deviceName(d);
  const about = [
    name !== `${d.maker} device` && d.maker,
    d.connected ? "On the network now" : `Last seen ${timeAgo(d.lastSeen, now)}`,
  ].filter(Boolean);
  return (
    <div className="cl-grid row">
      <div className="a-name">
        <div style={{ overflowWrap: "anywhere" }}>{name}</div>
        {d.new && <Badge tone="warning">New</Badge>}
      </div>
      <div style={{ gridArea: "status" }}>
        <button
          className="btn interactive"
          style={{ minWidth: "7rem" }}
          aria-label={`${d.mine ? "Rename" : "Name"} ${name}, ${d.ip}`}
          onClick={onOpen}
        >
          {d.mine ? "Rename" : "Name"}
        </button>
      </div>
      <div className="a-info weak tiny" style={{ overflowWrap: "anywhere" }}>
        <div>{about.join(" · ")}</div>
        <div>
          <span className="mono">{d.ip}</span>
          {d.mac && (
            <>
              {" "}
              · <span className="mono">{d.mac}</span>
            </>
          )}
        </div>
        <div>
          {d.baseline ? `Here since the first check, ${day(d.firstSeen)}` : `Joined ${day(d.firstSeen)}`}
        </div>
        {d.extender && (
          <div>
            {d.mac ? "Through a Wi-Fi extender" : "Behind a Wi-Fi extender, which hides its Wi-Fi address"}
          </div>
        )}
        {!d.mine && d.private && <div>It hides its maker, as most phones, tablets and laptops do.</div>}
      </div>
    </div>
  );
}

export function DeviceDialog({ d, onClose, onSaved }) {
  const [name, setName] = useState(d.name);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(null);
  const input = useRef(null);
  const id = useId();

  const save = async (change) => {
    if (busy) return;
    setBusy(true);
    setFailed(null);
    try {
      await saveDevice({ id: d.id, ...change });
      await onSaved(change);
      onClose();
    } catch (err) {
      setFailed(err.message);
      setBusy(false);
    }
  };
  const submit = (e) => {
    e.preventDefault();
    if (name.trim()) return save({ name, mine: true });
    setFailed("Type a name first.");
    input.current.focus();
  };

  return (
    <Modal
      title={deviceName(d)}
      subtitle={[d.maker, d.ip].filter(Boolean).join(" · ")}
      onClose={onClose}
      initialFocus={input}
    >
      <form className="modal-body" onSubmit={submit}>
        {failed && <Alert tone="error">{failed}</Alert>}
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
        <div className="button-row">
          <button type="submit" className="btn btn-primary interactive" aria-busy={busy}>
            Save name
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

export default function DevicesView({ devices, now = Date.now() }) {
  const { data, error, reload } = devices;
  const [saved, setSaved] = useState([]); // named on this visit
  const [open, setOpen] = useState(null);
  const [checking, setChecking] = useState(false);
  const [checkFailed, setCheckFailed] = useState(null);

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
  const { check, yours } = splitDevices(all, saved);
  const here = all.filter((d) => d.connected).length;
  // A check that ran and failed says so itself.
  const stale = data && !data.errors.length && now - Date.parse(data.checkedAt) > STALE_MS;
  const rows = (list) => list.map((d) => <DeviceRow key={d.id} d={d} now={now} onOpen={() => setOpen(d)} />);

  return (
    <>
      <div className="slide-in page" style={{ maxWidth: "64rem", marginLeft: 0 }}>
        <div className="page-head wrap">
          <div>
            <h1 className="page-title">Devices</h1>
            {data?.checkedAt && (
              <p className="page-sub">
                Checked {timeAgo(data.checkedAt, now)} · {here} on your network now
              </p>
            )}
          </div>
          <button className="btn interactive" onClick={checkNow} aria-busy={checking}>
            <RefreshCw {...ICON} className={checking ? "spin" : undefined} />
            Check now
          </button>
        </div>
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
        {data?.checkedAt && (
          <div className="cl-col">
            <Section title="To check" sub={check.length ? "Name the ones you recognize." : undefined}>
              {check.length ? rows(check) : <div className="empty">Every device is yours.</div>}
            </Section>
            <Section title="Yours">{rows(yours)}</Section>
          </div>
        )}
      </div>
      {open && (
        <DeviceDialog
          key={open.id}
          d={open}
          onClose={() => setOpen(null)}
          onSaved={async (change) => {
            if (change.mine && !open.mine) setSaved((s) => [...s, open.id]);
            await reload();
          }}
        />
      )}
    </>
  );
}
