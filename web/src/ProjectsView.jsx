import React, { useCallback, useEffect, useState } from "react";
import {
  ChevronDown,
  ChevronRight,
  ExternalLink,
  Info,
  Pencil,
  Plus,
  RefreshCw,
  TriangleAlert,
} from "lucide-react";
import { Alert, Badge, CopyButton, ICON, ICON_SM, SearchField, clickable } from "./components";
import { matchTerms } from "./health";
import { timeAgo } from "./ConfigsView";
import { getNote } from "./notes";

// Projects page: the git repos in the project folders, and the work in them that exists only on
// this Mac. Data comes from `basecamp serve` (GET /api/projects), checked live and offline:
// basecamp never fetches, commits or deletes anything; the tidy-up commands are for a terminal.

export const PROJECT_STATUS = {
  attention: { label: "Needs attention", tone: "warning" },
  tidy: { label: "Tidy up", tone: "information" },
  clean: { label: "All saved", tone: "success" },
};

export function useProjects() {
  const [state, setState] = useState({ data: null, error: null, loading: true });
  const load = useCallback(() => {
    setState((s) => ({ ...s, loading: true }));
    return fetch("/api/projects", { cache: "no-store" })
      .then((r) => {
        if (!r.ok) throw new Error(`basecamp API answered ${r.status}`);
        return r.json();
      })
      .then((data) => setState({ data, error: null, loading: false }))
      .catch((err) => setState((s) => ({ ...s, error: err.message, loading: false })));
  }, []);
  useEffect(() => {
    load();
    const id = setInterval(load, 5 * 60_000);
    return () => clearInterval(id);
  }, [load]);
  return { ...state, reload: load };
}

/** The sidebar count: repos with work only on this Mac. */
export function projectsCount(projects) {
  const n = projects.data?.projects?.filter((p) => p.status === "attention").length;
  return n ? { n, tone: "warning" } : null;
}

const sq = (s) => (/^[\w@%+=:,./~-]+$/.test(s) ? s : `'${s.replace(/'/g, `'\\''`)}'`);
const base = (p) => p.split("/").pop();

/**
 * Terminal commands that tidy a repo without losing anything: they only remove branches whose
 * commits are all on main or on a remote, and worktrees that are gone or clean on a merged branch.
 */
export function cleanupCommands(p) {
  if (!p.git) return [];
  const g = `git -C ${sq(p.path)}`;
  const out = [];
  const wtBranches = new Set((p.worktrees || []).map((w) => w.branch).filter(Boolean));
  const branches = p.branches || [];
  const free = (b) => !b.current && !wtBranches.has(b.name);
  const merged = branches.filter((b) => b.merged && free(b)).map((b) => b.name);
  if (merged.length) out.push(`${g} branch -d ${merged.map(sq).join(" ")}`);
  const gone = branches.filter((b) => b.gone && !b.merged && b.unpushed === 0 && free(b)).map((b) => b.name);
  if (gone.length)
    out.push(
      `${g} branch -D ${gone.map(sq).join(" ")}   # deleted on the remote; every commit is on a remote`,
    );
  const isMerged = (name) => branches.some((b) => b.name === name && b.merged);
  for (const w of p.worktrees || []) {
    if (!w.missing && w.changeCount === 0 && !w.locked && isMerged(w.branch)) {
      out.push(`${g} worktree remove ${sq(w.path)} && ${g} branch -d ${sq(w.branch)}`);
    }
  }
  const missing = (p.worktrees || []).filter((w) => w.missing && !w.locked);
  if (missing.length) {
    const mergedGone = missing.map((w) => w.branch).filter((b) => b && isMerged(b));
    out.push(
      `${g} worktree prune${mergedGone.length ? ` && ${g} branch -d ${mergedGone.map(sq).join(" ")}` : ""}`,
    );
  }
  if (p.behind > 0 && p.changeCount === 0 && p.branch === p.defaultBranch) out.push(`${g} pull --ff-only`);
  return out;
}

/** One line for the row: the first issue, else the last commit. */
export function summaryLine(p) {
  if (p.issues?.length)
    return p.issues[0].text + (p.issues.length > 1 ? ` (+${p.issues.length - 1} more)` : "");
  if (p.lastSubject) return p.lastSubject;
  return p.git ? "No commits yet" : "";
}

function StatusBadge({ status }) {
  const s = PROJECT_STATUS[status] || PROJECT_STATUS.attention;
  return <Badge tone={s.tone}>{s.label}</Badge>;
}

function ProjectRow({ p, open, onToggle, note, onOpenNote }) {
  const Chev = open ? ChevronDown : ChevronRight;
  const sub = p.git
    ? [p.detached ? "detached HEAD" : p.branch, p.remote || "no remote"].filter(Boolean).join(" · ")
    : "not a git repo";
  return (
    <div className="row-wrap">
      <div
        className="proj-grid row interactive"
        {...clickable(onToggle, open)}
        aria-label={`${p.name}, ${(PROJECT_STATUS[p.status] || {}).label}`}
      >
        <span className="a-badge">
          {p.status === "clean" && p.issues?.some((i) => i.kind === "localonly") ? (
            <Badge tone="neutral">Local only</Badge>
          ) : (
            <StatusBadge status={p.status} />
          )}
        </span>
        <div className="a-name">
          <div className="mono ellipsis">{p.name}</div>
          <div className="weak tiny ellipsis">{sub}</div>
        </div>
        <div
          className="a-info tiny ellipsis"
          style={{ color: p.status === "attention" ? "var(--text-warning)" : "var(--text-weak)" }}
        >
          {summaryLine(p)}
        </div>
        <div
          className="a-last weak tiny"
          style={{ whiteSpace: "nowrap" }}
          title={p.lastCommit ? `Last commit ${new Date(p.lastCommit).toLocaleString()}` : ""}
        >
          {p.lastCommit ? timeAgo(p.lastCommit) : ""}
        </div>
        <span className="a-note">
          <button
            className={`icon-btn interactive${note ? " has-note" : ""}`}
            aria-label={note ? `View your note on ${p.name}` : `Add a note to ${p.name}`}
            onClick={(e) => {
              e.stopPropagation();
              onOpenNote(p);
            }}
            onKeyDown={(e) => e.stopPropagation()}
          >
            {note ? <Pencil {...ICON} /> : <Plus {...ICON} />}
          </button>
        </span>
        <span className="a-chev">
          <Chev {...ICON_SM} />
        </span>
      </div>
      {open && <ProjectDetail p={p} note={note} />}
    </div>
  );
}

function branchState(b, p) {
  const out = [];
  if (b.current)
    out.push(
      <Badge key="cur" tone="neutral" icon={null}>
        checked out
      </Badge>,
    );
  if (b.unpushed > 0)
    out.push(
      <Badge key="un" tone="warning">
        {b.unpushed} not pushed
      </Badge>,
    );
  if (b.merged)
    out.push(
      <Badge key="m" tone="information">
        merged
      </Badge>,
    );
  else if (b.gone)
    out.push(
      <Badge key="g" tone="information">
        deleted on remote
      </Badge>,
    );
  if (b.behind > 0)
    out.push(
      <Badge key="b" tone="neutral" icon={null}>
        {b.behind} behind
      </Badge>,
    );
  if (b.worktree)
    out.push(
      <span key="w" className="weak tiny" style={{ overflowWrap: "anywhere" }} title={b.worktree}>
        in worktree <span className="mono">{base(b.worktree)}</span>
      </span>,
    );
  if (!out.length && b.name === p.defaultBranch && b.upstream)
    out.push(
      <span key="ok" className="weak tiny">
        on {b.upstream}
      </span>,
    );
  if (!out.length && !b.upstream && p.remote)
    out.push(
      <span key="nu" className="weak tiny">
        no upstream, commits are on a remote
      </span>,
    );
  return out;
}

function ProjectDetail({ p, note }) {
  const cmds = cleanupCommands(p);
  const gh = /^[\w.-]+\/[\w.-]+$/.test(p.remote || "") ? `https://github.com/${p.remote}` : null;
  return (
    <div
      className="slide-in proj-indent"
      style={{
        paddingTop: "0.25rem",
        paddingRight: "1.5rem",
        paddingBottom: "1.5rem",
        display: "flex",
        flexDirection: "column",
        gap: "1.25rem",
        minWidth: 0,
      }}
    >
      {note && (
        <p className="weak" style={{ whiteSpace: "pre-wrap" }}>
          <span className="eyebrow" style={{ marginRight: "0.5rem" }}>
            Your note
          </span>
          {note}
        </p>
      )}

      {p.issues?.length > 0 && (
        <ul style={{ listStyle: "none", display: "flex", flexDirection: "column", gap: "0.5rem" }}>
          {p.issues.map((is, i) => {
            const Icon = is.level === "warning" ? TriangleAlert : Info;
            return (
              <li
                key={i}
                style={{
                  display: "flex",
                  gap: "0.75rem",
                  color: is.level === "warning" ? "var(--text-warning)" : "var(--text-weak)",
                }}
              >
                <Icon {...ICON_SM} style={{ marginTop: "0.25rem", flexShrink: 0 }} />
                <span style={{ overflowWrap: "anywhere" }}>{is.text}</span>
              </li>
            );
          })}
        </ul>
      )}

      <div className="kv-grid">
        <span className="weak">Folder</span>
        <span className="mono weak" style={{ overflowWrap: "anywhere" }}>
          {p.path}
        </span>
        {p.git && (
          <>
            <span className="weak">Remote</span>
            <span className="mono weak" style={{ overflowWrap: "anywhere" }}>
              {gh ? (
                <a className="tap-link" href={gh} target="_blank" rel="noreferrer">
                  {p.remote}
                  <ExternalLink {...ICON_SM} style={{ marginLeft: "0.25rem", verticalAlign: "-0.125rem" }} />
                </a>
              ) : (
                p.remote || "none"
              )}
            </span>
            <span className="weak">Last commit</span>
            <span className="weak">
              {p.lastCommit ? `${timeAgo(p.lastCommit)}: ${p.lastSubject}` : "none"}
            </span>
            <span className="weak">Last fetch</span>
            <span className="weak">
              {p.lastFetch ? timeAgo(p.lastFetch) : "never"}
              {p.remote ? " (basecamp doesn’t fetch, so “behind” and “merged” are as of then)" : ""}
            </span>
          </>
        )}
      </div>

      {p.changeCount > 0 && (
        <div>
          <h3 className="eyebrow" style={{ marginBottom: "0.5rem" }}>
            Not committed ({p.changeCount})
          </h3>
          <pre
            className="code"
            style={{ maxHeight: "16rem", whiteSpace: "pre-wrap", wordBreak: "break-all" }}
          >
            {p.changes.join("\n")}
            {p.changeCount > p.changes.length ? `\n… and ${p.changeCount - p.changes.length} more` : ""}
          </pre>
        </div>
      )}

      {p.branches?.length > 0 && (
        <div>
          <h3 className="eyebrow" style={{ marginBottom: "0.25rem" }}>
            Branches ({p.branches.length})
          </h3>
          <div className="tiny">
            {p.branches.map((b) => (
              <div key={b.name} className="branch-grid">
                <span className="b-name mono" style={{ overflowWrap: "anywhere" }}>
                  {b.name}
                </span>
                <span className="b-state">{branchState(b, p)}</span>
                <span className="b-last weak" style={{ whiteSpace: "nowrap", textAlign: "right" }}>
                  {b.lastCommit ? timeAgo(b.lastCommit) : ""}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}

      {p.worktrees?.length > 0 && (
        <div>
          <h3 className="eyebrow" style={{ marginBottom: "0.25rem" }}>
            Worktrees ({p.worktrees.length})
          </h3>
          <div className="tiny">
            {p.worktrees.map((w) => (
              <div key={w.path} className="branch-grid">
                <span className="b-name mono weak" style={{ overflowWrap: "anywhere" }}>
                  {w.path}
                </span>
                <span className="b-state">
                  {w.branch && (
                    <span className="mono" style={{ overflowWrap: "anywhere" }}>
                      {w.branch}
                    </span>
                  )}
                  {w.missing ? (
                    <Badge tone="information">folder gone</Badge>
                  ) : w.changeCount > 0 ? (
                    <Badge tone="warning">{w.changeCount} not committed</Badge>
                  ) : (
                    <Badge tone="success">clean</Badge>
                  )}
                  {w.locked && (
                    <Badge tone="neutral" icon={null}>
                      locked
                    </Badge>
                  )}
                </span>
                <span className="b-last" />
              </div>
            ))}
          </div>
        </div>
      )}

      {cmds.length > 0 && (
        <div>
          <div
            style={{
              display: "flex",
              justifyContent: "space-between",
              alignItems: "center",
              gap: "1rem",
              flexWrap: "wrap",
              marginBottom: "0.5rem",
            }}
          >
            <div>
              <h3 className="eyebrow">Tidy up in a terminal</h3>
              <p className="weak tiny">
                These keep every commit: they only remove what is merged, on a remote, or already gone.
              </p>
            </div>
            <CopyButton text={cmds.join("\n")} label="Copy commands" minWidth="12rem" />
          </div>
          <pre className="code" style={{ whiteSpace: "pre-wrap", wordBreak: "break-all" }}>
            {cmds.join("\n")}
          </pre>
        </div>
      )}
    </div>
  );
}

export default function ProjectsView({ projects, notes, onOpenNote }) {
  const { data, error, loading, reload } = projects;
  const [open, setOpen] = useState({});
  const [query, setQuery] = useState("");
  const [hideClean, setHideClean] = useState(true);

  if (!data) {
    return (
      <div className="page" style={{ maxWidth: "50rem", marginLeft: 0 }}>
        <h1 className="page-title">Projects</h1>
        <p className="page-sub" style={{ marginBottom: "1rem" }}>
          {loading
            ? "Checking your repos…"
            : `The Projects page talks to basecamp serve, which is not reachable (${error}). The same check is on the command line:`}
        </p>
        {!loading && <pre className="code">basecamp projects -pretty</pre>}
      </div>
    );
  }

  const list = data.projects || [];
  const attention = list.filter((p) => p.status === "attention").length;
  const tidy = list.filter((p) => p.status === "tidy").length;
  const shown = list.filter(
    (p) =>
      (!hideClean || p.status !== "clean") &&
      matchTerms(query, [
        p.name,
        p.branch,
        p.remote,
        p.lastSubject,
        getNote(notes, "projects", p.name),
        ...(p.issues || []).map((i) => i.text),
      ]),
  );
  const roots = data.roots || [];

  return (
    <div className="slide-in page">
      <div className="page-head wrap">
        <div>
          <h1 className="page-title">Projects</h1>
          <p className="page-sub">
            Git repos in{" "}
            {roots.length
              ? roots.map((r, i) => (
                  <React.Fragment key={r}>
                    {i ? ", " : ""}
                    <span className="mono tiny">{r}</span>
                  </React.Fragment>
                ))
              : "no folder yet"}
            . Checked {timeAgo(data.generatedAt)}, without fetching.
          </p>
        </div>
        <button className="btn interactive" onClick={reload} aria-busy={loading}>
          <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
          Check again
        </button>
      </div>

      {error && (
        <Alert tone="error">The last check didn’t finish ({error}). This shows the one before it.</Alert>
      )}
      {data.errors?.map((e) => (
        <Alert key={e} tone="warning">
          {e}
        </Alert>
      ))}

      {list.length === 0 ? (
        <div className="card" style={{ padding: "1.5rem" }}>
          <p style={{ marginBottom: "1rem" }}>
            {data.configured
              ? "No folders found in the project folders."
              : "basecamp looked in ~/Developer, ~/Projects, ~/code and ~/src and found nothing."}{" "}
            Say where your repos are in <span className="mono tiny">{data.configPath}</span>:
          </p>
          <pre className="code">{'{ "roots": ["~/path/to/projects"], "ignore": [] }'}</pre>
        </div>
      ) : (
        <>
          <div className="card strip">
            <Badge tone={attention ? "warning" : "success"}>
              {attention ? `${attention} with work only on this Mac` : "No unexpected local work"}
            </Badge>
            <span className="stat">
              <strong>{list.length}</strong>
              <span className="weak">folders</span>
            </span>
            {tidy > 0 && (
              <span className="stat">
                <strong>{tidy}</strong>
                <span className="weak">to tidy up</span>
              </span>
            )}
          </div>
          <div className="inventory-tools">
            <SearchField label="Search projects and notes" value={query} onChange={setQuery} />
            <label className="check-label">
              <input type="checkbox" checked={hideClean} onChange={(e) => setHideClean(e.target.checked)} />
              Hide clean projects
            </label>
            <span role="status" className="weak tiny">
              {shown.length} of {list.length} folders
            </span>
          </div>

          <section className="card" style={{ overflow: "hidden" }} aria-label="Repos">
            <div className="proj-grid grid-head eyebrow list-head">
              <span className="a-badge">Status</span>
              <span className="a-name">Repo</span>
              <span className="a-info">What to do</span>
              <span className="a-last">Last commit</span>
              <span className="a-note" />
              <span className="a-chev" />
            </div>
            {shown.length === 0 && (
              <div className="empty">
                {query.trim()
                  ? "No matches. Try another search or show clean projects."
                  : "No projects need attention."}
              </div>
            )}
            {shown.map((p) => (
              <ProjectRow
                key={p.path}
                p={p}
                open={!!open[p.path]}
                onToggle={() => setOpen((o) => ({ ...o, [p.path]: !o[p.path] }))}
                note={getNote(notes, "projects", p.name)}
                onOpenNote={() => onOpenNote({ name: p.name, detail: p.path, systemNote: summaryLine(p) })}
              />
            ))}
          </section>
        </>
      )}
    </div>
  );
}
