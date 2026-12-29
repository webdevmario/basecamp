package main

import (
	"encoding/json"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"
)

// DevicesReport is what the Devices page shows.
type DevicesReport struct {
	CheckedAt string   `json:"checkedAt"`
	Devices   []Device `json:"devices"` // in address order
	Errors    []string `json:"errors"`
}

type Device struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // this-mac, router or device
	Name      string `json:"name"`
	Mine      bool   `json:"mine"`
	New       bool   `json:"new"` // joined after the first check, and not marked as the user's yet
	Connected bool   `json:"connected"`
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Maker     string `json:"maker"`
	Private   bool   `json:"private"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	Baseline  bool   `json:"baseline"`
}

const deviceNameMax = 80

// registerDevicesRoutes serves what the check in devices.go saw (404 until it has run once):
//
//	GET   /api/devices  every device seen so far
//	PATCH /api/devices  {"id", "name"?, "mine"?} changes one device; needs the X-Basecamp header
//
// PATCH answers with the new report and only writes devices-named.json: nothing changes on the
// network. One device at a time, so two open pages don't overwrite each other.
func registerDevicesRoutes(mux *http.ServeMux, dataDir string) {
	seenPath, namedPath := devicesPaths(dataDir)
	var mu sync.Mutex

	handle := func(edit func(r *http.Request, snap devicesSnapshot, named *devicesNamed) (int, string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if edit != nil && r.Header.Get("X-Basecamp") == "" {
				http.Error(w, "missing X-Basecamp header", http.StatusForbidden)
				return
			}
			mu.Lock()
			defer mu.Unlock()
			snap, err := loadWatchFile[devicesSnapshot](seenPath)
			if err == nil && snap.CheckedAt == "" && len(snap.Errors) == 0 { // missing, or damaged and set aside
				http.Error(w, "the check hasn't run yet", http.StatusNotFound)
				return
			}
			var named devicesNamed
			if err == nil {
				named, err = loadWatchFile[devicesNamed](namedPath)
			}
			if err == nil && edit != nil {
				r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
				if code, msg := edit(r, snap, &named); code != 0 {
					http.Error(w, msg, code)
					return
				}
				err = saveWatchFile(namedPath, named)
			}
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			dotWriteJSON(w, http.StatusOK, devicesReport(snap, named))
		}
	}
	mux.HandleFunc("GET /api/devices", handle(nil))
	mux.HandleFunc("PATCH /api/devices", handle(editDevice))
}

func editDevice(r *http.Request, snap devicesSnapshot, named *devicesNamed) (int, string) {
	var body struct {
		ID   string  `json:"id"`
		Name *string `json:"name"`
		Mine *bool   `json:"mine"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (body.Name == nil && body.Mine == nil) {
		return http.StatusBadRequest, "expected a device and its name, or whether it is yours"
	}
	if _, ok := snap.Devices[body.ID]; !ok {
		return http.StatusNotFound, "no such device"
	}
	d := named.Devices[body.ID]
	if body.Name != nil {
		d.Name = strings.TrimSpace(*body.Name)
		if utf8.RuneCountInString(d.Name) > deviceNameMax {
			return http.StatusBadRequest, "that name is too long"
		}
	}
	if body.Mine != nil {
		d.Mine = *body.Mine
	}
	if named.Devices == nil {
		named.Devices = map[string]namedDevice{}
	}
	named.Devices[body.ID] = d
	return 0, ""
}

func devicesReport(snap devicesSnapshot, named devicesNamed) DevicesReport {
	rep := DevicesReport{CheckedAt: snap.CheckedAt, Devices: []Device{}, Errors: snap.Errors}
	for id, s := range snap.Devices {
		n := named.Devices[id]
		d := Device{ID: id, Kind: "device", Name: n.Name, Mine: n.Mine, Connected: s.LastSeen == snap.CheckedAt,
			MAC: s.MAC, IP: s.IP, Maker: s.Maker, Private: privateMAC(s.MAC),
			FirstSeen: s.FirstSeen, LastSeen: s.LastSeen, Baseline: s.Baseline}
		switch {
		case id == thisMacID:
			d.Kind, d.Mine = "this-mac", true
		case s.Router:
			d.Kind, d.Mine = "router", true
		}
		d.New = !d.Mine && !s.Baseline
		rep.Devices = append(rep.Devices, d)
	}
	slices.SortFunc(rep.Devices, func(a, b Device) int {
		x, _ := netip.ParseAddr(a.IP) // an unreadable address sorts first
		y, _ := netip.ParseAddr(b.IP)
		if c := x.Compare(y); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return rep
}
