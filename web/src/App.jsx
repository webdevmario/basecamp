import React, { useState, useMemo, useEffect } from 'react';
import { ChevronRight, Lightbulb, Menu, Pencil, Plus, RefreshCw, TriangleAlert } from 'lucide-react';
import {
  Alert, Badge, CategoryIcon, ICON, ICON_SM, INSIGHT_ICONS, PlaybookActions, ScoreRing, StatusBadge, TONE_ICON,
  clickable, useEscape,
} from './components';
import { assessCategory, globalHealth, totalIssues } from './health';
import { generatePlaybook } from './playbook';
import { useNotes, getNote } from './notes';
import NoteModal from './NoteModal';
import VersionDetail from './VersionDetail';
import ConfigsView from './ConfigsView';
import JobsView, { useJobs, jobsCount } from './JobsView';
import ProjectsView, { useProjects, projectsCount } from './ProjectsView';
import ClaudeView, { useClaude, claudeCount } from './ClaudeView';

// Fallback data for when no scan.json exists yet
const EMPTY_DATA = {
  meta: { hostname: 'No scan yet', os: '', lastScan: null },
  categories: [],
};

// Pages that aren't scan categories. Jobs keeps its #jobs link (Springboard's Jobs tile opens it).
const PAGES = { jobs: 'Jobs', projects: 'Projects', claude: 'Claude', configs: 'Configs', playbook: 'Setup playbook' };

export default function App() {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState(null);
  // #jobs, #projects and #claude open those pages directly (Springboard links to #jobs)
  const hashView = () => ({ '#jobs': 'jobs', '#projects': 'projects', '#claude': 'claude' })[window.location.hash] || null;
  const [view, setView] = useState(hashView);
  const [filterIssues, setFilterIssues] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [scanError, setScanError] = useState(null);
  const [modalItem, setModalItem] = useState(null);
  const [versionItem, setVersionItem] = useState(null);
  const [notes, saveNote, notesError] = useNotes();
  const [navOpen, setNavOpen] = useState(false); // the sidebar drawer on phones
  const jobs = useJobs();
  const projects = useProjects();
  const claude = useClaude();
  useEscape(() => setNavOpen(false), navOpen);
  useEffect(() => {
    const onHash = () => { const v = hashView(); if (v) setView(v); };
    window.addEventListener('hashchange', onHash);
    return () => window.removeEventListener('hashchange', onHash);
  }, []);

  // Load scan data
  useEffect(() => {
    fetch('/scan.json')
      .then(r => {
        if (!r.ok) throw new Error('No scan data found');
        return r.json();
      })
      .then(d => {
        setData(d);
        if (d.categories?.length) setView(v => v ?? d.categories[0].id);
        setLoading(false);
      })
      .catch(err => {
        setData(EMPTY_DATA);
        setLoading(false);
        setError(err.message);
      });
  }, []);

  const go = (next) => {
    setView(next);
    setFilterIssues(false);
    setNavOpen(false);
    history.replaceState(null, '', next === 'jobs' || next === 'projects' || next === 'claude' ? `#${next}` : ' ');
    if (next === 'projects' && !projects.loading) projects.reload();
    if (next === 'claude' && !claude.loading) claude.reload();
  };

  const cat = data?.categories?.find(c => c.id === view);

  const healthMap = useMemo(() => {
    if (!data?.categories) return {};
    const m = {};
    data.categories.forEach(c => { m[c.id] = assessCategory(c); });
    return m;
  }, [data]);

  const gHealth = useMemo(() => globalHealth(data?.categories || [], healthMap), [data, healthMap]);
  const tIssues = useMemo(() => totalIssues(data?.categories || [], healthMap), [data, healthMap]);
  const catHealth = healthMap[view] || { score: 100, insights: [], stale: 0, outdated: 0, total: 0 };

  const filteredItems = useMemo(() => {
    if (!cat?.items) return [];
    if (!filterIssues) return cat.items;
    return cat.items.filter(i => i.status === 'stale' || i.status === 'outdated');
  }, [cat, filterIssues]);

  const playbook = useMemo(() => data ? generatePlaybook(data) : '', [data]);

  const handleSaveNote = (value) => {
    if (modalItem) saveNote(view, modalItem.name, value);
  };

  // Asks basecamp serve to scan now; without a server, just reloads the last scan.
  const runScan = () => {
    if (scanning) return;
    setScanning(true);
    setScanError(null);
    fetch('/api/scan', { method: 'POST', headers: { 'X-Basecamp': '1' } })
      .then(r => r.ok ? r : fetch('/scan.json', { cache: 'no-store' }))
      .then(r => r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`)))
      .then(d => {
        setData(d);
        setError(null);
        // The first scan (or one that dropped a category) needs a category to show.
        setView(cur => cur in PAGES || d.categories?.some(c => c.id === cur) ? cur : d.categories?.[0]?.id ?? null);
      })
      .catch(err => setScanError(`The scan didn't run (${err.message}). Check that basecamp serve is running, then try again.`))
      .finally(() => setScanning(false));
  };

  if (loading) {
    return (
      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'center', height: '100vh' }}>
        <p className="weak">Loading scan data…</p>
      </div>
    );
  }

  const title = PAGES[view] || cat?.label || 'basecamp';
  const jobCount = jobsCount(jobs);

  return (
    <div className="shell">
      {/* Phones: a top bar with the menu button; the sidebar opens over the page as a drawer */}
      <header className="topbar">
        <button className="icon-btn interactive" onClick={() => setNavOpen(true)} aria-label="Open menu" aria-expanded={navOpen}>
          <Menu {...ICON} />
        </button>
        <span className="ellipsis" style={{ flex: 1, fontSize: 'var(--text-body)', fontWeight: 600 }}>{title}</span>
        <ScoreRing score={gHealth} size={40} />
      </header>
      <div className="scrim" data-open={navOpen || undefined} onClick={() => setNavOpen(false)} />

      <nav className="sidebar" data-open={navOpen || undefined} aria-label="Sections">
        <div style={{ padding: '1.5rem 1.5rem 1.25rem', borderBottom: '1px solid var(--stroke-weak)' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.75rem', marginBottom: '0.5rem' }}>
            <img src="/favicon.svg?v=2" alt="" width="32" height="32" style={{ width: '2rem', height: '2rem', borderRadius: 'var(--radius-control)' }} />
            <span style={{ fontSize: 'var(--text-h4)', fontWeight: 600, letterSpacing: '-0.02em' }}>basecamp</span>
          </div>
          <div className="weak tiny">
            {data.meta.hostname}{data.meta.os ? <><br />{data.meta.os}</> : null}
          </div>
        </div>

        <div style={{ padding: '1rem 1.5rem', borderBottom: '1px solid var(--stroke-weak)', display: 'flex', alignItems: 'center', gap: '1rem' }}>
          <ScoreRing score={gHealth} size={46} />
          <div>
            <div style={{ fontWeight: 600 }}>Health</div>
            <div className="weak tiny">{tIssues === 0 ? 'All clear' : `${tIssues} to review`}</div>
          </div>
        </div>

        <div style={{ flex: 1, overflow: 'auto', padding: '0.75rem' }}>
          <NavItem id="jobs" label="Jobs" current={view === 'jobs'} count={jobCount} onClick={() => go('jobs')} />
          <NavItem id="projects" label="Projects" current={view === 'projects'} count={projectsCount(projects)} onClick={() => go('projects')} />
          <NavItem id="claude" label="Claude" current={view === 'claude'} count={claudeCount(claude)} onClick={() => go('claude')} />
          <div className="nav-sep" />
          {data.categories.map(c => {
            const h = healthMap[c.id];
            const issues = h ? h.stale + h.outdated : 0;
            return (
              <NavItem key={c.id} id={c.id} label={c.label} current={view === c.id} onClick={() => go(c.id)}
                count={issues ? { n: issues, tone: issues > 2 ? 'error' : 'warning' } : null} />
            );
          })}
          <div className="nav-sep" />
          <NavItem id="configs" label="Configs" current={view === 'configs'} onClick={() => go('configs')} />
          <NavItem id="playbook" label="Setup playbook" current={view === 'playbook'} onClick={() => go('playbook')} />
        </div>

        <div style={{ padding: '1rem 1rem 1.25rem', borderTop: '1px solid var(--stroke-weak)' }}>
          {/* Keeps its label while scanning (dimmed), so nothing in the sidebar moves */}
          <button className="btn interactive btn-block" onClick={runScan} aria-busy={scanning}>
            <RefreshCw {...ICON} className={scanning ? 'spin' : undefined} />Run scan
          </button>
          <div className="weak tiny" style={{ marginTop: '0.5rem' }}>
            {data.meta.lastScan
              ? `Last scan ${new Date(data.meta.lastScan).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' })}`
              : 'No scan yet'}
          </div>
        </div>
      </nav>

      <main className="main">
        {(scanError || notesError) && (
          <div className="page" style={{ paddingBottom: 0 }}>
            {scanError && <Alert tone="error">{scanError}</Alert>}
            {notesError && <Alert tone="error">Your last note wasn't saved to the server ({notesError}). Open it and save it again.</Alert>}
          </div>
        )}
        {view === 'jobs' ? (
          <JobsView jobs={jobs} />
        ) : view === 'projects' ? (
          <ProjectsView projects={projects} notes={notes} onOpenNote={setModalItem} />
        ) : view === 'claude' ? (
          <ClaudeView claude={claude} onOpenConfigs={() => go('configs')} />
        ) : error && !data.categories.length ? (
          <div className="page" style={{ maxWidth: '44rem', marginLeft: 0 }}>
            <h1 className="page-title">No scan yet</h1>
            <p className="page-sub" style={{ marginBottom: '1.5rem' }}>
              basecamp needs one scan of this Mac before it can show anything. It takes about a minute.
            </p>
            <button className="btn btn-primary interactive" onClick={runScan} aria-busy={scanning}>
              <RefreshCw {...ICON} className={scanning ? 'spin' : undefined} />Run first scan
            </button>
            <p className="weak" style={{ margin: '2rem 0 0.5rem' }}>Without the server, scan from the command line:</p>
            <pre className="code">{`cd cli
go build -o basecamp .
./basecamp scan -o ~/.basecamp/scan.json
./basecamp serve`}</pre>
          </div>
        ) : view === 'playbook' ? (
          <div className="slide-in page" style={{ maxWidth: '64rem', marginLeft: 0 }}>
            <div className="page-head">
              <div>
                <h1 className="page-title">Setup playbook</h1>
                <p className="page-sub">A bash script that sets up a new Mac like this one, generated from the last scan. Items marked for review are left out.</p>
              </div>
            </div>
            <PlaybookActions script={playbook} hostname={data.meta.hostname} />
            <pre className="code" style={{ whiteSpace: 'pre-wrap', wordBreak: 'break-all' }}>{playbook}</pre>
          </div>
        ) : view === 'configs' ? (
          <ConfigsView />
        ) : cat ? (
          <CategoryPage cat={cat} health={catHealth} items={filteredItems} filterIssues={filterIssues}
            onToggleFilter={() => setFilterIssues(f => !f)} notes={notes}
            onOpenNote={setModalItem} onOpenVersions={setVersionItem} />
        ) : null}
      </main>

      {modalItem && (
        <NoteModal
          item={modalItem}
          userNote={getNote(notes, view, modalItem.name)}
          onClose={() => setModalItem(null)}
          onSave={handleSaveNote}
        />
      )}
      {versionItem && (
        <VersionDetail item={versionItem} onClose={() => setVersionItem(null)} />
      )}
    </div>
  );
}

function NavItem({ id, label, current, count, onClick }) {
  return (
    <button className="nav-btn interactive" aria-current={current ? 'page' : undefined} onClick={onClick}>
      <CategoryIcon id={id} className="nav-icon" />
      <span style={{ flex: 1 }}>{label}</span>
      {count && (
        <Badge tone={count.tone} icon={null}>
          <span className="sr-only">{count.tone === 'error' ? 'Needs attention: ' : 'To review: '}</span>{count.n}
        </Badge>
      )}
    </button>
  );
}

function CategoryPage({ cat, health, items, filterIssues, onToggleFilter, notes, onOpenNote, onOpenVersions }) {
  const issues = health.stale + health.outdated;
  return (
    <div className="slide-in page" key={cat.id}>
      <div className="page-head">
        <div>
          <h1 className="page-title">{cat.label}</h1>
          <p className="page-sub">{cat.desc}</p>
        </div>
        <ScoreRing score={health.score} size={52} label={`${cat.label} health ${health.score} out of 100`} />
      </div>

      <div className="card strip">
        <span className="stat"><span className="weak">Total</span><strong>{health.total}</strong></span>
        <Badge tone="success">{health.total - issues} good</Badge>
        {health.outdated > 0 && <Badge tone="warning">{health.outdated} outdated</Badge>}
        {health.stale > 0 && <Badge tone="error" icon={TriangleAlert}>{health.stale} to review</Badge>}
        {issues > 0 && (
          <button className="btn btn-tertiary interactive" onClick={onToggleFilter} aria-pressed={filterIssues} style={{ marginLeft: 'auto' }}>
            {filterIssues ? 'Show all items' : `Show only the ${issues} to review`}
          </button>
        )}
      </div>

      {health.insights.length > 0 && (
        <div className="card" style={{ padding: '1rem 1.5rem', marginBottom: '1.5rem' }}>
          <h2 className="eyebrow" style={{ marginBottom: '0.25rem' }}>Observations</h2>
          {health.insights.map((ins, i) => {
            const Icon = INSIGHT_ICONS[ins.type] || Lightbulb;
            return (
              <div key={i} style={{
                display: 'flex', gap: '0.75rem', alignItems: 'flex-start', color: 'var(--text-weak)', lineHeight: 1.5,
                padding: '0.5rem 0', borderTop: i > 0 ? '1px solid var(--stroke-weak)' : 'none',
              }}>
                <Icon {...ICON} color="var(--icon-neutral)" style={{ marginTop: '0.125rem' }} />
                <span>{ins.text}</span>
              </div>
            );
          })}
        </div>
      )}

      <div className="card" style={{ overflow: 'hidden' }}>
        <div className="item-grid grid-head eyebrow list-head">
          <span>Name</span>
          <span>Status</span>
          <span>Info</span>
          <span><span className="sr-only">Note</span></span>
        </div>

        {items.length === 0 ? (
          <div className="empty">
            {filterIssues ? 'Nothing to review here.'
              : cat.id === 'globals' ? 'Nothing installed globally with npm (current Node), pip or cargo. npm and corepack ship with Node, so they aren’t listed.'
              : 'Nothing found in this category.'}
          </div>
        ) : items.map((item, i) => {
          const hasVersions = item.versions?.length > 1;
          const hasUserNote = getNote(notes, cat.id, item.name).trim().length > 0;
          const rowProps = hasVersions
            ? { ...clickable(() => onOpenVersions(item)), 'aria-label': `${item.name}: compare ${item.versions.length} versions`, className: 'item-grid row interactive' }
            : { className: 'item-grid row' };
          return (
            <div key={i} {...rowProps}>
              <div className="a-name">
                <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem' }}>
                  <span className="mono ellipsis">{item.name}</span>
                  {hasVersions && (
                    <span className="weak tiny" style={{ display: 'inline-flex', alignItems: 'center', flexShrink: 0 }}>
                      {item.versions.length} versions<ChevronRight {...ICON_SM} color="var(--icon-neutral)" />
                    </span>
                  )}
                </div>
                <div className="weak tiny ellipsis">{item.detail}</div>
              </div>

              <div className="a-status"><StatusBadge status={item.status} /></div>

              <div className="a-info weak tiny ellipsis" style={{ lineHeight: 1.5 }}>{item.systemNote || '-'}</div>

              <div className="a-note">
                <button className={`icon-btn interactive${hasUserNote ? ' has-note' : ''}`}
                  onClick={(e) => { e.stopPropagation(); onOpenNote(item); }}
                  title={hasUserNote ? 'View your note' : 'Add a note'}
                  aria-label={`${hasUserNote ? 'View your note on' : 'Add a note to'} ${item.name}`}>
                  {hasUserNote ? <Pencil {...ICON} /> : <Plus {...ICON} />}
                </button>
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
