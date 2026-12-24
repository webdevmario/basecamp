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

// useNotes returns [notes, saveNote, error]. saveNote(categoryId, itemName, text) saves one
// note ('' deletes it). error is set when the last save didn't reach the server.
export function useNotes() {
  const [notes, setNotes] = useState({});
  const [error, setError] = useState(null);
  const mode = useRef(null); // null until loaded, then 'server' or 'local'
  const early = useRef({}); // notes saved before the first load answered

  useEffect(() => {
    const local = loadLocal();
    const finish = (m, base) => {
      mode.current = m;
      const pending = early.current;
      early.current = {};
      setNotes(applyNoteChanges(base, pending));
      if (Object.keys(pending).length) {
        if (m === "server") patchServer(pending).catch((e) => setError(e.message));
        else saveLocal(applyNoteChanges(base, pending));
      }
    };
    fetch("/api/notes", { cache: "no-store" })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((raw) => {
        const server = cleanNotes(raw);
        // One-time move of this browser's old notes up to the server. If that fails, the
        // server notes still show and the old ones stay in this browser for next time.
        const moving = Object.fromEntries(Object.entries(local).filter(([k]) => !(k in server)));
        if (Object.keys(moving).length) {
          patchServer(moving).then(
            () => localStorage.removeItem(STORAGE_KEY),
            () => {},
          );
        } else {
          localStorage.removeItem(STORAGE_KEY);
        }
        finish("server", { ...server, ...moving });
      })
      .catch(() => finish("local", local));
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
      patchServer(change).catch((e) => setError(e.message));
    }
  };

  return [notes, saveNote, error];
}

// Key format: "categoryId::itemName"
export function noteKey(categoryId, itemName) {
  return `${categoryId}::${itemName}`;
}

export function getNote(notes, categoryId, itemName) {
  return notes[noteKey(categoryId, itemName)] || "";
}
