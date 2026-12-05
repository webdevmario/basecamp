package main

import (
	"errors"
	"strings"
	"testing"
)

const testPlist = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>autohide</key>
	<true/>
	<key>tilesize</key>
	<real>48</real>
	<key>mod-count</key>
	<integer>850</integer>
	<key>orientation</key>
	<string>it's "left" &amp; up</string>
	<key>persistent-apps</key>
	<array>
		<dict>
			<key>tile-data</key>
			<dict>
				<key>book</key>
				<data>AAAA</data>
				<key>file-label</key>
				<string>Safari</string>
				<key>file-mod-date</key>
				<integer>12345</integer>
			</dict>
		</dict>
	</array>
	<key>NSWindow Frame Main</key>
	<string>0 0 800 600</string>
	<key>SULastCheckTime</key>
	<date>2026-01-01T00:00:00Z</date>
	<key>activationKey</key>
	<string>ABCD-EFGH</string>
	<key>blob</key>
	<data>AAAA</data>
	<key>LeftSplitWidth</key>
	<real>930</real>
	<key>emptyList</key>
	<array/>
</dict>
</plist>
`

func fakeDefaults(domains map[string]string) func(string, ...string) ([]byte, error) {
	return func(name string, args ...string) ([]byte, error) {
		if name != "defaults" {
			return nil, errors.New("unexpected command " + name)
		}
		host := ""
		if args[0] == "-currentHost" {
			host, args = "+", args[1:]
		}
		if xml, ok := domains[host+args[1]]; ok {
			return []byte(xml), nil
		}
		return []byte(`<?xml version="1.0"?><plist version="1.0"><dict/></plist>`), nil
	}
}

func TestParsePlist(t *testing.T) {
	v, err := parsePlist([]byte(testPlist))
	if err != nil {
		t.Fatal(err)
	}
	if v.Kind != "dict" || len(v.Keys) != len(v.Items) || len(v.Keys) != 11 {
		t.Fatalf("got %s with %d keys, %d values", v.Kind, len(v.Keys), len(v.Items))
	}
	if v.Keys[3] != "orientation" || v.Items[3].Text != `it's "left" & up` {
		t.Errorf("orientation = %q", v.Items[3].Text)
	}
	if got := v.Items[4].Items[0].Items[0].Keys; strings.Join(got, ",") != "book,file-label,file-mod-date" {
		t.Errorf("nested keys = %v", got)
	}
}

func TestPrefsScriptAppDomain(t *testing.T) {
	env := &dotEnv{Run: fakeDefaults(map[string]string{"com.example.app": testPlist})}
	out, err := buildPrefsScript(env, prefsScript{
		Title:   "Example settings",
		QuitApp: "Example",
		Domains: []prefsDomain{{Domain: "com.example.app", Drop: []string{"mod-count", "*SplitWidth"}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := string(out)
	for _, want := range []string{
		`if pgrep -xq 'Example'; then osascript -e 'quit app "Example"'`,
		`defaults write 'com.example.app' 'autohide' -bool true`,
		`defaults write 'com.example.app' 'tilesize' -float 48`,
		`defaults write 'com.example.app' 'orientation' -string 'it'\''s "left" & up'`,
		// data and the Dock's modification dates are left out of nested values
		`defaults write 'com.example.app' 'persistent-apps' '<array><dict><key>tile-data</key><dict><key>file-label</key><string>Safari</string></dict></dict></array>'`,
		`defaults write 'com.example.app' 'emptyList' '<array></array>'`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing line:\n%s\nin:\n%s", want, s)
		}
	}
	for _, gone := range []string{"mod-count", "NSWindow Frame", "SULastCheckTime", "activationKey", "ABCD", "blob", "LeftSplitWidth"} {
		if strings.Contains(s, gone) {
			t.Errorf("script should leave out %q:\n%s", gone, s)
		}
	}
	if len(scanSecrets(out)) != 0 {
		t.Errorf("script trips the secret scanner: %v", scanSecrets(out))
	}
}

func TestPrefsScriptChosenKeysAndCurrentHost(t *testing.T) {
	env := &dotEnv{Run: fakeDefaults(map[string]string{
		"com.apple.dock":  testPlist,
		"+NSGlobalDomain": `<plist version="1.0"><dict><key>com.apple.mouse.tapBehavior</key><integer>1</integer><key>other</key><integer>2</integer></dict></plist>`,
	})}
	out, err := buildPrefsScript(env, prefsScript{
		Title: "macOS settings",
		Domains: []prefsDomain{
			// activationKey is listed but still refused: the secret filter always applies.
			{Domain: "com.apple.dock", Keys: []string{"autohide", "mod-*", "activationKey"}, Comment: "Dock"},
			{Domain: "NSGlobalDomain", CurrentHost: true, Keys: []string{"com.apple.mouse.*"}},
			{Domain: "com.apple.missing", Keys: []string{"x"}},
		},
		After: []string{"killall Dock"},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `#!/bin/bash
# macOS settings, saved by basecamp dotfiles. Run it on a Mac to apply them:
# each line sets one key and leaves every other setting alone.

# Dock
defaults write 'com.apple.dock' 'autohide' -bool true
defaults write 'com.apple.dock' 'mod-count' -int 850

defaults -currentHost write 'NSGlobalDomain' 'com.apple.mouse.tapBehavior' -int 1

killall Dock
`
	if string(out) != want {
		t.Errorf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestPrefsScriptNothingSet(t *testing.T) {
	env := &dotEnv{Run: fakeDefaults(nil)}
	out, err := buildPrefsScript(env, prefsScript{Title: "x", Domains: []prefsDomain{{Domain: "com.example.none"}}})
	if err != nil || out != nil {
		t.Fatalf("want nothing to save, got %q, %v", out, err)
	}
}

func TestMatchKeyList(t *testing.T) {
	list := []string{"exact", "wvous-*", "*SplitWidth", "show*GestureEnabled"}
	for key, want := range map[string]bool{
		"exact": true, "exactly": false, "wvous-tl-corner": true, "LeftSplitWidth": true,
		"SplitWidthLeft": false, "showAppExposeGestureEnabled": true, "showGestureEnabled": true, "show": false,
	} {
		if got := matchKeyList(list, key); got != want {
			t.Errorf("matchKeyList(%q) = %v, want %v", key, got, want)
		}
	}
}
