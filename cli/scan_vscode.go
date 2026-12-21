package main

import (
	"fmt"
	"regexp"
	"strings"
)

// Ignore diagnostics printed by the CLI alongside extension IDs.
var extensionLine = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.[a-zA-Z0-9_.-]+(@[a-zA-Z0-9+_.-]+)?$`)

func scanVSCode() Category {
	if !commandExists("code") {
		return Category{
			ID: "vscode", Label: "VS Code", Icon: "💎",
			Desc:     "Extensions and editor configuration",
			Warnings: []string{"Install the 'code' command from VS Code to check extensions."},
			Items:    nil,
		}
	}

	var items []Item

	// Get installed extensions
	var warnings []string
	out, err := runOutput("code", "--list-extensions", "--show-versions")
	if err != nil {
		warnings = append(warnings, "VS Code extensions could not be listed.")
	}
	for _, ext := range outputLines(out) {
		if !extensionLine.MatchString(ext) {
			continue
		}
		parts := strings.SplitN(ext, "@", 2)
		id := parts[0]
		version := ""
		if len(parts) > 1 {
			version = parts[1]
		}

		// Extract a display name from the ID
		nameParts := strings.SplitN(id, ".", 2)
		displayName := id
		if len(nameParts) > 1 {
			displayName = nameParts[1]
			// "vscode-eslint" and "svelte-vscode" read better without the "vscode"
			if trimmed := strings.TrimSuffix(strings.TrimPrefix(displayName, "vscode-"), "-vscode"); trimmed != "" {
				displayName = trimmed
			}
			// Convert kebab-case to title
			displayName = strings.ReplaceAll(displayName, "-", " ")
			displayName = strings.Title(displayName)
		}

		status := "active"
		systemNote := ""

		// Check for known deprecated/built-in extensions
		lowerID := strings.ToLower(id)
		switch {
		case strings.Contains(lowerID, "bracket-pair"):
			status = "stale"
			systemNote = "This feature is now built into VS Code natively"
		case strings.Contains(lowerID, "trailing-spaces") && isVSCodeSettingEnabled("files.trimTrailingWhitespace"):
			status = "stale"
			systemNote = "VS Code has built-in trailing whitespace trimming"
		}

		detail := id
		if version != "" {
			detail = fmt.Sprintf("%s@%s", id, version)
		}

		items = append(items, Item{
			Name:       displayName,
			Detail:     detail,
			Status:     status,
			SystemNote: systemNote,
		})
	}

	return Category{
		Warnings: warnings,
		ID:       "vscode",
		Label:    "VS Code",
		Icon:     "💎",
		Desc:     "Extensions and editor configuration",
		Items:    items,
	}
}

// isVSCodeSettingEnabled checks if a VS Code setting is true in user settings
func isVSCodeSettingEnabled(key string) bool {
	settingsPath := "~/Library/Application Support/Code/User/settings.json"
	lines := readFileLines(settingsPath)
	content := strings.Join(lines, "\n")
	return strings.Contains(content, fmt.Sprintf(`"%s": true`, key))
}
