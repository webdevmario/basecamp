import React, { useEffect, useRef, useState } from "react";
import {
  Blocks,
  CalendarClock,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  ExternalLink,
  GraduationCap,
  Link2,
  ListChecks,
  Plug,
  RefreshCw,
  Settings2,
  Sparkles,
  Webhook,
} from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, Modal, PageHead, Section, Skeleton, clickable } from "./components";
import { CLAUDE_GROUPS, claudeGroup, claudeItems } from "./claudeGroups";
import { timeAgo } from "./ConfigsView";
import { useReport } from "./useReport";

// Claude pages: what Claude Code and the Claude desktop app are set up with on this Mac, and
// whether each piece is in the config backup (the Configs tab saves it to the private repo).
// `/#claude` lists the groups, `/#claude/skills` is one group, and an item opens in a side panel.
// Data comes from `basecamp serve` (GET /api/claude), read live.

const GROUP_ICONS = {
  skills: Sparkles,
  hooks: Webhook,
  tasks: CalendarClock,
  mcp: Plug,
  plugins: Blocks,
  preferences: ListChecks,
  settings: Settings2,
  learning: GraduationCap,
  links: Link2,
};

export const BACKUP = {
  saved: { label: "Saved", tone: "success" },
  pending: { label: "Next save", tone: "information" },
  blocked: { label: "Not saved: secret", tone: "error" },
  none: { label: "Not in backup", tone: "neutral" },
};

export function useClaude() {
  return useReport("/api/claude");
}

/** The sidebar count: Claude files the backup refuses because they look like secrets. */
export function claudeCount(claude) {
  const n = claude.data?.backup?.blocked;
  return n ? { n, tone: "error" } : null;
}

/** The state of the backup in one line. */
export function backupSummary(b) {
  if (!b) return { tone: "neutral", text: "Backup not checked" };
  if (!b.repoReady) return { tone: "warning", text: "No config backup set up yet" };
  if (b.blocked)
    return {
      tone: "error",
      text: `${b.blocked} ${b.blocked === 1 ? "file" : "files"} not saved: ${b.blocked === 1 ? "it looks like a secret" : "they look like secrets"}`,
    };
  if (b.pending)
    return {
      tone: "information",
      text: `${b.pending} ${b.pending === 1 ? "file waits" : "files wait"} for the next save`,
    };
  return { tone: "success", text: "Everything is in the backup" };
}

// Saved is the normal state, so only the others get a badge.
function BackupBadge({ item }) {
  if (item.synced || !item.backup || item.backup === "saved") return null;
  const b = BACKUP[item.backup] || BACKUP.none;
  return <Badge tone={b.tone}>{b.label}</Badge>;
}

function ItemRow({ item, onOpen }) {
  return (
    <div
      {...(item.opens ? clickable(() => onOpen(item)) : {})}
      className={`cl-item row${item.opens ? " interactive" : ""}`}
    >
      <span className="mono cl-item-name">{item.name}</span>
      <span className="weak tiny cl-item-line">{item.line}</span>
      <span className="cl-item-end">
        <BackupBadge item={item} />
        {item.off && <Badge tone="neutral">Off</Badge>}
        {item.opens && <ChevronRight {...ICON} color="var(--icon-neutral)" />}
      </span>
    </div>
  );
}

/** One item in full, in a panel on the right (a bottom sheet on phones). */
export function ItemPanel({ item, onClose }) {
  const facts = [
    ["Kept in", item.path],
    ["Files", item.files],
    ["Changed", item.modified && timeAgo(item.modified)],
    ["Backup", item.synced ? "Comes back when you sign in to Claude" : BACKUP[item.backup]?.label],
  ].filter(([, value]) => value);
  return (
    <Modal side title={item.name} onClose={onClose}>
      <div className="modal-body board-detail">
        <section>
          <p className={item.text ? undefined : "lead"}>{item.text || item.line}</p>
        </section>
        {item.command && (
          <section>
            <h3>Runs</h3>
            <p className="mono tiny">{item.command}</p>
          </section>
        )}
        <section>
          <dl className="cl-facts">
            {facts.map(([label, value]) => (
              <div key={label}>
                <dt className="weak">{label}</dt>
                <dd>{value}</dd>
              </div>
            ))}
          </dl>
        </section>
      </div>
    </Modal>
  );
}

function Skills({ items, onOpen }) {
  const [open, setOpen] = useState(false);
  const Chev = open ? ChevronDown : ChevronRight;
  const n = items.defaults.length;
  return (
    <>
      <Section title="Custom" count={items.skills.length} sub="Made or added by you">
        {items.skills.length === 0 && <div className="empty">No custom skills yet.</div>}
        {items.skills.map((s) => (
          <ItemRow key={s.key} item={s} onOpen={onOpen} />
        ))}
      </Section>
      {n > 0 && (
        <Section title="Default" sub="Made by Anthropic">
          <div {...clickable(() => setOpen((v) => !v), open)} className="cl-fold row interactive">
            <Chev {...ICON} />
            {n} default {n === 1 ? "skill" : "skills"}
          </div>
          {open && items.defaults.map((s) => <ItemRow key={s.key} item={s} onOpen={onOpen} />)}
        </Section>
      )}
    </>
  );
}

function Preferences({ items }) {
  return (
    <ol className="cl-prefs">
      {items.map((p) => (
        <li key={p.key}>{p.name}</li>
      ))}
    </ol>
  );
}

function Settings({ items, data }) {
  const mem = data.memory || {};
  return (
    <dl className="cl-facts cl-settings">
      {items.map((s) => (
        <div key={s.key}>
          <dt className="weak">{s.name}</dt>
          <dd>{s.line}</dd>
        </div>
      ))}
      <div>
        <dt className="weak">Auto memory</dt>
        <dd>
          {mem.files
            ? `${mem.files} files in ${mem.projects} ${mem.projects === 1 ? "project" : "projects"}`
            : "None yet"}{" "}
          {mem.files > 0 && <BackupBadge item={mem} />}
          {mem.skippedFiles > 0 && (
            <div className="weak tiny">
              {mem.skippedFiles} more in {mem.skippedProjects}{" "}
              {mem.skippedProjects === 1 ? "project" : "projects"} stay on this Mac (memorySkip)
            </div>
          )}
        </dd>
      </div>
    </dl>
  );
}

function Links({ items }) {
  return items.map((l) => (
    <a key={l.key} className="cl-link row interactive" href={l.url} target="_blank" rel="noreferrer">
      {l.name}
      <ExternalLink {...ICON_SM} />
    </a>
  ));
}

function GroupBody({ group, items, data, onOpen }) {
  if (group.id === "skills") return <Skills items={items} onOpen={onOpen} />;
  const own = items[group.id];
  return (
    <div className="card cl-card">
      {group.id === "settings" ? (
        <Settings items={own} data={data} />
      ) : own.length === 0 ? (
        <div className="empty">None yet.</div>
      ) : group.id === "preferences" ? (
        <Preferences items={own} />
      ) : group.id === "links" ? (
        <Links items={own} />
      ) : (
        own.map((it) => <ItemRow key={it.key} item={it} onOpen={onOpen} />)
      )}
    </div>
  );
}

/** The first page: one line per group, naming what is in it. */
function GroupList({ items }) {
  return (
    <nav className="card cl-card" aria-label="Claude setup">
      {CLAUDE_GROUPS.filter((g) => !g.optional || items[g.id].length > 0).map((g) => {
        const Icon = GROUP_ICONS[g.id];
        const own = items[g.id];
        const count = g.id === "plugins" ? own.filter((p) => !p.unused).length : own.length;
        const named = own.length > 0 && !["preferences", "settings", "learning"].includes(g.id);
        // No number: one refused file can hold several of these
        const blocked = own.some((it) => it.backup === "blocked");
        return (
          <a key={g.id} id={`claude-${g.id}`} href={`#claude/${g.id}`} className="cl-group row interactive">
            <Icon {...ICON} color="var(--icon-neutral)" />
            <span className="cl-group-text">
              <span className="cl-group-title">
                {g.title}
                {g.id !== "settings" && <span className="weak"> · {count}</span>}
              </span>
              <span className="weak tiny ellipsis">
                {named ? own.map((it) => it.name).join(", ") : g.about}
              </span>
            </span>
            {blocked && <Badge tone="error">Not saved</Badge>}
            <ChevronRight {...ICON} color="var(--icon-neutral)" />
          </a>
        );
      })}
    </nav>
  );
}

function BackupAlert({ backup }) {
  const sum = backupSummary(backup);
  if (sum.tone !== "error" && sum.tone !== "warning") return null;
  return (
    <Alert tone={sum.tone}>
      {sum.text}.{" "}
      <a className="cl-inline-link" href="#configs">
        {sum.tone === "error" ? "See which in Configs" : "Set it up in Configs"}
      </a>
    </Alert>
  );
}

/** `part` is the group in the address (`/#claude/skills`); without one this is the list of groups. */
export default function ClaudeView({ claude, part }) {
  const { data, error, loading, reload } = claude;
  const [item, setItem] = useState(null);
  const group = claudeGroup(part);
  const back = useRef(null);
  const shown = useRef(group?.id);

  // Going in puts the keyboard on the way back; coming back puts it on the line that was opened
  useEffect(() => {
    const before = shown.current;
    if (before === group?.id) return;
    shown.current = group?.id;
    setItem(null);
    (group ? back.current : document.getElementById(`claude-${before}`))?.focus({ preventScroll: true });
  }, [group]);

  const sum = backupSummary(data?.backup);
  const first = !data && !error; // a retry after a failure keeps the message on screen
  const items = data && claudeItems(data);
  return (
    <div className="page" key={group?.id || "list"}>
      {group && (
        <a ref={back} className="cl-back interactive" href="#claude">
          <ChevronLeft {...ICON} />
          Claude
        </a>
      )}
      <PageHead
        title={group?.title || "Claude"}
        loading={first}
        sub={
          first
            ? group?.about || "Checking now"
            : !data
              ? `The Claude page talks to basecamp serve, which is not reachable (${error}). The same check is on the command line:`
              : group?.about ||
                `Checked ${timeAgo(data.generatedAt)}${sum.tone === "error" || sum.tone === "warning" ? "" : ` · ${sum.text}`}`
        }
        actions={
          (!group || error) && (
            <button className="btn interactive" onClick={reload} aria-busy={loading}>
              <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
              Check again
            </button>
          )
        }
      />
      {!data && (first ? <Skeleton strip={false} /> : <pre className="code">basecamp claude -pretty</pre>)}
      {data && error && (
        <Alert tone="error">
          The last check didn’t finish ({error}). This shows the one from {timeAgo(data.generatedAt)}.
        </Alert>
      )}
      {data?.errors?.map((e) => (
        <Alert key={e} tone="warning">
          {e}
        </Alert>
      ))}
      {data && !group && <BackupAlert backup={data.backup} />}
      {data && !group && <GroupList items={items} />}
      {data && group && <GroupBody group={group} items={items} data={data} onOpen={setItem} />}
      {item && <ItemPanel item={item} onClose={() => setItem(null)} />}
    </div>
  );
}
