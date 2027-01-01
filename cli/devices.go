package main

import (
	"cmp"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// The device check lists what is on the home network and notices when something new joins. It runs
// at the start of `basecamp jobs -neighbors` (every 15 minutes). One tiny packet goes to each address
// on the network, so quiet devices answer, then it reads the Mac's own list of neighbors. It can't
// see what a device does and can't block one: that is the router's job.
//
// Two files, one writer each, so the check and the server never overwrite each other:
//
//	devices.json        every device seen so far (the check writes it)
//	devices-named.json  the names the user gave, which devices are theirs and which are the same one
//	                    (the server writes it)

const thisMacID = "this-mac"

// seenDevice is one device, known by its hardware address, or by its home address behind an extender
// (devices_extender.go). This Mac has several and gets one entry. Another device with several gets one
// for each, joined through SameAs (devices_same.go).
type seenDevice struct {
	MAC       string     `json:"mac"` // empty when an extender hides it
	IP        string     `json:"ip"`
	Maker     string     `json:"maker,omitempty"`
	Called    string     `json:"called,omitempty"` // the name it gives itself (devices_lookup.go)
	Page      bool       `json:"page,omitempty"`   // it has a web page of its own
	Router    bool       `json:"router,omitempty"`
	Extender  string     `json:"extender,omitempty"` // the extender that answered for it, by hardware address
	Link      deviceLink `json:"link,omitzero"`      // how it is connected (devices_router.go)
	FirstSeen string     `json:"firstSeen"`
	LastSeen  string     `json:"lastSeen"`
	Baseline  bool       `json:"baseline,omitempty"` // already there at the very first check
	Notified  bool       `json:"notified,omitempty"`
	SameAs    string     `json:"sameAs,omitempty"` // the device this is another address of
	Beside    string     `json:"beside,omitempty"` // since when both have been here at once
	Apart     bool       `json:"apart,omitempty"`  // they stayed, so it is another device with the same name
	Stays     []stay     `json:"stays,omitempty"`  // when it was home (devices_history.go)
	Back      string     `json:"back,omitempty"`   // it came back and that wasn't announced yet: when it was last seen before
}

type devicesSnapshot struct {
	Started     bool                  `json:"started"`   // the starting point is taken
	CheckedAt   string                `json:"checkedAt"` // the last check that worked
	Devices     map[string]seenDevice `json:"devices"`
	Errors      []string              `json:"errors"`
	Checks      []stay                `json:"checks,omitempty"`      // when the checks ran
	Extenders   []string              `json:"extenders,omitempty"`   // their hardware addresses
	MakersTried string                `json:"makersAsked,omitempty"` // the last download, worked or not
}

type namedDevice struct {
	Name string `json:"name"`
	Mine bool   `json:"mine"`
}

type devicesNamed struct {
	Devices map[string]namedDevice `json:"devices"`
	SameAs  map[string]string      `json:"sameAs,omitempty"` // what the user joined, or took out ("")
}

// homeNetwork is the network behind the router.
type homeNetwork struct {
	Router netip.Addr
	Prefix netip.Prefix
}

// devicesEnv is everything the check touches, so tests can fake it.
type devicesEnv struct {
	Now       time.Time
	Network   func() (homeNetwork, error)
	Neighbors func() (list []neighbor, wakeErr, err error)
	GetMakers func() ([]byte, error) // downloads the public lists of makers
	LookUp    func(router netip.Addr, ips []string) map[string]deviceDetails
	Links     func(router netip.Addr) (map[string]deviceLink, error) // by hardware address
}

func defaultDevicesEnv(neighbors io.Reader) devicesEnv {
	return devicesEnv{
		Now:       time.Now(),
		Network:   findHomeNetwork,
		Neighbors: func() ([]neighbor, error, error) { return readNeighbors(neighbors) },
		GetMakers: downloadMakers,
		LookUp:    lookUpDevices,
		Links:     readRouterLinks,
	}
}

func devicesPaths(dataDir string) (seen, named string) {
	return filepath.Join(dataDir, "devices.json"), filepath.Join(dataDir, "devices-named.json")
}

// runDevices does one check. The first one takes what is there as the starting point and doesn't
// notify. A notification that couldn't be sent is tried again on the next check.
func runDevices(dataDir string, env devicesEnv, send func(title, body string) error) error {
	seenPath, namedPath := devicesPaths(dataDir)
	existed := fileExists(seenPath)
	snap, err := loadWatchFile[devicesSnapshot](seenPath)
	if err != nil {
		return err
	}
	if existed && !fileExists(seenPath) {
		snap.Started = true // damaged and set aside: what is there now isn't a trusted starting point
	}
	named, err := loadWatchFile[devicesNamed](namedPath)
	if err != nil {
		return err
	}
	if snap.Devices == nil {
		snap.Devices = map[string]seenDevice{}
	}
	snap.Errors = []string{}

	home, err := env.Network()
	if err != nil {
		fmt.Fprintln(os.Stderr, "devices: home network:", err)
		snap.Errors = append(snap.Errors, "Couldn't find the home network")
		return saveWatchFile(seenPath, snap)
	}
	list, wakeErr, err := env.Neighbors()
	found, behind := homeDevices(list, home, snap.Extenders)
	if err != nil {
		fmt.Fprintln(os.Stderr, "devices: neighbor list:", err)
		snap.Errors = append(snap.Errors, "Couldn't read the list of devices")
		return saveWatchFile(seenPath, snap)
	}
	if len(found) == 0 { // this Mac is always in the list, so macOS is hiding it
		snap.Errors = append(snap.Errors, "macOS isn't letting basecamp see your network. "+allowLocalNetwork)
		return saveWatchFile(seenPath, snap)
	}
	if wakeErr != nil {
		fmt.Fprintln(os.Stderr, "devices: looking for quiet devices:", wakeErr)
		snap.Errors = append(snap.Errors, "Couldn't look for quiet devices, so some may be missing. "+allowLocalNetwork)
	}

	before, checked := lastSeenBy(snap, named), snap.CheckedAt
	stoodFor := learnExtenders(&snap, behind, named)
	recordDevices(&snap, found, behind, stoodFor, env.Now)
	snap.Started, snap.CheckedAt = true, fmtTime(env.Now)
	if err := addMakers(dataDir, env, &snap); err != nil {
		fmt.Fprintln(os.Stderr, "devices: list of makers:", err)
	}
	addDetails(env, home, &snap)
	addLinks(env, home, &snap)
	wait := matchDevices(&snap, named, env.Now)
	recordStays(&snap, env.Now)
	markReturns(&snap, named, before, checked)

	var fresh []string
	for id, d := range snap.Devices {
		_, chosen := named.SameAs[id] // the user has seen it
		if !d.Baseline && !d.Notified && !d.Router && id != thisMacID && !named.Devices[id].Mine &&
			!chosen && !wait[id] && named.owner(id, snap.Devices) == id {
			fresh = append(fresh, id)
		}
	}
	slices.Sort(fresh)
	if len(fresh) > 0 && send != nil {
		n := devicesNotification(fresh, snap.Devices)
		if err := send(n.title, n.body); err != nil {
			fmt.Fprintln(os.Stderr, "notification failed:", err)
		} else {
			for _, id := range fresh {
				d := snap.Devices[id]
				d.Notified = true
				snap.Devices[id] = d
			}
		}
	}
	notifyReturns(&snap, send)
	return saveWatchFile(seenPath, snap)
}

const allowLocalNetwork = "Allow basecamp in System Settings > Privacy & Security > Local Network"

func devicesNotification(ids []string, all map[string]seenDevice) notification {
	n := notification{title: "New device on your network", body: describeDevices(ids, all)}
	if len(ids) > 1 {
		n.title = fmt.Sprintf("%d new devices on your network", len(ids))
	}
	return n
}

// describeDevices names up to three devices for a notification.
func describeDevices(ids []string, all map[string]seenDevice) string {
	lines := make([]string, len(ids))
	for i, id := range ids {
		d := all[id]
		what := "Unknown device"
		if d.Maker != "" {
			what = d.Maker + " device"
		}
		if name := cmp.Or(d.Called, d.Link.Name); name != "" {
			what += " called " + name
		}
		lines[i] = fmt.Sprintf("%s (%s)", what, d.IP)
	}
	body := strings.Join(lines[:min(3, len(lines))], ", ")
	if len(lines) > 3 {
		body += fmt.Sprintf(" and %d more", len(lines)-3)
	}
	return body
}

var defaultRoute = regexp.MustCompile(`(?m)^default\s+(\d+\.\d+\.\d+\.\d+)\s+\S+\s+(en\d+)\b`)

// findHomeNetwork skips VPN routes: only a real network port (en0, en1) leads to the home router.
func findHomeNetwork() (homeNetwork, error) {
	out, err := runOutput("/usr/sbin/netstat", "-rn", "-f", "inet")
	if err != nil {
		return homeNetwork{}, err
	}
	m := defaultRoute.FindStringSubmatch(out)
	if m == nil {
		return homeNetwork{}, errors.New("no router found")
	}
	router, err := netip.ParseAddr(m[1])
	if err != nil {
		return homeNetwork{}, err
	}
	port, err := net.InterfaceByName(m[2])
	if err != nil {
		return homeNetwork{}, err
	}
	addrs, err := port.Addrs()
	if err != nil {
		return homeNetwork{}, err
	}
	for _, a := range addrs {
		p, err := netip.ParsePrefix(a.String())
		if err == nil && p.Addr().IsPrivate() && p.Contains(router) {
			return homeNetwork{Router: router, Prefix: p.Masked()}, nil
		}
	}
	return homeNetwork{}, fmt.Errorf("%s has no home address", m[2])
}

// wakeDevices sends one byte to every address, which makes macOS ask who has it. Nothing needs to
// reply to the byte itself. It fails only when not a single one could be sent: an address nobody
// uses gives an error too.
func wakeDevices(home homeNetwork) error {
	var lastErr error
	sent := 0
	for _, ip := range hostAddresses(home.Prefix) {
		conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(netip.AddrPortFrom(ip, 9)))
		if err == nil {
			_, err = conn.Write([]byte{0})
			conn.Close()
		}
		if err != nil {
			lastErr = err
		} else {
			sent++
		}
		time.Sleep(2 * time.Millisecond)
	}
	if sent == 0 {
		return errors.Join(errors.New("nothing could be sent"), lastErr)
	}
	time.Sleep(3 * time.Second) // time to answer
	return nil
}

// hostAddresses lists a network's usable addresses, at most the 1,022 of a /22.
func hostAddresses(p netip.Prefix) []netip.Addr {
	if !p.Addr().Is4() || p.Bits() < 22 || p.Bits() > 30 {
		return nil
	}
	base := binary.BigEndian.Uint32(p.Masked().Addr().AsSlice())
	var list []netip.Addr
	for i := uint32(1); i < 1<<(32-p.Bits())-1; i++ {
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], base+i)
		list = append(list, netip.AddrFrom4(b))
	}
	return list
}
