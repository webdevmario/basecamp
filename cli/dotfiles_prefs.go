package main

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Preferences (macOS settings and app settings) are saved as shell scripts of
// `defaults write` lines, one key per line. Running a script merges those keys
// into the Mac's preferences, unlike `defaults import`, which would replace a
// whole domain and wipe whatever the new Mac already holds there (licenses,
// sign-ins).

// prefsDomain picks keys from one preferences domain.
type prefsDomain struct {
	Domain      string
	CurrentHost bool
	// Keys to keep. A trailing * matches a prefix. Empty keeps every key that
	// passes the noise and secret filters, which suits app domains.
	Keys []string
	// Drop lists more keys to leave out (same * rule), on top of the filters.
	Drop []string
	// Comment heads the domain's block in the script.
	Comment string
}

// prefsScript is one generated script: macOS settings, or one app's settings.
type prefsScript struct {
	Title   string
	Domains []prefsDomain
	// QuitApp is the app's process name. The script quits it first, or the app
	// would write its old settings back when it quits.
	QuitApp string
	// After runs once every key is written (restart the Dock, Finder...).
	After []string
}

func genPrefs(s prefsScript) func(env *dotEnv) ([]byte, error) {
	return func(env *dotEnv) ([]byte, error) { return buildPrefsScript(env, s) }
}

func buildPrefsScript(env *dotEnv, s prefsScript) ([]byte, error) {
	var body bytes.Buffer
	for _, d := range s.Domains {
		args := []string{"export", d.Domain, "-"}
		if d.CurrentHost {
			args = append([]string{"-currentHost"}, args...)
		}
		out, err := env.Run("defaults", args...)
		if err != nil || len(out) == 0 {
			continue // domain not on this Mac
		}
		root, err := parsePlist(out)
		if err != nil {
			return nil, fmt.Errorf("%s: %v", d.Domain, err)
		}
		if root.Kind != "dict" {
			continue
		}
		var lines []string
		for i, key := range root.Keys {
			if !keepPrefKey(d, key) {
				continue
			}
			if line, ok := defaultsWriteLine(d, key, root.Items[i]); ok {
				lines = append(lines, line)
			}
		}
		if len(lines) == 0 {
			continue
		}
		if d.Comment != "" {
			fmt.Fprintf(&body, "\n# %s\n", d.Comment)
		} else {
			body.WriteString("\n")
		}
		for _, l := range lines {
			body.WriteString(l + "\n")
		}
	}
	if body.Len() == 0 {
		return nil, nil // nothing set on this Mac: nothing to save
	}

	var b bytes.Buffer
	b.WriteString("#!/bin/bash\n")
	fmt.Fprintf(&b, "# %s, saved by basecamp dotfiles. Run it on a Mac to apply them:\n", s.Title)
	b.WriteString("# each line sets one key and leaves every other setting alone.\n")
	if s.QuitApp != "" {
		fmt.Fprintf(&b, "\n# Quit %s first, or it writes its old settings back when it quits.\n", s.QuitApp)
		q := shq(s.QuitApp)
		fmt.Fprintf(&b, "if pgrep -xq %s; then osascript -e %s; sleep 2; fi\n", q, shq(`quit app "`+s.QuitApp+`"`))
	}
	b.Write(body.Bytes())
	if len(s.After) > 0 {
		b.WriteString("\n")
		for _, l := range s.After {
			b.WriteString(l + "\n")
		}
	}
	return b.Bytes(), nil
}

// Keys that are never settings: window positions, update checks, analytics,
// migration markers and per-machine identifiers. They change on their own and
// would make every nightly save a new commit.
var prefsNoise = regexp.MustCompile(`^(NSWindow Frame|NSWindowLastPosition|NSSplitView|NSToolbar Configuration|NSNav|NSOSPLast|NSTableView|NSStatusItem Preferred Position|SU[A-Z]|MSAppCenter|IK[A-Z]|amplitude)|__DEFAULTS__|(?i)(lastcheck|lastsync|last.*date|timestamp|migrat|onboarding|firstrun|haslaunched|launchedbefore|installationdate|analytics|telemetry)`)

// Keys that may hold credentials, licenses or who you are. Left out even when
// the value looks harmless: the dotfiles repo is private, but it is still a copy.
var prefsSecretKey = regexp.MustCompile(`(?i)(token|secret|passw|license|serial|activation|credential|api.?key|auth|registration|cookie|session.?id|anonymousid|installid|device.?id|deviceidentifier|email|account|clouduser|cloudsync|userid)`)

func keepPrefKey(d prefsDomain, key string) bool {
	if matchKeyList(d.Drop, key) {
		return false
	}
	if len(d.Keys) > 0 {
		// Chosen by hand: only the secret filter still applies.
		return matchKeyList(d.Keys, key) && !prefsSecretKey.MatchString(key)
	}
	return !prefsNoise.MatchString(key) && !prefsSecretKey.MatchString(key)
}

// matchKeyList matches exact keys, or patterns with one * standing for any run
// of characters ("wvous-*", "*SplitWidth", "show*GestureEnabled").
func matchKeyList(list []string, key string) bool {
	for _, k := range list {
		pre, post, wild := strings.Cut(k, "*")
		if !wild {
			if k == key {
				return true
			}
			continue
		}
		if len(key) >= len(pre)+len(post) && strings.HasPrefix(key, pre) && strings.HasSuffix(key, post) {
			return true
		}
	}
	return false
}

// defaultsWriteLine turns one key into a `defaults write` line. Dates and raw
// data are left out: they are timestamps and archived objects, not settings.
func defaultsWriteLine(d prefsDomain, key string, v *plistValue) (string, bool) {
	var val string
	switch v.Kind {
	case "true", "false":
		val = "-bool " + v.Kind
	case "integer":
		val = "-int " + v.Text
	case "real":
		val = "-float " + v.Text
	case "string":
		val = "-string " + shq(v.Text)
	case "dict", "array":
		frag := plistFragment(v)
		if frag == "" {
			return "", false
		}
		val = shq(frag)
	default:
		return "", false
	}
	host := ""
	if d.CurrentHost {
		host = "-currentHost "
	}
	return fmt.Sprintf("defaults %swrite %s %s %s", host, shq(d.Domain), shq(key), val), true
}

// Keys inside a dict or array that change by themselves (the Dock stamps each
// app's modification date), so they would make a new commit every night.
var prefsNestedNoise = regexp.MustCompile(`(?i)mod-date$`)

// plistFragment writes a dict or array as the XML `defaults write` accepts,
// dropping data and date values inside it. Empty when nothing is left.
func plistFragment(v *plistValue) string {
	var b strings.Builder
	var write func(v *plistValue) bool
	write = func(v *plistValue) bool {
		switch v.Kind {
		case "dict":
			b.WriteString("<dict>")
			for i, k := range v.Keys {
				child := v.Items[i]
				if child.Kind == "data" || child.Kind == "date" || prefsNestedNoise.MatchString(k) {
					continue
				}
				b.WriteString("<key>" + xmlEscape(k) + "</key>")
				write(child)
			}
			b.WriteString("</dict>")
		case "array":
			b.WriteString("<array>")
			for _, child := range v.Items {
				if child.Kind == "data" || child.Kind == "date" {
					continue
				}
				write(child)
			}
			b.WriteString("</array>")
		case "true", "false":
			b.WriteString("<" + v.Kind + "/>")
		default:
			b.WriteString("<" + v.Kind + ">" + xmlEscape(v.Text) + "</" + v.Kind + ">")
		}
		return true
	}
	write(v)
	return b.String()
}

func xmlEscape(s string) string {
	var b bytes.Buffer
	xml.EscapeText(&b, []byte(s))
	return b.String()
}

// shq quotes a string for bash.
func shq(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ---- a small XML plist reader (the standard library has none) ----

type plistValue struct {
	Kind  string // dict, array, string, integer, real, true, false, date, data
	Text  string
	Keys  []string      // dict keys, parallel to Items
	Items []*plistValue // dict values or array items
}

func parsePlist(data []byte) (*plistValue, error) {
	dec := xml.NewDecoder(bytes.NewReader(data))
	dec.Strict = false
	for {
		tok, err := dec.Token()
		if err == io.EOF {
			return nil, fmt.Errorf("empty plist")
		}
		if err != nil {
			return nil, err
		}
		if se, ok := tok.(xml.StartElement); ok && se.Name.Local != "plist" {
			return parsePlistValue(dec, se)
		}
	}
}

func parsePlistValue(dec *xml.Decoder, start xml.StartElement) (*plistValue, error) {
	v := &plistValue{Kind: start.Name.Local}
	switch v.Kind {
	case "dict", "array":
		pendingKey := ""
		haveKey := false
		for {
			tok, err := dec.Token()
			if err != nil {
				return nil, err
			}
			switch t := tok.(type) {
			case xml.StartElement:
				if v.Kind == "dict" && t.Name.Local == "key" {
					text, err := elementText(dec)
					if err != nil {
						return nil, err
					}
					pendingKey, haveKey = text, true
					continue
				}
				child, err := parsePlistValue(dec, t)
				if err != nil {
					return nil, err
				}
				if v.Kind == "dict" {
					if !haveKey {
						return nil, fmt.Errorf("dict value without a key")
					}
					v.Keys = append(v.Keys, pendingKey)
					haveKey = false
				}
				v.Items = append(v.Items, child)
			case xml.EndElement:
				return v, nil
			}
		}
	case "true", "false":
		if err := dec.Skip(); err != nil {
			return nil, err
		}
		return v, nil
	default:
		text, err := elementText(dec)
		if err != nil {
			return nil, err
		}
		v.Text = text
		return v, nil
	}
}

// elementText reads character data up to the current element's end tag.
func elementText(dec *xml.Decoder) (string, error) {
	var b strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", err
		}
		switch t := tok.(type) {
		case xml.CharData:
			b.Write(t)
		case xml.StartElement:
			if err := dec.Skip(); err != nil {
				return "", err
			}
		case xml.EndElement:
			return b.String(), nil
		}
	}
}

// ---- what gets saved ----

// macosSettings is the System Settings worth carrying to another Mac. Keys are
// chosen by hand: these domains also hold caches, recents and window state.
var macosSettings = prefsScript{
	Title: "macOS settings",
	Domains: []prefsDomain{
		{Domain: "NSGlobalDomain", Comment: "Appearance, keyboard, text input, scrolling, sounds", Keys: []string{
			"AppleInterfaceStyle", "AppleInterfaceStyleSwitchesAutomatically", "AppleAccentColor",
			"AppleHighlightColor", "AppleAquaColorVariant", "AppleReduceDesktopTinting",
			"AppleShowAllExtensions", "AppleShowScrollBars", "AppleScrollerPagingBehavior",
			"AppleMiniaturizeOnDoubleClick", "AppleActionOnDoubleClick", "AppleEnableSwipeNavigateWithScrolls",
			"AppleWindowTabbingMode", "AppleKeyboardUIMode", "ApplePressAndHoldEnabled",
			"KeyRepeat", "InitialKeyRepeat", "NSAutomatic*", "WebAutomaticSpellingCorrectionEnabled",
			"KB_DoubleQuoteOption", "KB_SingleQuoteOption", "NSUserQuotesArray", "NSUserDictionaryReplacementItems",
			"NSTableViewDefaultSizeMode", "NSDocumentSaveNewDocumentsToCloud", "NSQuitAlwaysKeepsWindows",
			"NSCloseAlwaysConfirmsChanges", "NSNavPanelExpandedStateForSaveMode*", "PMPrintingExpandedStateForPrint*",
			"NSWindowShouldDragOnGesture", "NSScrollAnimationEnabled", "NSStatusItemSpacing", "NSStatusItemSelectionPadding",
			"_HIHideMenuBar", "AppleMenuBarVisibleInFullscreen", "AppleSpacesSwitchOnActivate",
			"AppleICUForce24HourTime", "AppleFirstWeekday", "AppleMeasurementUnits", "AppleMetricUnits", "AppleTemperatureUnit",
			"com.apple.swipescrolldirection", "com.apple.mouse.scaling", "com.apple.scrollwheel.scaling",
			"com.apple.trackpad.*", "com.apple.keyboard.fnState", "com.apple.sound.beep.*", "com.apple.sound.uiaudio.enabled",
			"com.apple.springing.*",
		}},
		{Domain: "NSGlobalDomain", CurrentHost: true, Comment: "Tap to click, trackpad gestures, modifier keys (this Mac's own copy)", Keys: []string{
			"com.apple.mouse.tapBehavior", "com.apple.trackpad.*", "com.apple.keyboard.modifiermapping.*",
		}, Drop: []string{"com.apple.trackpad.version"}},
		{Domain: "com.apple.dock", Comment: "Dock: size, hiding, apps and folders in it, hot corners", Keys: []string{
			"autohide", "autohide-delay", "autohide-time-modifier", "tilesize", "magnification", "largesize",
			"orientation", "mineffect", "minimize-to-application", "show-recents", "show-process-indicators",
			"launchanim", "static-only", "showhidden", "mru-spaces", "expose-group-apps", "expose-animation-duration",
			"scroll-to-open", "enable-spring-load-actions-on-all-items", "show*GestureEnabled",
			"wvous-*", "persistent-apps", "persistent-others",
		}},
		{Domain: "com.apple.finder", Comment: "Finder", Keys: []string{
			"AppleShowAllFiles", "ShowPathbar", "ShowStatusBar", "ShowSidebar", "ShowRecentTags", "ShowTabView",
			"FXPreferredViewStyle", "FXPreferredGroupBy", "FXArrangeGroupViewBy", "FXDefaultSearchScope",
			"FXEnableExtensionChangeWarning", "FXRemoveOldTrashItems", "WarnOnEmptyTrash",
			"_FXShowPosixPathInTitle", "_FXSortFoldersFirst", "_FXSortFoldersFirstOnDesktop",
			"NewWindowTarget", "NewWindowTargetPath", "ShowExternalHardDrivesOnDesktop", "ShowHardDrivesOnDesktop",
			"ShowMountedServersOnDesktop", "ShowRemovableMediaOnDesktop", "CreateDesktop", "QuitMenuItem",
			"FavoriteTagNames", "DisableAllAnimations", "StandardViewSettings", "DesktopViewSettings",
		}},
		{Domain: "com.apple.desktopservices", Comment: "No .DS_Store files on network and USB drives", Keys: []string{
			"DSDontWriteNetworkStores", "DSDontWriteUSBStores",
		}},
		{Domain: "com.apple.WindowManager", Comment: "Stage Manager, desktop clicks, window tiling", Drop: []string{"GloballyEnabledEver", "HasDisplayed*"}},
		{Domain: "com.apple.spaces", Comment: "Displays have separate Spaces", Keys: []string{"spans-displays"}},
		{Domain: "com.apple.AppleMultitouchTrackpad", Comment: "Trackpad", Drop: []string{"version"}},
		{Domain: "com.apple.driver.AppleBluetoothMultitouch.trackpad", Comment: "Magic Trackpad", Drop: []string{"version"}},
		{Domain: "com.apple.AppleMultitouchMouse", Comment: "Magic Mouse", Drop: []string{"version"}},
		{Domain: "com.apple.driver.AppleBluetoothMultitouch.mouse", Comment: "Magic Mouse (Bluetooth driver)", Drop: []string{"version"}},
		{Domain: "com.apple.HIToolbox", Comment: "Input sources and the fn/globe key", Keys: []string{
			"AppleEnabledInputSources", "AppleFnUsageType", "AppleDictationAutoEnable",
		}},
		{Domain: "com.apple.symbolichotkeys", Comment: "Keyboard shortcuts (System Settings, Keyboard, Shortcuts)", Keys: []string{"AppleSymbolicHotKeys"}},
		{Domain: "com.apple.screencapture", Comment: "Screenshots", Keys: []string{
			"location", "type", "style", "target", "target-*", "video", "disable-shadow", "show-thumbnail",
			"include-date", "showsCursor", "show-cursor",
		}},
		{Domain: "com.apple.menuextra.clock", Comment: "Menu bar clock", Drop: []string{"TimeAnnouncementsIntervalIdentifier"}},
		{Domain: "com.apple.controlcenter", Comment: "Menu bar items shown", Keys: []string{"NSStatusItem Visible *"}},
		{Domain: "com.apple.controlcenter", CurrentHost: true, Comment: "Menu bar items shown (this Mac's own copy)", Drop: []string{"LastSelected*"}},
		{Domain: "com.apple.universalaccess", Comment: "Accessibility (needs Full Disk Access for Terminal to write)", Keys: []string{
			"reduceMotion", "reduceTransparency", "increaseContrast", "differentiateWithoutColor",
			"mouseDriverCursorSize", "closeViewScrollWheelToggle", "showWindowTitlebarIcons", "showToolbarButtonShapes",
		}},
		{Domain: "com.apple.TimeMachine", Comment: "Time Machine", Keys: []string{"DoNotOfferNewDisksForBackup"}},
	},
	After: []string{
		"# Restart what reads these settings. Keyboard and trackpad changes need a log out.",
		"killall Dock Finder SystemUIServer ControlCenter 2>/dev/null",
		`echo "macOS settings applied. Log out and back in for keyboard and trackpad changes."`,
	},
}

// appSettings are apps whose settings live in a plain preferences domain.
// Sandboxed apps (Amphetamine, Klack, Antinote) keep theirs in containers macOS
// guards from other apps, so a nightly job can't read them. Raycast and Things
// sync on their own (Raycast cloud sync, Things Cloud).
var appSettings = []struct {
	ID, Label string
	Script    prefsScript
}{
	{"loop", "Loop", prefsScript{Title: "Loop settings", QuitApp: "Loop", Domains: []prefsDomain{
		{Domain: "com.MrKai77.Loop", Drop: []string{"timesLooped", "patchesApplied", "LuminareSettingsWindow*", "lastUsed*", "currentIcon"}},
	}}},
	{"cleanshot", "CleanShot X", prefsScript{Title: "CleanShot X settings", QuitApp: "CleanShot X", Domains: []prefsDomain{
		{Domain: "pl.maketheweb.cleanshotx", Drop: []string{"s0*", "QTIP_*", "MGR*", "last*", "updater*", "microphoneDeviceID", "AVDesktop*", "migrated", "stopRecordingPopupDisplayed"}},
	}}},
	{"tableplus", "TablePlus", prefsScript{Title: "TablePlus settings", QuitApp: "TablePlus", Domains: []prefsDomain{
		// ViewSetting is per-table column layout for every database ever opened.
		{Domain: "com.tinyapp.TablePlus", Drop: []string{"ViewSetting"}},
	}}},
	{"transmit", "Transmit", prefsScript{Title: "Transmit settings", QuitApp: "Transmit", Domains: []prefsDomain{
		// Favorites sync through Panic Sync; these are the app's preferences.
		{Domain: "com.panic.Transmit", Drop: []string{"Last*", "*SplitWidth", "PreferencesVersion", "SyncCursorData", "left.servers.*", "right.servers.*", "RemoteOutlineView*", "InfoDocked"}},
	}}},
	{"rex", "Rex", prefsScript{Title: "Rex settings", QuitApp: "Rex", Domains: []prefsDomain{
		{Domain: "com.superlogical.rex", Drop: []string{"Workspace.lastFocusedSession", "Workspace.programActivitySeen", "Workspace.launchKeyboardLayoutID", "rex.local-server.cached-route*", "RexSync.*", "Shortcuts.*Prompt", "rex.sync.*"}},
	}}},
}

func prefsManifest() []configEntry {
	out := []configEntry{{
		ID: "macos-defaults", Label: "macOS settings", Group: "macOS", RepoPath: "macos/defaults.sh",
		Generate: genPrefs(macosSettings), RestoreHint: "bash macos/defaults.sh",
	}}
	for _, a := range appSettings {
		out = append(out, configEntry{
			ID: a.ID + "-prefs", Label: a.Label + " settings", Group: "Apps", RepoPath: "apps/" + a.ID + ".sh",
			Generate: genPrefs(a.Script), RestoreHint: "bash apps/" + a.ID + ".sh",
		})
	}
	// Apps that keep settings in a plain file.
	out = append(out,
		configEntry{ID: "ghostty", Label: "Ghostty config", Group: "Apps", Source: "Library/Application Support/com.mitchellh.ghostty/config", RepoPath: "apps/ghostty/config"},
		configEntry{ID: "ghostty-xdg", Label: "Ghostty config", Group: "Apps", Source: ".config/ghostty/config", RepoPath: "apps/ghostty/xdg-config"},
		configEntry{ID: "rex-init", Label: "Rex init.lua", Group: "Apps", Source: ".config/rex/init.lua", RepoPath: "apps/rex/init.lua"},
	)
	return out
}
