package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAgentStatus(t *testing.T) {
	for output, want := range map[string]string{
		"": "unloaded",
		"agent = {\n\tstate = waiting\n\t\tstate = running\n}": "loaded",
		"agent = {\n\tstate = running\n}":                      "running",
		"agent = {\n\tpid = 123\n}":                            "running",
	} {
		if got := agentStatus(parseLaunchctlPrint(output)); got != want {
			t.Errorf("%q: got %s, want %s", output, got, want)
		}
	}
}

func TestBrewService(t *testing.T) {
	for line, want := range map[string]string{
		"Name Status User File":           "",
		"postgresql@16 started user file": "running",
		"redis none":                      "stopped",
		"httpd error 256 user file":       "failed",
		"Warning: something changed":      "",
	} {
		item, ok := brewService(line)
		if ok != (want != "") || item.Status != want {
			t.Errorf("%q: %#v", line, item)
		}
	}
}

func TestPackageParsing(t *testing.T) {
	if _, err := npmPackages("not a report"); err == nil {
		t.Fatal("accepted invalid npm output")
	}
	items, err := npmPackages(`{"dependencies":{"npm":{"version":"11"},"tslint":{"version":"6"},"@org/pkg":{"version":"1.0-beta","dependencies":{"nested":{"version":"2"}}},"missing":{}}}`)
	if err != nil || len(items) != 2 || items[0].Name != "@org/pkg" || items[0].Detail != "1.0-beta · npm" || items[1].Status != "stale" {
		t.Fatal(items)
	}
	for _, line := range []string{"pip==1", "some warning", "a==", "==1", "a==1==2"} {
		if _, _, ok := pipPackage(line); ok {
			t.Errorf("accepted %q", line)
		}
	}
	if n, v, ok := pipPackage(" project-name==1.2+local "); !ok || n != "project-name" || v != "1.2+local" {
		t.Fatal(n, v)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "package.json"), []byte(`{"nested":{"version":"wrong"},"version":"2.4"}`), 0600); err != nil {
		t.Fatal(err)
	}
	if v := readPackageVersion(dir); v != "2.4" {
		t.Fatal(v)
	}
}

func TestInventoryOutput(t *testing.T) {
	if runtimeVersion("", "ruby") != "" || runtimeVersion("ruby", "ruby") != "" || runtimeVersion("deno 2.3 (stable)", "deno") != "2.3" {
		t.Fatal("invalid runtime parse")
	}
	if extensionLine.MatchString("Warning: ignoring invalid option") || !extensionLine.MatchString("publisher.my-ext@1.2.3-beta.1") {
		t.Fatal("invalid extension parse")
	}
}

func TestIncompleteServices(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("PATH", t.TempDir())
	cat := scanServices()
	if len(cat.Warnings) != 1 || len(cat.Items) != 0 {
		t.Fatalf("failed login check should be visible: %+v", cat)
	}
}
