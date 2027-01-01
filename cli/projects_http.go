package main

import (
	"encoding/json"
	"log"
	"net/http"
	"sync"
)

// registerProjectsRoutes serves the Projects page:
//
//	GET  /api/projects       every repo, checked live (about a second for 30 repos)
//	POST /api/projects/tidy  {"path"} tidies one repo, {} all of them; needs the X-Basecamp header
//
// Tidying answers with what it did. See projects_tidy.go for what it may remove.
func registerProjectsRoutes(mux *http.ServeMux, dataDir string) {
	var mu sync.Mutex // one check or tidy-up at a time

	mux.HandleFunc("GET /api/projects", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		dotWriteJSON(w, http.StatusOK, buildProjectsReport(dataDir))
	})

	mux.HandleFunc("POST /api/projects/tidy", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Basecamp") == "" {
			http.Error(w, "missing X-Basecamp header", http.StatusForbidden)
			return
		}
		var body struct {
			Path string `json:"path"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&body); err != nil {
			http.Error(w, "expected a repo's path, or {} for all of them", http.StatusBadRequest)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		// The page only names a repo. What to remove is worked out here, from the repo as it is now.
		found := false
		res := TidyResult{Removed: []TidiedBranch{}, Failed: []TidyFailure{}}
		for _, p := range buildProjectsReport(dataDir).Projects {
			if body.Path == "" || p.Path == body.Path {
				found = true
				tidyProject(p, &res)
			}
		}
		if !found && body.Path != "" {
			http.Error(w, "no such project", http.StatusNotFound)
			return
		}
		for _, b := range res.Removed {
			log.Printf("tidy: %s: removed branch %s (was %s)", b.Project, b.Branch, b.Was)
		}
		if res.Worktrees > 0 {
			log.Printf("tidy: forgot %s whose folder was gone", plural(res.Worktrees, "worktree"))
		}
		for _, f := range res.Failed {
			log.Printf("tidy: %s: %s: %s", f.Project, f.What, f.Why)
		}
		dotWriteJSON(w, http.StatusOK, res)
	})
}
