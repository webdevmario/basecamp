import React from "react";
import { ChevronRight } from "lucide-react";
import { Badge, CategoryIcon, ICON, PageHead } from "./components";
import { timeAgo } from "./ConfigsView";
import { jobsCount, jobsStale } from "./JobsView";
import { projectsCount } from "./ProjectsView";

function Report({ id, title, source, metric, status, go }) {
  const { data, error } = source;
  let message = status;
  if (error) message = { tone: "error", text: "Check failed" };
  else if (!data) message = { tone: "neutral", text: "Checking…" };
  else if (data.errors?.length) message = { tone: "warning", text: "Incomplete check" };
  return (
    <button className="card report interactive" onClick={() => go(id)}>
      <span className="report-title">
        <CategoryIcon id={id} />
        {title}
      </span>
      <ChevronRight {...ICON} className="report-arrow" />
      {/* A blank number is as tall as a real one, so the card keeps its height */}
      <span className="report-value">{data ? metric : <strong>{"\u00a0"}</strong>}</span>
      <Badge tone={message.tone}>{message.text}</Badge>
    </button>
  );
}

export default function Overview({ meta, jobs, projects, claude, go }) {
  const jobsTotal = jobs.data?.jobs?.length || 0;
  const flagged = jobsCount(jobs);
  const local = projectsCount(projects)?.n || 0;
  const folders = projects.data?.projects || [];
  const tidy = folders.filter((p) => p.status === "tidy").length;
  const backup = claude.data?.backup;
  const scanned = `Scanned ${timeAgo(meta.lastScan)}`;
  const machine = [meta.hostname, meta.os, meta.chip, meta.memory, scanned].filter(Boolean);
  const jobStatus = jobsStale(jobs.data)
    ? { tone: "warning", text: "Report out of date" }
    : flagged
      ? { tone: flagged.tone, text: flagged.n + " to review" }
      : !jobsTotal
        ? { tone: "neutral", text: "No jobs found" }
        : { tone: "success", text: "No alerts" };
  const projectStatus = local
    ? { tone: "warning", text: local + " to review" }
    : tidy
      ? { tone: "information", text: tidy + " to tidy up" }
      : !folders.length
        ? { tone: "neutral", text: "No folders found" }
        : { tone: "success", text: "Nothing to review" };
  const backupStatus = !backup?.repoReady
    ? { tone: "warning", text: "Not set up" }
    : backup.blocked
      ? { tone: "error", text: backup.blocked + " blocked" }
      : backup.pending
        ? { tone: "information", text: backup.pending + " pending" }
        : !backup.total
          ? { tone: "neutral", text: "No files" }
          : { tone: "success", text: "Up to date" };

  return (
    <>
      <PageHead
        title="Overview"
        sub={
          <div className="machine-info">
            {machine.map((part, i) => (
              <span key={i}>{part}</span>
            ))}
          </div>
        }
      />
      <section className="reports" aria-label="Latest checks">
        <Report
          id="jobs"
          title="Jobs"
          source={jobs}
          go={go}
          status={jobStatus}
          metric={
            <>
              <strong>{jobsTotal}</strong> monitored
            </>
          }
        />
        <Report
          id="projects"
          title="Projects"
          source={projects}
          go={go}
          status={projectStatus}
          metric={
            <>
              <strong>{folders.length}</strong> checked
            </>
          }
        />
        <Report
          id="claude"
          title="Claude backup"
          source={claude}
          go={go}
          status={backupStatus}
          metric={
            backup?.repoReady ? (
              <>
                <strong>
                  {backup.saved}/{backup.total}
                </strong>{" "}
                files saved
              </>
            ) : (
              "Backup setup"
            )
          }
        />
      </section>
    </>
  );
}
