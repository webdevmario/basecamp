package main

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// What the Changes page needs to say what an item does, and which part of it changed.

const (
	commandSetting  = "command"
	watchUnreadable = "basecamp can't read this file"
)

// watchSetting is one setting of an item, as text with secrets masked. Hash is there when something is
// hidden, so a changed secret is noticed; it stays on the Mac and never reaches the page.
type watchSetting struct {
	Text string `json:"text,omitempty"`
	Hash string `json:"hash,omitempty"`
}

// watchEdit is one setting that differs from what was accepted.
type watchEdit struct {
	Key    string `json:"key"`
	Kind   string `json:"kind"` // added, removed, changed
	Was    string `json:"was,omitempty"`
	Now    string `json:"now,omitempty"`
	Hidden bool   `json:"hidden,omitempty"` // it changed in a part that isn't shown
}

var secretKey = regexp.MustCompile(`(?i)^(?:` + secretName + `)$`)

// plainEnv are the environment variables whose values are shown. Any other could hold a secret under
// a name the masking doesn't know.
var plainEnv = map[string]bool{"PATH": true, "HOME": true, "SHELL": true, "LANG": true, "TZ": true,
	"PORT": true, "NODE_ENV": true}

// startupSettings flattens a startup file (without its schedule) into one entry per setting.
func startupSettings(p plistAgent, keys map[string]any) map[string]watchSetting {
	command := watchSetting{Text: startupCommand(p)}
	if !slices.Equal(maskSecrets(p.ProgramArguments), p.ProgramArguments) {
		command.Hash = watchHash(p.ProgramArguments...)
	}
	out := map[string]watchSetting{commandSetting: command}
	for k, v := range keys {
		if k != "Program" && k != "ProgramArguments" {
			flattenSetting(out, k, k, v)
		}
	}
	return out
}

func flattenSetting(out map[string]watchSetting, path, name string, v any) {
	raw, _ := json.Marshal(v)
	hidden := watchSetting{Text: masked, Hash: watchHash(string(raw))}
	if secretKey.MatchString(name) {
		out[path] = hidden
		return
	}
	texts := func(list []string) {
		shown := maskSecrets(list)
		s := watchSetting{Text: strings.Join(shown, ", ")}
		if !slices.Equal(shown, list) {
			s.Hash = hidden.Hash
		}
		out[path] = s
	}
	switch v := v.(type) {
	case string:
		texts([]string{v})
	case map[string]any:
		for k, e := range v {
			if path == "EnvironmentVariables" && !plainEnv[k] {
				one, _ := json.Marshal(e)
				out[path+"."+k] = watchSetting{Text: masked, Hash: watchHash(string(one))}
				continue
			}
			flattenSetting(out, path+"."+k, k, e)
		}
	case []any:
		var list []string
		for _, e := range v {
			if s, ok := e.(string); ok {
				list = append(list, s)
			}
		}
		if len(list) == len(v) {
			texts(list)
			return
		}
		for i, e := range v {
			flattenSetting(out, fmt.Sprintf("%s.%d", path, i+1), name, e)
		}
	default:
		out[path] = watchSetting{Text: string(raw)}
	}
}

// watchEdits lists the settings that differ, the command first.
func watchEdits(was, now map[string]watchSetting) []watchEdit {
	var edits []watchEdit
	for k, n := range now {
		w, had := was[k]
		switch {
		case !had:
			edits = append(edits, watchEdit{Key: k, Kind: "added", Now: n.Text})
		case w != n:
			edits = append(edits, watchEdit{Key: k, Kind: "changed", Was: w.Text, Now: n.Text, Hidden: w.Text == n.Text})
		}
	}
	for k, w := range was {
		if _, still := now[k]; !still {
			edits = append(edits, watchEdit{Key: k, Kind: "removed", Was: w.Text})
		}
	}
	sort.Slice(edits, func(a, b int) bool {
		if (edits[a].Key == commandSetting) != (edits[b].Key == commandSetting) {
			return edits[a].Key == commandSetting
		}
		return edits[a].Key < edits[b].Key
	})
	return edits
}

// explainChange fills in what changed, or says why that can't be told.
func explainChange(c *WatchChange, was, now watchItem) {
	switch {
	case now.Detail == watchUnreadable:
		c.Note = "basecamp can't read this file any more, so it can't say what changed."
	case was.Detail == watchUnreadable:
		c.Note = "basecamp couldn't read this file before, so it can't say what changed."
	case was.Settings != nil && now.Settings != nil:
		c.Edits = watchEdits(was.Settings, now.Settings)
	case was.Detail != now.Detail:
		c.Edits = []watchEdit{{Key: commandSetting, Kind: "changed", Was: was.Detail, Now: now.Detail}}
		c.Note = "Other settings may have changed too: basecamp hadn't saved the earlier ones."
	default:
		c.Note = "Something else in it changed. basecamp hadn't saved the earlier settings, so it can't say what."
	}
}

// rememberSettings adds the settings to items accepted before basecamp kept them, while the item is
// still the one that was accepted. It says whether it added any.
func rememberSettings(snap watchSnapshot, acc watchAccepted) bool {
	added := false
	for id, was := range acc.Items {
		now, ok := snap.Items[id]
		if ok && was.Settings == nil && now.Settings != nil && was.Fingerprint == now.Fingerprint {
			acc.Items[id] = now
			added = true
		}
	}
	return added
}

// startupWhen finishes the sentence "Runs ...".
func startupWhen(p plistAgent, daemon bool) string {
	if specs, err := p.calendar(); err != nil {
		return ""
	} else if len(specs) > 0 {
		when := describeCalendar(specs)
		if when[0] >= '0' && when[0] <= '9' {
			when = "at " + when
		}
		return when
	}
	switch p.kind() {
	case "interval":
		return describeInterval(p.StartInterval)
	case "service":
		return "all the time"
	case "watch":
		return "when certain files change"
	case "at-load":
		if daemon {
			return "when the Mac starts"
		}
		return "when you log in"
	}
	return "only when something asks for it"
}

// startupRights says whose rights it runs with. Files in LaunchDaemons run as root unless they name a user.
func startupRights(dir, user string) string {
	switch {
	case strings.HasPrefix(dir, "/Library/LaunchDaemons") && (user == "" || user == "root"):
		return "The whole Mac, with full admin rights"
	case strings.HasPrefix(dir, "/Library/LaunchDaemons"):
		return "The whole Mac, as the user " + user
	case strings.HasPrefix(dir, "/Library/LaunchAgents"):
		return "Everyone who logs in to this Mac"
	}
	return "Your account"
}

var appInPath = regexp.MustCompile(`([^/]+\.app)/`)

// startupApp is the app the program sits in, if any.
func startupApp(p plistAgent) string {
	if m := appInPath.FindStringSubmatch(p.program()); m != nil {
		return m[1]
	}
	return ""
}
