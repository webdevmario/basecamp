package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNamedShell(t *testing.T) {
	home := t.TempDir()
	got := namedShell(home, "com.basecamp-jobs")
	want := filepath.Join(home, ".local", "libexec", "launchers", "basecamp-jobs")
	if got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	if target, _ := os.Readlink(got); target != "/bin/bash" {
		t.Fatalf("link points at %q", target)
	}
	if again := namedShell(home, "com.basecamp-jobs"); again != want {
		t.Fatalf("second call: %s", again)
	}
	if n := namedShell(home, "com.webdevmario.side.board"); filepath.Base(n) != "side-board" {
		t.Fatalf("label naming: %s", n)
	}
	// A link that isn't ours is left alone, and the job still runs through plain bash.
	other := filepath.Join(home, ".local", "libexec", "launchers", "clash")
	os.Symlink("/bin/zsh", other)
	if n := namedShell(home, "com.clash"); n != "/bin/bash" {
		t.Fatalf("clash: %s", n)
	}
	for _, l := range []string{"com.sh", "com.bash", "com."} {
		if n := namedShell(home, l); n != "/bin/bash" {
			t.Fatalf("%s: %s", l, n)
		}
	}
	// It runs like bash.
	out, err := exec.Command(got, "-c", "echo $BASH_VERSION").Output()
	if err != nil || !strings.HasPrefix(string(out), "3.") && !strings.HasPrefix(string(out), "5.") {
		t.Fatalf("run: %v %q", err, out)
	}
}

func TestNightlyPlistNamedShell(t *testing.T) {
	p := nightlyPlist("/h/.local/libexec/launchers/basecamp-dotfiles", "/b", "/r", "/l", 3, 0)
	if !strings.Contains(p, "<string>/h/.local/libexec/launchers/basecamp-dotfiles</string><string>-c</string>") {
		t.Fatalf("plist doesn't start the named shell:\n%s", p)
	}
}
