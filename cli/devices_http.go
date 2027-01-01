package main

import (
	"cmp"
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
	Checks    []stay   `json:"checks"` // when the checks ran, so a gap in them isn't taken for a device that left
}

type Device struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"` // this-mac, router or device
	Name       string `json:"name"`
	Mine       bool   `json:"mine"`
	New        bool   `json:"new"` // joined after the first check, and not marked as the user's yet
	Connected  bool   `json:"connected"`
	MAC        string `json:"mac"`
	IP         string `json:"ip"`
	Maker      string `json:"maker"`
	Called     string `json:"called"` // the name it gives itself
	Page       bool   `json:"page"`   // it has a web page at its home address
	Private    bool   `json:"private"`
	Extender   bool   `json:"extender"` // on the network through a Wi-Fi extender; mac is empty when that hides it
	Wired      bool   `json:"wired"`
	Network    string `json:"network"`    // the Wi-Fi network it is on, empty when the router doesn't say
	Band       string `json:"band"`       // such as "5 GHz"
	RouterName string `json:"routerName"` // what the router calls it, which can be a guess
	FirstSeen  string `json:"firstSeen"`
	LastSeen   string `json:"lastSeen"`
	Baseline   bool   `json:"baseline"`

	Addresses []DeviceAddress `json:"addresses"` // every address it uses, the first one known first

	Stays []stay      `json:"stays"` // when it was home (devices_history.go)
	With  []companion `json:"with"`  // the user's devices that come and go with it
	Turns []companion `json:"turns"` // the ones that leave when it comes, so it may be one of them
}

// DeviceAddress is one way a device was seen (devices_same.go). Its ID is the device's own for the first.
type DeviceAddress struct {
	ID        string `json:"id"`
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Extender  bool   `json:"extender"`
	Connected bool   `json:"connected"`
	LastSeen  string `json:"lastSeen"`
}

const deviceNameMax = 80

// registerDevicesRoutes serves what the check in devices.go saw (404 until it has run once):
//
//	GET   /api/devices  every device seen so far
//	PATCH /api/devices  {"id", "name"?, "mine"?} changes one device; needs the X-Basecamp header
//	PATCH /api/devices  {"id", "sameAs"} says it is another address of that device, or with "" that it isn't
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
		ID     string  `json:"id"`
		Name   *string `json:"name"`
		Mine   *bool   `json:"mine"`
		SameAs *string `json:"sameAs"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (body.Name == nil && body.Mine == nil) == (body.SameAs == nil) {
		return http.StatusBadRequest, "expected a device and its name, whether it is yours, or which device it is"
	}
	if _, ok := snap.Devices[body.ID]; !ok {
		return http.StatusNotFound, "no such device"
	}
	joined := named.owner(body.ID, snap.Devices) != body.ID
	if body.SameAs != nil && *body.SameAs == "" {
		if !joined {
			return http.StatusConflict, "that is already a device of its own"
		}
		setSameAs(named, body.ID, "")
		return 0, ""
	}
	if joined { // by a check, while the page was open
		return http.StatusConflict, "that is now one of another device's addresses"
	}
	if body.SameAs != nil {
		return joinDevice(body.ID, *body.SameAs, snap, named)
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

// joinDevice makes a device, with every address it has, part of one of the user's.
func joinDevice(id, to string, snap devicesSnapshot, named *devicesNamed) (int, string) {
	target, ok := snap.Devices[to]
	if !ok {
		return http.StatusNotFound, "no such device"
	}
	if to == id || !canJoin(id, snap.Devices[id]) || !canJoin(to, target) {
		return http.StatusBadRequest, "those can't be the same device"
	}
	if !named.Devices[to].Mine || named.owner(to, snap.Devices) != to {
		return http.StatusConflict, "that isn't one of your devices anymore"
	}
	var addresses []string
	for a := range snap.Devices {
		if named.owner(a, snap.Devices) == id {
			addresses = append(addresses, a)
		}
	}
	for _, a := range addresses {
		setSameAs(named, a, to)
	}
	return 0, ""
}

func setSameAs(named *devicesNamed, id, to string) {
	if named.SameAs == nil {
		named.SameAs = map[string]string{}
	}
	named.SameAs[id] = to
}

func devicesReport(snap devicesSnapshot, named devicesNamed) DevicesReport {
	rep := DevicesReport{CheckedAt: snap.CheckedAt, Devices: []Device{}, Errors: snap.Errors,
		Checks: recentStays(snap.Checks, snap.CheckedAt)}
	groups := map[string][]string{}
	for id := range snap.Devices {
		device := named.owner(id, snap.Devices)
		groups[device] = append(groups[device], id)
	}
	for id, addresses := range groups {
		rep.Devices = append(rep.Devices, reportDevice(id, addresses, snap, named.Devices[id]))
	}
	addCompanions(rep.Devices, snap.Checks)
	for i, d := range rep.Devices {
		rep.Devices[i].Stays = recentStays(d.Stays, snap.CheckedAt)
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

// reportDevice shows a device as it was seen last, at the newest address when there are two.
func reportDevice(id string, addresses []string, snap devicesSnapshot, n namedDevice) Device {
	when := parseTime
	slices.SortFunc(addresses, func(a, b string) int {
		if a == id { // the device's own entry first
			return -1
		}
		if b == id {
			return 1
		}
		return cmp.Or(when(snap.Devices[a].FirstSeen).Compare(when(snap.Devices[b].FirstSeen)), strings.Compare(a, b))
	})
	first := snap.Devices[id]
	s := first
	for _, a := range addresses[1:] {
		if d := snap.Devices[a]; !when(d.LastSeen).Before(when(s.LastSeen)) {
			s = d
		}
	}
	d := Device{ID: id, Kind: "device", Name: n.Name, Mine: n.Mine, Connected: s.LastSeen == snap.CheckedAt,
		MAC: s.MAC, IP: s.IP, Maker: s.Maker, Called: s.Called, Page: s.Page, Private: privateMAC(s.MAC), Extender: s.Extender != "",
		Wired: s.Link.Wired, Network: s.Link.Network, Band: s.Link.Band, RouterName: s.Link.Name,
		FirstSeen: first.FirstSeen, LastSeen: s.LastSeen, Baseline: first.Baseline}
	for _, a := range addresses {
		e := snap.Devices[a]
		d.Stays = joinStays(d.Stays, e.Stays)
		d.Maker, d.Called = cmp.Or(d.Maker, e.Maker), cmp.Or(d.Called, e.Called)
		if when(e.FirstSeen).Before(when(d.FirstSeen)) {
			d.FirstSeen = e.FirstSeen
		}
		d.Addresses = append(d.Addresses, DeviceAddress{ID: a, MAC: e.MAC, IP: e.IP, Extender: e.Extender != "",
			Connected: e.LastSeen == snap.CheckedAt, LastSeen: e.LastSeen})
	}
	switch {
	case id == thisMacID:
		d.Kind, d.Mine = "this-mac", true
	case first.Router:
		d.Kind, d.Mine = "router", true
	}
	d.New = !d.Mine && !d.Baseline
	return d
}
