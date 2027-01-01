// When a device was home over the last seven days, one bar a day (Devices page, Details). The stays and the
// times the checks ran come from cli/devices_history.go.

const DAYS = 7;
const MINUTE = 60_000;
const CHECK_EVERY = 15 * MINUTE;

const date = (ms) =>
  new Date(ms).toLocaleDateString("en-US", { weekday: "long", month: "short", day: "numeric" });
const clock = (ms) => new Date(ms).toLocaleTimeString("en-US", { hour: "numeric", minute: "2-digit" });

function midnight(now, daysAgo) {
  const d = new Date(now);
  return new Date(d.getFullYear(), d.getMonth(), d.getDate() - daysAgo).getTime();
}

/** The parts of these stretches between two moments, in ms. */
function clip(stretches, from, to) {
  return stretches
    .map((s) => ({ from: Math.max(Date.parse(s.from), from), to: Math.min(Date.parse(s.to), to) }))
    .filter((s) => s.to >= s.from && s.from < to);
}

const total = (stretches) => stretches.reduce((sum, s) => sum + s.to - s.from, 0);

/** "All day", "5 h 30 min" or "Not home". */
function howLong(home, checked) {
  if (!home.length) return "Not home";
  const ms = total(home);
  if (ms >= total(checked)) return "All day";
  const mins = Math.max(Math.round(ms / MINUTE), 15); // seen in one check
  const h = Math.floor(mins / 60);
  return [h > 0 && `${h} h`, mins % 60 > 0 && `${mins % 60} min`].filter(Boolean).join(" ");
}

/** The days the checks covered, newest first, each with its stays as parts of the day. */
export function historyDays(stays, checks, now) {
  const days = [];
  for (let ago = 0; ago < DAYS; ago++) {
    const from = midnight(now, ago);
    const to = midnight(now, ago - 1);
    const checked = clip(checks, from, to);
    if (!checked.length) continue;
    const home = clip(stays, from, to);
    const part = (s) => ({
      left: ((s.from - from) / (to - from)) * 100,
      width: (Math.max(s.to - s.from, CHECK_EVERY) / (to - from)) * 100,
    });
    days.push({
      key: from,
      label: ago ? new Date(from).toLocaleDateString("en-US", { weekday: "short" }) : "Today",
      checked: checked.map(part),
      home: home.map(part),
      howLong: howLong(home, checked),
      times: home.map((s) => `${clock(s.from)} to ${clock(s.to)}`).join(", "),
    });
  }
  return days;
}

const Parts = ({ parts, className }) =>
  parts.map((p) => (
    <span key={p.left} className={className} style={{ left: `${p.left}%`, width: `${p.width}%` }} />
  ));

export default function DeviceHistory({ stays = [], checks = [], lastSeen, now }) {
  const days = historyDays(stays, checks, now);
  if (!days.length) return null;
  const seen = Date.parse(lastSeen);
  if (!days.some((d) => d.home.length)) {
    return (
      <section className="dev-history" aria-label="When it was home">
        <h3 className="label">When it was home</h3>
        <p>
          Last here {date(seen)}, {clock(seen)}.
        </p>
      </section>
    );
  }
  const since = Date.parse(checks[0].from);
  const gaps = days.some((d) => d.checked.length > 1);
  return (
    <section className="dev-history" aria-label="When it was home">
      <h3 className="label">When it was home</h3>
      {since > midnight(now, DAYS - 1) && (
        <p className="hint">
          basecamp started keeping this history on {date(since)}, at {clock(since)}.
        </p>
      )}
      {gaps && <p className="hint">Blank parts: basecamp wasn’t checking.</p>}
      <p className="dev-key weak">
        <span className="dev-home" aria-hidden="true" />
        Home
        <span className="dev-checked" aria-hidden="true" />
        Not home
      </p>
      <ul>
        {days.map((d) => (
          <li key={d.key}>
            <span>{d.label}</span>
            <span className="dev-day" title={d.times} aria-hidden="true">
              <Parts parts={d.checked} className="dev-checked" />
              <Parts parts={d.home} className="dev-home" />
            </span>
            <span className="weak">
              {d.howLong}
              {d.times && <span className="sr-only">, {d.times}</span>}
            </span>
          </li>
        ))}
      </ul>
      <div className="dev-hours weak" aria-hidden="true">
        <div>
          <span>12 AM</span>
          <span>Noon</span>
          <span>12 AM</span>
        </div>
      </div>
    </section>
  );
}
