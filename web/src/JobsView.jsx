import React, { useCallback, useEffect, useMemo, useState } from "react";
import { ChevronDown, ChevronRight, Clock, Play, RefreshCw, TriangleAlert } from "lucide-react";
import { Alert, Badge, ICON, ICON_SM, SearchField, clickable } from "./components";
import { matchTerms } from "./health";

// The Jobs tab: every scheduled LaunchAgent, whether its last run worked, and backups that are
// stale or don't reach the offsite image. Data: GET /jobs.json, written by `basecamp jobs`
// (launchd com.basecamp-jobs, every 15 minutes).

const RED = new Set(["failed", "missed", "stale", "unloaded", "down"]);

const STATUS = {
  ok: { tone: "success", label: "OK" },
  running: { tone: "success", label: "Running", icon: Play },
  idle: { tone: "neutral", label: "Idle" },
  warning: { tone: "warning", label: "Warning" },
  pending: { tone: "neutral", label: "Pending", icon: Clock },
  unknown: { tone: "neutral", label: "Unknown" },
  failed: { tone: "error", label: "Failed" },
  missed: { tone: "error", label: "Missed" },
  stale: { tone: "error", label: "Stale" },
  unloaded: { tone: "error", label: "Unloaded" },
  down: { tone: "error", label: "Down" },
};
const statusCfg = (s) => STATUS[s] || STATUS.unknown;
const toneColor = (tone) => (tone === "neutral" ? "var(--text-weak)" : `var(--text-${tone})`);

/** Loads /jobs.json; App uses it for the sidebar badge and passes it to <JobsView>. */
export function useJobs() {
  const [state, setState] = useState({ data: null, error: null, loading: true });
  const load = useCallback(() => {
    setState((s) => ({ ...s, loading: true }));
    return fetch("/jobs.json", { cache: "no-store" })
      .then((r) => {
        if (!r.ok) throw new Error(r.status === 404 ? "No jobs report yet" : `HTTP ${r.status}`);
        return r.json();
      })
      .then((data) => setState({ data, error: null, loading: false }))
      .catch((err) => setState((s) => ({ ...s, error: err.message, loading: false })));
  }, []);
  useEffect(() => {
    load();
    const id = setInterval(load, 60_000);
    return () => clearInterval(id);
  }, [load]);
  return { ...state, reload: load };
}

function jobNeedsReview(job) {
  return job.red || job.status === "warning" || RED.has(job.status);
}

export function jobsCount(jobs) {
  const flagged = (jobs.data?.jobs || []).filter(jobNeedsReview);
  const red = flagged.some((j) => j.red || RED.has(j.status));
  return flagged.length ? { n: flagged.length, tone: red ? "error" : "warning" } : null;
}

export function jobsStale(data) {
  return (
    data && (!(Date.parse(data.generatedAt) > 0) || Date.now() - Date.parse(data.generatedAt) > 60 * 60_000)
  );
}

// ---------- time helpers ----------

const toDate = (s) => (s ? new Date(s) : null);
const hm = (d) => d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", hour12: false });

function dayLabel(d, now = new Date()) {
  const start = (x) => new Date(x.getFullYear(), x.getMonth(), x.getDate()).getTime();
  const diff = Math.round((start(now) - start(d)) / 86_400_000);
  if (diff === 0) return "today";
  if (diff === 1) return "yesterday";
  if (diff === -1) return "tomorrow";
  return d.toLocaleDateString([], { weekday: "short", month: "short", day: "numeric" });
}
const when = (s) => {
  const d = toDate(s);
  return d ? `${dayLabel(d)} ${hm(d)}` : "";
};
function ago(s) {
  const d = toDate(s);
  if (!d) return "";
  const mins = Math.round((Date.now() - d.getTime()) / 60_000);
  if (mins < 1) return "just now";
  if (mins < 60) return `${mins} min ago`;
  const h = Math.round(mins / 60);
  return h < 48 ? `${h} h ago` : `${Math.round(h / 24)} days ago`;
}
const minutesOfDay = (d) => d.getHours() * 60 + d.getMinutes() + d.getSeconds() / 60;
const parseHM = (s) => {
  const [h, m] = s.split(":").map(Number);
  return h * 60 + m;
};
const fmtHM = (m) =>
  `${String(Math.floor(m / 60) % 24).padStart(2, "0")}:${String(Math.round(m % 60)).padStart(2, "0")}`;

// ---------- small pieces ----------

function JobBadge({ status }) {
  const c = statusCfg(status);
  return (
    <Badge tone={c.tone} icon={c.icon}>
      {c.label}
    </Badge>
  );
}

// Chips are badges without the tone icon when they sit in a row of others; the text says it all.
function Chip({ tone = "neutral", children, title }) {
  return (
    <Badge tone={tone} icon={tone === "error" || tone === "warning" ? undefined : null} title={title}>
      {children}
    </Badge>
  );
}

const OFFSITE = {
  "in-image": ["success", (s) => `in ${s.offsiteImage}`],
  "next-image": ["neutral", () => "goes in the next offsite image"],
  "not-included": ["warning", () => "not in the offsite image"],
  unknown: ["neutral", () => "offsite: unknown"],
};

/** One line saying what the last run did. */
function resultLine(job) {
  if (job.report?.summary) return job.report.summary;
  if (job.reasons?.length) return job.reasons[0];
  if (job.status === "running" && job.kind !== "service") return "running now";
  // Prefer the last timestamped line (what the job reported) over trailing noise like pruned paths.
  const tail = (job.log?.tail || []).map((l) => l.trim()).filter(Boolean);
  const stamp = /^\[?\d{4}-\d{2}-\d{2}[T ][\d:.]+(Z|[+-]\d{2}:?\d{2})?\]?\s*/;
  const line = [...tail].reverse().find((l) => stamp.test(l)) || tail[tail.length - 1];
  if (line) return line.replace(stamp, "");
  return job.log?.error || "no output";
}

// ---------- night timeline ----------

function NightTimeline({ jobs }) {
  const rows = jobs.filter((j) => j.kind === "calendar" && j.slots?.length);
  const layout = useMemo(() => {
    if (!rows.length) return null;
    const slots = rows.flatMap((j) => j.slots.map(parseHM));
    const start = Math.floor(Math.min(...slots) / 60) * 60;
    let end = Math.max(...slots) + 30;
    for (const j of rows) {
      const s = toDate(j.runStart),
        e = toDate(j.runEnd);
      if (s && e && e - s < 6 * 3600_000) {
        const em = minutesOfDay(e) + (e.getDate() !== s.getDate() ? 1440 : 0);
        if (em > end && em - start < 8 * 60) end = em + 10;
      }
    }
    end = Math.ceil(end / 30) * 30;
    return { start, end };
  }, [rows]);
  if (!layout) return null;
  const { start, end } = layout;
  const span = end - start;
  const pct = (m) => `${((m - start) / span) * 100}%`;
  // Label only widely spaced times. The half-hour grid stays aligned with the bars.
  const ticks = [];
  for (let m = start; m <= end; m += 30) ticks.push(m);

  return (
    <section
      className="card"
      style={{ padding: "1rem 1.5rem", marginBottom: "1.5rem" }}
      aria-label="Last night's runs"
    >
      <div
        style={{
          display: "flex",
          justifyContent: "space-between",
          flexWrap: "wrap",
          gap: "0.5rem 1rem",
          marginBottom: "0.75rem",
        }}
      >
        <h2 className="eyebrow">
          Last night, {fmtHM(start)} to {fmtHM(end)}
        </h2>
        <span className="weak tiny" style={{ display: "flex", gap: "1rem", alignItems: "center" }}>
          <span>
            <span
              style={{
                display: "inline-block",
                width: "0.625rem",
                height: "0.625rem",
                border: "2px solid var(--stroke-strong)",
                borderRadius: 2,
                marginRight: "0.5rem",
              }}
            />
            scheduled
          </span>
          <span>
            <span
              style={{
                display: "inline-block",
                width: "1rem",
                height: "0.5rem",
                background: "var(--text-success)",
                borderRadius: 2,
                marginRight: "0.5rem",
                verticalAlign: "middle",
              }}
            />
            ran
          </span>
        </span>
      </div>
      <div className="timeline-grid">
        <div className="time-axis mono weak tiny">
          <span>{fmtHM(start)}</span>
          {span >= 120 && <span>{fmtHM(start + span / 2)}</span>}
          <span>{fmtHM(end)}</span>
        </div>
        {rows.map((j) => {
          const color = toneColor(statusCfg(j.status).tone);
          const s = toDate(j.runStart) || toDate(j.lastRun);
          const e = toDate(j.runEnd) || toDate(j.lastRun);
          // Only draw the run if it belongs to the night being shown (its own most recent slot).
          const due = toDate(j.dueSlot);
          const fresh =
            s && (!due || s >= new Date(due.getTime() - 5 * 60_000)) && Date.now() - s < 30 * 3600_000;
          let barL = null,
            barW = null;
          const sm = s ? minutesOfDay(s) : 0;
          const inWindow = fresh && sm >= start - 5 && sm <= end;
          if (inWindow) {
            let em = e ? minutesOfDay(e) : sm;
            if (em < sm) em += 1440;
            barL = Math.max(start, Math.min(end, sm));
            barW = Math.max(0.6, Math.min(end, em) - barL);
          }
          const title = inWindow
            ? `${j.label}: ran ${hm(s)}${e && e - s > 60_000 ? ` to ${hm(e)}` : ""} · ${statusCfg(j.status).label}`
            : fresh
              ? `${j.label}: last ran ${when(j.lastRun)}, outside this window · ${statusCfg(j.status).label}`
              : `${j.label}: no run for the latest slot · ${statusCfg(j.status).label}`;
          const missed = RED.has(j.status) && !inWindow;
          return (
            <React.Fragment key={j.label}>
              <div className="mono weak tiny ellipsis" style={{ paddingRight: "0.75rem" }} title={j.label}>
                {j.label.replace(/^(com|local)\./, "")}
              </div>
              <div
                title={title}
                role="img"
                aria-label={title}
                style={{
                  position: "relative",
                  height: "1.5rem",
                  borderRadius: "var(--radius-control)",
                  background: "var(--fill-weaker)",
                }}
              >
                {ticks.map((m) => (
                  <span
                    key={m}
                    style={{
                      position: "absolute",
                      left: pct(m),
                      top: 0,
                      bottom: 0,
                      width: 1,
                      background: "var(--stroke-weak)",
                    }}
                  />
                ))}
                {j.slots.map((sl) => (
                  <span
                    key={sl}
                    style={{
                      position: "absolute",
                      left: pct(parseHM(sl)),
                      top: "0.375rem",
                      width: "0.75rem",
                      height: "0.75rem",
                      marginLeft: "-0.375rem",
                      border: `2px ${missed ? "dashed" : "solid"} ${missed ? color : "var(--stroke-strong)"}`,
                      borderRadius: 2,
                    }}
                  />
                ))}
                {inWindow && (
                  <span
                    style={{
                      position: "absolute",
                      left: pct(barL),
                      width: `${(barW / span) * 100}%`,
                      minWidth: "0.375rem",
                      top: "0.5rem",
                      height: "0.5rem",
                      borderRadius: 2,
                      background: color,
                    }}
                  />
                )}
              </div>
            </React.Fragment>
          );
        })}
      </div>
    </section>
  );
}

// ---------- job rows ----------

function JobRow({ job, open, onToggle }) {
  const c = statusCfg(job.status);
  const lastRun =
    job.kind === "service"
      ? job.pid
        ? `pid ${job.pid}`
        : "not running"
      : when(job.lastRun) || "no run seen";
  const Chev = open ? ChevronDown : ChevronRight;
  return (
    <div className="row-wrap">
      <div
        className="job-grid row interactive"
        {...clickable(onToggle, open)}
        aria-label={`${job.label}, ${c.label}`}
      >
        <span className="a-badge">
          <JobBadge status={job.status} />
        </span>
        <div className="a-name mono ellipsis">{job.label}</div>
        <div className="a-sched weak tiny ellipsis">{job.schedule}</div>
        <div
          className="a-last weak tiny"
          style={{ whiteSpace: "nowrap" }}
          title={job.lastRunSource ? `from ${job.lastRunSource}` : ""}
        >
          {lastRun}
        </div>
        <div
          className="a-result tiny ellipsis"
          style={{ color: RED.has(job.status) ? toneColor(c.tone) : "var(--text-weak)" }}
        >
          {resultLine(job)}
        </div>
        <span className="a-chev">
          <Chev {...ICON_SM} />
        </span>
      </div>
      {!open && job.snapshots?.length > 0 && (
        <div
          className="job-indent"
          style={{
            display: "flex",
            gap: "0.5rem",
            flexWrap: "wrap",
            paddingRight: "1.5rem",
            paddingBottom: "0.75rem",
          }}
        >
          {job.snapshots.map((s) => (
            <SnapshotChips key={s.name} snap={s} compact />
          ))}
        </div>
      )}
      {open && <JobDetail job={job} />}
    </div>
  );
}

function SnapshotChips({ snap, compact }) {
  const hours = snap.ageHours ?? 0; // older jobs.json leaves out 0
  const age = snap.error
    ? null
    : hours < 36
      ? `${Math.round(hours)} h old`
      : `${(hours / 24).toFixed(1)} days old`;
  const off = snap.offsite && OFFSITE[snap.offsite];
  return (
    <span style={{ display: "inline-flex", gap: "0.5rem", alignItems: "center", flexWrap: "wrap" }}>
      <Chip tone={snap.stale ? "error" : "success"} title={snap.file || snap.error}>
        {snap.name}: {snap.error ? "no snapshot" : age}
      </Chip>
      {off && !(compact && snap.offsite === "in-image") && <Chip tone={off[0]}>{off[1](snap)}</Chip>}
      {off && compact && snap.offsite === "in-image" && (
        <Chip tone="success" title={snap.offsiteImage}>
          in offsite image
        </Chip>
      )}
    </span>
  );
}

function JobDetail({ job }) {
  const errSet = new Set(job.errors || []);
  const warnSet = new Set(job.warnings || []);
  const kv = (k, v) =>
    v ? (
      <div style={{ display: "contents" }}>
        <span className="weak">{k}</span>
        <span className="mono weak" style={{ wordBreak: "break-all" }}>
          {v}
        </span>
      </div>
    ) : null;
  const exit =
    job.lastExit === undefined || job.lastExit === null ? "never exited since load" : String(job.lastExit);
  const tone = statusCfg(job.status).tone;
  return (
    <div
      className="slide-in job-indent"
      style={{
        paddingTop: "0.25rem",
        paddingRight: "1.5rem",
        paddingBottom: "1.5rem",
        display: "flex",
        flexDirection: "column",
        gap: "1rem",
        minWidth: 0,
      }}
    >
      {job.reasons?.length > 0 && (
        <Alert tone={tone === "neutral" || tone === "success" ? "information" : tone}>
          {job.reasons.map((r, i) => (
            <div key={i}>{r}</div>
          ))}
        </Alert>
      )}
      {job.notes?.length > 0 && (
        <ul
          style={{
            display: "flex",
            flexDirection: "column",
            gap: "0.25rem",
            paddingLeft: "1.25rem",
            color: "var(--text-weak)",
          }}
        >
          {job.notes.map((n, i) => (
            <li key={i} style={{ color: n.level === "warn" ? "var(--text-warning)" : undefined }}>
              {n.level === "warn" && (
                <TriangleAlert {...ICON_SM} style={{ verticalAlign: "-0.125rem", marginRight: "0.375rem" }} />
              )}
              {n.text}
            </li>
          ))}
        </ul>
      )}
      {job.report && (
        <div className="weak">
          Status file: {job.report.ok === false ? "failed" : "ok"}
          {job.report.summary ? `, ${job.report.summary}` : ""}
          {job.report.finished ? ` (finished ${when(job.report.finished)})` : ""}
        </div>
      )}
      {job.snapshots?.length > 0 && (
        <div>
          <h3 className="eyebrow" style={{ marginBottom: "0.5rem" }}>
            Backups
          </h3>
          <div className="backups-grid tiny">
            {job.snapshots.map((s) => {
              const off = s.offsite && OFFSITE[s.offsite];
              return (
                <React.Fragment key={s.name}>
                  <span className="mono weak" style={{ overflowWrap: "anywhere" }}>
                    {s.file || s.name}
                  </span>
                  <Chip tone={s.stale ? "error" : "success"}>
                    {s.error ? s.error : `${when(s.at)}${s.source === "log" ? " (from log)" : ""}`}
                  </Chip>
                  <span>{off ? <Chip tone={off[0]}>{off[1](s)}</Chip> : null}</span>
                </React.Fragment>
              );
            })}
          </div>
        </div>
      )}
      <div className="kv-grid">
        {kv("Command", job.command)}
        {kv("Runs", `${job.runs} since load · last exit ${exit}${job.pid ? ` · pid ${job.pid}` : ""}`)}
        {kv(
          "Last run",
          job.lastRun
            ? `${when(job.lastRun)} (${job.lastRunSource})${job.runStart && job.runEnd && job.runEnd !== job.runStart ? `, ${hm(new Date(job.runStart))} to ${hm(new Date(job.runEnd))}` : ""}`
            : "",
        )}
        {kv("Next run", when(job.nextRun))}
        {kv("Plist", job.plist)}
      </div>
      {job.log && (
        <div>
          <div
            style={{
              marginBottom: "0.5rem",
              display: "flex",
              justifyContent: "space-between",
              alignItems: "baseline",
              flexWrap: "wrap",
              gap: "0.25rem 0.75rem",
            }}
          >
            <h3 className="eyebrow">Log tail</h3>
            <span className="mono weak tiny" style={{ overflowWrap: "anywhere" }}>
              {job.log.path}
              {job.log.modTime ? ` · written ${ago(job.log.modTime)}` : ""}
            </span>
          </div>
          <pre
            className="code"
            style={{ maxHeight: "20rem", whiteSpace: "pre-wrap", wordBreak: "break-word" }}
          >
            {job.log.error ? (
              <span style={{ color: "var(--text-warning)" }}>{job.log.error}</span>
            ) : job.log.tail.length === 0 ? (
              <span>(empty)</span>
            ) : (
              job.log.tail.map((l, i) => {
                const chars = [...l];
                const trimmed = chars.length > 300 ? chars.slice(0, 300).join("") + "…" : l;
                const color =
                  errSet.has(trimmed) || errSet.has(l)
                    ? "var(--text-error)"
                    : warnSet.has(trimmed) || warnSet.has(l)
                      ? "var(--text-warning)"
                      : undefined;
                return (
                  <div key={i} style={{ color }}>
                    {l || " "}
                  </div>
                );
              })
            )}
          </pre>
          {job.errors?.length > 0 && !job.log.tail.some((l) => errSet.has(l)) && (
            <div className="mono tiny" style={{ marginTop: "0.5rem", color: "var(--text-error)" }}>
              {job.errors.map((e, i) => (
                <div key={i}>{e}</div>
              ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

// ---------- the tab ----------

export default function JobsView({ jobs }) {
  const { data, error, loading, reload } = jobs;
  const [open, setOpen] = useState({});
  const [query, setQuery] = useState("");
  const [review, setReview] = useState(false);
  const [showThirdParty, setShowThirdParty] = useState(false);
  const toggle = (label) => setOpen((o) => ({ ...o, [label]: !o[label] }));

  if (!data) {
    return (
      <div className="page" style={{ maxWidth: "50rem", marginLeft: 0 }}>
        <h1 className="page-title">Jobs</h1>
        <p className="page-sub" style={{ marginBottom: "1rem" }}>
          {loading
            ? "Loading jobs…"
            : `${error}. Run the check once, or install the 15-minute job with scripts/install-service.sh:`}
        </p>
        {!loading && <pre className="code">{"cd cli && go build -o basecamp . && ./basecamp jobs"}</pre>}
      </div>
    );
  }

  const all = data.jobs || [];
  const count = jobsCount(jobs);
  const filtering = review || !!query.trim();
  const shown = all.filter(
    (j) =>
      (!review || jobNeedsReview(j)) &&
      matchTerms(query, [j.label, j.kind, j.schedule, j.status, j.command, ...(j.reasons || [])]),
  );
  const scheduled = shown.filter((j) => j.kind === "calendar" || j.kind === "interval");
  const services = shown.filter((j) => j.kind === "service");
  const other = shown.filter((j) => !["calendar", "interval", "service"].includes(j.kind));
  const monitoredServices = all.filter((j) => j.kind === "service");
  const stale = jobsStale(data);
  const gaps = (data.findings || []).filter((f) => f.level !== "info");
  // Group /tmp notes so five services don't take ten lines
  const tmpLabels = [...new Set(gaps.filter((f) => /wiped on reboot/.test(f.text)).map((f) => f.label))];
  const otherGaps = gaps.filter((f) => !/wiped on reboot/.test(f.text));
  const listHead = (
    <div className="job-grid grid-head eyebrow list-head">
      <span>Status</span>
      <span>Job</span>
      <span>Schedule</span>
      <span>Last run</span>
      <span>Result</span>
      <span />
    </div>
  );

  return (
    <div className="slide-in page">
      <div className="page-head wrap">
        <div>
          <h1 className="page-title">Jobs</h1>
          <p className="page-sub">
            Scheduled LaunchAgents on {data.host}, checked every 15 minutes. Last check{" "}
            {ago(data.generatedAt)}.
          </p>
        </div>
        {/* Keeps its label while loading (dimmed), so the header doesn't shift */}
        <button className="btn interactive" onClick={reload} aria-busy={loading}>
          <RefreshCw {...ICON} className={loading ? "spin" : undefined} />
          Reload jobs
        </button>
      </div>

      {error && <Alert tone="error">Reload failed ({error}). Showing the previous report.</Alert>}
      {stale && (
        <Alert tone="warning">
          The last check is over an hour old. Check that <code>com.basecamp-jobs</code> is loaded:{" "}
          <code>launchctl print gui/$UID/com.basecamp-jobs</code>.
        </Alert>
      )}

      <div className="card strip">
        <Badge tone={count?.tone || (all.length && !stale && !error ? "success" : "neutral")}>
          {count
            ? count.n + " to review"
            : !all.length
              ? "No jobs found"
              : stale || error
                ? "Previous report"
                : "No alerts"}
        </Badge>
        <span className="stat">
          <strong>{all.filter((j) => j.kind === "calendar" || j.kind === "interval").length}</strong>{" "}
          scheduled
        </span>
        {monitoredServices.length > 0 && (
          <span className="stat">
            <strong>
              {monitoredServices.filter((j) => j.status === "running").length}/{monitoredServices.length}
            </strong>{" "}
            services up
          </span>
        )}
        {data.offsite?.image && (
          <span className="stat" style={{ flexWrap: "wrap" }}>
            <span className="weak">Offsite</span>
            <span className="mono tiny">{data.offsite.image}</span>
            <span className="weak">{when(data.offsite.at)}</span>
          </span>
        )}
      </div>

      {(otherGaps.length > 0 || tmpLabels.length > 0) && (
        <section className="card" style={{ padding: "1rem 1.5rem", marginBottom: "1.5rem" }}>
          <h2 className="eyebrow" style={{ marginBottom: "0.25rem" }}>
            Gaps
          </h2>
          {otherGaps.map((f, i) => (
            <div
              key={i}
              style={{
                display: "flex",
                gap: "0.75rem",
                padding: "0.5rem 0",
                color: "var(--text-weak)",
                borderTop: i ? "1px solid var(--stroke-weak)" : "none",
              }}
            >
              <TriangleAlert
                {...ICON}
                color={f.level === "error" ? "var(--text-error)" : "var(--text-warning)"}
                style={{ marginTop: "0.125rem" }}
              />
              <span>
                <span className="mono tiny">{f.label}</span>: {f.text}
              </span>
            </div>
          ))}
          {tmpLabels.length > 0 && (
            <div
              style={{
                display: "flex",
                gap: "0.75rem",
                padding: "0.5rem 0",
                color: "var(--text-weak)",
                borderTop: otherGaps.length ? "1px solid var(--stroke-weak)" : "none",
              }}
            >
              <TriangleAlert {...ICON} color="var(--text-warning)" style={{ marginTop: "0.125rem" }} />
              <span>
                Logging to /tmp (lost on reboot): <span className="mono tiny">{tmpLabels.join(", ")}</span>
              </span>
            </div>
          )}
        </section>
      )}

      <div className="inventory-tools">
        <SearchField label="Search monitored jobs" value={query} onChange={setQuery} />
        {(count || review) && (
          <label className="check-label">
            <input type="checkbox" checked={review} onChange={(e) => setReview(e.target.checked)} />
            To review ({count?.n || 0})
          </label>
        )}
        <span role="status" className="weak tiny">
          {filtering && shown.length + " of "}
          {all.length} jobs
        </span>
      </div>
      {!filtering && <NightTimeline jobs={scheduled} />}
      {filtering && !shown.length && <div className="empty">No matching jobs. Try clearing the filters.</div>}
      {[
        ["Scheduled jobs", scheduled],
        ["Always-on services", services],
        ["Other jobs", other],
      ].map(
        ([title, rows]) =>
          rows.length > 0 && (
            <section className="result-group" key={title} aria-label={title}>
              <h2 className="cl-h">
                {title} <span className="weak">· {rows.length}</span>
              </h2>
              <div className="card" style={{ overflow: "hidden" }}>
                {listHead}
                {rows.map((j) => (
                  <JobRow key={j.label} job={j} open={!!open[j.label]} onToggle={() => toggle(j.label)} />
                ))}
              </div>
            </section>
          ),
      )}

      {!filtering && data.thirdParty?.length > 0 && (
        <section style={{ marginBottom: "1.5rem" }}>
          <button
            className="btn btn-tertiary interactive"
            onClick={() => setShowThirdParty((v) => !v)}
            aria-expanded={showThirdParty}
            style={{ paddingLeft: 0, textDecoration: "none", fontSize: "var(--text-small)" }}
          >
            {showThirdParty ? <ChevronDown {...ICON} /> : <ChevronRight {...ICON} />}Third-party agents (
            {data.thirdParty.length})
          </button>
          {showThirdParty && (
            <div className="card" style={{ padding: "0.5rem 1.5rem", marginTop: "0.5rem" }}>
              {data.thirdParty.map((t) => (
                <div
                  key={t.label}
                  className="tiny"
                  style={{
                    display: "flex",
                    gap: "1rem",
                    padding: "0.5rem 0",
                    color: "var(--text-weak)",
                    alignItems: "center",
                  }}
                >
                  <span className="mono" style={{ flex: 1, minWidth: 0, overflowWrap: "anywhere" }}>
                    {t.label}
                  </span>
                  <span>{t.kind}</span>
                  <span style={{ width: "7rem" }}>
                    {t.loaded ? (
                      <Badge tone="success">loaded</Badge>
                    ) : (
                      <Badge tone="neutral" icon={null}>
                        not loaded
                      </Badge>
                    )}
                  </span>
                </div>
              ))}
            </div>
          )}
        </section>
      )}

      <details>
        <summary className="job-help interactive">Job status files</summary>
        <p className="weak tiny" style={{ lineHeight: 1.6, maxWidth: "65ch" }}>
          A job can say what it did by writing{" "}
          <code>{"~/Library/Application Support/jobs/<label>.json"}</code> with <code>ok</code>,{" "}
          <code>started</code>, <code>finished</code> and <code>summary</code> (see the README).
          {data.wantsStatusFile?.length > 0 && (
            <>
              {" "}
              None of these do yet: <span className="mono">{data.wantsStatusFile.join(", ")}</span>.
            </>
          )}
        </p>
      </details>
    </div>
  );
}
