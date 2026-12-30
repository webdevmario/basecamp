package main

import (
	"context"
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
	details   map[string]deviceDetails // by home address
	sendErr   error
	start     func() error // what Check now starts
}

func newFakeNetwork(t *testing.T) *fakeNetwork {
	f := &fakeNetwork{t: t, data: t.TempDir(), list: []neighbor{router, mac, tv}}
	f.env = devicesEnv{
		Now:       time.Now(), // the maker list's age is read from the file system
		Network:   func() (homeNetwork, error) { return testHome, nil },
		Neighbors: func() ([]neighbor, error, error) { return f.list, f.wakeErr, nil },
		GetMakers: func() ([]byte, error) { f.downloads++; return []byte(makersCSV), f.makersErr },
		LookUp:    func(netip.Addr, []string) map[string]deviceDetails { return f.details },
		Links:     func(netip.Addr) (map[string]deviceLink, error) { return nil, nil },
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
	registerDevicesRoutes(mux, f.data, f.start)
	path := "/api/devices"
	if method == "POST" {
		path += "/check"
	}
	r := httptest.NewRequest(method, path, strings.NewReader(body))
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
	got, behind := homeDevices([]neighbor{
		router, mac, tv, tv,
		answered("10.0.0.3", "00:00:5e:00:00:03", true),  // this Mac's Wi-Fi
		answered("10.0.0.2", "00:00:5e:00:00:02", false), // and its Ethernet, seen from there
		{IP: netip.MustParseAddr("10.0.0.40")},           // nobody answered
		answered("10.0.0.255", "ff:ff:ff:ff:ff:ff", false),
		answered("169.254.1.1", "00:00:5e:00:00:50", false),
		answered("224.0.0.251", "01:00:5e:00:00:fb", true),
	}, testHome, nil)
	if len(got) != 3 || len(behind) != 0 {
		t.Fatalf("want this Mac, the router and the TV, got %v", got)
	}
	if got[thisMacID].IP != "10.0.0.2" || !got["00:00:5e:00:00:01"].Router || got[idTV].IP != "10.0.0.20" {
		t.Errorf("got %v", got)
	}
}

// behindExtender is what the Mac's list shows for devices an extender answers for.
func behindExtender(ips ...string) []neighbor {
	list := []neighbor{router, mac, tv}
	for _, ip := range ips {
		list = append(list, answered(ip, "02:00:5e:00:00:99", false))
	}
	return list
}

func TestDevicesBehindAnExtender(t *testing.T) {
	const at = "02:00:5e:00:00:99@"
	f := newFakeNetwork(t)
	f.list = append(f.list, phone)
	f.check()
	f.request("PATCH", `{"id":"`+idPhone+`","name":"Phone","mine":true}`, true)

	// The phone (.30) moves behind the extender, next to two devices never seen before.
	f.list = behindExtender("10.0.0.30", "10.0.0.31", "10.0.0.32")
	if sent := f.check(); len(sent) != 1 || !strings.Contains(sent[0], "2 new devices") {
		t.Errorf("each device behind it counts, and the phone is known: %v", sent)
	}
	if d := f.device(idPhone); !d.Connected || d.Name != "Phone" || !d.Extender || d.MAC != idPhone {
		t.Errorf("phone: %+v", d)
	}
	if d := f.device(at + "10.0.0.31"); !d.New || !d.Extender || d.MAC != "" || d.IP != "10.0.0.31" {
		t.Errorf("a device only seen there: %+v", d)
	}

	// Once known as an extender it stays one, with a single device behind it too.
	f.request("PATCH", `{"id":"`+at+`10.0.0.31","name":"Watch","mine":true}`, true)
	f.list = behindExtender("10.0.0.31")
	f.check()
	if _, rep := f.request("GET", "", false); len(rep.Devices) != 6 || f.device(at+"10.0.0.32").Connected {
		t.Errorf("got %+v", rep.Devices)
	}

	// Something with a hardware address never seen before is new, even at the watch's address.
	f.list = []neighbor{router, mac, tv, answered("10.0.0.31", "02:00:5e:00:00:31", false)}
	if sent := f.check(); len(sent) != 1 || !strings.Contains(sent[0], "10.0.0.31") {
		t.Errorf("it can't pass for the watch: %v", sent)
	}
	if d := f.device(at + "10.0.0.31"); d.Name != "Watch" || d.Connected || d.MAC != "" {
		t.Errorf("watch: %+v", d)
	}
}

// Some extenders use another hardware address per band.
func TestExtenderWithASecondAddress(t *testing.T) {
	const at = "02:00:5e:00:00:99@"
	f := newFakeNetwork(t)
	f.list = behindExtender("10.0.0.30", "10.0.0.31", "10.0.0.32")
	f.check()
	names := map[string]string{"10.0.0.30": "Tablet", "10.0.0.31": "Watch"}
	for ip, name := range names {
		f.request("PATCH", `{"id":"`+at+ip+`","name":"`+name+`","mine":true}`, true)
	}
	for _, ips := range [][]string{{"10.0.0.30", "10.0.0.31"}, {"10.0.0.31"}, {"10.0.0.30", "10.0.0.31", "10.0.0.32"}} {
		f.list = []neighbor{router, mac, tv}
		for _, ip := range ips {
			f.list = append(f.list, answered(ip, "02:00:5e:00:00:98", false))
		}
		f.check()
		for ip, name := range names {
			if d := f.device(at + ip); d.Name != name || d.IP != ip || d.MAC != "" {
				t.Errorf("%s with %v there: %+v", name, ips, d)
			}
		}
	}
	if _, rep := f.request("GET", "", false); len(rep.Devices) != 6 || !f.device(at+"10.0.0.30").Connected {
		t.Errorf("the second address is known as an extender's too: %+v", rep.Devices)
	}
}

func TestExtenderTakenForOneDevice(t *testing.T) {
	f := newFakeNetwork(t)
	f.list = behindExtender("10.0.0.30", "10.0.0.31")
	f.check() // two addresses can be one device whose address changed
	if _, rep := f.request("GET", "", false); len(rep.Devices) != 4 {
		t.Errorf("got %+v", rep.Devices)
	}
	f.list = behindExtender("10.0.0.30", "10.0.0.31", "10.0.0.32")
	if sent := f.check(); len(sent) != 0 || f.device("02:00:5e:00:00:99@10.0.0.31").New {
		t.Errorf("they were there all along: %v", sent)
	}
	if _, rep := f.request("GET", "", false); len(rep.Devices) != 6 {
		t.Errorf("the entry that stood for all of them is gone: %+v", rep.Devices)
	}
}

func TestDeviceListedBothWays(t *testing.T) {
	f := newFakeNetwork(t)
	// The phone just moved, and .2 is this Mac.
	f.list = append(behindExtender("10.0.0.2", "10.0.0.30", "10.0.0.31", "10.0.0.32"), phone)
	f.check()
	if _, rep := f.request("GET", "", false); len(rep.Devices) != 6 || f.device(idPhone).Extender {
		t.Errorf("got %+v", rep.Devices)
	}
}

func TestAddressAnswersForAnotherDeviceLater(t *testing.T) {
	f := newFakeNetwork(t)
	f.list = append(f.list, phone)
	f.check()
	f.env.Now = f.env.Now.Add(addressKept + time.Minute)
	f.list = behindExtender("10.0.0.30", "10.0.0.31", "10.0.0.32")
	f.check()
	if f.device(idPhone).Connected {
		t.Error("after a week the address may be someone else's")
	}
}

func TestCheckNow(t *testing.T) {
	f := newFakeNetwork(t)
	f.check()
	started := 0
	f.start = func() error { started++; f.list = append(f.list, phone); f.check(); return nil }
	if code, _ := f.request("POST", "", false); code != http.StatusForbidden || started != 0 {
		t.Errorf("without the header: %d, started %d", code, started)
	}
	if code, rep := f.request("POST", "", true); code != http.StatusOK || started != 1 || len(rep.Devices) != 4 {
		t.Errorf("answers with what the check saw: %d %+v", code, rep)
	}
	// The job is just finishing at first, so starting it does nothing. Then it takes a moment.
	checkRetry = 20 * time.Millisecond
	t.Cleanup(func() { checkRetry = 2 * time.Second })
	started = 0
	f.start = func() error {
		if started++; started == 2 {
			time.AfterFunc(50*time.Millisecond, func() { f.list = f.list[:3]; f.check() })
			return errors.New("already running")
		}
		return nil
	}
	if code, _ := f.request("POST", "", true); code != http.StatusOK || started < 2 || f.device(idPhone).Connected {
		t.Errorf("asks again and waits: %d, started %d", code, started)
	}
	f.start = func() error { return errors.New("no such job") }
	if code, _ := f.request("POST", "", true); code != http.StatusInternalServerError {
		t.Errorf("a check that can't start: %d", code)
	}
	seenPath, _ := devicesPaths(f.data)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if err := checkDevicesNow(ctx, seenPath, func() error { return nil }); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a check that never ends: %v", err)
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
	list, _, _ = readNeighbors(strings.NewReader(wakeFailed + "not allowed\n? (10.0.0.1) at 0:0:5e:0:0:1 on en0 [ethernet]\n10.0.0.1  0:0:5e:0:0:1  expired  expired  en0  1\n"))
	if len(list) != 1 {
		t.Errorf("nothing was woken, so an expired entry can still be there: %v", list)
	}
}

// The Mac is on Ethernet (en0) and Wi-Fi (en1), and Wi-Fi keeps what it heard about a device that left.
func TestNeighborsThatExpired(t *testing.T) {
	list, _, err := readNeighbors(strings.NewReader(`? (10.0.0.1) at 0:0:5e:0:0:1 on en0 ifscope [ethernet]
? (10.0.0.1) at 0:0:5e:0:0:1 on en1 ifscope [ethernet]
? (10.0.0.2) at 0:0:5e:0:0:2 on en0 ifscope permanent [ethernet]
? (10.0.0.20) at 0:0:5e:0:0:20 on en0 ifscope [ethernet]
? (10.0.0.30) at 2:0:5e:0:0:30 on en1 ifscope [ethernet]
? (10.0.0.40) at 2:0:5e:0:0:99 on en1 ifscope [ethernet]
Neighbor                Linklayer Address Expire(O) Expire(I)          Netif Refs Prbs
10.0.0.1                0:0:5e:0:0:1      2m58s     2m58s          en0    1
10.0.0.1                0:0:5e:0:0:1      expired   expired        en1    1
10.0.0.2                0:0:5e:0:0:2      (none)    (none)         en0
10.0.0.9                (incomplete)      1m6s      expired        en0    1   10
10.0.0.20               0:0:5e:0:0:20     1m14s     expired        en0    1
10.0.0.30               2:0:5e:0:0:30     expired   expired        en1    1    1
10.0.0.40               2:0:5e:0:0:99     expired   1m52s          en1    4
`))
	// The phone left, and so did the one behind the extender, though the extender itself is still heard.
	if err != nil || !reflect.DeepEqual(list, []neighbor{router, mac, tv}) {
		t.Errorf("got %v, %v", list, err)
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
	if len(rep.Errors) != 1 || !reflect.DeepEqual(f.device(idTV), before) {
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
	data, err := os.ReadFile(filepath.Join(f.data, makersFile))
	if err != nil || string(data) != makersCSV {
		t.Errorf("a wrong answer must not replace the list: %q %v", data, err)
	}
}

func TestSmallMakers(t *testing.T) {
	f := newFakeNetwork(t)
	f.check()
	seenPath, _ := devicesPaths(f.data)
	snap, err := loadWatchFile[devicesSnapshot](seenPath)
	if err != nil {
		t.Fatal(err)
	}
	// How an install from before the small makers' lists looks: a fresh file of its own, and the shared name.
	if err := os.Rename(filepath.Join(f.data, makersFile), filepath.Join(f.data, "makers.csv")); err != nil {
		t.Fatal(err)
	}
	d := snap.Devices[idTV]
	d.Maker, snap.MakersTried = sharedMaker, ""
	snap.Devices[idTV] = d
	if err := saveWatchFile(seenPath, snap); err != nil {
		t.Fatal(err)
	}
	f.makersErr = errors.New("offline")
	f.check()
	if got := f.device(idTV).Maker; got != sharedMaker {
		t.Errorf("after a failed download: %q", got)
	}
	f.env.Now = f.env.Now.Add(makersRetry)
	f.env.GetMakers = func() ([]byte, error) {
		return []byte("Registry,Assignment,Organization Name\nMA-L,00005E,IEEE Registration Authority\n" +
			"Registry,Assignment,Organization Name\nMA-M,00005E0,Small Cameras Inc.\n" +
			"Registry,Assignment,Organization Name\nMA-S,00005E111,Tiny Clocks Ltd\n"), nil
	}
	f.list = append(f.list, answered("10.0.0.21", "00:00:5e:11:10:21", false), answered("10.0.0.22", "00:00:5e:22:20:22", false))
	f.check()
	for id, want := range map[string]string{idTV: "Small Cameras", "00:00:5e:11:10:21": "Tiny Clocks", "00:00:5e:22:20:22": ""} {
		if got := f.device(id).Maker; got != want {
			t.Errorf("%s: %q, want %q", id, got, want)
		}
	}
}

func TestDetails(t *testing.T) {
	f := newFakeNetwork(t)
	f.details = map[string]deviceDetails{"10.0.0.20": {Called: "Example-TV", Page: true}}
	f.check()
	if d := f.device(idTV); d.Called != "Example-TV" || !d.Page {
		t.Errorf("got %+v", d)
	}
	f.details = nil // asleep: it is still on the network but answers nothing
	f.check()
	if d := f.device(idTV); d.Called != "Example-TV" || !d.Page {
		t.Errorf("what it said before stays, got %+v", d)
	}
	// Someone else has its home address now, and what they say isn't the TV's.
	f.details = map[string]deviceDetails{"10.0.0.20": {Called: "Phone"}}
	f.list = []neighbor{router, mac, answered("10.0.0.20", idPhone, false)}
	f.check()
	if tv, phone := f.device(idTV), f.device(idPhone); tv.Called != "Example-TV" || phone.Called != "Phone" || phone.Page {
		t.Errorf("TV %+v, phone %+v", tv, phone)
	}
}

func TestCleanCalled(t *testing.T) {
	for in, want := range map[string]string{
		"Example-TV.local.":     "Example-TV",
		"EX_CAM-1.example.net.": "EX_CAM-1",
		"unknown00005e000020.":  "",
		"bad\x1bname.local.":    "",
		strings.Repeat("a", 65): "",
	} {
		if got := cleanCalled(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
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
