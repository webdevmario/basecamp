import { useState } from "react";
import { Alert, Modal } from "./components";
import { tidy, tidyWords } from "./projectTidy";

const sum = (list, of) => list.reduce((n, p) => n + of(p), 0);

/** Says what a tidy-up removes, does it, and says how it went in the same place. */
export default function TidyDialog({ repos, one, onClose, onDone }) {
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(null);
  const [done, setDone] = useState(null);
  const branches = sum(repos, (p) => p.branches.length);
  const worktrees = sum(repos, (p) => p.worktrees);

  const run = async () => {
    if (busy) return;
    setBusy(true);
    setFailed(null);
    try {
      setDone(await tidy(one ? repos[0].path : undefined));
      onDone();
    } catch (err) {
      setFailed(err.message);
    }
    setBusy(false);
  };

  return (
    <Modal title={one ? `Tidy up ${repos[0].name}` : "Tidy up projects"} onClose={onClose}>
      <div className="modal-body">
        {failed && <Alert tone="error">{failed}</Alert>}
        {done ? (
          <TidyDone done={done} />
        ) : (
          <>
            <p style={{ marginBottom: "1rem" }}>
              Removes {tidyWords(branches, worktrees)}. Every commit is already on your main branch or on
              GitHub, and no files change.
            </p>
            <ul className="tidy-list">
              {repos.map((p) => (
                <li key={p.path}>
                  <span className="mono">{p.name}</span>
                  <span className="weak">{tidyWords(p.branches.length, p.worktrees)}</span>
                </li>
              ))}
            </ul>
          </>
        )}
        <div className="button-row">
          {!done && (
            <button className="btn btn-primary interactive" onClick={run} aria-busy={busy}>
              Tidy up
            </button>
          )}
          <button className="btn interactive" onClick={onClose}>
            {done ? "Close" : "Cancel"}
          </button>
        </div>
      </div>
    </Modal>
  );
}

export function TidyDone({ done: { removed, worktrees, failed } }) {
  return (
    <div role="status" style={{ marginBottom: "1.5rem" }}>
      <Alert tone={failed.length ? "warning" : "success"}>
        {removed.length || worktrees
          ? `Removed ${tidyWords(removed.length, worktrees)}.`
          : failed.length
            ? "Nothing was removed."
            : "All tidy."}
        {failed.length > 0 && " Git kept some:"}
      </Alert>
      {failed.length > 0 && (
        <ul className="tidy-list">
          {failed.map((f) => (
            <li key={`${f.project} ${f.what}`}>
              <span className="mono">
                {f.project}: {f.what}
              </span>
              <span className="weak">{f.why}</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
