import React, { useId, useRef, useState } from "react";
import { splitPkg } from "./playbook";
import { Badge, Modal } from "./components";

const STATUS = {
  installed: { tone: "success", label: "Installed" },
  missing: { tone: "error", label: "Missing" },
  extra: { tone: "information", label: "Extra" },
  differs: { tone: "warning", label: "Different" },
};

// Compares the global packages of one installed version with the current (first) one.
export function compareVersions(primary, selected, isCurrent) {
  const toMap = (v) =>
    Object.fromEntries((v.globals || []).map((g) => [splitPkg(g).name, splitPkg(g).version]));
  const primaryPkgs = toMap(primary);
  const selectedPkgs = toMap(selected);
  if (isCurrent) {
    return Object.entries(primaryPkgs)
      .map(([name, version]) => ({ name, version, status: "installed" }))
      .sort((a, b) => a.name.localeCompare(b.name));
  }
  const allNames = [...new Set([...Object.keys(primaryPkgs), ...Object.keys(selectedPkgs)])].sort();
  return allNames.map((name) => {
    const inCurrent = name in primaryPkgs;
    const inSelected = name in selectedPkgs;
    let status = "installed";
    if (inCurrent && !inSelected) status = "missing";
    else if (!inCurrent && inSelected) status = "extra";
    else if (primaryPkgs[name] && selectedPkgs[name] && primaryPkgs[name] !== selectedPkgs[name])
      status = "differs";
    return {
      name,
      version: inSelected ? selectedPkgs[name] : null,
      currentVersion: primaryPkgs[name],
      status,
    };
  });
}

export default function VersionDetail({ item, onClose }) {
  const [activeIdx, setActiveIdx] = useState(0);
  const selectRef = useRef(null);
  const selectId = useId();
  if (!item?.versions) return null;

  const pkgName = (s) => splitPkg(s).name;
  const primary = item.versions[0];
  const single = item.versions.length === 1;
  const baseline = primary.label === "current" ? "current" : "reference";
  const selected = item.versions[activeIdx];
  const isCurrent = activeIdx === 0;
  const rows = compareVersions(primary, selected, isCurrent);
  const missingPkgs = rows.filter((r) => r.status === "missing");

  let syncCmd = null;
  if (missingPkgs.length > 0 && !isCurrent) {
    if (item.versionManager === "nvm") {
      syncCmd = `nvm use ${selected.version} && npm install -g ${missingPkgs.map((p) => p.name).join(" ")}`;
    } else if (item.versionManager === "pyenv") {
      syncCmd = `pyenv shell ${selected.version} && pip install ${missingPkgs.map((p) => p.name).join(" ")}`;
    }
  }

  return (
    <Modal
      title={item.name}
      subtitle={`${single ? primary.version : item.versions.length + " versions"} via ${item.versionManager}`}
      onClose={onClose}
      width="44rem"
      initialFocus={single ? undefined : selectRef}
    >
      <div className="modal-body">
        {!single && (
          <label className="label" htmlFor={selectId}>
            Version to compare with the {baseline} one
          </label>
        )}
        <div
          style={{
            display: single ? "none" : "flex",
            alignItems: "center",
            gap: "1rem",
            flexWrap: "wrap",
            marginBottom: "1.5rem",
          }}
        >
          <select
            id={selectId}
            ref={selectRef}
            className="select"
            value={activeIdx}
            onChange={(e) => setActiveIdx(parseInt(e.target.value, 10))}
            style={{ maxWidth: "100%" }}
          >
            {item.versions.map((v, i) => {
              let gapCount = 0;
              if (i > 0) {
                const thisPkgs = new Set((v.globals || []).map(pkgName));
                gapCount = (primary.globals || []).filter((g) => !thisPkgs.has(pkgName(g))).length;
              }
              const label =
                v.version +
                (v.label ? ` (${v.label})` : "") +
                (i === 0 && v.label !== "current" ? " · reference" : "") +
                (gapCount > 0 ? ` · ${gapCount} missing` : "");
              return (
                <option key={v.version} value={i}>
                  {label}
                </option>
              );
            })}
          </select>
          {!isCurrent && missingPkgs.length > 0 && <Badge tone="error">{missingPkgs.length} missing</Badge>}
        </div>

        <div className="card" style={{ overflow: "hidden" }}>
          <div className="eyebrow list-head pkg-grid grid-head">
            <span className="a-name">Package</span>
            <span className="a-ver">Version</span>
            <span className="a-status">{isCurrent ? "" : "Status"}</span>
          </div>

          {rows.length === 0 && (
            <div className="empty">
              No global packages in {isCurrent ? "this version" : "either version"}
              {item.versionManager === "nvm"
                ? " (npm and corepack ship with Node, so they aren’t listed)"
                : ""}
              .
            </div>
          )}
          {rows.map((row) => (
            <div key={row.name} className="row pkg-grid">
              <div className="a-name mono" style={{ overflowWrap: "anywhere" }}>
                {row.name}
                {row.status === "differs" && (
                  <span className="weak tiny" style={{ marginLeft: "0.5rem" }}>
                    {baseline}: {row.currentVersion}
                  </span>
                )}
              </div>
              <div className="a-ver mono weak tiny">{row.version || "-"}</div>
              <div className="a-status">
                {!isCurrent && <Badge tone={STATUS[row.status].tone}>{STATUS[row.status].label}</Badge>}
              </div>
            </div>
          ))}
        </div>

        {syncCmd && (
          <div style={{ marginTop: "1.5rem" }}>
            <div className="eyebrow" style={{ marginBottom: "0.5rem" }}>
              Command to match the {baseline} version
            </div>
            <pre className="code" style={{ whiteSpace: "pre-wrap", wordBreak: "break-all" }}>
              {syncCmd}
            </pre>
          </div>
        )}
      </div>
    </Modal>
  );
}
