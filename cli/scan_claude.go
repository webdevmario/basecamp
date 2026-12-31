package main

// Claude: what this Mac's Claude Code and Claude desktop app are set up with (skills, hooks,
// plugins, MCP servers, scheduled tasks, settings, learned preferences, auto memory), and
// whether each piece is in the dotfiles backup. Read-only.
//
// Optional ~/.basecamp/claude-config.json adds your own links and a learning queue:
//
//	{ "learningQueue": "~/notes/claude-queue.md", "links": [{ "label": "AI news", "url": "https://..." }],
//	  "memorySkip": ["private-project"] }
//
// memorySkip keeps those projects' auto memory out of the backup (see claudeMemoryKeep).
// The learning queue is the first markdown table in that file with "Feature" and "Status" columns.

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type ClaudeReport struct {
	GeneratedAt string           `json:"generatedAt"`
	ConfigPath  string           `json:"configPath"`
	Configured  bool             `json:"configured"`
	Backup      ClaudeBackup     `json:"backup"`
	Skills      []ClaudeSkill    `json:"skills"`
	Hooks       []ClaudeHook     `json:"hooks"`
	Plugins     []ClaudePlugin   `json:"plugins"`
	MCPServers  []ClaudeMCP      `json:"mcpServers"`
	Scheduled   []ClaudeSkill    `json:"scheduledTasks"`
	Settings    []ClaudeSetting  `json:"settings"`
	Preferences []string         `json:"preferences"`
	Memory      ClaudeMemory     `json:"memory"`
	Learning    []ClaudeLearning `json:"learning,omitempty"`
	Links       []ClaudeLink     `json:"links,omitempty"`
	Errors      []string         `json:"errors,omitempty"`
}

// ClaudeBackup counts the Claude files in the dotfiles backup by status.
type ClaudeBackup struct {
	RepoReady bool `json:"repoReady"` // the dotfiles repo exists
	Saved     int  `json:"saved"`
	Pending   int  `json:"pending"` // new or changed: the next save takes them
	Blocked   int  `json:"blocked"` // look like they hold a secret: never saved
	Total     int  `json:"total"`
}

type ClaudeSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Path        string `json:"path"`
	Files       int    `json:"files"`
	Modified    string `json:"modified,omitempty"`
	Synced      bool   `json:"synced,omitempty"`  // from claude.ai, restored by signing in
	Default     bool   `json:"default,omitempty"` // one of Anthropic's, not something the user added
	Backup      string `json:"backup"`
}

type ClaudeHook struct {
	Event   string `json:"event"`
	Matcher string `json:"matcher,omitempty"`
	Command string `json:"command"`
	Backup  string `json:"backup"` // settings.json and, when the command runs a file in ~/.claude/hooks, that file
}

type ClaudePlugin struct {
	Name        string `json:"name"`
	Marketplace string `json:"marketplace,omitempty"`
	Enabled     bool   `json:"enabled"`
	Kind        string `json:"kind"`             // plugin, or a marketplace no plugin uses
	Source      string `json:"source,omitempty"` // the marketplace's repo, address or folder
}

type ClaudeMCP struct {
	Name    string `json:"name"`
	App     string `json:"app"` // Claude Code or Claude desktop
	Type    string `json:"type,omitempty"`
	Command string `json:"command"`
	Backup  string `json:"backup"`
}

type ClaudeSetting struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

type ClaudeMemory struct {
	Projects int    `json:"projects"`
	Files    int    `json:"files"`
	Backup   string `json:"backup"`
	// Left out of the backup by memorySkip.
	SkippedProjects int `json:"skippedProjects,omitempty"`
	SkippedFiles    int `json:"skippedFiles,omitempty"`
}

type ClaudeLearning struct {
	Feature string `json:"feature"`
	Status  string `json:"status"`
}

type ClaudeLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type ClaudeConfig struct {
	LearningQueue string       `json:"learningQueue,omitempty"`
	MemorySkip    []string     `json:"memorySkip,omitempty"` // project folders whose auto memory stays off the backup
	Links         []ClaudeLink `json:"links,omitempty"`
}

// Backup states shown per item, worst first.
const (
	backupBlocked = "blocked" // a file looks like it holds a secret
	backupPending = "pending" // new or changed since the last save
	backupSaved   = "saved"
	backupNone    = "none" // not part of the backup
)

// backupIndex maps a file on the Mac to its dotfiles status.
type backupIndex map[string]string

// of folds every file at or under path into one state.
func (b backupIndex) of(paths ...string) string {
	rank := map[string]int{backupBlocked: 3, backupPending: 2, backupSaved: 1}
	out := ""
	for _, p := range paths {
		for src, st := range b {
			if src == p || strings.HasPrefix(src, p+string(filepath.Separator)) {
				if rank[st] > rank[out] {
					out = st
				}
			}
		}
	}
	if out == "" {
		return backupNone
	}
	return out
}

func claudeBackupState(status string) string {
	switch status {
	case statusSynced:
		return backupSaved
	case statusNew, statusChanged:
		return backupPending
	case statusBlocked, statusError:
		return backupBlocked
	}
	return "" // missing: gone from the Mac
}

func buildClaudeReport(env *dotEnv, dataDir string) ClaudeReport {
	home := env.Home
	claudeDir := filepath.Join(home, ".claude")
	rep := ClaudeReport{
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
		ConfigPath:  env.display(filepath.Join(dataDir, "claude-config.json")),
	}

	// Backup: the Claude part of the dotfiles manifest, read the same way the Configs tab does.
	var manifest []configEntry
	for _, e := range env.Manifest {
		if e.Group == claudeGroup {
			manifest = append(manifest, e)
		}
	}
	sub := *env
	sub.Manifest = manifest
	idx := backupIndex{}
	mcpBackup, desktopBackup := backupNone, backupNone
	rep.Backup.RepoReady = isGitRepo(env.RepoDir)
	for _, f := range collectConfigs(&sub) {
		st := claudeBackupState(f.Status)
		if st == "" {
			continue
		}
		rep.Backup.Total++
		switch st {
		case backupSaved:
			rep.Backup.Saved++
		case backupPending:
			rep.Backup.Pending++
		case backupBlocked:
			rep.Backup.Blocked++
		}
		switch {
		case f.EntryID == "claude-mcp":
			mcpBackup = st
		case f.absSource != "":
			idx[f.absSource] = st
		}
	}
	desktopBackup = idx.of(filepath.Join(home, claudeDesktopConfig))

	// Skills: the ones in the folder, then the ones claude.ai syncs down (Anthropic's and the user's own).
	skillsDir := filepath.Join(claudeDir, "skills")
	for _, dir := range subdirs(skillsDir) {
		if filepath.Base(dir) == "synced" {
			continue
		}
		if s, ok := readSkill(env, dir); ok {
			s.Backup = idx.of(dir)
			rep.Skills = append(rep.Skills, s)
		}
	}
	for _, bucket := range subdirs(filepath.Join(skillsDir, "synced")) {
		dirs := subdirs(bucket)
		defaults, err := defaultSkills(bucket)
		if err != nil && len(dirs) > 0 {
			rep.Errors = append(rep.Errors, "claude.ai's list of skills couldn't be read, so Claude's default skills are shown with the custom ones")
		}
		for _, dir := range dirs {
			if s, ok := readSkill(env, dir); ok {
				s.Synced = true
				s.Default = defaults[filepath.Base(dir)]
				s.Backup = backupNone
				rep.Skills = append(rep.Skills, s)
			}
		}
	}

	// Scheduled tasks are skills with a schedule kept by the app.
	for _, dir := range subdirs(filepath.Join(claudeDir, "scheduled-tasks")) {
		if s, ok := readSkill(env, dir); ok {
			s.Backup = idx.of(dir)
			rep.Scheduled = append(rep.Scheduled, s)
		}
	}

	settingsPath := filepath.Join(claudeDir, "settings.json")
	var settings map[string]json.RawMessage
	if data, err := os.ReadFile(settingsPath); err == nil {
		if err := json.Unmarshal(data, &settings); err != nil {
			rep.Errors = append(rep.Errors, "~/.claude/settings.json is not valid JSON: "+err.Error())
		}
	}
	rep.Hooks = claudeHooks(settings, func(cmd string) string {
		paths := []string{settingsPath}
		hooksDir := filepath.Join(claudeDir, "hooks")
		for _, field := range strings.Fields(cmd) {
			p := expandHomeIn(home, strings.Trim(field, `"'`))
			if strings.HasPrefix(p, hooksDir+string(filepath.Separator)) {
				paths = append(paths, p)
			}
		}
		return idx.of(paths...)
	})
	rep.Plugins = claudePlugins(settings)
	rep.Settings = claudeSettings(settings)

	if servers, err := readClaudeMCP(home); err != nil {
		rep.Errors = append(rep.Errors, err.Error())
	} else {
		rep.MCPServers = append(rep.MCPServers, mcpList(env, servers, "Claude Code", mcpBackup)...)
	}
	if data, err := os.ReadFile(filepath.Join(home, claudeDesktopConfig)); err == nil {
		var doc struct {
			MCPServers map[string]json.RawMessage `json:"mcpServers"`
		}
		if json.Unmarshal(data, &doc) == nil {
			rep.MCPServers = append(rep.MCPServers, mcpList(env, doc.MCPServers, "Claude desktop", desktopBackup)...)
		}
	}

	if data, err := os.ReadFile(filepath.Join(claudeDir, "CLAUDE.md")); err == nil {
		rep.Preferences = markdownBullets(data, "## Learned preferences")
	}

	cfg, ok, err := loadClaudeConfig(filepath.Join(dataDir, "claude-config.json"))

	projectsDir := filepath.Join(claudeDir, "projects")
	for _, dir := range subdirs(projectsDir) {
		n := 0
		walkFiles(filepath.Join(dir, "memory"), func(string) { n++ })
		switch {
		case n == 0:
		case memorySkipped(cfg.MemorySkip, filepath.Base(dir)):
			rep.Memory.SkippedProjects++
			rep.Memory.SkippedFiles += n
		default:
			rep.Memory.Projects++
			rep.Memory.Files += n
		}
	}
	rep.Memory.Backup = idx.of(projectsDir)

	rep.Configured = ok
	if err != nil {
		rep.Errors = append(rep.Errors, err.Error())
	}
	rep.Links = cfg.Links
	if cfg.LearningQueue != "" {
		data, err := os.ReadFile(expandHomeIn(home, cfg.LearningQueue))
		if err != nil {
			rep.Errors = append(rep.Errors, "learning queue: "+describeReadErr(err))
		} else {
			rep.Learning = learningQueue(data)
		}
	}
	return rep
}

func loadClaudeConfig(path string) (ClaudeConfig, bool, error) {
	var cfg ClaudeConfig
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return cfg, false, nil
		}
		return cfg, false, err
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, true, fmt.Errorf("%s is not valid JSON: %v", filepath.Base(path), err)
	}
	return cfg, true, nil
}

func subdirs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasPrefix(e.Name(), ".") {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

// defaultSkills names the synced skills that are Anthropic's, from the manifest claude.ai keeps beside them.
func defaultSkills(bucket string) (map[string]bool, error) {
	data, err := os.ReadFile(filepath.Join(bucket, "manifest.json"))
	if err != nil {
		return nil, err
	}
	var manifest struct {
		Skills []struct {
			Name   string `json:"name"`
			Source string `json:"source"` // "anthropic", "anthropic-example", "plugin" ...
		} `json:"skills"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		return nil, err
	}
	defaults := map[string]bool{}
	for _, s := range manifest.Skills {
		if strings.HasPrefix(s.Source, "anthropic") {
			defaults[s.Name] = true
		}
	}
	return defaults, nil
}

// readSkill reads a folder holding SKILL.md: its front matter name and description,
// its file count and the newest change in it.
func readSkill(env *dotEnv, dir string) (ClaudeSkill, bool) {
	data, err := os.ReadFile(filepath.Join(dir, "SKILL.md"))
	if err != nil {
		return ClaudeSkill{}, false
	}
	fm := frontMatter(data)
	s := ClaudeSkill{Name: fm["name"], Description: fm["description"], Path: env.display(dir)}
	if s.Name == "" {
		s.Name = filepath.Base(dir)
	}
	var newest time.Time
	walkFiles(dir, func(rel string) {
		if !keepNoBytecode(filepath.ToSlash(rel)) {
			return
		}
		s.Files++
		if info, err := os.Stat(filepath.Join(dir, rel)); err == nil && info.ModTime().After(newest) {
			newest = info.ModTime()
		}
	})
	if !newest.IsZero() {
		s.Modified = newest.UTC().Format(time.RFC3339)
	}
	return s, true
}

// frontMatter reads the simple key: value lines between the leading --- fences.
func frontMatter(data []byte) map[string]string {
	out := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	if !sc.Scan() || strings.TrimSpace(sc.Text()) != "---" {
		return out
	}
	for sc.Scan() {
		line := sc.Text()
		if strings.TrimSpace(line) == "---" {
			break
		}
		k, v, ok := strings.Cut(line, ":")
		if !ok || strings.HasPrefix(line, " ") {
			continue
		}
		v = strings.TrimSpace(v)
		if len(v) >= 2 && (v[0] == '"' || v[0] == '\'') && v[len(v)-1] == v[0] {
			if v[0] == '"' {
				var s string
				if json.Unmarshal([]byte(v), &s) == nil {
					v = s
				} else {
					v = v[1 : len(v)-1]
				}
			} else {
				v = v[1 : len(v)-1]
			}
		}
		out[strings.TrimSpace(k)] = v
	}
	return out
}

func claudeHooks(settings map[string]json.RawMessage, backup func(cmd string) string) []ClaudeHook {
	var hooks map[string][]struct {
		Matcher string `json:"matcher"`
		Hooks   []struct {
			Type    string `json:"type"`
			Command string `json:"command"`
		} `json:"hooks"`
	}
	if raw, ok := settings["hooks"]; !ok || json.Unmarshal(raw, &hooks) != nil {
		return nil
	}
	events := make([]string, 0, len(hooks))
	for ev := range hooks {
		events = append(events, ev)
	}
	sort.Strings(events)
	var out []ClaudeHook
	for _, ev := range events {
		for _, group := range hooks[ev] {
			for _, h := range group.Hooks {
				cmd := h.Command
				if cmd == "" {
					cmd = h.Type
				}
				out = append(out, ClaudeHook{Event: ev, Matcher: group.Matcher, Command: cmd, Backup: backup(cmd)})
			}
		}
	}
	return out
}

// claudePlugins lists each plugin with where it comes from. A marketplace is only listed when no plugin uses it:
// one is often named like its plugin, and then reads as the same plugin twice.
func claudePlugins(settings map[string]json.RawMessage) []ClaudePlugin {
	var markets map[string]struct {
		Source map[string]string `json:"source"`
	}
	sources := map[string]string{}
	if raw, ok := settings["extraKnownMarketplaces"]; ok && json.Unmarshal(raw, &markets) == nil {
		for name, m := range markets {
			sources[name] = cmp.Or(m.Source["repo"], m.Source["url"], m.Source["path"])
		}
	}
	var out []ClaudePlugin
	var enabled map[string]json.RawMessage // true, false, or a list of allowed versions
	if raw, ok := settings["enabledPlugins"]; ok && json.Unmarshal(raw, &enabled) == nil {
		used := map[string]bool{}
		for id, on := range enabled {
			name, market, _ := strings.Cut(id, "@")
			used[market] = true
			out = append(out, ClaudePlugin{Name: name, Marketplace: market, Enabled: string(on) != "false", Kind: "plugin", Source: sources[market]})
		}
		for market := range used {
			delete(sources, market)
		}
	}
	for name, src := range sources {
		out = append(out, ClaudePlugin{Name: name, Kind: "marketplace", Source: src})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind == "plugin"
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// claudeSettings picks the settings worth seeing at a glance; the rest is in the file.
func claudeSettings(settings map[string]json.RawMessage) []ClaudeSetting {
	var out []ClaudeSetting
	str := func(key, label string) {
		var v string
		if raw, ok := settings[key]; ok && json.Unmarshal(raw, &v) == nil && v != "" {
			out = append(out, ClaudeSetting{label, v})
		}
	}
	str("model", "Model")
	str("outputStyle", "Output style")
	str("theme", "Theme")
	var perms struct {
		DefaultMode string   `json:"defaultMode"`
		Allow       []string `json:"allow"`
		Ask         []string `json:"ask"`
		Deny        []string `json:"deny"`
	}
	if raw, ok := settings["permissions"]; ok && json.Unmarshal(raw, &perms) == nil {
		if perms.DefaultMode != "" {
			out = append(out, ClaudeSetting{"Permission mode", perms.DefaultMode})
		}
		out = append(out, ClaudeSetting{"Permission rules", fmt.Sprintf("%d allow, %d ask, %d deny", len(perms.Allow), len(perms.Ask), len(perms.Deny))})
	}
	if _, ok := settings["autoMode"]; ok {
		out = append(out, ClaudeSetting{"Auto mode", "set up"})
	}
	var attr map[string]any
	if raw, ok := settings["attribution"]; ok && json.Unmarshal(raw, &attr) == nil {
		if c, ok := attr["commit"].(string); ok && c == "" {
			out = append(out, ClaudeSetting{"Commit attribution", "off"})
		}
	}
	return out
}

func mcpList(env *dotEnv, servers map[string]json.RawMessage, app, backup string) []ClaudeMCP {
	names := make([]string, 0, len(servers))
	for n := range servers {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []ClaudeMCP
	for _, n := range names {
		var s struct {
			Type    string   `json:"type"`
			Command string   `json:"command"`
			Args    []string `json:"args"`
			URL     string   `json:"url"`
		}
		json.Unmarshal(servers[n], &s)
		cmd := s.URL
		if s.Command != "" {
			cmd = strings.TrimSpace(env.display(s.Command) + " " + strings.Join(s.Args, " "))
		}
		if s.Type == "" {
			s.Type = map[bool]string{true: "http", false: "stdio"}[s.URL != ""]
		}
		out = append(out, ClaudeMCP{Name: n, App: app, Type: s.Type, Command: cmd, Backup: backup})
	}
	return out
}

// markdownBullets returns the top-level "- " items under heading, up to the next heading.
func markdownBullets(data []byte, heading string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "#") {
			in = strings.TrimSpace(line) == heading
			continue
		}
		if !in {
			continue
		}
		if item, ok := strings.CutPrefix(line, "- "); ok {
			out = append(out, strings.TrimSpace(item))
		} else if len(out) > 0 && strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "" {
			out[len(out)-1] += " " + strings.TrimSpace(line)
		}
	}
	return out
}

// learningQueue reads the first markdown table with Feature and Status columns.
func learningQueue(data []byte) []ClaudeLearning {
	var out []ClaudeLearning
	featureCol, statusCol := -1, -1
	cells := func(line string) []string {
		parts := strings.Split(strings.Trim(strings.TrimSpace(line), "|"), "|")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		return parts
	}
	for _, line := range strings.Split(string(data), "\n") {
		t := strings.TrimSpace(line)
		if !strings.HasPrefix(t, "|") {
			if featureCol >= 0 && len(out) > 0 {
				break // the table ended
			}
			featureCol, statusCol = -1, -1
			continue
		}
		c := cells(t)
		if featureCol < 0 {
			for i, h := range c {
				switch strings.ToLower(h) {
				case "feature":
					featureCol = i
				case "status":
					statusCol = i
				}
			}
			if statusCol < 0 {
				featureCol = -1
			}
			continue
		}
		if strings.Trim(t, "|-: ") == "" || featureCol >= len(c) || statusCol >= len(c) {
			continue // the --- row
		}
		feature := strings.ReplaceAll(strings.ReplaceAll(c[featureCol], "**", ""), "`", "")
		out = append(out, ClaudeLearning{Feature: feature, Status: c[statusCol]})
	}
	return out
}

func registerClaudeRoutes(mux *http.ServeMux, dataDir string) {
	var mu sync.Mutex
	mux.HandleFunc("GET /api/claude", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		rep := buildClaudeReport(defaultDotEnv(), dataDir)
		mu.Unlock()
		dotWriteJSON(w, http.StatusOK, rep)
	})
}

func runClaude(args []string) {
	fs := flag.NewFlagSet("claude", flag.ExitOnError)
	pretty := fs.Bool("pretty", false, "Pretty-print JSON")
	data := fs.String("data", defaultDataDir(), "Directory holding claude-config.json")
	fs.Parse(args)
	rep := buildClaudeReport(defaultDotEnv(), *data)
	enc := json.NewEncoder(os.Stdout)
	if *pretty {
		enc.SetIndent("", "  ")
	}
	enc.Encode(rep)
}
