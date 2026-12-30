package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"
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
	Called    string `json:"called"` // the name it gives itself
	Page      bool   `json:"page"`   // it has a web page at its home address
	Private   bool   `json:"private"`
	Extender  bool   `json:"extender"` // on the network through a Wi-Fi extender; mac is empty when that hides it
	Wired     bool   `json:"wired"`
	Network   string `json:"network"` // the Wi-Fi network it is on, empty when the router doesn't say
	Band      string `json:"band"`    // such as "5 GHz"
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	Baseline  bool   `json:"baseline"`
}

const deviceNameMax = 80

// registerDevicesRoutes serves what the check in devices.go saw (404 until it has run once):
//
//	GET   /api/devices  every device seen so far
//	PATCH /api/devices  {"id", "name"?, "mine"?} changes one device; needs the X-Basecamp header
//	POST  /api/devices/check  checks now and answers when it is done; needs the header too
//
// PATCH answers with the new report and only writes devices-named.json: nothing changes on the
// network. One device at a time, so two open pages don't overwrite each other.
func registerDevicesRoutes(mux *http.ServeMux, dataDir string, startCheck func() error) {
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

	report := handle(nil)
	var checking sync.Mutex
	mux.HandleFunc("POST /api/devices/check", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Basecamp") == "" {
			http.Error(w, "missing X-Basecamp header", http.StatusForbidden)
			return
		}
		if !checking.TryLock() {
			http.Error(w, "a check is already running", http.StatusConflict)
			return
		}
		defer checking.Unlock()
		ctx, cancel := context.WithTimeout(r.Context(), devicesCheckTimeout)
		defer cancel()
		if err := checkDevicesNow(ctx, seenPath, startCheck); err != nil {
			log.Printf("devices: check now: %v", err)
			code := http.StatusInternalServerError
			if errors.Is(err, context.DeadlineExceeded) {
				code = http.StatusGatewayTimeout
			}
			http.Error(w, err.Error(), code)
			return
		}
		report(w, r)
	})
}

const devicesCheckTimeout = time.Minute

// checkRetry is how long Check now waits before it asks again. Tests shorten it.
var checkRetry = 2 * time.Second

// checkDevicesNow starts a check and waits until it has saved what it saw, or why it couldn't look.
// It keeps asking, because a job that is just finishing has already saved and can't be started again
// until it ends.
func checkDevicesNow(ctx context.Context, seenPath string, start func() error) error {
	before := fileModTime(seenPath)
	if err := start(); err != nil {
		return err
	}
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	again := time.NewTicker(checkRetry)
	defer again.Stop()
	for fileModTime(seenPath).Equal(before) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-again.C:
			_ = start() // the first one worked, so a job may be running: only the file counts now
		case <-tick.C:
		}
	}
	return nil
}

// startJobsCheck has launchd run the background check now. This server can't look itself: macOS
// shows the neighbor list only to that job's shell (devices_neighbors.go). When the job is already
// running, launchd leaves it running.
func startJobsCheck() error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "launchctl", "kickstart", fmt.Sprintf("gui/%d/com.basecamp-jobs", os.Getuid())).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl: %w: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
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
			MAC: s.MAC, IP: s.IP, Maker: s.Maker, Called: s.Called, Page: s.Page, Private: privateMAC(s.MAC), Extender: s.Extender != "",
			Wired: s.Link.Wired, Network: s.Link.Network, Band: s.Link.Band,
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
