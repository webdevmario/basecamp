import React, { useEffect, useRef } from 'react';

// Calls onEscape when Escape is pressed (not while an IME is composing text).
export function useEscape(onEscape, active = true) {
  const cb = useRef(onEscape);
  cb.current = onEscape;
  useEffect(() => {
    if (!active) return;
    const onKey = e => { if (e.key === 'Escape' && !e.isComposing) cb.current(); };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [active]);
}

const STATUS_CONFIG = {
  active:  { color: 'var(--green)', bg: 'rgba(52,211,153,0.1)', label: 'OK' },
  current: { color: 'var(--green)', bg: 'rgba(52,211,153,0.1)', label: 'OK' },
  running: { color: 'var(--green)', bg: 'rgba(52,211,153,0.1)', label: 'Running' },
  outdated:{ color: 'var(--yellow)', bg: 'rgba(251,191,36,0.1)', label: 'Update' },
  stale:   { color: 'var(--red)', bg: 'rgba(248,113,113,0.1)', label: 'Review' },
};

export function getStatusConfig(status) {
  return STATUS_CONFIG[status] || STATUS_CONFIG.active;
}

export function ScoreRing({ score, size = 52 }) {
  const r = (size - 7) / 2;
  const c = 2 * Math.PI * r;
  const off = c - (score / 100) * c;
  const col = score >= 90 ? 'var(--green)' : score >= 70 ? 'var(--yellow)' : 'var(--red)';
  return (
    // Drawn in a size-by-size box, shown a quarter bigger and in rem so it grows with the text.
    <svg viewBox={`0 0 ${size} ${size}`} width={`${(size * 1.25) / 16}rem`} height={`${(size * 1.25) / 16}rem`} style={{ transform: 'rotate(-90deg)', flexShrink: 0 }}>
      <circle cx={size/2} cy={size/2} r={r} fill="none" stroke="rgba(255,255,255,0.05)" strokeWidth={4.5} />
      <circle cx={size/2} cy={size/2} r={r} fill="none" stroke={col} strokeWidth={4.5}
        strokeDasharray={c} strokeDashoffset={off} strokeLinecap="round"
        style={{ transition: 'stroke-dashoffset 0.5s ease' }} />
      <text x={size/2} y={size/2} textAnchor="middle" dominantBaseline="central"
        fill={col} fontSize={size * 0.26} fontWeight="700" fontFamily="'Outfit', sans-serif"
        style={{ transform: 'rotate(90deg)', transformOrigin: 'center' }}>
        {score}
      </text>
    </svg>
  );
}

export function StatusBadge({ status }) {
  const cfg = getStatusConfig(status);
  return (
    <span style={{
      fontSize: 'var(--text-xs)', fontWeight: 700, letterSpacing: '0.05em', textTransform: 'uppercase',
      padding: '0.25rem 0', borderRadius: '0.375rem', color: cfg.color, background: cfg.bg,
      textAlign: 'center', width: '4.75rem', display: 'inline-flex', alignItems: 'center', justifyContent: 'center',
    }}>{cfg.label}</span>
  );
}

export const INSIGHT_ICONS = {
  cleanup: '🧹', update: '⬆️', observe: '👁', security: '🛡',
};

// Copy and download buttons for the generated setup playbook.
export function PlaybookActions({ script, hostname }) {
  const [copied, setCopied] = React.useState(false);
  const copy = () => {
    const done = () => { setCopied(true); setTimeout(() => setCopied(false), 1500); };
    // Plain http over the tailnet isn't a secure context, so there may be no Clipboard API,
    // or it may refuse: fall back to the old textarea copy.
    const fallback = () => {
      const ta = Object.assign(document.createElement('textarea'), { value: script });
      document.body.appendChild(ta);
      ta.select();
      if (document.execCommand('copy')) done();
      ta.remove();
    };
    if (navigator.clipboard) navigator.clipboard.writeText(script).then(done, fallback);
    else fallback();
  };
  const download = () => {
    const url = URL.createObjectURL(new Blob([script], { type: 'text/x-shellscript' }));
    const a = Object.assign(document.createElement('a'), {
      href: url,
      download: `basecamp-playbook-${(hostname || 'mac').toLowerCase()}.sh`,
    });
    a.click();
    setTimeout(() => URL.revokeObjectURL(url), 1000); // Safari cancels the download if it's revoked at once
  };
  return (
    <div style={{ display: 'flex', gap: '0.625rem', marginBottom: '1rem' }}>
      {/* Copy reserves the width of "Copied" so the row doesn't shift */}
      <button className="btn" onClick={copy} style={{ minWidth: '6.5rem' }}>{copied ? 'Copied' : 'Copy'}</button>
      <button className="btn" onClick={download}>Download .sh</button>
    </div>
  );
}
