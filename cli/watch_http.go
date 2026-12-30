package main

import (
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strings"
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
	History     []watchHistory    `json:"history"` // newest first
}

// watchHistory is one accepted change. Kept says why it can't be undone, when it can't.
type watchHistory struct {
	At     string      `json:"at"`
	Change WatchChange `json:"change"`
	Kept   string      `json:"kept,omitempty"`
}

const maxWatchHistory = 100

// watchPick names one change as the page showed it.
type watchPick struct {
	ID          string `json:"id"`
	Fingerprint string `json:"fingerprint"`
}

// registerWatchRoutes serves what the check in watch.go saw (404 until it has run once):
//
//	GET  /api/watch         protections, and the changes to review
//	POST /api/watch/accept  {"changes": [{"id", "fingerprint"}]}; 409 when one changed again meanwhile
//	POST /api/watch/undo    {"id", "at"} of one accept in the history; 409 when it can't be undone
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
			added := err == nil && rememberSettings(snap, acc)
			if err == nil && edit != nil {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if code, msg := edit(r, snap, &acc); code != 0 {
					http.Error(w, msg, code)
					return
				}
			}
			if err == nil && (edit != nil || added) {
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
	mux.HandleFunc("POST /api/watch/undo", handle(undoWatch))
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
	at := fmtTime(time.Now())
	next := watchAccepted{Items: map[string]watchItem{}, Off: map[string]string{}}
	maps.Copy(next.Items, acc.Items)
	maps.Copy(next.Off, acc.Off)
	for _, pick := range body.Changes {
		c, ok := pending[pick.ID]
		if !ok || c.Fingerprint != pick.Fingerprint {
			return http.StatusConflict, "this changed since you opened the page"
		}
		delete(pending, pick.ID)
		done := watchDone{At: at, Change: c}
		if id, protection := strings.CutPrefix(c.ID, watchProtect+":"); protection {
			done.WasOff = acc.Off[id]
			next.Off[id] = at
		} else {
			if was, known := acc.Items[c.ID]; known {
				done.Was = &was
			}
			next.Items[c.ID] = snap.Items[c.ID]
		}
		next.History = append(next.History, done)
	}
	next.History = append(next.History, acc.History...)
	next.History = next.History[:min(len(next.History), maxWatchHistory)]
	*acc = next
	return 0, ""
}

// undoWatch puts back what was accepted before one entry of the history, so its change is to review again.
func undoWatch(r *http.Request, snap watchSnapshot, acc *watchAccepted) (int, string) {
	var body struct {
		ID string `json:"id"`
		At string `json:"at"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ID == "" {
		return http.StatusBadRequest, "expected the change to undo"
	}
	i := slices.IndexFunc(acc.History, func(d watchDone) bool { return d.Change.ID == body.ID && d.At == body.At })
	if i < 0 {
		return http.StatusConflict, "that isn't in the history any more"
	}
	if why := undoBlocked(snap, *acc, i); why != "" {
		return http.StatusConflict, why
	}
	done := acc.History[i]
	id, protection := strings.CutPrefix(body.ID, watchProtect+":")
	switch {
	case protection && done.WasOff != "":
		acc.Off[id] = done.WasOff
	case protection:
		delete(acc.Off, id)
	case done.Was != nil:
		acc.Items[id] = *done.Was
	default:
		delete(acc.Items, id)
	}
	acc.History = slices.Delete(acc.History, i, i+1)
	return 0, ""
}

// undoBlocked says why an accept can't be undone, or "" when it can.
func undoBlocked(snap watchSnapshot, acc watchAccepted, i int) string {
	id := acc.History[i].Change.ID
	if slices.ContainsFunc(acc.History[:i], func(d watchDone) bool { return d.Change.ID == id }) {
		return "Accepted again since"
	}
	if protection, ok := strings.CutPrefix(id, watchProtect+":"); ok {
		for _, p := range snap.Protections {
			if p.ID == protection && p.Known == "off" {
				return ""
			}
		}
		return "Back on now"
	}
	if _, there := snap.Items[id]; !there {
		return "No longer on this Mac"
	}
	return ""
}

func watchReport(snap watchSnapshot, acc watchAccepted) WatchReport {
	rep := WatchReport{CheckedAt: snap.CheckedAt, Protections: snap.Protections, Changes: watchChanges(snap, acc),
		Errors: snap.Errors, History: []watchHistory{}}
	for i, d := range acc.History {
		rep.History = append(rep.History, watchHistory{At: d.At, Change: d.Change, Kept: undoBlocked(snap, acc, i)})
	}
	for _, it := range snap.Items {
		if it.Group == watchProfile {
			rep.Profiles++
		} else {
			rep.Startup++
		}
	}
	return rep
}
