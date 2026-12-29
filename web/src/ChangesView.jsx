import { useState } from "react";
import { Alert, Badge } from "./components";
import { Section } from "./ClaudeView";
import { timeAgo } from "./ConfigsView";
import { useReport } from "./useReport";

// Changes page: startup items, configuration profiles and protections that changed since the user
// last accepted them. Data comes from the 15-minute check (GET /api/watch, cli/watch.go). Accepting
// only updates basecamp's own list; nothing on the Mac changes.

const PROTECTIONS = {
  filevault: {
    does: "Encrypts the disk.",
    fix: "Turn it back on in System Settings > Privacy & Security.",
  },
  gatekeeper: {
    does: "Checks apps before they open for the first time.",
    fix: "Turn it back on in System Settings > Privacy & Security.",
  },
  sip: {
    does: "Keeps system files from being changed.",
    fix: "Turn it back on from Recovery: start up in Recovery, open Terminal and run csrutil enable.",
  },
  firewall: {
    does: "Limits which apps accept connections from the network.",
    fix: "Turn it back on in System Settings > Network > Firewall.",
  },
};

const STATUS = {
  on: { tone: "success", label: "On" },
  off: { tone: "warning", label: "Off" },
  unknown: { tone: "neutral", label: "Couldn't check" },
};

const STALE_MS = 45 * 60_000; // three missed checks

export function useChanges() {
  return useReport("/api/watch", {
    every: 60_000,
    missing: "The first check hasn't run yet. It runs every 15 minutes.",
  });
}

/** The sidebar count: changes nobody has accepted yet. */
export function changesCount(changes) {
  const n = changes.data?.changes?.length;
  return n ? { n, tone: "warning" } : null;
}

const key = (c) => `${c.id}|${c.fingerprint}`;

/** Accepted rows stay where they were until the page is left: protections first, then by id. */
export function reviewRows(pending, accepted) {
  const waiting = new Set(pending.map(key));
  const rows = [...pending, ...accepted.filter((c) => !waiting.has(key(c)))];
  const rank = (c) => (c.kind === "off" ? 0 : 1);
  return rows.sort((a, b) => rank(a) - rank(b) || (a.id < b.id ? -1 : a.id > b.id ? 1 : 0));
}

export function changeTitle(c) {
  if (c.kind === "off") return "Turned off";
  const what = c.group === "profile" ? "configuration profile" : "startup item";
  return `${c.kind === "new" ? "New" : "Changed"} ${what}`;
}

const post = async (path, body) => {
  const r = await fetch(path, {
    method: "POST",
    headers: { "X-Basecamp": "1", "Content-Type": "application/json" },
    body: JSON.stringify(body || {}),
  });
  if (r.status === 409)
    throw new Error("Something changed since you opened this page. Check the list again.");
  if (!r.ok) throw new Error(`That wasn't saved (basecamp answered ${r.status}). Try again.`);
};

function ChangeRow({ c, accepted, canUndo, busy, onAccept, onUndo }) {
  const protection = PROTECTIONS[c.id.replace("protection:", "")];
  return (
    <div className="cl-grid row">
      <div className="a-name">
        <div style={{ overflowWrap: "anywhere" }}>{c.name}</div>
        <div className="weak tiny">{changeTitle(c)}</div>
      </div>
      <div style={{ gridArea: "status" }}>
        {!accepted ? (
          <button
            className="btn interactive"
            aria-label={`${c.kind === "off" ? "Leave off" : "Accept"} ${c.name}`}
            aria-busy={busy}
            onClick={onAccept}
          >
            {c.kind === "off" ? "Leave off" : "Accept"}
          </button>
        ) : canUndo ? (
          <button className="btn interactive" aria-label={`Undo ${c.name}`} aria-busy={busy} onClick={onUndo}>
            Undo
          </button>
        ) : (
          <Badge tone="success">Accepted</Badge>
        )}
      </div>
      <div className="a-info weak tiny" style={{ overflowWrap: "anywhere" }}>
        {c.kind === "off" && protection?.fix}
        {c.kind === "changed" &&
          c.detail &&
          c.was === c.detail &&
          "Something else in it changed. This part is the same:"}
        {c.was && c.was !== c.detail && (
          <div>
            Was: <span className="mono">{c.was}</span>
          </div>
        )}
        {c.detail && (
          <div>
            {c.was && c.was !== c.detail && "Now: "}
            <span className="mono">{c.detail}</span>
          </div>
        )}
        {c.place && <div>In {c.place}</div>}
      </div>
    </div>
  );
}

export default function ChangesView({ changes, now = Date.now() }) {
  const { data, error, reload } = changes;
  const [accepted, setAccepted] = useState([]);
  const [last, setLast] = useState([]); // keys of the last accept, the one Undo takes back
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(null);

  const act = async (request, done) => {
    if (busy) return;
    setBusy(true);
    setFailed(null);
    try {
      await request();
      done();
    } catch (err) {
      setFailed(err.message);
    }
    await reload();
    setBusy(false);
  };
  const accept = (list) =>
    act(
      () =>
        post("/api/watch/accept", {
          changes: list.map(({ id, fingerprint }) => ({ id, fingerprint })),
        }),
      () => {
        setAccepted((a) => [...a.filter((x) => !list.some((c) => key(c) === key(x))), ...list]);
        setLast(list.map(key));
      },
    );
  const undo = () =>
    act(
      () => post("/api/watch/undo"),
      () => {
        setAccepted((a) => a.filter((c) => !last.includes(key(c))));
        setLast([]);
      },
    );

  const pending = data?.changes || [];
  const waiting = new Set(pending.map(key));
  const rows = reviewRows(pending, accepted);
  const stale = data && now - Date.parse(data.checkedAt) > STALE_MS;

  return (
    <div className="slide-in page" style={{ maxWidth: "64rem", marginLeft: 0 }}>
      <div className="page-head">
        <div>
          <h1 className="page-title">Changes</h1>
          {data && (
            <p className="page-sub">
              Checked {timeAgo(data.checkedAt)} · {data.startup} startup items · {data.profiles} configuration{" "}
              {data.profiles === 1 ? "profile" : "profiles"}
            </p>
          )}
        </div>
        {rows.length > 1 && (
          <button
            className="btn btn-primary interactive"
            style={{ flexShrink: 0, whiteSpace: "nowrap", visibility: pending.length ? undefined : "hidden" }}
            aria-busy={busy}
            onClick={() => accept(pending)}
          >
            Accept all
          </button>
        )}
      </div>
      {error && <Alert tone={data ? "error" : "information"}>{error}</Alert>}
      {failed && <Alert tone="error">{failed}</Alert>}
      {stale && (
        <Alert tone="warning">The checks have stopped. Look for com.basecamp-jobs on the Jobs page.</Alert>
      )}
      {data?.errors?.map((e) => (
        <Alert key={e} tone="warning">
          {e}. basecamp will try again at the next check.
        </Alert>
      ))}
      {data && (
        <div className="cl-col">
          <Section title="To review" sub={rows.length ? "Accept the ones you recognize." : undefined}>
            {rows.length === 0 && <div className="empty">Nothing new.</div>}
            {rows.map((c) => (
              <ChangeRow
                key={key(c)}
                c={c}
                accepted={!waiting.has(key(c))}
                canUndo={last.includes(key(c))}
                busy={busy}
                onAccept={() => accept([c])}
                onUndo={undo}
              />
            ))}
          </Section>
          <Section title="Protections">
            {data.protections.map((p) => {
              const s = STATUS[p.status] || STATUS.unknown;
              return (
                <div key={p.id} className="cl-grid row">
                  <div className="a-name">{p.name}</div>
                  <div style={{ gridArea: "status" }}>
                    <Badge tone={s.tone}>{s.label}</Badge>
                  </div>
                  <div className="a-info weak tiny">{PROTECTIONS[p.id]?.does}</div>
                </div>
              );
            })}
          </Section>
        </div>
      )}
    </div>
  );
}
