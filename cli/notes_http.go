package main

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
)

// registerNotesRoutes keeps the per-item notes in dataDir/notes.json, so they are the
// same on every device instead of living in one browser's localStorage.
//
//	GET   /api/notes   {"categoryId::itemName": "note", ...}
//	PATCH /api/notes   merges the given notes in; an empty note deletes that key
//	PUT   /api/notes   replaces the whole map (kept for older pages)
//
// The page sends PATCH with only the note that changed, so two devices editing different
// notes never overwrite each other.
func registerNotesRoutes(mux *http.ServeMux, dataDir string) {
	path := filepath.Join(dataDir, "notes.json")
	var mu sync.Mutex

	mux.HandleFunc("GET /api/notes", func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		notes, err := readNotes(path)
		mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		json.NewEncoder(w).Encode(notes)
	})

	mux.HandleFunc("PATCH /api/notes", func(w http.ResponseWriter, r *http.Request) {
		changes, ok := decodeNotes(w, r)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		notes, err := readNotes(path)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		for k, v := range changes {
			if v == "" {
				delete(notes, k)
			} else {
				notes[k] = v
			}
		}
		writeNotes(w, path, notes)
	})

	mux.HandleFunc("PUT /api/notes", func(w http.ResponseWriter, r *http.Request) {
		notes, ok := decodeNotes(w, r)
		if !ok {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		writeNotes(w, path, notes)
	})
}

// readNotes returns the stored notes, or an empty map when the file is missing. A file that
// isn't a JSON object of strings (hand-edited, cut short) is kept aside as notes.json.bad
// and reads as empty, so one bad file doesn't take the notes feature down.
func readNotes(path string) (map[string]string, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return map[string]string{}, nil
	}
	if err != nil {
		return nil, err
	}
	var notes map[string]string
	if err := json.Unmarshal(data, &notes); err != nil || notes == nil {
		if err := os.Rename(path, path+".bad"); err != nil {
			return nil, err // still in place: reading it as empty would let the next save replace it
		}
		log.Printf("notes: %s is not a JSON object of notes; moved to %s.bad", path, path)
		return map[string]string{}, nil
	}
	return notes, nil
}

func decodeNotes(w http.ResponseWriter, r *http.Request) (map[string]string, bool) {
	var notes map[string]string
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&notes); err != nil || notes == nil {
		http.Error(w, "expected a JSON object of string notes", http.StatusBadRequest)
		return nil, false
	}
	return notes, true
}

func writeNotes(w http.ResponseWriter, path string, notes map[string]string) {
	data, _ := json.MarshalIndent(notes, "", "  ")
	if err := writeFileAtomic(path, data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
