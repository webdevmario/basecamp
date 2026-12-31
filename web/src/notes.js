import { useEffect, useRef, useState } from "react";

// Notes used to live only in this browser's localStorage. They now live on the server
// (~/.basecamp/notes.json via /api/notes) so every device sees the same ones;
// localStorage is the fallback when no server answers (plain `vite` without basecamp serve).
//
// Each save sends only the note that changed (PATCH), and the server merges it in, so two
// devices editing different notes never overwrite each other.
const STORAGE_KEY = "basecamp-user-notes";

// Keeps only string values, so old or corrupt data can't crash the page.
export function cleanNotes(raw) {
  if (!raw || typeof raw !== "object" || Array.isArray(raw)) return {};
  const out = {};
  for (const [k, v] of Object.entries(raw)) if (typeof v === "string" && v.trim()) out[k] = v;
  return out;
}

// The server's notes plus any written while it couldn't be reached. When both have a note for the same
// item, the browser's text goes under the server's, so neither is lost.
export function withLocalNotes(server, local) {
  const changes = {};
  for (const [k, v] of Object.entries(local)) {
    if (!server[k]) changes[k] = v;
    else if (!server[k].includes(v)) changes[k] = `${server[k]}\n\n${v}`;
  }
  return changes;
}

// Applies changes ({key: text}, '' deletes) to notes, returning a new object.
export function applyNoteChanges(notes, changes) {
  const next = { ...notes };
  for (const [k, v] of Object.entries(changes)) {
    if (v.trim()) next[k] = v;
    else delete next[k];
  }
  return next;
}

function loadLocal() {
  try {
    return cleanNotes(JSON.parse(localStorage.getItem(STORAGE_KEY) || "{}"));
  } catch {
    return {};
  }
}

function saveLocal(notes) {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(notes));
  } catch {
    // localStorage full or unavailable
  }
}

function patchServer(changes) {
  return fetch("/api/notes", {
    method: "PATCH",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(changes),
  }).then((r) => {
    if (!r.ok) throw new Error(`notes not saved (${r.status})`);
  });
}

const notSaved = (e) =>
  `Your last note wasn't saved to the server (${e.message}). Open it and save it again.`;

// useNotes returns [notes, saveNote, error, ready]. saveNote(categoryId, itemName, text) saves one
// note ('' deletes it). error is a message to show when the notes
// didn't load or the last save didn't reach the server. ready is false until the first load answers.
export function useNotes() {
  const [notes, setNotes] = useState({});
  const [error, setError] = useState(null);
  const [ready, setReady] = useState(false);
  const mode = useRef(null); // null until loaded, then 'server' or 'local'
  const early = useRef({}); // notes saved before the first load answered

  useEffect(() => {
    const local = loadLocal();
    const finish = (m, base) => {
      mode.current = m;
      const pending = early.current;
      early.current = {};
      setNotes(applyNoteChanges(base, pending));
      setReady(true);
      if (Object.keys(pending).length) {
        if (m === "server") patchServer(pending).catch((e) => setError(notSaved(e)));
        else saveLocal(applyNoteChanges(base, pending));
      }
    };
    fetch("/api/notes", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((raw) => {
        const server = cleanNotes(raw);
        // Add what was written while the server couldn't be reached. If that fails, the server's
        // notes still show and this browser keeps its own for next time.
        const adding = withLocalNotes(server, local);
        const added = Object.keys(adding).length ? patchServer(adding) : Promise.resolve();
        added.then(
          () => localStorage.removeItem(STORAGE_KEY),
          () => {
            // kept in this browser, tried again on the next load
          },
        );
        finish("server", { ...server, ...adding });
      })
      .catch((e) => {
        finish("local", local);
        setError(
          `Your notes didn't load (${e.message}). Anything you write now stays in this browser until they load again.`,
        );
      });
  }, []);

  const saveNote = (categoryId, itemName, text) => {
    const change = { [noteKey(categoryId, itemName)]: text };
    setNotes((n) => {
      const next = applyNoteChanges(n, change);
      if (mode.current === "local") saveLocal(next);
      return next;
    });
    if (mode.current === null) Object.assign(early.current, change);
    else if (mode.current === "server") {
      setError(null);
      patchServer(change).catch((e) => setError(notSaved(e)));
    }
  };

  return [notes, saveNote, error, ready];
}

// Key format: "categoryId::itemName"
export function noteKey(categoryId, itemName) {
  return `${categoryId}::${itemName}`;
}

export function getNote(notes, categoryId, itemName) {
  return notes[noteKey(categoryId, itemName)] || "";
}
