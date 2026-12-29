package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"sync"
	"time"
)

// WatchReport is what the Changes page shows.
type WatchReport struct {
	CheckedAt   string            `json:"checkedAt"`
	Protections []watchProtection `json:"protections"`
	Changes     []WatchChange     `json:"changes"`
	Startup     int               `json:"startup"`
	Profiles    int               `json:"profiles"`
	Errors      []string          `json:"errors"`
}

// watchPick names one change as the page showed it.
type watchPick struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}

// registerWatchRoutes serves what the check in watch.go saw (404 until it has run once):
//
//	GET  /api/watch         protections, and the changes to review
//	POST /api/watch/accept  {"changes": [{"id", "fingerprint"}]}; 409 when one changed again meanwhile
//	POST /api/watch/undo    takes back the last accept
//
// Both POSTs need the X-Basecamp header and answer with the new report. They only write
// watch-accepted.json: nothing on the Mac is turned on, off or removed.
func registerWatchRoutes(mux *http.ServeMux, dataDir string) {
	snapPath, accPath := watchPaths(dataDir)
	var mu sync.Mutex

	// handle loads both files, lets edit change what is accepted, and answers with the report.
	handle := func(edit func(r *http.Request, snap watchSnapshot, acc *watchAccepted) (int, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if edit != nil && r.Header.Get("X-Basecamp") == "" {
				http.Error(w, "missing X-Basecamp header", http.StatusForbidden)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			snap, err := loadWatchFile[watchSnapshot](snapPath)
			if err == nil && snap.CheckedAt == "" { // missing, or damaged and set aside
				http.Error(w, "the check hasn't run yet", http.StatusNotFound)
				return
			}
			var acc watchAccepted
			if err == nil {
				acc, err = loadWatchFile[watchAccepted](accPath)
			}
			if err == nil && edit != nil {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if code, msg := edit(r, snap, &acc); code != 0 {
					http.Error(w, msg, code)
					return
				}
				err = saveWatchFile(accPath, acc)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			dotWriteJSON(w, http.StatusOK, watchReport(snap, acc))
		}
	}

	mux.HandleFunc("GET /api/watch", handle(nil))
	mux.HandleFunc("POST /api/watch/accept", handle(acceptWatch))
	mux.HandleFunc("POST /api/watch/undo", handle(func(_ *http.Request, _ watchSnapshot, acc *watchAccepted) (int, string) {
		if acc.Undo == nil {
			return http.StatusConflict, "nothing to undo"
		}
		*acc = *acc.Undo
		return 0, ""
	}))
}

func acceptWatch(r *http.Request, snap watchSnapshot, acc *watchAccepted) (int, string) {
	var body struct {
		Changes []watchPick `json:"changes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Changes) == 0 {
		return http.StatusBadRequest, "expected the changes to accept"
	}
	pending := map[string]WatchChange{}
	for _, c := range watchChanges(snap, *acc) {
		pending[c.ID] = c
	}
	next := watchAccepted{Items: map[string]watchItem{}, Off: map[string]string{},
		Undo: &watchAccepted{Items: acc.Items, Off: acc.Off}}
	maps.Copy(next.Items, acc.Items)
	maps.Copy(next.Off, acc.Off)
	for _, pick := range body.Changes {
		c, ok := pending[pick.ID]
		if !ok || c.Fingerprint != pick.Fingerprint {
			return http.StatusConflict, "this changed since you opened the page"
		}
		if c.Group == watchProtect {
			next.Off[c.ID[len(watchProtect)+1:]] = fmtTime(time.Now())
		} else {
			next.Items[c.ID] = snap.Items[c.ID]
		}
	}
	*acc = next
	return 0, ""
}

func watchReport(snap watchSnapshot, acc watchAccepted) WatchReport {
	rep := WatchReport{CheckedAt: snap.CheckedAt, Protections: snap.Protections, Changes: watchChanges(snap, acc),
		Errors: snap.Errors}
	for _, it := range snap.Items {
		if it.Group == watchProfile {
			rep.Profiles++
		} else {
			rep.Startup++
		}
	}
	return rep
}
