package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
)

// The Mac watch notices three kinds of change since the last time the user accepted what was there:
// a new or edited startup file, a new or edited configuration profile, and a built-in protection
// that was on and is now off. It runs at the start of `basecamp jobs` (every 15 minutes), changes
// nothing on the Mac, and doesn't look for malware.
//
// Two files, one writer each, so the check and the server never overwrite each other:
//
//	watch.json           what the last check saw (the check writes it)
//	watch-accepted.json  what the user accepted (the server writes it; the very first check starts it)

const (
	watchStartup = "startup"
	watchProfile = "profile"
	watchProtect = "protection"
)

// watchItem is a startup file or a configuration profile. Fingerprint changes when what it does changes.
// Stamp identifies a startup file's exact contents, so one that can't be parsed for a moment isn't a change.
type watchItem struct {
	Group       string `json:"group"`
	Name        string `json:"name"`
	Place       string `json:"place,omitempty"`
	Detail      string `json:"detail,omitempty"`
	Fingerprint string `json:"fingerprint"`
	Stamp       string `json:"stamp,omitempty"`
	App         string `json:"app,omitempty"`
	When        string `json:"when,omitempty"`
	Rights      string `json:"rights,omitempty"`

	Settings map[string]watchSetting `json:"settings,omitempty"`
}

type watchProtection struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Status string `json:"status"`          // on, off, unknown
	Known  string `json:"known,omitempty"` // the last status that wasn't unknown
	LastOn string `json:"lastOn,omitempty"`
}

type watchSnapshot struct {
	CheckedAt   string               `json:"checkedAt"`
	Items       map[string]watchItem `json:"items"`
	Protections []watchProtection    `json:"protections"`
	Errors      []string             `json:"errors"`   // checks that couldn't run
	Notified    map[string]string    `json:"notified"` // change id -> fingerprint already notified
	partial     bool                 // some startup files or profiles couldn't be read
}

type watchAccepted struct {
	Items   map[string]watchItem `json:"items"`
	Off     map[string]string    `json:"off"`               // protection id -> when its being off was accepted
	History []watchDone          `json:"history,omitempty"` // newest first
}

// watchDone is one accepted change, with what was accepted before it, so it can be undone.
type watchDone struct {
	At     string      `json:"at"`
	Change WatchChange `json:"change"`
	Was    *watchItem  `json:"was,omitempty"`
	WasOff string      `json:"wasOff,omitempty"`
}

// WatchChange is one thing to review.
type WatchChange struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"` // new, changed, off
	Group       string `json:"group"`
	Name        string `json:"name"`
	Place       string `json:"place,omitempty"`
	Detail      string `json:"detail,omitempty"`
	App         string `json:"app,omitempty"`
	When        string `json:"when,omitempty"`
	Rights      string `json:"rights,omitempty"`
	Note        string `json:"note,omitempty"` // what basecamp can't tell about it
	Fingerprint string `json:"fingerprint"`

	Edits []watchEdit `json:"edits,omitempty"`
}

// watchEnv is everything the check reads, so tests can fake it.
type watchEnv struct {
	Now       time.Time
	Folders   []string
	ReadPlist func(path string) ([]byte, error)
	Run       func(name string, args ...string) (string, error)
}

func defaultWatchEnv() watchEnv {
	return watchEnv{
		Now:     time.Now(),
		Folders: []string{expandHome("~/Library/LaunchAgents"), "/Library/LaunchAgents", "/Library/LaunchDaemons"},
		ReadPlist: func(path string) ([]byte, error) {
			out, err := runOutput("/usr/bin/plutil", "-convert", "json", "-o", "-", path)
			return []byte(out), err
		},
		Run: runOutput,
	}
}

func watchPaths(dataDir string) (snapshot, accepted string) {
	return filepath.Join(dataDir, "watch.json"), filepath.Join(dataDir, "watch-accepted.json")
}

// runWatch does one check. A notification that couldn't be sent is tried again on the next check.
// The first check accepts what is already there, so it waits until the folders and profiles can be read:
// otherwise what it missed would show up as new later.
func runWatch(dataDir string, env watchEnv, send func(title, body string) error) error {
	snapPath, accPath := watchPaths(dataDir)
	first := !fileExists(snapPath) && !fileExists(accPath)
	prev, err := loadWatchFile[watchSnapshot](snapPath)
	if err != nil {
		return err
	}
	lost := !first && !fileExists(snapPath)
	snap := takeWatchSnapshot(env, prev)
	if first {
		if snap.partial {
			return fmt.Errorf("no starting point yet: %s", strings.Join(snap.Errors, "; "))
		}
		if err := saveWatchFile(accPath, watchAccepted{Items: snap.Items, Off: map[string]string{}}); err != nil {
			return err
		}
	}
	if lost { // nobody knows what was on before, so anything off is worth a look
		for i, p := range snap.Protections {
			if p.Known == "off" {
				snap.Protections[i].LastOn = snap.CheckedAt
			}
		}
	}
	acc, err := loadWatchFile[watchAccepted](accPath)
	if err != nil {
		return err
	}
	changes := watchChanges(snap, acc)
	snap.Notified = map[string]string{}
	var fresh []WatchChange
	for _, c := range changes {
		if prev.Notified[c.ID] == c.Fingerprint {
			snap.Notified[c.ID] = c.Fingerprint
		} else {
			fresh = append(fresh, c)
		}
	}
	if len(fresh) > 0 && send != nil {
		n := watchNotification(fresh)
		if err := send(n.title, n.body); err != nil {
			fmt.Fprintln(os.Stderr, "notification failed:", err)
		} else {
			for _, c := range fresh {
				snap.Notified[c.ID] = c.Fingerprint
			}
		}
	}
	return saveWatchFile(snapPath, snap)
}

// saveWatchFile keeps the file to this user: commands can hold secrets the masking doesn't know.
func saveWatchFile(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return writeFileMode(path, data, 0o600)
}

// loadWatchFile reads one of the two files. Missing reads as empty. A damaged one is kept aside as
// .bad and reads as empty too: everything then shows up for review instead of being trusted.
func loadWatchFile[T any](path string) (T, error) {
	var v, empty T
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return empty, nil
	}
	if err != nil {
		return empty, err
	}
	if err := json.Unmarshal(data, &v); err != nil {
		if err := os.Rename(path, path+".bad"); err != nil {
			return empty, err
		}
		log.Printf("watch: %s is damaged; moved to %s.bad", path, path)
		return empty, nil
	}
	return v, nil
}

func takeWatchSnapshot(env watchEnv, prev watchSnapshot) watchSnapshot {
	snap := watchSnapshot{CheckedAt: fmtTime(env.Now), Items: map[string]watchItem{}, Errors: []string{}}
	// When a place can't be read, what the last check saw there stays, so it never looks removed.
	keep := func(group, place string) {
		for id, it := range prev.Items {
			if it.Group == group && (place == "" || it.Place == place) {
				snap.Items[id] = it
			}
		}
	}
	for _, dir := range env.Folders {
		items, err := readStartupFolder(env, dir, prev.Items)
		if err != nil {
			snap.Errors = append(snap.Errors, "Couldn't read the startup folder "+dir)
			keep(watchStartup, dir)
			continue
		}
		maps.Copy(snap.Items, items)
	}
	// Without admin rights `profiles` lists only the user's own; system_profiler groups them by owner.
	out, err := env.Run("/usr/sbin/system_profiler", "SPConfigurationProfileDataType", "-json")
	if err == nil {
		var items map[string]watchItem
		if items, err = parseProfiles(out); err == nil {
			maps.Copy(snap.Items, items)
		}
	}
	if err != nil {
		snap.Errors = append(snap.Errors, "Couldn't read the configuration profiles")
		keep(watchProfile, "")
	}
	snap.partial = len(snap.Errors) > 0
	before := map[string]watchProtection{}
	for _, p := range prev.Protections {
		before[p.ID] = p
	}
	for _, c := range protectionChecks {
		out, _ := env.Run(c.cmd[0], c.cmd[1:]...) // some exit non-zero when off, so the text decides
		status := c.status(out)
		p := watchProtection{ID: c.id, Name: c.name, Status: status, Known: status, LastOn: before[c.id].LastOn}
		switch status {
		case "on":
			p.LastOn = snap.CheckedAt
		case "unknown":
			p.Known = before[c.id].Known
			snap.Errors = append(snap.Errors, "Couldn't check "+c.name)
		}
		snap.Protections = append(snap.Protections, p)
	}
	return snap
}

func readStartupFolder(env watchEnv, dir string, prev map[string]watchItem) (map[string]watchItem, error) {
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	items := map[string]watchItem{}
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".plist") {
			continue
		}
		path := filepath.Join(dir, e.Name())
		items[path] = startupItem(env, dir, path, prev[path])
	}
	return items, nil
}

// watchSchedule is when a job runs, not what it does. Every other key in a startup file counts as a change.
var watchSchedule = []string{"StartInterval", "StartCalendarInterval", "ThrottleInterval"}

// startupItem describes one startup file. The fingerprint covers all of it except its schedule. The
// settings are kept as text with secrets masked, so the page can say which one changed.
func startupItem(env watchEnv, dir, path string, prev watchItem) watchItem {
	it := watchItem{Group: watchStartup, Name: strings.TrimSuffix(filepath.Base(path), ".plist"), Place: dir,
		Stamp: fileStamp(path)}
	data, err := env.ReadPlist(path)
	var p plistAgent
	var keys map[string]any
	if err == nil {
		if p, err = parsePlistJSON(data); err == nil {
			err = json.Unmarshal(data, &keys)
		}
	}
	if err != nil {
		if prev.Stamp == it.Stamp { // same file as last time: keep what was read then
			return prev
		}
		it.Detail = watchUnreadable
		it.Fingerprint = it.Stamp
		return it
	}
	for _, k := range watchSchedule {
		delete(keys, k)
	}
	canonical, _ := json.Marshal(keys) // sorts the keys
	it.Detail = startupCommand(p)
	it.Fingerprint = watchHash(string(canonical))
	it.Settings = startupSettings(p, keys)
	user, _ := keys["UserName"].(string)
	it.App, it.Rights = startupApp(p), startupRights(dir, user)
	it.When = startupWhen(p, strings.HasPrefix(dir, "/Library/LaunchDaemons"))
	return it
}

// fileStamp hashes the contents, or the size and date of a file this user can't read.
func fileStamp(path string) string {
	if raw, err := os.ReadFile(path); err == nil {
		return watchHash(string(raw))
	}
	if st, err := os.Stat(path); err == nil {
		return watchHash("unreadable", fmt.Sprint(st.Size()), st.ModTime().UTC().String())
	}
	return watchHash("missing")
}

// startupCommand is everything the job runs: the program when it differs from the first argument
// (launchd starts Program, whatever the arguments say), then every argument.
func startupCommand(p plistAgent) string {
	args := maskSecrets(p.ProgramArguments)
	for i, a := range args {
		if strings.ContainsAny(a, " \t\n") {
			args[i] = `"` + a + `"`
		}
	}
	cmd := strings.Join(args, " ")
	switch {
	case p.Program == "" || (len(args) > 0 && p.Program == p.ProgramArguments[0]):
		return cmd
	case cmd == "":
		return p.Program
	}
	return p.Program + " (arguments: " + cmd + ")"
}

const (
	secretName = `[\w-]*(?:token|secret|passw|pwd|credential|bearer|authorization|cookie)[\w-]*|[\w-]*key`
	masked     = "•••"
)

var (
	secretFlag   = regexp.MustCompile(`(?i)^-+(?:` + secretName + `)$`)
	secretWhole  = regexp.MustCompile(`(?i)^(-*(?:` + secretName + `)=)[\s\S]+$`)
	secretInline = regexp.MustCompile(`(?i)((?:^|[\s"';&?])(?:-+(?:` + secretName + `)[= ]\s*|(?:` + secretName +
		`)(?:=|:\s*)(?:(?:bearer|basic)\s+)?))("[^"]*"|'[^']*'|[^\s"';&]+)`)
	secretURL = regexp.MustCompile(`(://[^/\s:@]*:)[^@/\s]+@`)
)

// maskSecrets hides values that look like secrets by the name in front of them. The fingerprint still
// covers them, so a changed one is noticed.
func maskSecrets(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		switch {
		case i > 0 && secretFlag.MatchString(args[i-1]):
			out[i] = masked
		case secretWhole.MatchString(a) && !strings.Contains(a, ";"):
			out[i] = secretWhole.ReplaceAllString(a, "${1}"+masked)
		default:
			a = secretInline.ReplaceAllString(a, "${1}"+masked)
			out[i] = secretURL.ReplaceAllString(a, "${1}"+masked+"@")
		}
	}
	return out
}

// parseProfiles reads the profiles. Their settings are only hashed: they can hold secrets.
func parseProfiles(out string) (map[string]watchItem, error) {
	type payload struct {
		Name string          `json:"_name"`
		Data json.RawMessage `json:"spconfigprofile_payload_data"`
	}
	type profile struct {
		Name     string    `json:"_name"`
		ID       string    `json:"spconfigprofile_profile_identifier"`
		Payloads []payload `json:"_items"`
	}
	var doc struct {
		Owners *[]struct {
			Name     string    `json:"_name"`
			Profiles []profile `json:"_items"`
		} `json:"SPConfigurationProfileDataType"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		return nil, err
	}
	if doc.Owners == nil {
		return nil, errors.New("no profile list in the answer")
	}
	items := map[string]watchItem{}
	for _, o := range *doc.Owners {
		for _, p := range o.Profiles {
			kinds := make([]string, len(p.Payloads))
			settings := make([]string, len(p.Payloads))
			byKind := map[string]watchSetting{}
			for i, pl := range p.Payloads {
				kinds[i] = pl.Name
				settings[i] = pl.Name + "\x00" + string(pl.Data)
			}
			sort.Strings(kinds)
			sort.Strings(settings) // macOS lists them in a different order each time
			for _, s := range settings {
				kind, _, _ := strings.Cut(s, "\x00")
				byKind[kind] = watchSetting{Hash: watchHash(byKind[kind].Hash, s)}
			}
			kinds = slices.Compact(kinds)
			name := p.Name
			if name == "" {
				name = p.ID
			}
			items["profile:"+o.Name+":"+p.ID] = watchItem{Group: watchProfile, Name: name, Place: o.Name,
				Detail: "Sets " + strings.Join(kinds, ", "), Fingerprint: watchHash(settings...),
				Settings: byKind}
		}
	}
	return items, nil
}

var protectionChecks = []struct {
	id, name string
	cmd      []string
	status   func(out string) string
}{
	{"filevault", "FileVault", []string{"/usr/bin/fdesetup", "status"},
		onOff("FileVault is On", "FileVault is Off")},
	{"gatekeeper", "Gatekeeper", []string{"/usr/sbin/spctl", "--status"},
		onOff("assessments enabled", "assessments disabled")},
	// A partly disabled SIP answers "unknown (Custom Configuration)", which counts as off.
	{"sip", "System Integrity Protection", []string{"/usr/bin/csrutil", "status"},
		onOff("status: enabled", "status: ")},
	{"firewall", "Firewall", []string{"/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate"},
		func(out string) string { // 1 is on, 2 is on and blocking everything
			if strings.Contains(out, "State = 0") {
				return "off"
			}
			return onOff("State = ", "\x00")(out)
		}},
}

func onOff(on, off string) func(string) string {
	return func(out string) string {
		switch {
		case strings.Contains(out, on):
			return "on"
		case strings.Contains(out, off):
			return "off"
		}
		return "unknown"
	}
}

// watchChanges compares the last check with what was accepted. Something removed isn't a change to
// review. A protection counts only when it was seen on after its being off was last accepted, so one
// that was already off at the first check stays quiet.
func watchChanges(snap watchSnapshot, acc watchAccepted) []WatchChange {
	changes := []WatchChange{}
	for _, p := range snap.Protections {
		if p.Known == "off" && p.LastOn != "" && laterTime(p.LastOn, acc.Off[p.ID]) {
			changes = append(changes, WatchChange{ID: watchProtect + ":" + p.ID, Kind: "off", Group: watchProtect,
				Name: p.Name, Fingerprint: p.LastOn})
		}
	}
	var items []WatchChange
	for id, it := range snap.Items {
		was, known := acc.Items[id]
		if known && (was.Fingerprint == it.Fingerprint || (it.Stamp != "" && was.Stamp == it.Stamp)) {
			continue
		}
		c := WatchChange{ID: id, Kind: "new", Group: it.Group, Name: it.Name, Place: it.Place, Detail: it.Detail,
			App: it.App, When: it.When, Rights: it.Rights, Fingerprint: it.Fingerprint}
		if known {
			c.Kind = "changed"
			explainChange(&c, was, it)
		} else if it.Detail == watchUnreadable {
			c.Note = "basecamp can't read this file, so look at it yourself before you accept it."
		}
		items = append(items, c)
	}
	sort.Slice(items, func(a, b int) bool { return items[a].ID < items[b].ID })
	return append(changes, items...)
}

func laterTime(a, b string) bool {
	if b == "" {
		return true
	}
	ta, tb := parseAnyTime(a, time.Local), parseAnyTime(b, time.Local)
	return ta.After(tb)
}

func (c WatchChange) sentence() string {
	switch {
	case c.Kind == "off":
		return c.Name + " was turned off"
	case c.Group == watchProfile:
		return c.Kind + " configuration profile: " + c.Name
	}
	return c.Kind + " startup item: " + c.Name
}

func watchNotification(fresh []WatchChange) notification {
	lines := make([]string, len(fresh))
	for i, c := range fresh {
		s := c.sentence()
		lines[i] = strings.ToUpper(s[:1]) + s[1:]
	}
	if len(lines) == 1 {
		return notification{title: "This Mac changed", body: lines[0]}
	}
	body := strings.Join(lines[:min(3, len(lines))], ", ")
	if len(lines) > 3 {
		body += fmt.Sprintf(" and %d more", len(lines)-3)
	}
	return notification{title: fmt.Sprintf("%d changes on this Mac", len(lines)), body: body}
}

func watchHash(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x01")))
	return hex.EncodeToString(sum[:8])
}
