// Words and differences for the Changes page: what an item does, and which part of it changed.

const SETTINGS = {
  command: "Command",
  StandardOutPath: "Log file",
  StandardErrorPath: "Error log file",
  RunAtLoad: "Start at login",
  KeepAlive: "Keep running",
  WorkingDirectory: "Working folder",
  UserName: "User it runs as",
  Disabled: "Turned off",
  WatchPaths: "Files that start it",
  AssociatedBundleIdentifiers: "App it belongs to",
  Label: "Label",
};

export function settingName(key, group) {
  if (group === "profile") return `Settings for ${key}`;
  if (key.startsWith("EnvironmentVariables."))
    return `Environment variable ${key.slice("EnvironmentVariables.".length)}`;
  return SETTINGS[key] || key;
}

/** "Log file changed" */
export const editTitle = (e, group) => `${settingName(e.key, group)} ${e.kind}`;

export const settingText = (text) => ({ true: "Yes", false: "No" })[text] || text || "";

export function changeTitle(c) {
  if (c.kind === "off") return "Turned off";
  const what = c.group === "profile" ? "configuration profile" : "startup item";
  return `${c.kind === "new" ? "New" : "Changed"} ${what}`;
}

/** What was accepted, in one line, for the history. */
export function changeSummary(c) {
  const edits = c.edits || [];
  if (c.kind !== "changed" || !edits.length) return changeTitle(c);
  if (edits.length > 2) return `${edits.length} settings changed`;
  return edits.map((e) => editTitle(e, c.group)).join(", ");
}

/** Read out after an accept. */
export function acceptedText(list) {
  if (list.length > 1) return `Accepted ${list.length} changes.`;
  return list[0].kind === "off" ? `${list[0].name} stays off.` : `Accepted ${list[0].name}.`;
}

/** What a startup item does, as short sentences. */
export function itemFacts(c) {
  return [
    c.when && `Runs ${c.when}.`,
    c.app && `Opens something in ${c.app}.`,
    c.rights?.includes("full admin rights") && "Has full admin rights.",
  ]
    .filter(Boolean)
    .join(" ");
}

const tokens = (s) => s.match(/\s+|[/:;=&"',]|[^\s/:;=&"',]+/g) || [];
const MAX_CELLS = 1_000_000;

/** Pairs [kind, text] with kind same, was or now: the longest run of words both sides share stays. */
function compare(a, b) {
  let start = 0;
  while (start < a.length && start < b.length && a[start] === b[start]) start++;
  let end = 0;
  while (end < a.length - start && end < b.length - start && a.at(-1 - end) === b.at(-1 - end)) end++;
  const x = a.slice(start, a.length - end);
  const y = b.slice(start, b.length - end);
  const out = a.slice(0, start).map((t) => ["same", t]);
  if (x.length * y.length > MAX_CELLS) {
    out.push(["was", x.join("")], ["now", y.join("")]);
  } else {
    const w = y.length + 1;
    const len = new Uint32Array((x.length + 1) * w);
    for (let i = x.length - 1; i >= 0; i--)
      for (let j = y.length - 1; j >= 0; j--)
        len[i * w + j] =
          x[i] === y[j] ? len[(i + 1) * w + j + 1] + 1 : Math.max(len[(i + 1) * w + j], len[i * w + j + 1]);
    let i = 0;
    let j = 0;
    while (i < x.length || j < y.length) {
      if (i < x.length && j < y.length && x[i] === y[j]) {
        out.push(["same", x[i]]);
        i++;
        j++;
      } else if (j >= y.length || (i < x.length && len[(i + 1) * w + j] >= len[i * w + j + 1])) {
        out.push(["was", x[i++]]);
      } else {
        out.push(["now", y[j++]]);
      }
    }
  }
  return out.concat(a.slice(a.length - end).map((t) => ["same", t]));
}

/**
 * The two sides of a change, each a list of {text, changed}. Separators alone between two changed
 * words count as changed, so a new path is one highlight and not five.
 */
export function wordDiff(was, now) {
  const runs = [];
  for (const [kind, text] of compare(tokens(was), tokens(now))) {
    const same = kind === "same";
    let last = runs.at(-1);
    if (!last || last.same !== same) runs.push((last = { same, was: "", now: "" }));
    if (kind !== "now") last.was += text;
    if (kind !== "was") last.now += text;
  }
  const merged = [];
  for (const [i, r] of runs.entries()) {
    const inside = i > 0 && i < runs.length - 1;
    const same = r.same && !(inside && !/[^\s/:;=&"',]/.test(r.was));
    const last = merged.at(-1);
    if (last && last.same === same) {
      last.was += r.was;
      last.now += r.now;
    } else merged.push({ ...r, same });
  }
  const side = (k) => merged.filter((r) => r[k]).map((r) => ({ text: r[k], changed: !r.same }));
  return { was: side("was"), now: side("now") };
}

const KEEP = 28;

/** Cuts long stretches that didn't change, keeping what's next to a change. */
export function shorten(parts) {
  return parts.map((p, i) => {
    if (p.changed || p.text.length <= KEEP * 2 + 10) return p;
    const head = i > 0 ? p.text.slice(0, KEEP) : "";
    const tail = i < parts.length - 1 ? p.text.slice(-KEEP) : "";
    return { ...p, text: head || tail ? `${head}…${tail}` : p.text };
  });
}
