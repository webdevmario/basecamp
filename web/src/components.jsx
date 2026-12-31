import React, { useEffect, useId, useRef, useState } from "react";
import {
  Bell,
  ArrowUp,
  Check,
  CircleCheck,
  CircleDashed,
  CircleX,
  Clock,
  Eye,
  Copy,
  Download,
  Search,
  FolderGit2,
  GitBranch,
  Sparkles,
  SquareKanban,
  Info,
  KeyRound,
  Layers,
  Monitor,
  Package,
  Play,
  Router,
  ScrollText,
  Server,
  LayoutDashboard,
  Terminal,
  TriangleAlert,
  Type,
  X,
} from "lucide-react";

// Outline icons (Lucide), per the practical style. Sized in rem so they grow with the text.
export const ICON = { size: "1.25rem", strokeWidth: 2, "aria-hidden": true };
export const ICON_SM = { size: "1rem", strokeWidth: 2, "aria-hidden": true };

// Category icons come from the page, not from scan.json (whose emoji the style doesn't use).
const CATEGORY_ICONS = {
  dotfiles: Terminal,
  versions: Layers,
  globals: Package,
  fonts: Type,
  macos: Monitor,
  security: KeyRound,
  services: Server,
  jobs: Clock,
  changes: Eye,
  devices: Router,
  alerts: Bell,
  configs: FolderGit2,
  playbook: ScrollText,
  overview: LayoutDashboard,
  board: SquareKanban,
  projects: GitBranch,
  claude: Sparkles,
};
export function CategoryIcon({ id, ...props }) {
  const Icon = CATEGORY_ICONS[id] || CircleDashed;
  return <Icon {...ICON} {...props} />;
}

// Tone: success, warning, error, information or neutral. Every status gets an icon too, so
// nothing depends on colour alone.
export const TONE_ICON = {
  success: CircleCheck,
  warning: TriangleAlert,
  error: CircleX,
  information: Info,
  neutral: CircleDashed,
};

export function Badge({ tone = "neutral", icon, children, title }) {
  const Icon = icon === undefined ? TONE_ICON[tone] : icon;
  return (
    <span className={`badge tone-${tone}`} title={title}>
      {Icon && <Icon {...ICON_SM} />}
      {children}
    </span>
  );
}

const STATUS_CONFIG = {
  active: { tone: "success", label: "OK", icon: Check },
  current: { tone: "success", label: "OK", icon: Check },
  running: { tone: "success", label: "Running", icon: Play },
  scheduled: { tone: "neutral", label: "Scheduled", icon: Clock },
  loaded: { tone: "neutral", label: "Loaded" },
  stopped: { tone: "neutral", label: "Stopped" },
  configured: { tone: "neutral", label: "At login" },
  unloaded: { tone: "neutral", label: "Not loaded" },
  failed: { tone: "error", label: "Failed" },
  outdated: { tone: "warning", label: "Update", icon: ArrowUp },
  stale: { tone: "error", label: "Review", icon: TriangleAlert },
};

export function StatusBadge({ status }) {
  const cfg = STATUS_CONFIG[status] || { tone: "warning", label: "Unknown" };
  return (
    <Badge tone={cfg.tone} icon={cfg.icon}>
      {cfg.label}
    </Badge>
  );
}

export function scoreTone(score) {
  return score >= 90 ? "success" : score >= 70 ? "warning" : "error";
}

export function ScoreRing({ score, size = 52, label }) {
  const r = (size - 7) / 2;
  const c = 2 * Math.PI * r;
  const off = c - (score / 100) * c;
  const col = `var(--text-${scoreTone(score)})`;
  // Drawn in a size-by-size box, shown a quarter bigger and in rem so it grows with the text.
  // The number is HTML text on top, never under 14px.
  const px = size * 1.25;
  return (
    <span
      role="img"
      aria-label={label || `Health ${score} out of 100`}
      style={{
        position: "relative",
        display: "inline-flex",
        alignItems: "center",
        justifyContent: "center",
        flexShrink: 0,
        width: `${px / 16}rem`,
        height: `${px / 16}rem`,
      }}
    >
      <svg
        viewBox={`0 0 ${size} ${size}`}
        width="100%"
        height="100%"
        aria-hidden="true"
        style={{ position: "absolute", inset: 0, transform: "rotate(-90deg)" }}
      >
        <circle cx={size / 2} cy={size / 2} r={r} fill="none" stroke="var(--stroke-weak)" strokeWidth={4.5} />
        <circle
          cx={size / 2}
          cy={size / 2}
          r={r}
          fill="none"
          stroke={col}
          strokeWidth={4.5}
          strokeDasharray={c}
          strokeDashoffset={off}
          strokeLinecap="round"
          style={{ transition: "stroke-dashoffset 0.5s ease-out" }}
        />
      </svg>
      <span
        aria-hidden="true"
        style={{
          position: "relative",
          color: col,
          fontWeight: 600,
          lineHeight: 1,
          fontSize: `${Math.max(px * 0.27, 14) / 16}rem`,
        }}
      >
        {score}
      </span>
    </span>
  );
}

export function SearchField({ label, value, onChange }) {
  const id = useId();
  const input = useRef(null);
  return (
    <div className="search-field">
      <label className="label" htmlFor={id}>
        {label}
      </label>
      <div className="search-box">
        <Search {...ICON} />
        <input
          id={id}
          ref={input}
          className="input"
          type="search"
          value={value}
          onChange={(e) => onChange(e.target.value)}
        />
        {value && (
          <button
            className="icon-btn interactive"
            aria-label="Clear search"
            onClick={() => {
              onChange("");
              input.current.focus();
            }}
          >
            <X {...ICON} />
          </button>
        )}
      </div>
    </div>
  );
}

// Calls onEscape when Escape is pressed (not while an IME is composing text).
export function useEscape(onEscape, active = true) {
  const cb = useRef(onEscape);
  cb.current = onEscape;
  useEffect(() => {
    if (!active) return;
    const onKey = (e) => {
      if (e.key === "Escape" && !e.isComposing) cb.current();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [active]);
}

// A dialog: closes on Escape, the scrim or the X; keeps Tab inside; puts focus back on the
// control that opened it. `side` makes it a full-height panel on the right (a bottom sheet on phones).
export function Modal({ title, subtitle, onClose, width = "36rem", side, initialFocus, children }) {
  const titleId = useId();
  const box = useRef(null);
  useEscape(onClose);
  useEffect(() => {
    const opener = document.activeElement;
    const t = setTimeout(() => (initialFocus?.current || box.current)?.focus(), 30);
    return () => {
      clearTimeout(t);
      opener?.focus?.();
    };
  }, []); // oxlint-disable-line react-hooks/exhaustive-deps -- once, when it opens
  const trap = (e) => {
    if (e.key !== "Tab") return;
    const f = box.current.querySelectorAll(
      'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])',
    );
    if (!f.length) return;
    const first = f[0],
      last = f[f.length - 1];
    if (e.shiftKey && document.activeElement === first) {
      e.preventDefault();
      last.focus();
    } else if (!e.shiftKey && document.activeElement === last) {
      e.preventDefault();
      first.focus();
    }
  };
  return (
    // oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- a tap outside; Escape and Close do the same
    <div className={`modal-scrim${side ? " side" : ""}`} onClick={onClose}>
      {/* oxlint-disable-next-line jsx-a11y/no-noninteractive-element-interactions -- keeps Tab inside the dialog */}
      <div
        className="modal"
        ref={box}
        role="dialog"
        aria-modal="true"
        aria-labelledby={titleId}
        tabIndex={-1}
        onKeyDown={trap}
        onClick={(e) => e.stopPropagation()}
        style={{ width }}
      >
        <div className="modal-head">
          <div style={{ minWidth: 0 }}>
            <h2 id={titleId} className="modal-title mono">
              {title}
            </h2>
            {subtitle && (
              <div className="weak tiny" style={{ marginTop: "0.25rem" }}>
                {subtitle}
              </div>
            )}
          </div>
          <button className="icon-btn interactive modal-close" onClick={onClose} aria-label="Close">
            <X {...ICON} />
          </button>
        </div>
        {children}
      </div>
    </div>
  );
}

// Props that make a non-button element (a table row) work like a button: Enter and Space
// activate it, and it can be tabbed to.
export function clickable(onActivate, expanded) {
  return {
    role: "button",
    tabIndex: 0,
    "aria-expanded": expanded,
    onClick: onActivate,
    onKeyDown: (e) => {
      if (e.target !== e.currentTarget) return;
      if (e.key === "Enter" || e.key === " ") {
        e.preventDefault();
        onActivate();
      }
    },
  };
}

// Copy and download buttons for the generated setup playbook.
/** Copies text; plain http over the tailnet isn't a secure context, so falls back to execCommand. */
export function copyText(text) {
  return new Promise((resolve, reject) => {
    const fallback = () => {
      const ta = Object.assign(document.createElement("textarea"), { value: text });
      document.body.appendChild(ta);
      ta.select();
      const ok = document.execCommand("copy");
      ta.remove();
      if (ok) resolve();
      else reject(new Error("copy failed"));
    };
    if (navigator.clipboard) navigator.clipboard.writeText(text).then(resolve, fallback);
    else fallback();
  });
}

/** A button that copies text and says how it went for a moment. It reserves its width so nothing shifts. */
export function CopyButton({ text, label = "Copy", minWidth = "10.5rem", className = "btn interactive" }) {
  const [result, setResult] = useState(null); // null, "Copied" or "Not copied"
  const timer = useRef(null);
  useEffect(() => () => clearTimeout(timer.current), []);
  const show = (text, ms) => {
    setResult(text);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setResult(null), ms);
  };
  const copy = () =>
    copyText(text).then(
      () => show("Copied", 1500),
      () => show("Not copied", 4000),
    );
  const Icon = result === "Copied" ? Check : result ? TriangleAlert : Copy;
  return (
    <button className={className} onClick={copy} style={{ minWidth }}>
      <Icon {...ICON} />
      {result ?? label}
    </button>
  );
}

export function PlaybookActions({ script, hostname }) {
  const download = () => {
    const url = URL.createObjectURL(new Blob([script], { type: "text/x-shellscript" }));
    const a = Object.assign(document.createElement("a"), {
      href: url,
      download: `basecamp-playbook-${(hostname || "mac").toLowerCase()}.sh`,
    });
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000); // Safari cancels the download if it's revoked at once
  };
  return (
    <>
      <CopyButton text={script} label="Copy script" />
      <button className="btn interactive" onClick={download}>
        <Download {...ICON} />
        Download script
      </button>
    </>
  );
}

/**
 * The top of every page: the title at the page's left edge, one short line under it, and what the page
 * can do on the right (under the title on phones). `aside` is something small that stays beside the title.
 * `loading` is for the first load, before there is a report to show.
 */
export function PageHead({ title, sub, aside, actions, loading }) {
  return (
    <div className="page-head" data-loading={loading || undefined}>
      <div className="page-head-text">
        <h1 className="page-title">{title}</h1>
        {sub && <div className="page-sub">{sub}</div>}
      </div>
      {aside}
      {actions && <div className="page-actions button-row">{actions}</div>}
    </div>
  );
}

const ROWS = ["55%", "40%", "65%", "45%", "60%", "50%"]; // widths, so it reads as a list

/** Holds the place of a report that takes a while the first time, in the shape of the page it becomes. */
export function Skeleton({ tools, strip = true }) {
  return (
    <div className="skeleton" aria-hidden="true">
      {strip && (
        <div className="card strip">
          <span className="bone" style={{ width: "18rem", height: "1.5rem" }} />
        </div>
      )}
      {tools && (
        <div className="inventory-tools">
          <div className="search-field">
            <span className="bone" style={{ width: "10rem", margin: "0.25rem 0 0.5rem" }} />
            <span className="bone" style={{ height: "var(--tap)" }} />
          </div>
        </div>
      )}
      <div className="card">
        {ROWS.map((width) => (
          <div key={width} className="row">
            <span className="bone" style={{ width, margin: "0.25rem 0 0.5rem" }} />
            <span className="bone" style={{ width: "30%" }} />
          </div>
        ))}
      </div>
    </div>
  );
}

/** A titled group: the heading and its count above one card. */
export function Section({ title, sub, count, children }) {
  return (
    <section className="cl-section" aria-label={title}>
      <div className="cl-section-head">
        <h2 className="cl-h">
          {title}
          {count != null && <span className="weak"> · {count}</span>}
        </h2>
        {sub && <div className="weak tiny">{sub}</div>}
      </div>
      <div className="card" style={{ overflow: "hidden" }}>
        {children}
      </div>
    </section>
  );
}

// Inline message (core.md 2.4): tone icon, tinted box, text that says what to do.
export function Alert({ tone = "information", children }) {
  const Icon = TONE_ICON[tone];
  return (
    <div className={`alert alert-${tone}`} role={tone === "error" ? "alert" : undefined}>
      <Icon {...ICON} color={`var(--text-${tone})`} />
      <div style={{ minWidth: 0 }}>{children}</div>
    </div>
  );
}
