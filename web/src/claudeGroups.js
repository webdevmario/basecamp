// What the Claude page lists: the report from `GET /api/claude` turned into groups of plain items.

/** The groups, in page order. `optional` ones only show when they have something in them. */
export const CLAUDE_GROUPS = [
  { id: "skills", title: "Skills", about: "Things Claude knows how to do" },
  { id: "hooks", title: "Hooks", about: "Scripts that run by themselves at set moments" },
  { id: "tasks", title: "Scheduled tasks", about: "Work Claude does on a schedule" },
  { id: "mcp", title: "MCP servers", about: "Apps and data Claude can use" },
  { id: "plugins", title: "Plugins", about: "Add-ons for Claude Code" },
  { id: "preferences", title: "Learned preferences", about: "What Claude has learned from your corrections" },
  { id: "settings", title: "Settings", about: "How Claude Code is set up" },
  { id: "learning", title: "Learning queue", about: "Claude features to try", optional: true },
  { id: "links", title: "Links", about: "Pages you keep at hand", optional: true },
];

export const claudeGroup = (id) => CLAUDE_GROUPS.find((g) => g.id === id);

/** The first sentence, without its full stop. Descriptions go on to tell Claude when to use the skill. */
export function firstSentence(text) {
  const all = (text || "").trim();
  const m = all.match(/^.*?[.!?](?=\s+["'(]?[A-Z]|$)/s);
  return (m ? m[0] : all).replace(/\.$/, "");
}

/** The script a hook runs, or the program when it isn't a script file. */
export function hookName(command) {
  const file = command.match(/([\w.-]+\.(?:py|sh|js|mjs|ts|rb))\b/);
  if (file) return file[1];
  const inner = command.replace(/^\S*sh\s+-\w*c\s+/, "").replace(/^["']/, "");
  return inner.split(/\s/)[0].split("/").pop() || command;
}

const MOMENTS = {
  SessionStart: "When a session starts",
  SessionEnd: "When a session ends",
  UserPromptSubmit: "When you send a message",
  Stop: "When Claude finishes",
  SubagentStop: "When a subagent finishes",
  Notification: "When Claude sends a notification",
  PreCompact: "Before a long conversation is shortened",
};

/** When a hook runs, in words. An event this doesn't know keeps its own name. */
export function hookMoment({ event, matcher }) {
  const tool =
    matcher === "Bash" ? "runs a command" : `uses ${matcher && matcher !== "*" ? matcher : "a tool"}`;
  if (event === "PreToolUse") return `Before Claude ${tool}`;
  if (event === "PostToolUse") return `After Claude ${tool}`;
  return (MOMENTS[event] || event) + (matcher ? ` (${matcher})` : "");
}

const WORST = ["blocked", "none", "pending", "saved"];
const worst = (a, b) => (WORST.indexOf(a) <= WORST.indexOf(b) ? a : b);

/** One row per server: the same one set up in two apps is still one server. */
export function mergeServers(servers) {
  const byKey = new Map();
  for (const m of servers || []) {
    const key = `${m.name}\n${m.command}`;
    const seen = byKey.get(key);
    if (seen) {
      seen.apps.push(m.app);
      seen.backup = worst(seen.backup, m.backup);
    } else byKey.set(key, { ...m, key, apps: [m.app] });
  }
  return [...byKey.values()];
}

const skill = (s) => ({
  key: s.path,
  name: s.name,
  line: firstSentence(s.description) || "No description",
  text: s.description,
  path: s.path,
  files: s.files,
  modified: s.modified,
  synced: s.synced,
  backup: s.backup,
  opens: true,
});

/** Every group's items by group id. `defaults` are the skills that come with Claude. */
export function claudeItems(data) {
  const skills = data.skills || [];
  return {
    // Made or added by the user, wherever they are kept
    skills: skills
      .filter((s) => !s.default)
      .sort((a, b) => a.name.localeCompare(b.name))
      .map(skill),
    defaults: skills.filter((s) => s.default).map(skill),
    hooks: (data.hooks || []).map((h, i) => ({
      key: String(i),
      name: hookName(h.command),
      line: hookMoment(h),
      command: h.command,
      backup: h.backup,
      opens: true,
    })),
    tasks: (data.scheduledTasks || []).map(skill),
    mcp: mergeServers(data.mcpServers).map((m) => ({
      key: m.key,
      name: m.name,
      line: `In ${m.apps.join(" and ")}`,
      command: m.command,
      backup: m.backup,
      opens: true,
    })),
    plugins: (data.plugins || []).map((p) => ({
      key: p.kind + p.name + (p.marketplace || ""),
      name: p.name,
      line:
        p.kind === "marketplace"
          ? `Marketplace, no plugins from it${p.source ? ` · ${p.source}` : ""}`
          : p.source || p.marketplace
            ? `From ${p.source || p.marketplace}`
            : "",
      unused: p.kind === "marketplace",
      off: p.kind === "plugin" && !p.enabled,
    })),
    preferences: (data.preferences || []).map((p) => ({ key: p, name: p })),
    settings: (data.settings || []).map((s) => ({ key: s.label, name: s.label, line: s.value })),
    learning: (data.learning || []).map((l) => ({ key: l.feature, name: l.feature, line: l.status })),
    links: (data.links || []).map((l) => ({ key: l.url, name: l.label, url: l.url })),
  };
}
