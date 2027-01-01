import { ExternalLink, GitBranch, Info, Pencil, Plus, TriangleAlert } from "lucide-react";
import { Badge, CopyButton, ICON, ICON_SM } from "./components";
import { timeAgo } from "./ConfigsView";
import { leftovers, restCommands } from "./projectTidy";

// An open row on the Projects page: what needs doing first, then what only git people want, folded.

const base = (p) => p.split("/").pop();

function Issues({ issues }) {
  if (!issues?.length) return null;
  return (
    <ul className="proj-issues">
      {issues.map((is) => {
        const warning = is.level === "warning";
        const Icon = warning ? TriangleAlert : Info;
        return (
          <li key={is.kind} style={{ color: warning ? "var(--text-warning)" : "var(--text-weak)" }}>
            <Icon {...ICON_SM} style={{ marginTop: "0.25rem", flexShrink: 0 }} />
            <span style={{ overflowWrap: "anywhere" }}>{is.text}</span>
          </li>
        );
      })}
    </ul>
  );
}

function Facts({ p }) {
  const gh = /^[\w.-]+\/[\w.-]+$/.test(p.remote || "") ? `https://github.com/${p.remote}` : null;
  return (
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
          <span className="weak">{p.lastCommit ? `${timeAgo(p.lastCommit)}: ${p.lastSubject}` : "none"}</span>
          {p.remote && (
            <>
              <span className="weak">Last fetch</span>
              <span className="weak">{p.lastFetch ? timeAgo(p.lastFetch) : "never"}</span>
            </>
          )}
        </>
      )}
    </div>
  );
}

/** The branches worth a line: not one that is finished (a tidy-up removes it, or Worktrees lists it), and not the default branch as it should be. */
export function branchesToShow(p) {
  return (p.branches || []).filter((b) => {
    if (b.unpushed > 0) return true;
    if (b.name === p.defaultBranch) return b.behind > 0;
    return !b.leftover && !(b.merged && b.worktree);
  });
}

function branchNotes(b, p) {
  const notes = [
    b.current && "checked out",
    b.merged && "merged",
    !b.merged && b.gone && "deleted on the remote",
    b.behind > 0 && `${b.behind} behind`,
    b.worktree && "in a worktree",
  ].filter(Boolean);
  if (!notes.length && !b.unpushed && p.remote) notes.push("saved on the remote");
  return notes.join(", ");
}

function Branches({ p }) {
  const list = branchesToShow(p);
  if (!list.length) return null;
  return (
    <div>
      <h3 className="eyebrow">Branches in progress</h3>
      <div className="tiny">
        {list.map((b) => (
          <div key={b.name} className="branch-grid">
            <span className="b-name mono" style={{ overflowWrap: "anywhere" }}>
              {b.name}
            </span>
            <span className="b-state">
              {b.unpushed > 0 && <Badge tone="warning">{b.unpushed} not pushed</Badge>}
              <span className="weak">{branchNotes(b, p)}</span>
            </span>
            <span className="b-last weak">{b.lastCommit ? timeAgo(b.lastCommit) : ""}</span>
          </div>
        ))}
      </div>
    </div>
  );
}

function Fold({ title, children }) {
  return (
    <details className="proj-fold">
      <summary className="interactive">{title}</summary>
      <div className="proj-fold-body">{children}</div>
    </details>
  );
}

function Worktrees({ worktrees }) {
  return (
    <div className="tiny">
      {worktrees.map((w) => (
        <div key={w.path} className="branch-grid" title={w.path}>
          <span className="b-name mono" style={{ overflowWrap: "anywhere" }}>
            {base(w.path)}
          </span>
          <span className="b-state">
            {w.changeCount > 0 && <Badge tone="warning">{w.changeCount} not committed</Badge>}
            <span className="weak" style={{ overflowWrap: "anywhere" }}>
              {[w.missing && "folder gone", w.locked && "locked", w.branch || "no branch"]
                .filter(Boolean)
                .join(", ")}
            </span>
          </span>
        </div>
      ))}
    </div>
  );
}

export default function ProjectDetail({ p, note, onOpenNote, onTidy }) {
  const left = leftovers(p);
  const rest = restCommands(p);
  return (
    <div className="fade-in proj-indent proj-detail">
      <Issues issues={p.issues} />
      {note && (
        <p className="weak" style={{ whiteSpace: "pre-wrap" }}>
          <span className="eyebrow" style={{ marginRight: "0.5rem" }}>
            Your note
          </span>
          {note}
        </p>
      )}
      <div className="button-row">
        {(left.branches.length > 0 || left.worktrees > 0) && (
          <button className="btn interactive" onClick={onTidy}>
            <GitBranch {...ICON} />
            Tidy up
          </button>
        )}
        <button className="btn btn-tertiary interactive" onClick={onOpenNote}>
          {note ? <Pencil {...ICON} /> : <Plus {...ICON} />}
          {note ? "Edit note" : "Add note"}
        </button>
      </div>
      <Facts p={p} />
      {p.changeCount > 0 && (
        <div>
          <h3 className="eyebrow" style={{ marginBottom: "0.5rem" }}>
            Not committed ({p.changeCount})
          </h3>
          <pre className="code proj-changes">
            {p.changes.join("\n")}
            {p.changeCount > p.changes.length ? `\n… and ${p.changeCount - p.changes.length} more` : ""}
          </pre>
        </div>
      )}
      <Branches p={p} />
      <div>
        {left.branches.length > 0 && (
          <Fold title={`Finished branches (${left.branches.length})`}>
            <p className="mono weak tiny proj-names">{left.branches.join(", ")}</p>
          </Fold>
        )}
        {p.worktrees?.length > 0 && (
          <Fold title={`Worktrees (${p.worktrees.length})`}>
            <Worktrees worktrees={p.worktrees} />
          </Fold>
        )}
        {rest.length > 0 && (
          <Fold title="Terminal commands">
            {p.worktrees?.length > 0 && (
              <p className="weak tiny">
                Removing a worktree also deletes files git ignores in it, such as .env. Check that no Claude
                session still uses it.
              </p>
            )}
            <pre className="code proj-changes">{rest.join("\n")}</pre>
            <CopyButton text={rest.join("\n")} label="Copy commands" minWidth="12rem" />
          </Fold>
        )}
      </div>
    </div>
  );
}
