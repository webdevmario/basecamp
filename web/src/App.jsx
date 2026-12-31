import React, { useState, useMemo, useEffect, useRef } from "react";
import { Menu, RefreshCw, X } from "lucide-react";
import { Alert, Badge, CategoryIcon, ICON, PageHead, PlaybookActions, useEscape } from "./components";
import { assessCategory, globalHealth, readScan } from "./health";
import Overview from "./Overview";
import Inventory from "./Inventory";
import { generatePlaybook } from "./playbook";
import { useNotes, getNote } from "./notes";
import NoteModal from "./NoteModal";
import VersionDetail from "./VersionDetail";
import ConfigsView, { useConfigs } from "./ConfigsView";
import BoardView, { useBoard } from "./BoardView";
import ChangesView, { useChanges, changesCount } from "./ChangesView";
import DevicesView, { useDevices, devicesCount } from "./DevicesView";
import JobsView, { useJobs, jobsCount } from "./JobsView";
import ProjectsView, { useProjects, projectsCount } from "./ProjectsView";
import PhoneAlerts from "./PhoneAlerts";
import { claudeGroup } from "./claudeGroups";
import ClaudeView, { useClaude, claudeCount } from "./ClaudeView";

// Fallback data for when no scan.json exists yet
const EMPTY_DATA = {
  meta: { hostname: "No scan yet", os: "", lastScan: null },
  categories: [],
};

// Pages that aren't scan categories. Jobs keeps its #jobs link (Springboard's Jobs tile opens it).
const PAGES = {
  overview: "Overview",
  board: "Board",
  jobs: "Jobs",
  changes: "Changes",
  devices: "Devices",
  projects: "Projects",
  claude: "Claude",
  alerts: "Phone alerts",
  configs: "Configs",
  playbook: "Setup playbook",
};

export default function App() {
  const [data, setData] = useState(null); // null until the last scan is read
  const [error, setError] = useState(null);
  const [route, setRoute] = useState(() => location.hash.slice(1));
  const main = useRef(null);
  const menu = useRef(null);
  const close = useRef(null);
  const [scanning, setScanning] = useState(false);
  const [scanError, setScanError] = useState(null);
  const [modalItem, setModalItem] = useState(null);
  const [versionItem, setVersionItem] = useState(null);
  const [notes, saveNote, notesError, notesReady] = useNotes();
  const [navOpen, setNavOpen] = useState(false); // the sidebar drawer on phones
  const jobs = useJobs();
  const changes = useChanges();
  const devices = useDevices();
  const projects = useProjects();
  const claude = useClaude();
  const board = useBoard();
  const configs = useConfigs();
  const dismissMenu = () => {
    setNavOpen(false);
    requestAnimationFrame(() => menu.current?.focus());
  };
  useEscape(dismissMenu, navOpen);
  useEffect(() => {
    if (!navOpen) return;
    close.current?.focus();
    const wide = matchMedia("(min-width: 768px)");
    const reset = () => setNavOpen(false);
    wide.addEventListener("change", reset);
    return () => wide.removeEventListener("change", reset);
  }, [navOpen]);
  useEffect(() => {
    const onHash = () => {
      setNavOpen(false);
      setModalItem(null);
      setVersionItem(null);
      setRoute(location.hash.slice(1));
    };
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, []);

  // Load scan data
  useEffect(() => {
    fetch("/scan.json")
      .then((r) => {
        if (!r.ok) throw new Error("No scan data found");
        return r.json();
      })
      .then(readScan)
      .then(setData)
      .catch((err) => {
        setData(EMPTY_DATA);
        setError(err.message);
      });
  }, []);

  const go = (next) => {
    setNavOpen(false);
    location.hash = next;
    main.current?.scrollTo(0, 0);
    requestAnimationFrame(() => main.current?.focus({ preventScroll: true }));
    if (next === "projects" && !projects.loading) projects.reload();
    if (next === "claude" && !claude.loading) claude.reload();
  };

  // Read these two when their page opens, by a tap or a direct link, not on every other page
  useEffect(() => {
    if (route === "board") void board.reload();
    if (route === "configs") void configs.reload();
  }, [route]); // oxlint-disable-line react-hooks/exhaustive-deps -- only when the page changes

  const [page, part] = route.split("/"); // `claude/skills` is a page inside Claude
  const cat = data?.categories.find((c) => c.id === page);
  const loaded = !!data;
  const isPage = Object.hasOwn(PAGES, page);
  const pending = !!page && !isPage && !data; // a category's page is named by the scan
  const view = cat?.id ?? (isPage || pending ? page : "overview");
  useEffect(() => {
    main.current?.scrollTo(0, 0);
  }, [view, part]);
  useEffect(() => {
    if (!loaded && !PAGES[view]) return; // its name comes with the scan
    const inside = view === "claude" && claudeGroup(part)?.title;
    document.title = `${inside ? `${inside} · ` : ""}${PAGES[view] || cat?.label || "Overview"} · basecamp`;
  }, [view, part, cat?.label, loaded]);

  const healthMap = useMemo(() => {
    if (!data?.categories) return {};
    const m = {};
    data.categories.forEach((c) => {
      m[c.id] = assessCategory(c);
    });
    return m;
  }, [data]);

  const playbook = useMemo(() => (data ? generatePlaybook(data) : ""), [data]);

  const handleSaveNote = (value) => {
    if (modalItem) saveNote(modalItem.category || view, modalItem.name, value);
  };

  // A failed rescan must leave the previous report visible with an error.
  const runScan = () => {
    if (scanning) return;
    setScanning(true);
    setScanError(null);
    fetch("/api/scan", { method: "POST", headers: { "X-Basecamp": "1" } })
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then(readScan)
      .then((d) => {
        setData(d);
        setError(null);
      })
      .catch((err) => {
        setNavOpen(false);
        main.current?.scrollTo(0, 0);
        setScanError(
          `The scan didn't run (${err.message}). Check that basecamp serve is running, then try again.`,
        );
      })
      .finally(() => setScanning(false));
  };

  const jobCount = jobsCount(jobs);

  return (
    <div className="shell">
      {/* Phones: a top bar with the menu button; the sidebar opens over the page as a drawer */}
      <header className="topbar" inert={navOpen}>
        <button
          className="icon-btn interactive"
          ref={menu}
          onClick={() => setNavOpen(true)}
          aria-label="Open menu"
          aria-expanded={navOpen}
        >
          <Menu {...ICON} />
        </button>
        <span className="ellipsis" style={{ flex: 1, fontSize: "var(--text-body)", fontWeight: 600 }}>
          basecamp
        </span>
        <img src="/favicon.svg?v=2" alt="" width="32" height="32" />
      </header>
      {/* oxlint-disable-next-line jsx-a11y/click-events-have-key-events, jsx-a11y/no-static-element-interactions -- a tap outside; Escape and Close do the same */}
      <div className="scrim" data-open={navOpen || undefined} onClick={dismissMenu} />

      <nav className="sidebar" data-open={navOpen || undefined} aria-label="Sections">
        <div className="brand">
          <img src="/favicon.svg?v=2" alt="" width="32" height="32" />
          <div>
            basecamp<div className="weak tiny">{data?.meta.hostname || "\u00a0"}</div>
          </div>
          <button
            ref={close}
            className="icon-btn interactive close-menu"
            aria-label="Close menu"
            onClick={dismissMenu}
          >
            <X {...ICON} />
          </button>
        </div>
        <div className="navigation">
          <NavItem
            id="overview"
            label="Overview"
            current={view === "overview"}
            onClick={() => go("overview")}
          />
          <NavItem id="board" label="Board" current={view === "board"} onClick={() => go("board")} />
          <NavItem
            id="jobs"
            label="Jobs"
            current={view === "jobs"}
            count={jobCount}
            onClick={() => go("jobs")}
          />
          <NavItem
            id="changes"
            label="Changes"
            current={view === "changes"}
            count={changesCount(changes)}
            onClick={() => go("changes")}
          />
          <NavItem
            id="devices"
            label="Devices"
            current={view === "devices"}
            count={devicesCount(devices)}
            onClick={() => go("devices")}
          />
          <NavItem
            id="projects"
            label="Projects"
            current={view === "projects"}
            count={projectsCount(projects)}
            onClick={() => go("projects")}
          />
          <NavItem
            id="claude"
            label="Claude"
            current={view === "claude"}
            count={claudeCount(claude)}
            onClick={() => go("claude")}
          />
          {data?.categories.length > 0 && <div className="eyebrow">Inventory</div>}
          {data?.categories.map((c) => {
            const h = healthMap[c.id];
            const issues = h.issues;
            return (
              <NavItem
                key={c.id}
                id={c.id}
                label={c.label}
                current={view === c.id}
                onClick={() => go(c.id)}
                count={issues ? { n: issues, tone: "warning" } : null}
              />
            );
          })}
          {/* Below the categories, so these wait until the scan says how many there are */}
          {data && (
            <>
              <div className="eyebrow">Settings and backup</div>
              <NavItem
                id="alerts"
                label="Phone alerts"
                current={view === "alerts"}
                onClick={() => go("alerts")}
              />
              <NavItem
                id="configs"
                label="Configs"
                current={view === "configs"}
                onClick={() => go("configs")}
              />
              <NavItem
                id="playbook"
                label="Setup playbook"
                current={view === "playbook"}
                onClick={() => go("playbook")}
              />
            </>
          )}
        </div>

        <div style={{ padding: "1rem 1rem 1.25rem", borderTop: "1px solid var(--stroke-weak)" }}>
          {/* Keeps its label while scanning (dimmed), so nothing in the sidebar moves */}
          <button className="btn interactive btn-block" onClick={runScan} aria-busy={scanning}>
            <RefreshCw {...ICON} className={scanning ? "spin" : undefined} />
            Run scan
          </button>
          <div className="weak tiny" style={{ marginTop: "0.5rem" }}>
            {!data
              ? "\u00a0"
              : data.meta.lastScan
                ? `Last scan ${new Date(data.meta.lastScan).toLocaleString(undefined, { month: "short", day: "numeric", hour: "numeric", minute: "2-digit" })}`
                : "No scan yet"}
          </div>
        </div>
      </nav>

      <main className="main" ref={main} tabIndex={-1} inert={navOpen}>
        {(scanError || notesError) && (
          <div className="page" style={{ paddingBottom: 0 }}>
            {scanError && <Alert tone="error">{scanError}</Alert>}
            {notesError && <Alert tone="error">{notesError}</Alert>}
          </div>
        )}
        {view === "board" ? (
          <BoardView board={board} />
        ) : view === "jobs" ? (
          <JobsView jobs={jobs} />
        ) : view === "changes" ? (
          <ChangesView changes={changes} />
        ) : view === "devices" ? (
          <DevicesView devices={devices} />
        ) : view === "projects" ? (
          <ProjectsView projects={projects} notes={notes} onOpenNote={setModalItem} />
        ) : view === "claude" ? (
          <ClaudeView claude={claude} part={part} />
        ) : view === "alerts" ? (
          <PhoneAlerts />
        ) : view === "configs" ? (
          <ConfigsView configs={configs} />
        ) : error ? (
          <div className="page">
            <PageHead
              title="No scan yet"
              sub="basecamp needs one scan of this Mac before it can show anything. It takes about a minute."
            />
            <button className="btn btn-primary interactive" onClick={runScan} aria-busy={scanning}>
              <RefreshCw {...ICON} className={scanning ? "spin" : undefined} />
              Run first scan
            </button>
            <p className="weak" style={{ margin: "2rem 0 0.5rem" }}>
              Without the server, scan from the command line:
            </p>
            <pre className="code">{`cd cli
go build -o basecamp .
./basecamp scan -o ~/.basecamp/scan.json
./basecamp serve`}</pre>
          </div>
        ) : pending ? (
          <div className="page">
            <p className="weak skeleton">Reading the last scan…</p>
          </div>
        ) : view === "playbook" ? (
          <div className="page">
            <PageHead
              title="Setup playbook"
              loading={!data}
              sub="Sets up a new Mac like this one. Items marked for review are left out."
              actions={<PlaybookActions script={playbook} hostname={data?.meta.hostname} />}
            />
            {data && (
              <pre className="code" style={{ whiteSpace: "pre-wrap", wordBreak: "break-all" }}>
                {playbook}
              </pre>
            )}
          </div>
        ) : (
          <div key={view} className="page">
            {!cat && !data && <PageHead title="Overview" sub="Reading the last scan…" />}
            {!cat && data && (
              <Overview meta={data.meta} jobs={jobs} projects={projects} claude={claude} go={go} />
            )}
            {data && (
              <Inventory
                categories={data.categories}
                category={cat}
                healthMap={healthMap}
                score={cat ? healthMap[cat.id].score : globalHealth(data.categories)}
                go={go}
                notes={notes}
                notesReady={notesReady}
                onOpenNote={setModalItem}
                onOpenVersions={setVersionItem}
              />
            )}
          </div>
        )}
      </main>

      {modalItem && (
        <NoteModal
          item={modalItem}
          userNote={getNote(notes, modalItem.category || view, modalItem.name)}
          onClose={() => setModalItem(null)}
          onSave={handleSaveNote}
        />
      )}
      {versionItem && <VersionDetail item={versionItem} onClose={() => setVersionItem(null)} />}
    </div>
  );
}

function NavItem({ id, label, current, count, onClick }) {
  return (
    <button className="nav-btn interactive" aria-current={current ? "page" : undefined} onClick={onClick}>
      <CategoryIcon id={id} className="nav-icon" />
      <span style={{ flex: 1 }}>{label}</span>
      {count && (
        <Badge tone={count.tone} icon={null}>
          <span className="sr-only">{count.tone === "error" ? "Needs attention: " : "To review: "}</span>
          {count.n}
        </Badge>
      )}
    </button>
  );
}
