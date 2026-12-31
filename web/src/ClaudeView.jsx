import React, { useState } from "react";
import { ChevronDown, ChevronRight, ExternalLink, RefreshCw } from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, PageHead, Section, Skeleton, clickable } from "./components";
import { timeAgo } from "./ConfigsView";
import { useReport } from "./useReport";

// Claude page: what Claude Code and the Claude desktop app are set up with on this Mac, and
// whether each piece is in the config backup (the Configs tab saves it to the private repo).
// Data comes from `basecamp serve` (GET /api/claude), read live.

export const BACKUP = {
  saved: { label: "Saved", tone: "success" },
  pending: { label: "Next save", tone: "information" },
  blocked: { label: "Not saved: secret", tone: "error" },
  none: { label: "Not in backup", tone: "neutral" },
};

// The learning queue's statuses, from "not started" to "in my workflow".
const LEARNING_TONE = { "in my workflow": "success", "tried once": "information", "read up": "neutral" };

export function useClaude() {
  return useReport("/api/claude");
}

/** The sidebar count: Claude files the backup refuses because they look like secrets. */
export function claudeCount(claude) {
  const n = claude.data?.backup?.blocked;
  return n ? { n, tone: "error" } : null;
}

/** The headline for the backup strip. */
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

function BackupBadge({ state, synced }) {
  if (synced) return <Badge tone="neutral">From claude.ai</Badge>;
  const b = BACKUP[state] || BACKUP.none;
  return <Badge tone={b.tone}>{b.label}</Badge>;
}

// A skill or scheduled task. The description is clamped to two lines; the row opens it.
function SkillRow({ s, open, onToggle }) {
  const long = (s.description || "").length > 140;
  const props = long
    ? { ...clickable(onToggle, open), className: "cl-grid row interactive" }
    : { className: "cl-grid row" };
  return (
    <div {...props}>
      <div className="a-name">
        <div className="mono" style={{ overflowWrap: "anywhere" }}>
          {s.name}
        </div>
        <div className="weak tiny">
          {s.files} {s.files === 1 ? "file" : "files"}
          {s.modified ? ` · changed ${timeAgo(s.modified)}` : ""}
        </div>
      </div>
      <div className={`a-info weak tiny${long && !open ? " clamp-2" : ""}`}>
        {s.description || "No description"}
        {long && <span className="sr-only">{open ? " (select to shorten)" : " (select to read all)"}</span>}
      </div>
      <span className="a-status">
        <BackupBadge state={s.backup} synced={s.synced} />
      </span>
    </div>
  );
}

function SkillList({ skills, empty }) {
  const [open, setOpen] = useState({});
  if (!skills.length) return <div className="empty">{empty}</div>;
  return skills.map((s) => (
    <SkillRow
      key={s.path}
      s={s}
      open={!!open[s.path]}
      onToggle={() => setOpen((o) => ({ ...o, [s.path]: !o[s.path] }))}
    />
  ));
}

/** Custom skills (made or added by the user, by name) and the ones that come with Claude. */
export function splitSkills(skills) {
  const all = skills || [];
  return {
    custom: all.filter((s) => !s.default).sort((a, b) => a.name.localeCompare(b.name)),
    defaults: all.filter((s) => s.default),
  };
}

// The skills that come with Claude, folded to one line: there is nothing to look after there.
function DefaultSkills({ skills }) {
  const [open, setOpen] = useState(false);
  if (!skills.length) return <div className="empty">None on this Mac.</div>;
  const Chev = open ? ChevronDown : ChevronRight;
  return (
    <>
      <div {...clickable(() => setOpen((v) => !v), open)} className="cl-fold row interactive">
        <Chev {...ICON} />
        {skills.length} default {skills.length === 1 ? "skill" : "skills"}
      </div>
      {open && <SkillList skills={skills} />}
    </>
  );
}

export default function ClaudeView({ claude, onOpenConfigs }) {
  const { data, error, loading, reload } = claude;

  if (!data) {
    const first = !error; // a retry after a failure keeps the message on screen
    return (
      <div className="page">
        <PageHead
          title="Claude"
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
              ? "Checking now · Claude Code and the desktop app on this Mac"
              : `The Claude page talks to basecamp serve, which is not reachable (${error}). The same check is on the command line:`
          }
        />
        {first ? <Skeleton /> : <pre className="code">basecamp claude -pretty</pre>}
      </div>
    );
  }

  const { custom, defaults } = splitSkills(data.skills);
  const hooks = data.hooks || [];
  const mcp = data.mcpServers || [];
  const plugins = data.plugins || [];
  const sum = backupSummary(data.backup);
  const mem = data.memory || {};

  return (
    <div className="page">
      <PageHead
        title="Claude"
        sub={`Checked ${timeAgo(data.generatedAt)} · Claude Code and the desktop app on this Mac`}
        actions={
          <button className="btn interactive" onClick={reload} aria-busy={loading}>
            <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
            Check again
          </button>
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

      <div className="card strip">
        <Badge tone={sum.tone}>{sum.text}</Badge>
        {data.backup?.repoReady && (
          <span className="stat">
            <strong>{data.backup.saved}</strong>
            <span className="weak">of {data.backup.total} files saved</span>
          </span>
        )}
        <span className="stat">
          <strong>{custom.length}</strong>
          <span className="weak">skills</span>
        </span>
        <span className="stat">
          <strong>{hooks.length}</strong>
          <span className="weak">hooks</span>
        </span>
        <span className="stat">
          <strong>{mcp.length}</strong>
          <span className="weak">MCP servers</span>
        </span>
        <button className="btn interactive" style={{ marginLeft: "auto" }} onClick={onOpenConfigs}>
          {data.backup?.repoReady ? "Open Configs to save" : "Set up backup in Configs"}
        </button>
      </div>

      <div className="cl-cols">
        <div className="cl-col">
          <Section
            title="Custom skills"
            count={custom.length}
            sub="Made or added by you. The ones on this Mac are saved with your configs."
          >
            <SkillList skills={custom} empty="No custom skills yet." />
          </Section>

          <Section
            title="Hooks"
            count={hooks.length}
            sub="From settings.json. The scripts they run in ~/.claude/hooks are saved too."
          >
            {hooks.length === 0 && <div className="empty">No hooks.</div>}
            {hooks.map((h, i) => (
              <div key={i} className="cl-grid row">
                <div className="a-name">
                  <div>{h.event}</div>
                  {h.matcher && (
                    <div className="weak tiny">
                      when <span className="mono">{h.matcher}</span>
                    </div>
                  )}
                </div>
                <div className="a-info mono tiny weak" style={{ overflowWrap: "anywhere" }}>
                  {h.command}
                </div>
                <span className="a-status">
                  <BackupBadge state={h.backup} />
                </span>
              </div>
            ))}
          </Section>

          <Section
            title="MCP servers"
            count={mcp.length}
            sub="Local servers. Connectors you add on claude.ai come back when you sign in."
          >
            {mcp.length === 0 && <div className="empty">No local MCP servers.</div>}
            {mcp.map((m) => (
              <div key={m.app + m.name} className="cl-grid row">
                <div className="a-name">
                  <div className="mono">{m.name}</div>
                  <div className="weak tiny">
                    {m.app} · {m.type}
                  </div>
                </div>
                <div className="a-info mono tiny weak" style={{ overflowWrap: "anywhere" }}>
                  {m.command}
                </div>
                <span className="a-status">
                  <BackupBadge state={m.backup} />
                </span>
              </div>
            ))}
          </Section>

          <Section
            title="Scheduled tasks"
            count={(data.scheduledTasks || []).length}
            sub="Their prompts are saved. Set the schedule again in the Claude app on a new Mac."
          >
            <SkillList skills={data.scheduledTasks || []} empty="No scheduled tasks." />
          </Section>

          <Section
            title="Default Claude skills"
            sub="Made by Anthropic. Signing in on a new Mac brings them back."
          >
            <DefaultSkills skills={defaults} />
          </Section>
        </div>

        <div className="cl-col">
          <Section title="Settings">
            <dl className="cl-dl">
              {(data.settings || []).map((s) => (
                <div key={s.label} className="cl-dl-row">
                  <dt className="weak">{s.label}</dt>
                  <dd>{s.value}</dd>
                </div>
              ))}
              <div className="cl-dl-row">
                <dt className="weak">Auto memory</dt>
                <dd>
                  {mem.files
                    ? `${mem.files} files in ${mem.projects} ${mem.projects === 1 ? "project" : "projects"}`
                    : "None yet"}
                  {mem.files > 0 && (
                    <>
                      {" "}
                      <BackupBadge state={mem.backup} />
                    </>
                  )}
                  {mem.skippedFiles > 0 && (
                    <div className="weak tiny">
                      {mem.skippedFiles} more in {mem.skippedProjects}{" "}
                      {mem.skippedProjects === 1 ? "project" : "projects"} stay on this Mac (memorySkip)
                    </div>
                  )}
                </dd>
              </div>
            </dl>
          </Section>

          <Section title="Plugins" count={plugins.filter((p) => p.kind === "plugin").length}>
            {plugins.length === 0 && <div className="empty">No plugins.</div>}
            {plugins.map((p) => (
              <div key={p.kind + p.name} className="cl-pair row">
                <div style={{ minWidth: 0 }}>
                  <div className="mono" style={{ overflowWrap: "anywhere" }}>
                    {p.name}
                  </div>
                  <div className="weak tiny" style={{ overflowWrap: "anywhere" }}>
                    {p.kind === "marketplace"
                      ? `Marketplace, no plugins from it${p.source ? ` · ${p.source}` : ""}`
                      : (p.source || p.marketplace) && `From ${p.source || p.marketplace}`}
                  </div>
                </div>
                {p.kind === "plugin" && (
                  <Badge tone={p.enabled ? "success" : "neutral"}>{p.enabled ? "On" : "Off"}</Badge>
                )}
              </div>
            ))}
          </Section>

          <Section
            title="Learned preferences"
            count={(data.preferences || []).length}
            sub="From the Learned preferences list in ~/.claude/CLAUDE.md."
          >
            {(data.preferences || []).length === 0 ? (
              <div className="empty">None yet.</div>
            ) : (
              <ol className="cl-prefs">
                {data.preferences.map((p) => (
                  <li key={p}>{p}</li>
                ))}
              </ol>
            )}
          </Section>

          {data.learning?.length > 0 && (
            <Section title="Learning queue" count={data.learning.length}>
              {data.learning.map((l) => (
                <div key={l.feature} className="cl-pair row">
                  <span style={{ minWidth: 0 }}>{l.feature}</span>
                  <Badge
                    tone={LEARNING_TONE[l.status.toLowerCase()] || "neutral"}
                    icon={LEARNING_TONE[l.status.toLowerCase()] ? undefined : null}
                  >
                    {l.status}
                  </Badge>
                </div>
              ))}
            </Section>
          )}

          {data.links?.length > 0 && (
            <Section title="Links">
              {data.links.map((l) => (
                <a
                  key={l.url}
                  className="cl-link row interactive"
                  href={l.url}
                  target="_blank"
                  rel="noreferrer"
                >
                  {l.label}
                  <ExternalLink {...ICON_SM} />
                </a>
              ))}
            </Section>
          )}

          {!data.configured && (
            <p className="weak tiny" style={{ overflowWrap: "anywhere" }}>
              To add your own links and a learning queue, write{" "}
              <span className="mono">{data.configPath}</span>:{" "}
              <span className="mono">
                {'{ "learningQueue": "~/notes/queue.md", "links": [{ "label": "…", "url": "https://…" }] }'}
              </span>
            </p>
          )}
        </div>
      </div>
    </div>
  );
}
