package main

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
)

func scanGlobalPackages() Category {
	items := []Item{} // never null in JSON

	var warnings []string

	// npm global packages
	if commandExists("npm") {
		out, err := runOutput("npm", "list", "-g", "--depth=0", "--json")
		// npm can print useful JSON and still exit nonzero for invalid dependencies.
		packages, parseErr := npmPackages(out)
		if err != nil || parseErr != nil {
			warnings = append(warnings, "The npm package list may be incomplete.")
		}
		items = append(items, packages...)
	}

	// pip3 global packages. Skipped with pyenv (counted under Runtimes) and for Apple's
	// /usr/bin/pip3, whose packages ship with the Command Line Tools rather than being yours.
	pip3, _ := exec.LookPath("pip3")
	if pip3 != "" && pip3 != "/usr/bin/pip3" && !commandExists("pyenv") {
		out, err := runOutput("pip3", "list", "--format=freeze")
		if err != nil {
			warnings = append(warnings, "The pip package list may be incomplete.")
		}
		for _, line := range outputLines(out) {
			name, version, ok := pipPackage(line)
			if !ok {
				continue
			}

			items = append(items, Item{
				Name:   name,
				Detail: fmt.Sprintf("%s · pip", version),
				Status: "current",
			})
		}
	}

	// cargo global packages
	if commandExists("cargo") {
		out, err := runOutput("cargo", "install", "--list")
		if err != nil {
			warnings = append(warnings, "The cargo package list may be incomplete.")
		}
		for _, line := range outputLines(out) {
			// Package headings end in a colon. Indented executable names follow.
			fields := strings.Fields(line)
			if len(fields) < 2 || !strings.HasSuffix(line, ":") || !strings.HasPrefix(fields[1], "v") {
				continue
			}
			version := strings.TrimSuffix(strings.TrimPrefix(fields[1], "v"), ":")
			if version != "" {
				items = append(items, Item{Name: fields[0], Detail: version + " · cargo", Status: "current"})
			}
		}
	}

	return Category{
		Warnings: warnings,
		ID:       "globals",
		Label:    "Global packages",
		Icon:     "📦",
		Desc:     "npm, pip, and cargo global installs",
		Items:    items,
	}
}

// Read only top-level packages. npm's text output can include paths and link targets.
func npmPackages(raw string) ([]Item, error) {
	var report struct {
		Dependencies map[string]struct{ Version string }
	}
	if err := json.Unmarshal([]byte(raw), &report); err != nil {
		return nil, err
	}
	var items []Item
	for name, pkg := range report.Dependencies {
		if name == "npm" || name == "corepack" || name == "" || pkg.Version == "" {
			continue
		}
		note := checkDeprecatedNPM(name)
		status := "current"
		if note != "" {
			status = "stale"
		}
		items = append(items, Item{Name: name, Detail: pkg.Version + " · npm", Status: status, SystemNote: note})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].Name < items[j].Name })
	return items, nil
}

func pipPackage(line string) (string, string, bool) {
	name, version, ok := strings.Cut(strings.TrimSpace(line), "==")
	return name, version, ok && name != "" && version != "" && !isStdPythonPkg(name) &&
		!strings.ContainsAny(name+version, " \t@=")
}

func checkDeprecatedNPM(name string) string {
	deprecated := map[string]string{
		"create-react-app": "Deprecated upstream; use Vite or Next.js",
		"nodemon":          "tsx --watch or node --watch provides equivalent functionality",
		"tslint":           "Deprecated; use ESLint with typescript-eslint",
		"bower":            "Deprecated; use npm/yarn/pnpm directly",
		"gulp":             "Consider modern alternatives like npm scripts or Vite",
		"grunt":            "Deprecated; consider npm scripts or modern bundlers",
		"request":          "Deprecated; use node-fetch, undici, or axios",
	}
	if note, ok := deprecated[name]; ok {
		return note
	}
	return ""
}
