import React, { useState } from "react";
import { ChevronDown, ChevronRight, GitBranch, RefreshCw } from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, PageHead, SearchField, Skeleton, clickable } from "./components";
import { matchTerms } from "./health";
import { timeAgo } from "./ConfigsView";
import { getNote } from "./notes";
import ProjectDetail from "./ProjectDetail";
import { toTidy } from "./projectTidy";
import TidyDialog from "./TidyDialog";
import { useReport } from "./useReport";

// Projects page: the git repos in the project folders, and the work in them that exists only on
// this Mac. Data comes from `basecamp serve` (GET /api/projects), checked live and offline:
// basecamp never fetches or commits. Tidy up removes branches whose work is saved (cli/projects_tidy.go).

export const PROJECT_STATUS = {
  attention: { label: "Needs attention", tone: "warning" },
  tidy: { label: "Tidy up", tone: "information" },
  clean: { label: "All saved", tone: "success" },
};

export function useProjects() {
  return useReport("/api/projects", { every: 5 * 60_000 });
}

/** The sidebar count: repos with work only on this Mac. */
export function projectsCount(projects) {
  const n = projects.data?.projects?.filter((p) => p.status === "attention").length;
  return n ? { n, tone: "warning" } : null;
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

function ProjectRow({ p, open, onToggle, note, onOpenNote, onTidy }) {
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
        <span className="a-chev">
          <Chev {...ICON_SM} />
        </span>
      </div>
      {open && <ProjectDetail p={p} note={note} onOpenNote={onOpenNote} onTidy={onTidy} />}
    </div>
  );
}

export default function ProjectsView({ projects, notes, onOpenNote }) {
  const { data, error, loading, reload } = projects;
  const [open, setOpen] = useState({});
  const [query, setQuery] = useState("");
  const [hideClean, setHideClean] = useState(true);
  const [tidying, setTidying] = useState(null); // what the open dialog is about, as it was when it opened

  if (!data) {
    const first = !error; // a retry after a failure keeps the message on screen
    return (
      <div className="page">
        <PageHead
          title="Projects"
          loading={first}
          actions={
            first && (
              <button className="btn interactive" aria-busy="true">
                <RefreshCw {...ICON} className="spin" />
                Check again
              </button>
            )
          }
          sub={
            first
              ? "Checking your repos…"
              : `The Projects page talks to basecamp serve, which is not reachable (${error}). The same check is on the command line:`
          }
        />
        {first ? <Skeleton tools /> : <pre className="code">basecamp projects -pretty</pre>}
      </div>
    );
  }

  const list = data.projects || [];
  const attention = list.filter((p) => p.status === "attention").length;
  const tidy = list.filter((p) => p.status === "tidy").length;
  const messy = toTidy(list);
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
    <div className="page">
      <PageHead
        title="Projects"
        sub={
          <>
            Checked {timeAgo(data.generatedAt)}, without fetching · repos in{" "}
            {roots.length
              ? roots.map((r, i) => (
                  <React.Fragment key={r}>
                    {i ? ", " : ""}
                    <span className="mono tiny">{r}</span>
                  </React.Fragment>
                ))
              : "no folder yet"}
          </>
        }
        actions={
          <>
            {messy.length > 0 && (
              <button className="btn interactive" onClick={() => setTidying({ repos: messy })}>
                <GitBranch {...ICON} />
                Tidy up all
              </button>
            )}
            <button className="btn interactive" onClick={reload} aria-busy={loading}>
              <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
              Check again
            </button>
          </>
        }
      />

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
                onTidy={() => setTidying({ repos: toTidy([p]), one: true })}
              />
            ))}
          </section>
        </>
      )}
      {tidying && <TidyDialog {...tidying} onClose={() => setTidying(null)} onDone={reload} />}
    </div>
  );
}
