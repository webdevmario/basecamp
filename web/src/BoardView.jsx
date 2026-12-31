import React, { useState } from "react";
import { createPortal } from "react-dom";
import { CalendarClock, GitPullRequest, Hourglass, Info, RefreshCw, TriangleAlert } from "lucide-react";
import { Alert, Badge, ICON, Modal, PageHead } from "./components";
import { timeAgo } from "./ConfigsView";
import { Markdown } from "./markdown";
import { useReport } from "./useReport";

// Board page: every project grouped by whose move is next. The notes files are the only copy;
// this page reads them live (GET /api/board) and never writes to them.

export const GROUPS = [
  { id: "waiting", label: "Waiting on you" },
  { id: "claude", label: "Ready for Claude" },
  { id: "try", label: "Try it and report" },
  { id: "quiet", label: "Nothing pending" },
];

export function useBoard() {
  const report = useReport("/api/board", { auto: false }); // App reads it when the page opens
  // Kept here, above the page, so coming back to the Board finds it as it was left
  const [group, setGroup] = useState("waiting");
  const [showAll, setShowAll] = useState(false);
  return { ...report, group, setGroup, showAll, setShowAll };
}

/** "2026-12-21" as "Dec 21", with the year once it isn't this one. */
export function shortDate(day, now = new Date()) {
  if (!day) return "";
  const [y, m, d] = day.split("-").map(Number);
  const opts = { month: "short", day: "numeric" };
  if (y !== now.getFullYear() && now - new Date(y, m - 1, d) > 180 * 86400000) opts.year = "numeric";
  return new Date(y, m - 1, d).toLocaleDateString("en-US", opts);
}

const ASK = {
  due: { tone: "warning", icon: CalendarClock },
  time: { tone: "neutral", icon: Hourglass },
  yesno: { tone: "neutral", icon: null },
};

/** A card's statuses, most important first; the card shows one and counts the rest. */
export function cardBadges(card) {
  const out = [];
  const ask = card.ask && { key: "ask", text: card.ask.text, ...ASK[card.ask.kind] };
  if (card.ask?.kind === "due") out.push(ask);
  for (const p of card.project?.pulls || [])
    out.push({
      key: `pr${p.number}`,
      text: `PR ${p.number} open`,
      tone: "information",
      icon: GitPullRequest,
    });
  if (ask && card.ask.kind !== "due") out.push(ask);
  const n = card.project?.changeCount;
  if (n)
    out.push({
      key: "changes",
      text: `${n} file${n === 1 ? "" : "s"} not committed`,
      tone: "warning",
      icon: TriangleAlert,
    });
  if (card.notesBehind)
    out.push({
      key: "behind",
      text: `Notes ${card.notesBehind} days behind`,
      tone: "information",
      icon: Info,
    });
  return out;
}

const CardBadge = ({ b }) => (
  <Badge tone={b.tone} icon={b.icon}>
    {b.text}
  </Badge>
);

function Card({ card, onOpen }) {
  const badges = cardBadges(card);
  return (
    <li>
      <article className="card board-card interactive">
        <h3>
          <button onClick={() => onOpen(card)}>{card.title}</button>
        </h3>
        <p>{card.action}</p>
        <div className="board-foot">
          {badges[0] && <CardBadge b={badges[0]} />}
          {badges.length > 1 && (
            <span>
              +{badges.length - 1}
              <span className="sr-only"> more in details</span>
            </span>
          )}
          {card.touched && <time dateTime={card.touched}>{shortDate(card.touched)}</time>}
        </div>
      </article>
    </li>
  );
}

function Details({ card, onClose }) {
  const badges = cardBadges(card);
  const p = card.project;
  return (
    <Modal
      side
      title={card.title}
      onClose={onClose}
      subtitle={
        badges.length > 0 && (
          <div className="board-badges">
            {badges.map((b) => (
              <CardBadge key={b.key} b={b} />
            ))}
          </div>
        )
      }
    >
      <div className="modal-body board-detail">
        {card.action && (
          <section>
            <p className="lead">{card.action}</p>
          </section>
        )}
        {card.private && (
          <section>
            <p>
              This one is marked private, so its details stay in your notes
              {card.review ? ` (review ${card.review.letter})` : ""}
            </p>
          </section>
        )}
        {card.review?.body && (
          <section>
            <h3>
              Review {card.review.letter}: {card.review.title}
            </h3>
            <Markdown text={card.review.body} />
          </section>
        )}
        {card.next && (
          <section>
            <h3>On the board{card.touched && `, ${shortDate(card.touched)}`}</h3>
            <Markdown text={card.next} />
          </section>
        )}
        {p && (
          <section>
            <h3>Git</h3>
            <ul>
              {p.pulls?.map((pr) => (
                <li key={pr.number}>
                  Open:{" "}
                  <a className="tap-link" href={pr.url} target="_blank" rel="noreferrer">
                    PR {pr.number}, {pr.title}
                  </a>
                </li>
              ))}
              {p.lastCommit && (
                <li>
                  Last commit {timeAgo(p.lastCommit)}: {p.lastSubject}
                </li>
              )}
              {p.issues?.map((is, i) => (
                <li key={i}>{is.text}</li>
              ))}
            </ul>
          </section>
        )}
        {card.notes && (
          <section>
            <h3>Notes</h3>
            <Markdown text={card.notes} />
          </section>
        )}
      </div>
    </Modal>
  );
}

const GhostCard = () => (
  <li className="card board-card">
    <span className="bone" style={{ width: "50%" }} />
    <span className="bone" style={{ width: "85%" }} />
    <span className="bone" style={{ width: "35%" }} />
  </li>
);

/** `cards` is null until the first report is in; the heading is there already, over placeholders. */
function Group({ group, cards, current, showAll, children, onOpen }) {
  return (
    <section
      className={`board-group ${group.id}`}
      data-current={current || undefined}
      aria-labelledby={`board-${group.id}`}
    >
      <div className="board-group-head">
        <h2 id={`board-${group.id}`}>{group.label}</h2>
        <span className="weak">{cards?.length}</span>
      </div>
      {!cards ? (
        <ul className="board-cards skeleton" aria-hidden="true">
          {[1, 2, 3, 4].map((n) => (
            <GhostCard key={n} />
          ))}
        </ul>
      ) : cards.length === 0 ? (
        <p className="weak board-empty">Nothing here right now</p>
      ) : (
        <ul className={`board-cards${showAll ? " all" : ""}`}>
          {cards.map((c) => (
            <Card key={c.id} card={c} onOpen={onOpen} />
          ))}
        </ul>
      )}
      {children}
    </section>
  );
}

export default function BoardView({ board }) {
  const { data, error, loading, reload, group, setGroup, showAll, setShowAll } = board;
  const [open, setOpen] = useState(null);
  const first = !data && !error; // the first report isn't in yet
  const of = (id) => (first ? null : (data?.cards || []).filter((c) => c.group === id));
  const waiting = of("waiting")?.length || 0;
  const props = (g) => ({ group: g, cards: of(g.id), current: group === g.id, onOpen: setOpen });

  return (
    <div className="page">
      <PageHead
        title="Board"
        loading={first}
        sub={
          data
            ? `Checked ${timeAgo(data.generatedAt)} · from your board, review list and git`
            : first
              ? "Checking now · from your board, review list and git"
              : `The Board page talks to basecamp serve, which is not reachable (${error})`
        }
        actions={
          <button className="btn interactive" onClick={reload} aria-busy={loading}>
            <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
            Check again
          </button>
        }
      />

      {data && error && (
        <Alert tone="error">The last check didn’t finish ({error}). This shows the one before it.</Alert>
      )}
      {data?.errors?.map((e) => (
        <Alert key={e} tone="warning">
          {e}
        </Alert>
      ))}

      {data && !data.configured && !data.errors?.length && (
        <div className="card" style={{ padding: "1.5rem" }}>
          <p style={{ marginBottom: "1rem" }}>
            Say where your notes are in <span className="mono tiny">{data.configPath}</span>:
          </p>
          <pre className="code">{'{ "board": "~/notes/BOARD.md", "review": "~/notes/REVIEW.md" }'}</pre>
        </div>
      )}

      {(first || data?.configured) && (
        <div className="board">
          {/* Phones and narrow windows show one group at a time */}
          <div className="board-tabs" role="group" aria-label="Groups">
            {GROUPS.map((g) => (
              <button
                key={g.id}
                className="board-tab interactive"
                aria-pressed={group === g.id}
                onClick={() => setGroup(g.id)}
              >
                <span>{g.label}</span>
                <span>{of(g.id)?.length}</span>
              </button>
            ))}
          </div>
          <div className="board-cols">
            <Group {...props(GROUPS[0])} showAll={showAll}>
              {waiting > 9 && (
                <button
                  className="btn interactive board-more"
                  data-count={waiting > 18 ? "many" : "some"}
                  onClick={() => setShowAll(!showAll)}
                >
                  {showAll ? "Show fewer" : `Show all ${waiting}`}
                </button>
              )}
            </Group>
            <Group {...props(GROUPS[1])} showAll />
            <Group {...props(GROUPS[2])} showAll />
          </div>
          {/* Below the others, so it waits until their height is known */}
          {!first && <Group {...props(GROUPS[3])} showAll />}
        </div>
      )}

      {open && createPortal(<Details card={open} onClose={() => setOpen(null)} />, document.body)}
    </div>
  );
}
