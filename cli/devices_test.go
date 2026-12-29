package main

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// All addresses here are made up. 02:... addresses are private ones (a phone's).
const (
	idTV      = "00:00:5e:00:00:20"
	idPhone   = "02:00:5e:00:00:30"
	makersCSV = "Registry,Assignment,Organization Name,Organization Address\nMA-L,00005E,\"Example Devices, Inc.\",\"1 Main St\"\n"
)

var (
	mac    = answered("10.0.0.2", "00:00:5e:00:00:02", true)
	router = answered("10.0.0.1", "00:00:5e:00:00:01", false)
	tv     = answered("10.0.0.20", idTV, false)
	phone  = answered("10.0.0.30", idPhone, false)
)

func answered(ip, hw string, permanent bool) neighbor {
	m, err := net.ParseMAC(hw)
	if err != nil {
		panic(err)
	}
	return neighbor{IP: netip.MustParseAddr(ip), MAC: m, Permanent: permanent}
}

var testHome = homeNetwork{Router: netip.MustParseAddr("10.0.0.1"), Prefix: netip.MustParsePrefix("10.0.0.0/24")}

type fakeNetwork struct {
	t         *testing.T
	data      string
	env       devicesEnv
	list      []neighbor
	wakeErr   error
	downloads int
	makersErr error
	sendErr   error
}

func newFakeNetwork(t *testing.T) *fakeNetwork {
	f := &fakeNetwork{t: t, data: t.TempDir(), list: []neighbor{router, mac, tv}}
	f.env = devicesEnv{
		Now:       time.Now(), // the maker list's age is read from the file system
		Network:   func() (homeNetwork, error) { return testHome, nil },
		Neighbors: func() ([]neighbor, error, error) { return f.list, f.wakeErr, nil },
		GetMakers: func() ([]byte, error) { f.downloads++; return []byte(makersCSV), f.makersErr },
	}
	return f
}

// check runs one check 15 minutes after the last and returns the notifications it tried to send.
func (f *fakeNetwork) check() []string {
	f.t.Helper()
	var sent []string
	f.env.Now = f.env.Now.Add(15 * time.Minute)
	err := runDevices(f.data, f.env, func(title, body string) error {
		sent = append(sent, title+": "+body)
		return f.sendErr
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return sent
}

func (f *fakeNetwork) request(method, body string, header bool) (int, DevicesReport) {
	f.t.Helper()
	mux := http.NewServeMux()
	registerDevicesRoutes(mux, f.data)
	r := httptest.NewRequest(method, "/api/devices", strings.NewReader(body))
	if header {
		r.Header.Set("X-Basecamp", "1")
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	var rep DevicesReport
	if w.Code == http.StatusOK {
		if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
			f.t.Fatal(err)
		}
	}
	return w.Code, rep
}

func (f *fakeNetwork) device(id string) Device {
	f.t.Helper()
	_, rep := f.request("GET", "", false)
	for _, d := range rep.Devices {
		if d.ID == id {
			return d
		}
	}
	f.t.Fatalf("%s isn't in the report", id)
	return Device{}
}

func TestHomeDevices(t *testing.T) {
	got := homeDevices([]neighbor{
		router, mac, tv, tv,
		answered("10.0.0.3", "00:00:5e:00:00:03", true),  // this Mac's Wi-Fi
		answered("10.0.0.2", "00:00:5e:00:00:02", false), // and its Ethernet, seen from there
		{IP: netip.MustParseAddr("10.0.0.40")},           // nobody answered
		answered("10.0.0.255", "ff:ff:ff:ff:ff:ff", false),
		answered("169.254.1.1", "00:00:5e:00:00:50", false),
		answered("224.0.0.251", "01:00:5e:00:00:fb", true),
	}, testHome)
	if len(got) != 3 {
		t.Fatalf("want this Mac, the router and the TV, got %v", got)
	}
	if got[thisMacID].IP != "10.0.0.2" || !got["00:00:5e:00:00:01"].Router || got[idTV].IP != "10.0.0.20" {
		t.Errorf("got %v", got)
	}
}

func TestReadNeighbors(t *testing.T) {
	list, wakeErr, err := readNeighbors(strings.NewReader(`? (10.0.0.1) at 0:0:5e:0:0:1 on en0 ifscope [ethernet]
? (10.0.0.2) at 0:0:5e:0:0:2 on en0 ifscope permanent [ethernet]
? (10.0.0.9) at (incomplete) on en0 ifscope [ethernet]
not a neighbor
`))
	if err != nil || wakeErr != nil || !reflect.DeepEqual(list, []neighbor{router, mac}) {
		t.Errorf("got %v, %v, %v", list, wakeErr, err)
	}
	list, wakeErr, err = readNeighbors(strings.NewReader(wakeFailed + "not allowed\n? (10.0.0.1) at 0:0:5e:0:0:1 on en0 [ethernet]\n"))
	if err != nil || wakeErr == nil || wakeErr.Error() != "not allowed" || len(list) != 1 {
		t.Errorf("a failed wake is passed on: %v, %v, %v", list, wakeErr, err)
	}
}

func TestHostAddresses(t *testing.T) {
	list := hostAddresses(testHome.Prefix)
	if len(list) != 254 || list[0].String() != "10.0.0.1" || list[253].String() != "10.0.0.254" {
		t.Errorf("got %d addresses", len(list))
	}
	if hostAddresses(netip.MustParsePrefix("10.0.0.0/8")) != nil {
		t.Error("a huge network must not be walked")
	}
}

func TestDevicesNotifyOncePerNewDevice(t *testing.T) {
	f := newFakeNetwork(t)
	if sent := f.check(); len(sent) != 0 {
		t.Errorf("the first check is the starting point, sent %v", sent)
	}
	f.list = append(f.list, phone)
	f.sendErr = errors.New("no notifier")
	f.check()
	f.sendErr = nil
	if sent := f.check(); len(sent) != 1 || !strings.Contains(sent[0], "10.0.0.30") {
		t.Errorf("an unsent notification is tried again, sent %v", sent)
	}
	if sent := f.check(); len(sent) != 0 {
		t.Errorf("once per device, sent %v", sent)
	}
	if d := f.device(idPhone); !d.New || !d.Private || d.Maker != "" {
		t.Errorf("phone: %+v", d)
	}
	if d := f.device(idTV); d.New || d.Mine || d.Maker != "Example Devices" {
		t.Errorf("TV: %+v", d)
	}
}

func TestDeviceThatLeavesStaysListed(t *testing.T) {
	f := newFakeNetwork(t)
	f.check()
	seen := f.device(idTV)
	f.list = []neighbor{router, mac}
	f.check()
	gone := f.device(idTV)
	if gone.Connected || gone.LastSeen != seen.LastSeen {
		t.Errorf("got %+v", gone)
	}
	f.list = append(f.list, tv)
	if sent := f.check(); len(sent) != 0 || !f.device(idTV).Connected {
		t.Errorf("a device that comes back isn't new, sent %v", sent)
	}
}

func TestDevicesFailedChecks(t *testing.T) {
	f := newFakeNetwork(t)
	if code, _ := f.request("GET", "", false); code != http.StatusNotFound {
		t.Errorf("before the first check: %d", code)
	}
	f.list = nil // what macOS answers without the Local Network permission
	f.check()
	if _, rep := f.request("GET", "", false); len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], "Local Network") {
		t.Errorf("a blocked first check says how to allow it: %+v", rep)
	}
	f.list = []neighbor{router, mac, tv}
	if sent := f.check(); len(sent) != 0 {
		t.Errorf("the first check that works is the starting point, sent %v", sent)
	}
	before := f.device(idTV)
	f.list = nil
	f.check()
	_, rep := f.request("GET", "", false)
	if len(rep.Errors) != 1 || f.device(idTV) != before {
		t.Errorf("a failed check keeps the list and says so: %+v", rep)
	}
	f.list = []neighbor{router, mac, tv}
	f.wakeErr = errors.New("not allowed")
	f.check()
	if _, rep = f.request("GET", "", false); len(rep.Errors) != 1 || !strings.Contains(rep.Errors[0], "Local Network") {
		t.Errorf("errors: %v", rep.Errors)
	}
}

func TestDamagedDeviceListIsNotTrusted(t *testing.T) {
	f := newFakeNetwork(t)
	f.check()
	seenPath, _ := devicesPaths(f.data)
	if err := os.WriteFile(seenPath, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if sent := f.check(); len(sent) != 1 || !f.device(idTV).New {
		t.Errorf("everything not marked as mine is worth a look again, sent %v", sent)
	}
	if !fileExists(seenPath + ".bad") {
		t.Error("the damaged file is kept aside")
	}
}

func TestEditDevice(t *testing.T) {
	f := newFakeNetwork(t)
	f.check()
	f.list = append(f.list, phone)
	f.check()
	if code, _ := f.request("PATCH", `{"id":"`+idTV+`","mine":true}`, false); code != http.StatusForbidden {
		t.Errorf("without the header: %d", code)
	}
	for body, want := range map[string]int{
		`{"id":"` + idTV + `"}`:                  http.StatusBadRequest,
		`not json`:                               http.StatusBadRequest,
		`{"id":"00:00:5e:00:00:99","mine":true}`: http.StatusNotFound,
		`{"id":"` + idTV + `","name":"` + strings.Repeat("a", 81) + `"}`: http.StatusBadRequest,
	} {
		if code, _ := f.request("PATCH", body, true); code != want {
			t.Errorf("%.40s: %d, want %d", body, code, want)
		}
	}
	f.request("PATCH", `{"id":"`+idTV+`","name":" Living room TV ","mine":true}`, true)
	f.request("PATCH", `{"id":"`+idPhone+`","name":"Phone","mine":true}`, true)
	f.request("PATCH", `{"id":"`+idPhone+`","mine":false}`, true)
	f.check()
	if d := f.device(idTV); d.Name != "Living room TV" || !d.Mine {
		t.Errorf("TV: %+v", d)
	}
	if d := f.device(idPhone); d.Name != "Phone" || d.Mine || !d.New {
		t.Errorf("phone: %+v", d)
	}
	_, namedPath := devicesPaths(f.data)
	if info, err := os.Stat(namedPath); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the names are private to this user: %v %v", info, err)
	}
}

func TestMakersList(t *testing.T) {
	f := newFakeNetwork(t)
	f.makersErr = errors.New("offline")
	f.check()
	f.check()
	if f.downloads != 1 || f.device(idTV).Maker != "" {
		t.Errorf("after a failed download wait a day, tried %d times", f.downloads)
	}
	f.makersErr = nil
	f.env.Now = f.env.Now.Add(24 * time.Hour)
	f.check()
	f.check()
	if f.downloads != 2 || f.device(idTV).Maker != "Example Devices" {
		t.Errorf("downloaded %d times, maker %q", f.downloads, f.device(idTV).Maker)
	}

	f.env.GetMakers = func() ([]byte, error) { return []byte("<html>sorry</html>"), nil }
	f.env.Now = f.env.Now.Add(makersMaxAge)
	f.check()
	data, err := os.ReadFile(filepath.Join(f.data, "makers.csv"))
	if err != nil || string(data) != makersCSV {
		t.Errorf("a wrong answer must not replace the list: %q %v", data, err)
	}
}

func TestShortMaker(t *testing.T) {
	for in, want := range map[string]string{
		"Example Devices, Inc.": "Example Devices",
		"Example Co., Ltd.":     "Example",
		"Inc":                   "Inc",
		"Example":               "Example",
	} {
		if got := shortMaker(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
