package main

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
)

func TestFrontMatter(t *testing.T) {
	fm := frontMatter([]byte("---\nname: pickup\ndescription: \"Say \\\"hi\\\": then go\"\n  nested: no\n---\n# body\nname: other\n"))
	if fm["name"] != "pickup" || fm["description"] != `Say "hi": then go` || fm["nested"] != "" {
		t.Fatalf("front matter = %#v", fm)
	}
	if len(frontMatter([]byte("# no fences\nname: x\n"))) != 0 {
		t.Fatal("read front matter without fences")
	}
}

func TestMarkdownBullets(t *testing.T) {
	md := "# Top\n- not this\n## Learned preferences\n\nIntro line.\n\n- One\n  continued\n- Two\n## Next\n- not this either\n"
	got := markdownBullets([]byte(md), "## Learned preferences")
	if len(got) != 2 || got[0] != "One continued" || got[1] != "Two" {
		t.Fatalf("bullets = %q", got)
	}
}

func TestLearningQueue(t *testing.T) {
	md := "| a | b |\n|---|---|\n| 1 | 2 |\n\n## Queue\n| # | Feature | Why | Status |\n|---|---|---|---|\n| 1 | **Skills** (`evals`) | base | not started |\n| 2 | Hooks | x | tried once |\n\n| Feature | Status |\n|---|---|\n| later | x |\n"
	got := learningQueue([]byte(md))
	if len(got) != 2 || got[0].Feature != "Skills (evals)" || got[0].Status != "not started" || got[1].Status != "tried once" {
		t.Fatalf("queue = %#v", got)
	}
}

func TestBackupIndex(t *testing.T) {
	sep := string(filepath.Separator)
	b := backupIndex{"/h/s/a" + sep + "x": backupSaved, "/h/s/a" + sep + "y": backupPending, "/h/s/ab" + sep + "z": backupBlocked}
	if got := b.of("/h/s/a"); got != backupPending {
		t.Fatalf("a = %s", got)
	}
	if got := b.of("/h/s/none"); got != backupNone {
		t.Fatalf("none = %s", got)
	}
}

func TestBuildClaudeReport(t *testing.T) {
	env := testEnv(t, claudeManifest)
	writeHome(t, env, ".claude/skills/pickup/SKILL.md", "---\nname: pickup\ndescription: Pick up\n---\n")
	writeHome(t, env, ".claude/skills/synced/b/morning/SKILL.md", "---\nname: morning\n---\n")
	writeHome(t, env, ".claude/hooks/guard.py", "print(1)\n")
	writeHome(t, env, ".claude/settings.json", `{"outputStyle":"Concise","hooks":{"Stop":[{"hooks":[{"type":"command","command":"python3 ~/.claude/hooks/guard.py"}]}]},"enabledPlugins":{"fd@official":true}}`)
	writeHome(t, env, ".claude/projects/-p/memory/MEMORY.md", "- x\n")
	writeHome(t, env, ".claude/projects/-p/abc.jsonl", "{}\n")
	writeHome(t, env, ".claude.json", `{"mcpServers":{"things":{"command":"uvx","args":["things-mcp"]}}}`)
	rep := buildClaudeReport(env, t.TempDir())
	if len(rep.Skills) != 2 || rep.Skills[0].Name != "pickup" || rep.Skills[0].Backup != backupPending || !rep.Skills[1].Synced {
		t.Fatalf("skills = %#v", rep.Skills)
	}
	if len(rep.Hooks) != 1 || rep.Hooks[0].Backup != backupPending {
		t.Fatalf("hooks = %#v", rep.Hooks)
	}
	if len(rep.MCPServers) != 1 || rep.MCPServers[0].Command != "uvx things-mcp" || rep.MCPServers[0].Type != "stdio" {
		t.Fatalf("mcp = %#v", rep.MCPServers)
	}
	if rep.Memory.Files != 1 || rep.Memory.Projects != 1 {
		t.Fatalf("memory = %#v", rep.Memory)
	}
	// settings, hook, skill, memory, mcp: 5 files to save, none saved yet
	if rep.Backup.Total != 5 || rep.Backup.Pending != 5 || rep.Plugins[0].Name != "fd" {
		t.Fatalf("backup = %#v plugins = %#v", rep.Backup, rep.Plugins)
	}
}

func TestDefaultSkills(t *testing.T) {
	env := testEnv(t, claudeManifest)
	for _, name := range []string{"morning", "pdf", "report", "unlisted"} {
		writeHome(t, env, ".claude/skills/synced/b/"+name+"/SKILL.md", "---\nname: "+name+"\n---\n")
	}
	check := func(manifest string, wantDefault, wantErrors int) map[string]bool {
		t.Helper()
		if manifest != "" {
			writeHome(t, env, ".claude/skills/synced/b/manifest.json", manifest)
		}
		rep := buildClaudeReport(env, t.TempDir())
		got := map[string]bool{}
		for _, s := range rep.Skills {
			if s.Default {
				got[s.Name] = true
			}
		}
		if len(rep.Skills) != 4 || len(got) != wantDefault || len(rep.Errors) != wantErrors {
			t.Fatalf("manifest %q: defaults %v, errors %q", manifest, got, rep.Errors)
		}
		return got
	}
	// Whose they are isn't known: nothing is called a default, and the page says why.
	check("", 0, 1)
	check("not json", 0, 1)
	got := check(`{"skills":[{"name":"morning","source":"anthropic-example"},{"name":"pdf","source":"anthropic"},{"name":"report","source":"plugin"}]}`, 2, 0)
	if !got["morning"] || !got["pdf"] {
		t.Fatalf("defaults = %v", got)
	}
}

func TestClaudePlugins(t *testing.T) {
	got := claudePlugins(map[string]json.RawMessage{
		"enabledPlugins": json.RawMessage(`{"tidy@tidy":["1.2.0"],"fd@official":false,"local":true}`),
		"extraKnownMarketplaces": json.RawMessage(`{"tidy":{"source":{"source":"github","repo":"someone/tidy"}},
			"unused":{"source":{"source":"url","url":"https://example.com/m"}}}`),
	})
	want := []ClaudePlugin{
		{Name: "fd", Marketplace: "official", Kind: "plugin"},
		{Name: "local", Enabled: true, Kind: "plugin"},
		{Name: "tidy", Marketplace: "tidy", Enabled: true, Kind: "plugin", Source: "someone/tidy"},
		{Name: "unused", Kind: "marketplace", Source: "https://example.com/m"},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("plugins = %#v", got)
	}
}
