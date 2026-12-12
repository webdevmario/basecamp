package main

import (
	"os"
	"path/filepath"
	"strings"
)

// namedShell returns a launcher for /bin/bash named after a LaunchAgent's label: a symlink in
// ~/.local/libexec/launchers. macOS lists background items in System Settings (Login Items, Allow
// in the Background) under the name of the program they start, so an agent that starts /bin/bash
// directly shows as "bash". Through the symlink it shows as, say, "basecamp-jobs", and nothing
// else changes: it is the same shell, with the same file access and code signature.
//
// devkit's name-agents uses the same folder and names. If the link can't be made, it falls back
// to /bin/bash, which works the same, just unnamed.
func namedShell(home, label string) string {
	const shell = "/bin/bash"
	name := strings.TrimPrefix(strings.TrimPrefix(label, "com.webdevmario."), "com.")
	name = strings.ReplaceAll(name, ".", "-")
	if name == "" || name == "sh" || name == "bash" || name == "zsh" {
		return shell
	}
	dir := filepath.Join(home, ".local", "libexec", "launchers")
	link := filepath.Join(dir, name)
	if target, err := os.Readlink(link); err == nil {
		if target == shell {
			return link
		}
		return shell // someone else's link: leave it alone
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return shell
	}
	if err := os.Symlink(shell, link); err != nil {
		return shell
	}
	return link
}
