package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The device check lists what is on the home network and notices when something new joins. It runs
// at the start of `basecamp jobs` (every 15 minutes). It sends one tiny packet to each address on
// the network, so quiet devices answer, then reads the Mac's own list of neighbors (`arp`). It can't
// see what a device does and can't block one: that is the router's job.
//
// Two files, one writer each, so the check and the server never overwrite each other:
//
//	devices.json        every device seen so far (the check writes it)
//	devices-named.json  the names the user gave and which devices are theirs (the server writes it)

const thisMacID = "this-mac"

// seenDevice is one device, known by its hardware address. This Mac has several and gets one entry.
type seenDevice struct {
	MAC       string `json:"mac"`
	IP        string `json:"ip"`
	Maker     string `json:"maker,omitempty"`
	Router    bool   `json:"router,omitempty"`
	FirstSeen string `json:"firstSeen"`
	LastSeen  string `json:"lastSeen"`
	Baseline  bool   `json:"baseline,omitempty"` // already there at the very first check
	Notified  bool   `json:"notified,omitempty"`
}

type devicesSnapshot struct {
	Started     bool                  `json:"started"`   // the starting point is taken
	CheckedAt   string                `json:"checkedAt"` // the last check that worked
	Devices     map[string]seenDevice `json:"devices"`
	Errors      []string              `json:"errors"`
	MakersTried string                `json:"makersTried,omitempty"`
}

type namedDevice struct {
	Name string `json:"name"`
	Mine bool   `json:"mine"`
}

type devicesNamed struct {
	Devices map[string]namedDevice `json:"devices"`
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
	Wake      func(homeNetwork) error // makes quiet devices show up in the neighbor list
	Neighbors func() (string, error)
	GetMakers func() ([]byte, error) // downloads the public list of makers
}

func defaultDevicesEnv() devicesEnv {
	return devicesEnv{
		Now:       time.Now(),
		Network:   findHomeNetwork,
		Wake:      wakeDevices,
		Neighbors: func() (string, error) { return runOutput("/usr/sbin/arp", "-an") },
		GetMakers: downloadMakers,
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
	first := !snap.Started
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
	wakeErr := env.Wake(home)
	out, err := env.Neighbors()
	found := parseNeighbors(out, home)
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

	now := fmtTime(env.Now)
	snap.Started, snap.CheckedAt = true, now
	for id, f := range found {
		d, known := snap.Devices[id]
		if !known {
			d = seenDevice{FirstSeen: now, Baseline: first}
		}
		d.MAC, d.IP, d.Router, d.LastSeen = f.MAC, f.IP, f.Router, now
		snap.Devices[id] = d
	}
	if err := addMakers(dataDir, env, &snap); err != nil {
		fmt.Fprintln(os.Stderr, "devices: list of makers:", err)
	}

	var fresh []string
	for id, d := range snap.Devices {
		if !d.Baseline && !d.Notified && !d.Router && id != thisMacID && !named.Devices[id].Mine {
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
	return saveWatchFile(seenPath, snap)
}

const allowLocalNetwork = "Allow basecamp in System Settings > Privacy & Security > Local Network"

func devicesNotification(ids []string, all map[string]seenDevice) notification {
	lines := make([]string, len(ids))
	for i, id := range ids {
		d := all[id]
		what := "Unknown device"
		if d.Maker != "" {
			what = d.Maker + " device"
		}
		lines[i] = fmt.Sprintf("%s (%s)", what, d.IP)
	}
	if len(lines) == 1 {
		return notification{title: "New device on your network", body: lines[0]}
	}
	body := strings.Join(lines[:min(3, len(lines))], ", ")
	if len(lines) > 3 {
		body += fmt.Sprintf(" and %d more", len(lines)-3)
	}
	return notification{title: fmt.Sprintf("%d new devices on your network", len(lines)), body: body}
}

var neighborLine = regexp.MustCompile(`\((\d+\.\d+\.\d+\.\d+)\) at ([0-9a-fA-F:]+) on \S+(.*)`)

// parseNeighbors reads `arp -an`. Only the home network counts: link-local, broadcast and multicast
// entries are left out, and so are addresses nobody answered for. The Mac's own addresses are the
// permanent ones. A device on both Ethernet and Wi-Fi is listed twice there and once here.
func parseNeighbors(out string, home homeNetwork) map[string]seenDevice {
	type entry struct {
		ip        netip.Addr
		mac       string
		permanent bool
	}
	var entries []entry
	own := map[string]bool{}
	for _, line := range strings.Split(out, "\n") {
		m := neighborLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		ip, err := netip.ParseAddr(m[1])
		mac, ok := normalizeMAC(m[2])
		if err != nil || !ok || !home.Prefix.Contains(ip) {
			continue
		}
		e := entry{ip, mac, strings.Contains(m[3], "permanent")}
		entries = append(entries, e)
		if e.permanent {
			own[mac] = true
		}
	}
	slices.SortStableFunc(entries, func(a, b entry) int { return a.ip.Compare(b.ip) })
	found := map[string]seenDevice{}
	for _, e := range entries {
		id := e.mac
		if own[e.mac] {
			id = thisMacID
		}
		d, dup := found[id]
		if !dup {
			d = seenDevice{MAC: e.mac, IP: e.ip.String()}
		}
		if e.ip == home.Router {
			d.IP, d.Router = e.ip.String(), true
		}
		found[id] = d
	}
	return found
}

// normalizeMAC pads each part (arp prints "a:b:c" for 0a:0b:0c) and refuses group addresses.
func normalizeMAC(s string) (string, bool) {
	parts := strings.Split(strings.ToLower(s), ":")
	if len(parts) != 6 {
		return "", false
	}
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 16, 8)
		if err != nil || (i == 0 && n&1 == 1) {
			return "", false
		}
		parts[i] = fmt.Sprintf("%02x", n)
	}
	mac := strings.Join(parts, ":")
	return mac, mac != "00:00:00:00:00:00"
}

// privateMAC says whether a device made its address up, as phones do. It then has no maker.
func privateMAC(mac string) bool {
	n, err := strconv.ParseUint(mac[:min(2, len(mac))], 16, 8)
	return err == nil && n&2 != 0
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
