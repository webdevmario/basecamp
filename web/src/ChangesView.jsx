import { Fragment, useEffect, useRef, useState } from "react";
import {
  acceptedText,
  changeSummary,
  changeTitle,
  editTitle,
  itemFacts,
  settingText,
  shorten,
  wordDiff,
} from "./changeText";
import { Alert, Badge, Modal, PageHead, Section } from "./components";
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
const HISTORY_SHOWN = 5;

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

function DiffLine({ sign, label, parts }) {
  const Tag = sign === "+" ? "ins" : "del";
  return (
    <div className={`chg-line ${sign === "+" ? "now" : "was"}`}>
      <span aria-hidden="true">{sign}</span>
      <span className="sr-only">{label}: </span>
      <span className="chg-text">
        {/* oxlint-disable react/no-array-index-key -- the parts of one fixed text */}
        {parts.map((p, i) =>
          p.changed ? <Tag key={i}>{p.text}</Tag> : <Fragment key={i}>{p.text}</Fragment>,
        )}
        {/* oxlint-enable react/no-array-index-key */}
      </span>
    </div>
  );
}

/** One setting that changed: before and now, with only the different words highlighted. */
function Edit({ e, group, full }) {
  const hidden = e.hidden || (!e.was && !e.now);
  const diff = wordDiff(settingText(e.was), settingText(e.now));
  const cut = full ? (parts) => parts : shorten;
  return (
    <div className="chg-edit">
      <div className="chg-edit-name">{editTitle(e, group)}</div>
      {hidden ? (
        e.kind === "changed" && (
          <div className="weak tiny">
            {group === "profile"
              ? "basecamp notices that they changed, but doesn't save or show them."
              : "Its value is kept hidden, in case it's a secret."}
          </div>
        )
      ) : (
        <div className="chg-diff mono">
          {e.kind !== "added" && <DiffLine sign="−" label="Before" parts={cut(diff.was)} />}
          {e.kind !== "removed" && <DiffLine sign="+" label="Now" parts={cut(diff.now)} />}
        </div>
      )}
    </div>
  );
}

function ChangeInfo({ c }) {
  if (c.kind === "off") return PROTECTIONS[c.id.replace("protection:", "")]?.fix;
  const edits = c.edits || [];
  const sameCommand =
    c.group === "startup" && edits.length > 0 && !edits.some((e) => e.key === "command") && !c.note;
  return (
    <>
      {itemFacts(c) && <div>{itemFacts(c)}</div>}
      {edits.map((e) => (
        <Edit key={e.key} e={e} group={c.group} />
      ))}
      {sameCommand && <div>The command is the same.</div>}
      {c.note && <div>{c.note}</div>}
      {c.kind === "new" && !c.note && c.detail && (
        <div className={`chg-cmd${c.group === "startup" ? " mono" : ""}`}>{c.detail}</div>
      )}
    </>
  );
}

function Row({ c, sub, info, onDetails, action }) {
  return (
    <div className="cl-grid chg-grid chg-row row">
      <div className="a-name">
        <div style={{ overflowWrap: "anywhere" }}>{c.name}</div>
        <div className="weak tiny">{sub}</div>
      </div>
      <div className="a-info weak tiny">{info}</div>
      <div className="chg-act">
        {action}
        {c.kind !== "off" && (
          <button className="btn interactive" aria-label={`Details of ${c.name}`} onClick={onDetails}>
            Details
          </button>
        )}
      </div>
    </div>
  );
}

function ChangeDetails({ c, onClose }) {
  const startup = c.group === "startup";
  const facts = [
    ["What it is", changeTitle(c)],
    ["Runs", c.when],
    ["Runs for", c.rights],
    ["App", c.app],
    [startup ? "File" : "Installed for", startup ? c.id : c.place],
  ].filter(([, value]) => value);
  const edits = c.edits || [];
  return (
    <Modal title={c.name} onClose={onClose} width="44rem">
      <div className="modal-body chg-details">
        <dl className="kv-grid dev-facts">
          {facts.map(([label, value]) => (
            <Fragment key={label}>
              <dt className="weak">{label}</dt>
              <dd style={{ overflowWrap: "anywhere" }}>{value}</dd>
            </Fragment>
          ))}
        </dl>
        {c.note && <p className="weak">{c.note}</p>}
        {edits.map((e) => (
          <Edit key={e.key} e={e} group={c.group} full />
        ))}
        {c.detail && !edits.some((e) => e.key === "command") && !c.note?.includes("can't read") && (
          <div className="chg-edit">
            <div className="chg-edit-name">{startup ? "Command" : "What it does"}</div>
            <div className={`chg-full${startup ? " mono" : ""}`}>{c.detail}</div>
          </div>
        )}
      </div>
    </Modal>
  );
}

export default function ChangesView({ changes, now = Date.now() }) {
  const { data, error, reload } = changes;
  const [said, setSaid] = useState(""); // read out after an accept or an undo
  const [open, setOpen] = useState(null); // the change shown in Details
  const [all, setAll] = useState(false); // the whole history
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(null);

  const review = useRef(null);
  const focusNext = useRef(null); // the tapped button is gone after an accept or an undo
  const settled = useRef(0);
  useEffect(() => {
    if (busy || !focusNext.current) return;
    review.current?.querySelector(focusNext.current)?.focus({ preventScroll: true });
    focusNext.current = null;
  }, [busy]);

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
    settled.current = performance.now();
    setBusy(false);
  };
  const accept = (list) => {
    // The next row moves up under the pointer, so a double click must not accept that one too.
    if (performance.now() - settled.current < 500) return;
    void act(
      () =>
        post("/api/watch/accept", {
          changes: list.map(({ id, fingerprint }) => ({ id, fingerprint })),
        }),
      () => {
        setSaid(acceptedText(list));
        focusNext.current = ".chg-accept, .chg-undo"; // the next one to review, else its Undo
      },
    );
  };
  const undo = ({ change, at }) =>
    act(
      () => post("/api/watch/undo", { id: change.id, at }),
      () => {
        setSaid(`${change.name} is back under To review.`);
        focusNext.current = ".chg-accept";
      },
    );

  const pending = data?.changes || [];
  const history = data?.history || [];
  const stale = data && now - Date.parse(data.checkedAt) > STALE_MS;

  const page = (
    <div className="page">
      <PageHead
        title="Changes"
        sub={
          data
            ? `Checked ${timeAgo(data.checkedAt)} · ${data.startup} startup items · ${data.profiles} configuration ${data.profiles === 1 ? "profile" : "profiles"}`
            : !error && "Reading the last check…"
        }
        actions={
          pending.length > 1 && (
            <button className="btn btn-primary interactive" aria-busy={busy} onClick={() => accept(pending)}>
              Accept all
            </button>
          )
        }
      />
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
        <div className="cl-col" ref={review}>
          <Section title="To review" sub={pending.length ? "Accept the ones you recognize." : undefined}>
            {pending.length === 0 && <div className="empty">Nothing new.</div>}
            {pending.map((c) => (
              <Row
                key={key(c)}
                c={c}
                sub={changeTitle(c)}
                info={<ChangeInfo c={c} />}
                onDetails={() => setOpen(c)}
                action={
                  <button
                    className="btn interactive chg-accept"
                    aria-label={`${c.kind === "off" ? "Leave off" : "Accept"} ${c.name}`}
                    aria-busy={busy}
                    onClick={() => accept([c])}
                  >
                    {c.kind === "off" ? "Leave off" : "Accept"}
                  </button>
                }
              />
            ))}
          </Section>
          <div className="sr-only" role="status">
            {said}
          </div>
          {history.length > 0 && (
            <Section title="History" sub="What you accepted. Undo puts one back under To review.">
              {history.slice(0, all ? undefined : HISTORY_SHOWN).map((h) => (
                <Row
                  key={`${h.at}|${h.change.id}`}
                  c={h.change}
                  sub={`Accepted ${timeAgo(h.at, now)}`}
                  info={
                    <>
                      {changeSummary(h.change)}
                      {h.kept && <div>Can't undo: {h.kept.toLowerCase()}.</div>}
                    </>
                  }
                  onDetails={() => setOpen(h.change)}
                  action={
                    !h.kept && (
                      <button
                        className="btn interactive chg-undo"
                        aria-label={`Undo accepting ${h.change.name}`}
                        aria-busy={busy}
                        onClick={() => undo(h)}
                      >
                        Undo
                      </button>
                    )
                  }
                />
              ))}
              {history.length > HISTORY_SHOWN && (
                <div className="row">
                  <button className="btn btn-tertiary interactive" onClick={() => setAll(!all)}>
                    {all ? "Show fewer" : `Show all ${history.length}`}
                  </button>
                </div>
              )}
            </Section>
          )}
          <Section title="Protections">
            {data.protections.map((p) => {
              const s = STATUS[p.status] || STATUS.unknown;
              return (
                <div key={p.id} className="cl-grid chg-grid row">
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
  return (
    <>
      {page}
      {open && <ChangeDetails c={open} onClose={() => setOpen(null)} />}
    </>
  );
}
