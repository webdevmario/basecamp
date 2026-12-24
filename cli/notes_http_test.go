package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func notesServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	dir := t.TempDir()
	mux := http.NewServeMux()
	registerNotesRoutes(mux, dir)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, filepath.Join(dir, "notes.json")
}

func notesDo(t *testing.T, srv *httptest.Server, method, body string) map[string]string {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+"/api/notes", strings.NewReader(body))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode >= 300 {
		t.Fatalf("%s: status %d", method, res.StatusCode)
	}
	res, err = http.Get(srv.URL + "/api/notes")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var got map[string]string
	if err := json.NewDecoder(res.Body).Decode(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// Two devices each change a different note: both notes survive.
func TestNotesPatchMerges(t *testing.T) {
	srv, _ := notesServer(t)
	notesDo(t, srv, "PATCH", `{"a::x":"from the laptop"}`)
	got := notesDo(t, srv, "PATCH", `{"b::y":"from the phone"}`)
	if got["a::x"] != "from the laptop" || got["b::y"] != "from the phone" {
		t.Fatalf("got %v", got)
	}
	got = notesDo(t, srv, "PATCH", `{"a::x":""}`)
	if _, ok := got["a::x"]; ok || len(got) != 1 {
		t.Fatalf("empty note should delete the key, got %v", got)
	}
}

// A corrupt or null notes.json reads as empty and is kept aside, not served as-is.
func TestNotesCorruptFile(t *testing.T) {
	for _, bad := range []string{"null", "{not json", `["a"]`} {
		srv, path := notesServer(t)
		os.WriteFile(path, []byte(bad), 0o644)
		got := notesDo(t, srv, "PATCH", `{"a::x":"kept"}`)
		if len(got) != 1 || got["a::x"] != "kept" {
			t.Fatalf("%q: got %v", bad, got)
		}
		if _, err := os.Stat(path + ".bad"); err != nil {
			t.Fatalf("%q: the bad file should be kept aside: %v", bad, err)
		}
	}
}

// If the corrupt file can't be moved aside it must stay as it is: a save that read it as empty
// would replace the only copy.
func TestNotesCorruptFileThatCannotMove(t *testing.T) {
	srv, path := notesServer(t)
	os.WriteFile(path, []byte("{not json"), 0o644)
	os.Chmod(filepath.Dir(path), 0o500)
	t.Cleanup(func() { os.Chmod(filepath.Dir(path), 0o700) })
	req, _ := http.NewRequest("PATCH", srv.URL+"/api/notes", strings.NewReader(`{"a::x":"new"}`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("status %d, want 500", res.StatusCode)
	}
	if got, _ := os.ReadFile(path); string(got) != "{not json" {
		t.Fatalf("the file changed: %q", got)
	}
}

func TestNotesRejectsNonObject(t *testing.T) {
	srv, _ := notesServer(t)
	req, _ := http.NewRequest("PATCH", srv.URL+"/api/notes", strings.NewReader(`null`))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("status %d, want 400", res.StatusCode)
	}
}

func TestClipRunes(t *testing.T) {
	if got := clip("héllo wörld", 7); got != "héllo w…" {
		t.Fatalf("got %q", got)
	}
	if got := clip("short", 10); got != "short" {
		t.Fatalf("got %q", got)
	}
}

// launchd's run count starts over after a reload or reboot (30 before, 1 now): that is a new run.
func TestObserveRunsAfterCounterReset(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "com.x.plist"), []byte(`{"Label":"com.x","ProgramArguments":["x"],"StartInterval":60}`), 0o644)
	runs := 1
	env := jobsEnv{
		Now: at("2026-12-11 10:00"), Loc: chicago, AgentsDir: dir,
		ReadPlist: os.ReadFile,
		Launchctl: func(string) string { return fmt.Sprintf("x = {\n\truns = %d\n}\n", runs) },
	}
	state := jobsState{Runs: map[string]runCount{"com.x": {Runs: 30, ChangedAt: "2026-12-10T09:00:00-06:00"}}}
	if got := observeRuns(&state, env); !got["com.x"].Equal(env.Now) {
		t.Fatalf("reset to 1 should count as a run now, got %v", got["com.x"])
	}
	env.Now = at("2026-12-11 10:15")
	if got := observeRuns(&state, env); got["com.x"].Equal(env.Now) {
		t.Fatal("same count again is not a new run")
	}
	runs = 0 // reloaded, not run yet
	if got := observeRuns(&state, env); got["com.x"].Equal(env.Now) {
		t.Fatal("a count of 0 is not a run")
	}
}
