package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Claude Code and the Claude desktop app: what a new Mac needs to work the same way.
// Left out on purpose: session transcripts, caches, history, and ~/.claude/skills/synced
// (claude.ai puts those skills back on its own after sign-in).

const claudeGroup = "Claude"

const claudeDesktopConfig = "Library/Application Support/Claude/claude_desktop_config.json"

var claudeManifest = []configEntry{
	{ID: "claude-settings", Label: "Claude Code settings", Group: claudeGroup, Source: ".claude/settings.json", RepoPath: "claude/settings.json"},
	{ID: "claude-md", Label: "Claude Code CLAUDE.md", Group: claudeGroup, Source: ".claude/CLAUDE.md", RepoPath: "claude/CLAUDE.md"},
	{ID: "claude-keybindings", Label: "Claude Code keybindings", Group: claudeGroup, Source: ".claude/keybindings.json", RepoPath: "claude/keybindings.json"},
	{ID: "claude-skills", Label: "Skill", Group: claudeGroup, Source: ".claude/skills", RepoPath: "claude/skills", Dir: true, Keep: always(keepClaudeSkill)},
	{ID: "claude-hooks", Label: "Hook script", Group: claudeGroup, Source: ".claude/hooks", RepoPath: "claude/hooks", Dir: true, Keep: always(keepNoBytecode)},
	{ID: "claude-scheduled", Label: "Scheduled task", Group: claudeGroup, Source: ".claude/scheduled-tasks", RepoPath: "claude/scheduled-tasks", Dir: true},
	{ID: "claude-memory", Label: "Auto memory", Group: claudeGroup, Source: ".claude/projects", RepoPath: "claude/memory", Dir: true, Keep: claudeMemoryKeep},
	{ID: "claude-mcp", Label: "Claude Code MCP servers", Group: claudeGroup, RepoPath: "claude/mcp-servers.json", Generate: genClaudeMCP,
		RestoreHint: `jq -r 'to_entries[] | "claude mcp add-json -s user \(.key) \(.value | tojson | @sh)"' claude/mcp-servers.json | bash`},
	{ID: "claude-desktop", Label: "Claude desktop app config", Group: claudeGroup, Source: claudeDesktopConfig, RepoPath: "claude/desktop/claude_desktop_config.json"},
}

// keepClaudeSkill saves your own skills, not the ones claude.ai syncs down.
func keepClaudeSkill(rel string) bool {
	return !strings.HasPrefix(rel, "synced/") && keepNoBytecode(rel)
}

func keepNoBytecode(rel string) bool {
	return !strings.Contains("/"+rel, "/__pycache__/") && !strings.HasSuffix(rel, ".pyc")
}

func always(keep func(string) bool) func(*dotEnv) func(string) bool {
	return func(*dotEnv) func(string) bool { return keep }
}

// keepClaudeMemory keeps only <project>/memory/** out of ~/.claude/projects, which
// otherwise holds every session transcript.
func keepClaudeMemory(rel string) bool {
	parts := strings.Split(rel, "/")
	return len(parts) >= 3 && parts[1] == "memory"
}

// claudeMemoryKeep also leaves out the projects named in memorySkip in
// ~/.basecamp/claude-config.json (memory that should stay on this Mac).
func claudeMemoryKeep(env *dotEnv) func(string) bool {
	cfg, _, _ := loadClaudeConfig(claudeConfigPath(env.Home))
	return func(rel string) bool {
		return keepClaudeMemory(rel) && !memorySkipped(cfg.MemorySkip, strings.SplitN(rel, "/", 2)[0])
	}
}

// memorySkipped is true when a ~/.claude/projects folder name contains any skip entry.
// Folder names are the project path with / turned into -, so "financial-insider" also
// covers that project's worktrees.
func memorySkipped(skip []string, folder string) bool {
	for _, s := range skip {
		if s = strings.TrimSpace(s); s != "" && strings.Contains(folder, s) {
			return true
		}
	}
	return false
}

func claudeConfigPath(home string) string {
	return filepath.Join(home, ".basecamp", "claude-config.json")
}

// genClaudeMCP copies the user-scope MCP servers out of ~/.claude.json. The rest of that
// file is app state (projects, counters, account) that changes every session.
func genClaudeMCP(env *dotEnv) ([]byte, error) {
	servers, err := readClaudeMCP(env.Home)
	if err != nil || len(servers) == 0 {
		return nil, err
	}
	out, err := json.MarshalIndent(servers, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// readClaudeMCP returns mcpServers from ~/.claude.json, nil when there is no file.
func readClaudeMCP(home string) (map[string]json.RawMessage, error) {
	data, err := os.ReadFile(filepath.Join(home, ".claude.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	var doc struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("~/.claude.json is not valid JSON: %v", err)
	}
	return doc.MCPServers, nil
}
