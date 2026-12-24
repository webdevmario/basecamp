import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronDown, ChevronRight, CloudUpload, RefreshCw } from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, SearchField, clickable } from "./components";
import { matchTerms } from "./health";

// Configs tab: what basecamp keeps saved in the private dotfiles repo.
// Data comes from `basecamp serve` (GET /api/dotfiles, POST /api/dotfiles/save).

const STATUS = {
  synced: { label: "In sync", tone: "success" },
  changed: { label: "Changed", tone: "warning" },
  new: { label: "Not saved", tone: "information" },
  blocked: { label: "Refused", tone: "error" },
  missing: { label: "Gone", tone: "neutral" },
  error: { label: "Skipped", tone: "neutral" },
};

const STATUS_HELP = {
  synced: "Matches the last save.",
  changed: "Edited since the last save.",
  new: "On this Mac, not saved yet.",
  blocked: "Looks like it holds a secret, so it is not copied.",
  missing: "Saved, but no longer on this Mac. Restore brings it back.",
  error: "Not copied.",
};

export async function fetchDotfiles() {
  const r = await fetch("/api/dotfiles", { cache: "no-store" });
  if (!r.ok) throw new Error(`basecamp API answered ${r.status}`);
  return r.json();
}

export async function saveDotfiles() {
  const r = await fetch("/api/dotfiles/save", { method: "POST", headers: { "X-Basecamp": "1" } });
  const body = await r.json().catch(() => ({}));
  if (!r.ok) throw new Error(body.error || `save failed (${r.status})`);
  return body;
}

export function groupFiles(files) {
  const groups = [];
  const byName = {};
  for (const f of files || []) {
    if (!byName[f.group]) {
      byName[f.group] = { name: f.group, files: [] };
      groups.push(byName[f.group]);
    }
    byName[f.group].files.push(f);
  }
  return groups;
}

export function timeAgo(iso, now = Date.now()) {
  if (!iso) return "never";
  const mins = Math.round((now - new Date(iso).getTime()) / 60000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins} min ago`;
  const hrs = Math.round(mins / 60);
  if (hrs < 24) return `${hrs} h ago`;
  const days = Math.round(hrs / 24);
  return `${days} day${days === 1 ? "" : "s"} ago`;
}

function StatusBadge({ status }) {
  const st = STATUS[status] || STATUS.error;
  return <Badge tone={st.tone}>{st.label}</Badge>;
}

function Diff({ text }) {
  return (
    <pre className="code" style={{ margin: "0 1.5rem 1rem", maxHeight: "33rem", whiteSpace: "pre" }}>
      {text.split("\n").map((line, i) => {
        const color = line.startsWith("+")
          ? "var(--text-success)"
          : line.startsWith("-")
            ? "var(--text-error)"
            : line.startsWith("@@")
              ? "var(--text-information)"
              : undefined;
        return (
          <div key={i} style={{ color }}>
            {line || " "}
          </div>
        );
      })}
    </pre>
  );
}

function FileRow({ f, open, onToggle }) {
  const canOpen = Boolean(f.diff) || f.secrets?.length > 0 || f.error;
  const Chev = open ? ChevronDown : ChevronRight;
  return (
    <div className="row-wrap">
      <div
        className={`file-grid row${canOpen ? " interactive" : ""}`}
        {...(canOpen ? clickable(onToggle, open) : {})}
      >
        <div className="a-name">
          <div className="mono ellipsis">{f.label}</div>
          <div className="weak tiny ellipsis">
            {f.generated ? "generated" : f.source} {"→"} {f.repoPath}
          </div>
        </div>
        <div className="a-status">
          <StatusBadge status={f.status} />
        </div>
        <div className="a-info weak tiny ellipsis">
          {f.status === "blocked"
            ? f.secrets.map((s) => `line ${s.line}: ${s.rule}`).join(", ")
            : f.error || STATUS_HELP[f.status]}
        </div>
        <div className="a-note" style={{ color: "var(--icon-neutral)", display: "flex" }}>
          {canOpen ? <Chev {...ICON_SM} /> : null}
        </div>
      </div>
      {open && f.status === "blocked" && (
        <div className="weak" style={{ margin: "0 1.5rem 1rem", lineHeight: 1.6 }}>
          Move the value out of the file (a keychain lookup or <code>$VAR</code> from a file basecamp does not
          save), or add <code>basecamp:allow</code> to the line if it is not really a secret.
        </div>
      )}
      {open && f.diff && <Diff text={f.diff} />}
    </div>
  );
}

export default function ConfigsView() {
  const [status, setStatus] = useState(null);
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [lastResult, setLastResult] = useState(null);
  const [openRows, setOpenRows] = useState({});
  const [query, setQuery] = useState("");
  const [onlyPending, setOnlyPending] = useState(false);

  const load = useCallback(() => {
    setLoading(true);
    fetchDotfiles()
      .then((s) => {
        setStatus(s);
        setError(null);
      })
      .catch((e) => setError(e.message))
      .finally(() => setLoading(false));
  }, []);

  useEffect(load, [load]);

  const save = () => {
    setSaving(true);
    setLastResult(null);
    saveDotfiles()
      .then((res) => {
        setLastResult(res);
        load();
      })
      .catch((e) => setLastResult({ error: e.message }))
      .finally(() => setSaving(false));
  };

  const files = useMemo(() => {
    const all = status?.files || [];
    return all.filter(
      (f) =>
        (!onlyPending || f.status !== "synced") &&
        matchTerms(query, [f.group, f.label, f.source, f.repoPath, f.status]),
    );
  }, [status, onlyPending, query]);
  const groups = useMemo(() => groupFiles(files), [files]);
  const counts = status?.counts || {};
  const pending = (counts.changed || 0) + (counts.new || 0);

  if (error && !status) {
    return (
      <div className="slide-in page" style={{ maxWidth: "50rem", marginLeft: 0 }}>
        <h1 className="page-title">Configs</h1>
        <p className="page-sub" style={{ marginBottom: "1.5rem" }}>
          The Configs tab talks to <code>basecamp serve</code>, which is not reachable ({error}). The same
          status is on the command line:
        </p>
        <pre className="code">{`basecamp dotfiles status
basecamp dotfiles diff
basecamp dotfiles save --push`}</pre>
      </div>
    );
  }

  const canSave = status?.initialized && (pending > 0 || status?.unpushed > 0);

  return (
    <div className="slide-in page">
      <div className="page-head wrap">
        <div>
          <h1 className="page-title">Configs</h1>
          <p className="page-sub">
            Saved to{" "}
            {status?.remote ? (
              <span className="mono tiny">
                {status.remote.replace(/^.*github\.com[:/]/, "").replace(/\.git$/, "")}
              </span>
            ) : (
              "a local repo"
            )}
            . Last save {timeAgo(status?.lastSave)}.
          </p>
        </div>
        <div className="button-row" style={{ alignItems: "center" }}>
          {/* Save is the one primary action, shown only when there's something to save */}
          {canSave && (
            <button className="btn btn-primary interactive" onClick={save} aria-busy={saving}>
              <CloudUpload {...ICON} />
              {pending > 0
                ? `Save ${pending} file${pending === 1 ? "" : "s"}${status?.remote ? " and push" : ""}`
                : `Push ${status.unpushed} save${status.unpushed === 1 ? "" : "s"}`}
            </button>
          )}
          {/* Keeps its label while checking (dimmed), so the buttons don't shift */}
          <button className="btn interactive" onClick={load} aria-busy={loading}>
            <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
            Check again
          </button>
        </div>
      </div>

      {!status?.initialized && status && (
        <Alert tone="warning">
          No dotfiles repo at <code>{status.repo}</code>. Run{" "}
          <code>basecamp dotfiles init &lt;git-url&gt;</code> to set one up.
        </Alert>
      )}
      {status?.unpushed > 0 && pending === 0 && (
        <Alert tone="warning">
          {status.unpushed} save{status.unpushed === 1 ? " is" : "s are"} not pushed yet.
        </Alert>
      )}
      {error && <Alert tone="error">Couldn’t refresh configs ({error}). Showing the previous check.</Alert>}
      {lastResult && <SaveNotice res={lastResult} />}

      <div className="card strip">
        {/* In sync always shows; the others only when there are some */}
        {["synced", "changed", "new", "blocked", "missing"]
          .filter((k) => k === "synced" || counts[k] > 0)
          .map((k) => (
            <Badge key={k} tone={STATUS[k].tone}>
              {counts[k] || 0} {STATUS[k].label.toLowerCase()}
            </Badge>
          ))}
      </div>
      <div className="inventory-tools">
        <SearchField label="Search config files" value={query} onChange={setQuery} />
        <label className="check-label">
          <input type="checkbox" checked={onlyPending} onChange={(e) => setOnlyPending(e.target.checked)} />
          Hide in-sync files
        </label>
        <span role="status" className="weak tiny">
          {files.length} of {status?.files?.length || 0} files
        </span>
      </div>

      <div style={{ display: "flex", flexDirection: "column", gap: "1.5rem" }}>
        {groups.length === 0 && (
          <div className="card empty">
            {!status
              ? "Checking your configs…"
              : query.trim()
                ? "No matches. Try another search or show in-sync files."
                : onlyPending
                  ? "Everything matches the last save."
                  : "No configs found."}
          </div>
        )}
        {groups.map((g) => (
          <section key={g.name}>
            <h2 className="eyebrow" style={{ marginBottom: "0.5rem" }}>
              {g.name}
            </h2>
            <div className="card" style={{ overflow: "hidden" }}>
              {g.files.map((f) => (
                <FileRow
                  key={f.repoPath}
                  f={f}
                  open={Boolean(openRows[f.repoPath])}
                  onToggle={() => setOpenRows((o) => ({ ...o, [f.repoPath]: !o[f.repoPath] }))}
                />
              ))}
            </div>
          </section>
        ))}
      </div>
    </div>
  );
}

function SaveNotice({ res }) {
  if (res.error)
    return (
      <Alert tone="error">
        The save didn't finish: {res.error}. Check the repo with <code>basecamp dotfiles status</code>, then
        try again.
      </Alert>
    );
  const parts = [];
  parts.push(
    res.saved?.length
      ? `Saved ${res.saved.length} file${res.saved.length === 1 ? "" : "s"}`
      : "Nothing new to save",
  );
  if (res.pushed) parts.push("pushed");
  if (res.pushError) parts.push(`push failed: ${res.pushError}`);
  return (
    <Alert tone={res.pushError ? "warning" : "success"}>
      {parts.join(", ")}.
      {res.skipped?.length > 0 && <> Skipped {res.skipped.map((s) => s.repoPath).join(", ")}.</>}
    </Alert>
  );
}
