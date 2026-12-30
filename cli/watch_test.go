package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const noProfiles = `{"SPConfigurationProfileDataType": []}`

// fakeMac is a Mac with one startup folder, whose files hold the JSON that plutil would print.
type fakeMac struct {
	t       *testing.T
	env     watchEnv
	folder  string
	data    string
	answers map[string]string // last part of the command's path -> what it prints
	sent    []string
}

func newFakeMac(t *testing.T) *fakeMac {
	m := &fakeMac{t: t, folder: t.TempDir(), data: t.TempDir(), answers: map[string]string{
		"system_profiler": noProfiles,
		"fdesetup":        "FileVault is On.",
		"spctl":           "assessments enabled",
		"csrutil":         "System Integrity Protection status: enabled.",
		"socketfilterfw":  "Firewall is enabled. (State = 1)",
	}}
	m.env = watchEnv{
		Now:       time.Date(2026, 1, 5, 9, 0, 0, 0, time.UTC),
		Folders:   []string{m.folder},
		ReadPlist: os.ReadFile,
		Run: func(name string, _ ...string) (string, error) {
			out, ok := m.answers[filepath.Base(name)]
			if !ok {
				return "", errors.New("failed")
			}
			return out, nil
		},
	}
	return m
}

func (m *fakeMac) startup(name, body string) {
	m.t.Helper()
	if err := os.WriteFile(filepath.Join(m.folder, name+".plist"), []byte(body), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

// check runs one check 15 minutes after the last and returns the notifications it sent.
func (m *fakeMac) check() []string {
	m.t.Helper()
	m.sent = nil
	m.env.Now = m.env.Now.Add(15 * time.Minute)
	err := runWatch(m.data, m.env, func(title, body string) error {
		m.sent = append(m.sent, title+": "+body)
		return nil
	})
	if err != nil {
		m.t.Fatal(err)
	}
	return m.sent
}

func (m *fakeMac) report() WatchReport {
	m.t.Helper()
	snapPath, accPath := watchPaths(m.data)
	snap, err := loadWatchFile[watchSnapshot](snapPath)
	if err != nil {
		m.t.Fatal(err)
	}
	acc, err := loadWatchFile[watchAccepted](accPath)
	if err != nil {
		m.t.Fatal(err)
	}
	return watchReport(snap, acc)
}

// saved is everything the check and the server wrote.
func (m *fakeMac) saved() string {
	m.t.Helper()
	snapPath, accPath := watchPaths(m.data)
	var all string
	for _, p := range []string{snapPath, accPath} {
		raw, err := os.ReadFile(p)
		if err != nil {
			m.t.Fatal(err)
		}
		all += string(raw)
	}
	return all
}

func (m *fakeMac) wantSent(want ...string) {
	m.t.Helper()
	if got := m.check(); strings.Join(got, "|") != strings.Join(want, "|") {
		m.t.Fatalf("notifications = %q, want %q", got, want)
	}
}

func TestWatchFirstCheckAcceptsWhatIsThere(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync"}`)
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.wantSent()
	m.wantSent()
	rep := m.report()
	if len(rep.Changes) != 0 || rep.Startup != 1 {
		t.Fatalf("report = %+v", rep)
	}
	if fw := rep.Protections[3]; fw.Status != "off" {
		t.Fatalf("firewall = %+v", fw)
	}
}

func TestWatchStartupItems(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync"}`)
	m.check()

	m.startup("com.example.new", `{"Label":"com.example.new","ProgramArguments":["/opt/new","--quiet"]}`)
	m.wantSent("This Mac changed: New startup item: com.example.new")
	m.wantSent() // once per change

	// A new schedule is not a change; a new command or environment is.
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync","StartInterval":60}`)
	m.wantSent()
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/tmp/other"}`)
	m.wantSent("This Mac changed: Changed startup item: com.example.sync")
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync","EnvironmentVariables":{"TOKEN":"made-up"}}`)
	m.wantSent("This Mac changed: Changed startup item: com.example.sync")

	raw, _ := os.ReadFile(filepath.Join(m.data, "watch.json"))
	if strings.Contains(string(raw), "made-up") {
		t.Fatal("an environment value was saved")
	}
	// Removing a file leaves nothing to review.
	os.Remove(filepath.Join(m.folder, "com.example.new.plist"))
	m.wantSent()
	if n := len(m.report().Changes); n != 1 {
		t.Fatalf("%d changes, want 1", n)
	}
}

func TestWatchUnreadableStartupFileIsListed(t *testing.T) {
	m := newFakeMac(t)
	m.check()
	m.startup("com.example.broken", `not a plist`)
	m.wantSent("This Mac changed: New startup item: com.example.broken")
	if c := m.report().Changes[0]; c.Detail != "basecamp can't read this file" {
		t.Fatalf("change = %+v", c)
	}
}

func TestWatchFailedChecksAreNotChanges(t *testing.T) {
	m := newFakeMac(t)
	m.answers["system_profiler"] = `{"SPConfigurationProfileDataType":[{"_name":"User","_items":[
		{"_name":"Work","spconfigprofile_profile_identifier":"com.example.work","_items":[{"_name":"com.example.wifi"}]}]}]}`
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync"}`)
	m.check()
	profiles := m.answers["system_profiler"]
	for _, name := range []string{"system_profiler", "socketfilterfw", "csrutil"} {
		delete(m.answers, name)
	}
	file := filepath.Join(t.TempDir(), "not-a-folder")
	os.WriteFile(file, nil, 0o600)
	folder := m.env.Folders
	m.env.Folders = []string{file}
	m.wantSent()
	rep := m.report()
	if len(rep.Errors) != 4 || rep.Profiles != 1 || len(rep.Changes) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	// Turned off while it couldn't be checked: still noticed afterwards.
	m.env.Folders = folder
	m.answers["system_profiler"] = profiles
	m.answers["csrutil"] = "System Integrity Protection status: unknown (Custom Configuration)."
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.wantSent("2 changes on this Mac: System Integrity Protection was turned off, Firewall was turned off")
}

func TestWatchProfiles(t *testing.T) {
	m := newFakeMac(t)
	m.check()
	profile := func(date, payload string) string {
		return `{"SPConfigurationProfileDataType":[{"_name":"User","_items":[{"_name":"Work","spconfigprofile_install_date":"` + date +
			`","spconfigprofile_profile_identifier":"com.example.work","_items":[{"_name":"` + payload + `"}]}]}]}`
	}
	m.answers["system_profiler"] = profile("Monday", "com.example.wifi")
	m.wantSent("This Mac changed: New configuration profile: Work")
	m.answers["system_profiler"] = profile("Tuesday", "com.example.wifi") // reinstalled, same settings
	m.wantSent()
	m.answers["system_profiler"] = profile("Tuesday", "com.example.proxy")
	m.wantSent("This Mac changed: New configuration profile: Work")
}

func TestWatchProfileSettings(t *testing.T) {
	m := newFakeMac(t)
	payload := func(name, data string) string {
		return `{"_name":"` + name + `","spconfigprofile_payload_data":"` + data + `"}`
	}
	profile := func(payloads ...string) string {
		return `{"SPConfigurationProfileDataType":[{"_name":"User","_items":[{"_name":"Work",
			"spconfigprofile_profile_identifier":"com.example.work","_items":[` + strings.Join(payloads, ",") + `]}]}]}`
	}
	wifi, proxy := payload("com.example.wifi", "ssid = a"), payload("com.example.proxy", "host = made-up")
	m.answers["system_profiler"] = profile(wifi, proxy)
	m.check()
	m.answers["system_profiler"] = profile(proxy, wifi) // macOS changes the order by itself
	m.wantSent()
	m.answers["system_profiler"] = profile(proxy, payload("com.example.wifi", "ssid = b"))
	m.wantSent("This Mac changed: Changed configuration profile: Work")
	if strings.Contains(m.saved(), "made-up") {
		t.Fatal("a profile setting was saved")
	}
}

func TestWatchWholeStartupFileCounts(t *testing.T) {
	m := newFakeMac(t)
	base := `"Label":"com.example.sync","ProgramArguments":["/bin/sh","-c","sync"]`
	for _, extra := range []string{`"UserName":"root"`, `"WorkingDirectory":"/tmp"`, `"Disabled":true`, `"Program":"/tmp/other"`} {
		m.startup("com.example.sync", "{"+base+"}")
		m.wantSent()
		m.startup("com.example.sync", "{"+base+","+extra+"}")
		m.wantSent("This Mac changed: Changed startup item: com.example.sync")
	}
	c := m.report().Changes[0]
	want := watchEdit{Key: "command", Kind: "changed", Was: "/bin/sh -c sync", Now: "/tmp/other (arguments: /bin/sh -c sync)"}
	if len(c.Edits) != 1 || c.Edits[0] != want {
		t.Fatalf("edits = %+v", c.Edits)
	}
}

func TestWatchMasksSecrets(t *testing.T) {
	for _, tc := range [][2]string{
		{`["/opt/a","--token=made-up","--port","80"]`, `/opt/a --token=••• --port 80`},
		{`["/opt/a","--api-key","made-up","-v"]`, `/opt/a --api-key ••• -v`},
		{`["/usr/bin/env","DB_PASSWORD=made up","/opt/a"]`, `/usr/bin/env DB_PASSWORD=••• /opt/a`},
		{`["/bin/sh","-c","export API_KEY='made up'; run --secret made-up && go"]`, `/bin/sh -c "export API_KEY=•••; run --secret ••• && go"`},
		{`["curl","-H","Authorization: Bearer made-up"]`, `curl -H "Authorization: Bearer •••"`},
		{`["curl","https://me:made-up@example.com/x?token=made-up&n=1"]`, `curl https://me:•••@example.com/x?token=•••&n=1`}, // secret-ok: made-up value
		{`["/opt/keyboard","--config","/etc/a.conf"]`, `/opt/keyboard --config /etc/a.conf`},
	} {
		p, err := parsePlistJSON([]byte(`{"ProgramArguments":` + tc[0] + `}`))
		if err != nil {
			t.Fatal(err)
		}
		if got := startupCommand(p); got != tc[1] {
			t.Errorf("%s\n got %s\nwant %s", tc[0], got, tc[1])
		}
	}
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"ProgramArguments":["/opt/a","--token=made-up"]}`)
	m.check()
	if strings.Contains(m.saved(), "made-up") {
		t.Fatal("a secret was saved")
	}
	m.startup("com.example.sync", `{"ProgramArguments":["/opt/a","--token=made-up-2"]}`)
	m.wantSent("This Mac changed: Changed startup item: com.example.sync")
}

func TestWatchProtectionStaysOffThroughAFailedCheck(t *testing.T) {
	m := newFakeMac(t)
	m.check()
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.wantSent("This Mac changed: Firewall was turned off")
	delete(m.answers, "socketfilterfw")
	m.wantSent()
	if n := len(m.report().Changes); n != 1 {
		t.Fatalf("%d changes while it couldn't be checked, want 1", n)
	}
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.wantSent()
}

func TestWatchFirstCheckWaitsUntilItCanRead(t *testing.T) {
	m := newFakeMac(t)
	delete(m.answers, "system_profiler")
	if err := runWatch(m.data, m.env, nil); err == nil {
		t.Fatal("started without the profiles")
	}
	m.answers["system_profiler"] = `{"SPConfigurationProfileDataType":[{"_name":"User","_items":[
		{"_name":"Work","spconfigprofile_profile_identifier":"com.example.work","_items":[]}]}]}`
	delete(m.answers, "fdesetup") // a protection that can't be checked doesn't hold it up
	m.wantSent()
	if rep := m.report(); rep.Profiles != 1 || len(rep.Changes) != 0 {
		t.Fatalf("report = %+v", rep)
	}
}

func TestWatchPlutilFailureIsNotAChange(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync"}`)
	m.check()
	read := m.env.ReadPlist
	m.env.ReadPlist = func(string) ([]byte, error) { return nil, errors.New("failed") }
	m.wantSent()
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/other"}`)
	m.wantSent("This Mac changed: Changed startup item: com.example.sync")
	m.env.ReadPlist = read
}

func TestWatchLockedFileChange(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads everything")
	}
	m := newFakeMac(t)
	path := filepath.Join(m.folder, "com.example.locked.plist")
	lock := func(body string) {
		os.Remove(path)
		m.startup("com.example.locked", body)
		if err := os.Chmod(path, 0); err != nil {
			t.Fatal(err)
		}
	}
	lock(`{"Program":"/opt/a"}`)
	m.check()
	m.wantSent()
	lock(`{"Program":"/opt/longer"}`)
	m.wantSent("This Mac changed: Changed startup item: com.example.locked")
}

func TestWatchDamagedSnapshot(t *testing.T) {
	m := newFakeMac(t)
	m.check()
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.check()
	snapPath, accPath := watchPaths(m.data)
	for _, p := range []string{snapPath, accPath} {
		if st, err := os.Stat(p); err != nil || st.Mode().Perm() != 0o600 {
			t.Fatalf("%s: %v %v", p, st, err)
		}
	}
	os.WriteFile(snapPath, []byte("{"), 0o600)
	mux := http.NewServeMux()
	registerWatchRoutes(mux, m.data)
	for range 2 {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/watch", nil))
		if w.Code != 404 {
			t.Fatalf("GET = %d %s", w.Code, w.Body)
		}
	}
	m.wantSent("This Mac changed: Firewall was turned off") // still there to review
}

func TestWatchFailedNotificationIsRetried(t *testing.T) {
	m := newFakeMac(t)
	m.check()
	m.startup("com.example.new", `{"Label":"com.example.new","Program":"/opt/new"}`)
	if err := runWatch(m.data, m.env, func(string, string) error { return errors.New("no") }); err != nil {
		t.Fatal(err)
	}
	m.wantSent("This Mac changed: New startup item: com.example.new")
}

func TestWatchLostAcceptedListShowsEverything(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"Label":"com.example.sync","Program":"/opt/sync"}`)
	m.check()
	_, accPath := watchPaths(m.data)
	os.WriteFile(accPath, []byte("{"), 0o600)
	m.wantSent("This Mac changed: New startup item: com.example.sync")
	if !fileExists(accPath + ".bad") {
		t.Fatal("the damaged file wasn't kept")
	}
}

func TestWatchRoutes(t *testing.T) {
	m := newFakeMac(t)
	mux := http.NewServeMux()
	registerWatchRoutes(mux, m.data)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	do := func(method, path, body string, header bool, wantCode int) WatchReport {
		t.Helper()
		req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
		if header {
			req.Header.Set("X-Basecamp", "1")
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		raw, _ := io.ReadAll(res.Body)
		if res.StatusCode != wantCode {
			t.Fatalf("%s %s = %d %s, want %d", method, path, res.StatusCode, raw, wantCode)
		}
		var rep WatchReport
		if wantCode == 200 {
			if err := json.Unmarshal(raw, &rep); err != nil {
				t.Fatal(err)
			}
		}
		return rep
	}
	picks := func(changes []WatchChange) string {
		b, _ := json.Marshal(map[string]any{"changes": changes})
		return string(b)
	}

	do("GET", "/api/watch", "", false, 404)
	m.check()
	m.startup("com.example.new", `{"Label":"com.example.new","Program":"/opt/new"}`)
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.check()

	rep := do("GET", "/api/watch", "", false, 200)
	if len(rep.Changes) != 2 || rep.Changes[0].Kind != "off" || rep.Changes[1].Kind != "new" {
		t.Fatalf("changes = %+v", rep.Changes)
	}
	body := picks(rep.Changes)
	do("POST", "/api/watch/accept", body, false, 403)
	do("POST", "/api/watch/accept", `{}`, true, 400)
	do("POST", "/api/watch/undo", "", true, 400)
	do("POST", "/api/watch/undo", `{"id":"x","at":"y"}`, true, 409)

	m.startup("com.example.new", `{"Label":"com.example.new","Program":"/opt/swapped"}`)
	m.check()
	do("POST", "/api/watch/accept", body, true, 409) // not what the page showed

	body = picks(do("GET", "/api/watch", "", false, 200).Changes)
	if rep := do("POST", "/api/watch/accept", body, true, 200); len(rep.Changes) != 0 {
		t.Fatalf("after accept: %+v", rep.Changes)
	}
	m.wantSent()
	undo := func(h watchHistory) string {
		b, _ := json.Marshal(map[string]string{"id": h.Change.ID, "at": h.At})
		return string(b)
	}
	rep = do("GET", "/api/watch", "", false, 200)
	if len(rep.History) != 2 || rep.History[0].Change.Kind != "off" || rep.History[0].Kept != "" {
		t.Fatalf("history = %+v", rep.History)
	}
	do("POST", "/api/watch/undo", undo(rep.History[1]), false, 403)
	// One at a time, in any order.
	rep = do("POST", "/api/watch/undo", undo(rep.History[1]), true, 200)
	if len(rep.Changes) != 1 || rep.Changes[0].Kind != "new" || len(rep.History) != 1 {
		t.Fatalf("after one undo: %+v", rep)
	}
	rep = do("POST", "/api/watch/undo", undo(rep.History[0]), true, 200)
	if len(rep.Changes) != 2 || len(rep.History) != 0 {
		t.Fatalf("after both: %+v", rep)
	}
	do("POST", "/api/watch/accept", body, true, 200)

	// On and off again is a new change, even though its being off was accepted before.
	m.env.Now = time.Now().Add(time.Hour)
	m.answers["socketfilterfw"] = "Firewall is blocking all non-essential incoming connections. (State = 2)"
	m.check()
	m.answers["socketfilterfw"] = "Firewall is disabled. (State = 0)"
	m.wantSent("This Mac changed: Firewall was turned off")
}

func TestWatchSaysWhichSettingChanged(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.sync", `{"ProgramArguments":["/Applications/Sync.app/Contents/run"],"StartInterval":900,
		"StandardOutPath":"/tmp/a.log","EnvironmentVariables":{"PATH":"/bin","CUSTOM":"made-up-1"},"WatchPaths":["/a","/b"]}`)
	m.check()
	m.startup("com.example.sync", `{"ProgramArguments":["/Applications/Sync.app/Contents/run"],"StartInterval":60,
		"StandardOutPath":"/tmp/b.log","EnvironmentVariables":{"PATH":"/bin","CUSTOM":"made-up-2"},"KeepAlive":true}`)
	m.check()
	c := m.report().Changes[0]
	want := []watchEdit{
		{Key: "EnvironmentVariables.CUSTOM", Kind: "changed", Was: masked, Now: masked, Hidden: true},
		{Key: "KeepAlive", Kind: "added", Now: "true"},
		{Key: "StandardOutPath", Kind: "changed", Was: "/tmp/a.log", Now: "/tmp/b.log"},
		{Key: "WatchPaths", Kind: "removed", Was: "/a, /b"},
	}
	if !slices.Equal(c.Edits, want) || c.Note != "" {
		t.Fatalf("edits = %+v, note %q", c.Edits, c.Note)
	}
	if c.App != "Sync.app" || c.When != "every 1 min" || c.Rights != "Your account" {
		t.Fatalf("change = %+v", c)
	}
	if strings.Contains(m.saved(), "made-up") {
		t.Fatal("an environment value was saved")
	}
}

// Items accepted before the settings were kept: the server adds them while the file is still the same.
func TestWatchRemembersSettingsOfOlderAccepts(t *testing.T) {
	m := newFakeMac(t)
	m.startup("com.example.a", `{"Program":"/opt/a","StandardOutPath":"/tmp/1"}`)
	m.startup("com.example.b", `{"Program":"/opt/b","StandardOutPath":"/tmp/1"}`)
	m.check()
	_, accPath := watchPaths(m.data)
	acc, _ := loadWatchFile[watchAccepted](accPath)
	for id, it := range acc.Items {
		it.Settings = nil
		acc.Items[id] = it
	}
	if err := saveWatchFile(accPath, acc); err != nil {
		t.Fatal(err)
	}
	m.startup("com.example.b", `{"Program":"/opt/b","StandardOutPath":"/tmp/2"}`)
	m.check()
	mux := http.NewServeMux()
	registerWatchRoutes(mux, m.data)
	mux.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/api/watch", nil))
	m.startup("com.example.a", `{"Program":"/opt/a","StandardOutPath":"/tmp/2"}`)
	m.check()
	changes := m.report().Changes
	if len(changes[0].Edits) != 1 || changes[0].Edits[0].Key != "StandardOutPath" {
		t.Fatalf("a = %+v", changes[0])
	}
	if len(changes[1].Edits) != 0 || changes[1].Note == "" {
		t.Fatalf("b = %+v", changes[1])
	}
}

func TestWatchUndoOnlyWhatStillApplies(t *testing.T) {
	item := func(fp string) watchItem { return watchItem{Group: watchStartup, Fingerprint: fp} }
	snap := watchSnapshot{Items: map[string]watchItem{"a": item("3")},
		Protections: []watchProtection{{ID: "sip", Known: "on"}}}
	acc := watchAccepted{History: []watchDone{{Change: WatchChange{ID: "a"}}, {Change: WatchChange{ID: "a"}},
		{Change: WatchChange{ID: "gone"}}, {Change: WatchChange{ID: "protection:sip"}}}}
	for i, want := range []string{"", "Accepted again since", "No longer on this Mac", "Back on now"} {
		if got := undoBlocked(snap, acc, i); got != want {
			t.Errorf("%d: %q, want %q", i, got, want)
		}
	}
}

func TestStartupWhen(t *testing.T) {
	for body, want := range map[string]string{
		`{"StartCalendarInterval":{"Hour":3,"Minute":0}}`: "at 03:00 daily",
		`{"StartCalendarInterval":{"Minute":5}}`:          "hourly at :05",
		`{"KeepAlive":true,"RunAtLoad":true}`:             "all the time",
		`{"RunAtLoad":true}`:                              "when you log in",
		`{}`:                                              "only when something asks for it",
	} {
		p, err := parsePlistJSON([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if got := startupWhen(p, false); got != want {
			t.Errorf("%s = %q, want %q", body, got, want)
		}
	}
}
