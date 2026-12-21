package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func scanServices() Category {
	var items []Item
	var warnings []string

	// Homebrew services
	if commandExists("brew") {
		out, err := runOutput("brew", "services", "list")
		if err != nil {
			warnings = append(warnings, "Homebrew services could not be checked.")
		}
		for _, line := range outputLines(out) {
			if item, ok := brewService(line); ok {
				items = append(items, item)
			}
		}
	}

	// One login item per line, including app names that contain commas.
	loginItems, err := runOutput("osascript", "-e", `set AppleScript's text item delimiters to linefeed
tell application "System Events" to set apps to name of every login item
return apps as text`)
	if err != nil {
		warnings = append(warnings, "Login items could not be read. Check Automation access to System Events and run the scan again.")
	}
	for _, app := range outputLines(loginItems) {
		items = append(items, Item{Name: app, Detail: "Login item", Status: "configured"})
	}

	// User Launch Agents
	home, _ := os.UserHomeDir()
	agentDir := filepath.Join(home, "Library", "LaunchAgents")
	agents, err := os.ReadDir(agentDir)
	if err != nil && !os.IsNotExist(err) {
		warnings = append(warnings, "The LaunchAgents folder could not be read.")
	}
	for _, entry := range agents {
		name := entry.Name()
		if entry.IsDir() || !strings.HasSuffix(name, ".plist") || strings.HasPrefix(name, ".") {
			continue
		}

		label := strings.TrimSuffix(name, ".plist")
		if data, err := readPlistJSON(filepath.Join(agentDir, name)); err == nil {
			if p, err := parsePlistJSON(data); err == nil && p.Label != "" {
				label = p.Label
			}
		}
		out := run("launchctl", "print", fmt.Sprintf("gui/%d/%s", os.Getuid(), label))
		items = append(items, Item{
			Name:       label,
			Detail:     "Launch Agent",
			Status:     agentStatus(parseLaunchctlPrint(out)),
			SystemNote: fmt.Sprintf("~/%s", filepath.Join("Library", "LaunchAgents", name)),
		})
	}

	return Category{
		Warnings: warnings,
		ID:       "services",
		Label:    "Services",
		Icon:     "🟢",
		Desc:     "Background services and login items",
		Items:    items,
	}
}

// A loaded agent can spend most of its life waiting for its next scheduled run.
func agentStatus(info launchdInfo) string {
	switch {
	case !info.Loaded:
		return "unloaded"
	case info.State == "running" || info.PID > 0:
		return "running"
	default:
		return "loaded"
	}
}

func brewService(line string) (Item, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] == "Name" {
		return Item{}, false
	}
	item := Item{Name: fields[0], Detail: "Homebrew service"}
	switch fields[1] {
	case "started":
		item.Status = "running"
	case "stopped", "none":
		item.Status = "stopped"
	case "error":
		item.Status = "failed"
		item.SystemNote = "Check the service log and run brew services list."
	case "unknown", "scheduled":
		item.Status = fields[1]
	default:
		return Item{}, false
	}
	if port := guessServicePort(item.Name); port > 0 {
		item.Detail += fmt.Sprintf(" · default port %d", port)
	}
	return item, true
}

func guessServicePort(name string) int {
	portMap := map[string]int{
		"postgresql":    5432,
		"postgresql@14": 5432,
		"postgresql@15": 5432,
		"postgresql@16": 5432,
		"postgresql@17": 5432,
		"mysql":         3306,
		"mysql@8.0":     3306,
		"redis":         6379,
		"memcached":     11211,
		"mongodb":       27017,
		"nginx":         80,
		"httpd":         8080,
		"dnsmasq":       53,
		"rabbitmq":      5672,
		"minio":         9000,
		"elasticsearch": 9200,
	}

	for key, port := range portMap {
		if strings.Contains(strings.ToLower(name), key) {
			return port
		}
	}
	return 0
}
