import React, { useState } from "react";
import { ChevronRight, Pencil, Plus } from "lucide-react";
import {
  Alert,
  Badge,
  CategoryIcon,
  ICON,
  ICON_SM,
  PageHead,
  ScoreRing,
  SearchField,
  StatusBadge,
} from "./components";
import { filterInventory } from "./health";
import { getNote } from "./notes";

function InventoryList({ cat, notes, onOpenNote, onOpenVersions }) {
  const hasInfo = cat.items.some((i) => i.systemNote);
  return (
    <div className={"card inventory-list" + (hasInfo ? "" : " simple")}>
      <div className="item-grid grid-head eyebrow list-head">
        <span>Name</span>
        <span>Status</span>
        {hasInfo && <span>{cat.id === "macos" ? "Restore command" : "Details"}</span>}
        <span>Note</span>
      </div>
      {cat.items.map((item, i) => {
        const note = getNote(notes, cat.id, item.name);
        const versions = item.versions?.length || 0;
        return (
          <div key={i} className="item-grid row">
            <div className="a-name">
              <div className="item-name mono">{item.name}</div>
              <div className="weak tiny">{item.detail}</div>
              {versions > 0 && (
                <button className="version-link interactive" onClick={() => onOpenVersions(item)}>
                  {versions > 1 ? "Compare " + versions + " versions" : "View packages"}
                  <ChevronRight {...ICON_SM} />
                </button>
              )}
              {note && <div className="note-preview tiny">{note}</div>}
            </div>
            <div className="a-status">
              <StatusBadge status={item.status} />
            </div>
            {item.systemNote && (
              <div className={"a-info weak tiny" + (cat.id === "macos" ? " mono" : "")}>
                {item.systemNote}
              </div>
            )}
            <button
              className={"a-note icon-btn interactive" + (note ? " has-note" : "")}
              onClick={() => onOpenNote({ ...item, category: cat.id })}
              aria-label={(note ? "Edit note on " : "Add a note to ") + item.name}
            >
              {note ? <Pencil {...ICON} /> : <Plus {...ICON} />}
            </button>
          </div>
        );
      })}
    </div>
  );
}

export default function Inventory({
  categories,
  category,
  healthMap,
  score,
  go,
  notes,
  notesReady,
  onOpenNote,
  onOpenVersions,
}) {
  const [query, setQuery] = useState("");
  const [review, setReview] = useState(false);
  const scope = category ? [category] : categories;
  const total = scope.reduce((n, c) => n + healthMap[c.id].total, 0);
  const issues = scope.reduce((n, c) => n + healthMap[c.id].issues, 0);
  const filtered = review || !!query.trim();
  const results = filterInventory(scope, query, review, (id, name) => getNote(notes, id, name));
  const count = results.reduce((n, c) => n + c.items.length, 0);
  const incomplete = scope.filter((c) => c.warnings?.length);
  const title = category?.label || "Inventory";
  const ring = total > 0 && !incomplete.length && (
    <ScoreRing score={score} size={44} label={title + " health " + score + " out of 100"} />
  );
  return (
    <section aria-label={title}>
      {category ? (
        <PageHead title={title} sub={category.desc} aside={ring} />
      ) : (
        <div className="inventory-head">
          <div>
            <h2 className="cl-h">{title}</h2>
            <p className="weak tiny">
              {total} items across {scope.length} categories
            </p>
          </div>
          {ring}
        </div>
      )}
      {incomplete.map((c) => (
        <Alert key={c.id} tone="warning">
          <strong>{c.label} check incomplete. </strong>
          {c.warnings.join(" ")}
        </Alert>
      ))}
      {total > 0 && (
        <div className="inventory-tools">
          <SearchField
            label={category ? "Search this category" : "Search inventory and notes"}
            value={query}
            onChange={setQuery}
          />
          {(issues > 0 || review) && (
            <label className="check-label">
              <input type="checkbox" checked={review} onChange={(e) => setReview(e.target.checked)} />
              To review ({issues})
            </label>
          )}
          <span role="status" className="weak tiny">
            {(category || filtered) && (
              <>
                {filtered && count + " of "}
                {total} {total === 1 ? "item" : "items"}
              </>
            )}
          </span>
        </div>
      )}
      {!category && !filtered ? (
        <div className="category-index card">
          {categories.map((c) => {
            const h = healthMap[c.id];
            return (
              <button key={c.id} className="category-link interactive" onClick={() => go(c.id)}>
                <CategoryIcon id={c.id} />
                <span>{c.label}</span>
                {h.issues > 0 && <Badge tone="warning">{h.issues} to review</Badge>}
                <span className="weak">{h.total}</span>
                <ChevronRight {...ICON_SM} />
              </button>
            );
          })}
        </div>
      ) : !notesReady ? null /* a note makes its row taller */ : results.length ? (
        results.map((c) => (
          <section key={c.id} className="result-group" aria-label={c.label}>
            {!category && (
              <h3>
                <button className="category-result interactive" onClick={() => go(c.id)}>
                  <CategoryIcon id={c.id} />
                  {c.label} ({c.items.length})<ChevronRight {...ICON_SM} />
                </button>
              </h3>
            )}
            <InventoryList cat={c} notes={notes} onOpenNote={onOpenNote} onOpenVersions={onOpenVersions} />
          </section>
        ))
      ) : (
        <div className="card empty">
          {filtered
            ? "No matches. Try a different search or clear the filters."
            : incomplete.length
              ? "No results available for this check."
              : category?.id === "globals"
                ? "No global packages found for the current Node, pip or cargo. npm and corepack ship with Node."
                : "No items found in this category."}
        </div>
      )}
    </section>
  );
}
