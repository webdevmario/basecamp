package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// neighbor is one entry in the Mac's own list of devices it has talked to on the local network.
type neighbor struct {
	IP        netip.Addr
	MAC       net.HardwareAddr // empty when nobody answered
	Permanent bool             // one of this Mac's own addresses
}

// macOS shows its neighbor list to its own `arp`, but gives a signed basecamp, or an `arp` that
// basecamp starts, an empty one, even with the Local Network permission on. So the background job's
// shell runs `basecamp wake` and then `arp -an`, and hands what both print to `basecamp jobs`.

// wakeFailed starts the line `basecamp wake` prints when nothing could be sent.
const wakeFailed = "wake failed: "

// runWake makes quiet devices show up in the neighbor list.
func runWake() {
	home, err := findHomeNetwork()
	if err != nil {
		return // `basecamp jobs` looks for it too, and reports it
	}
	if err := wakeDevices(home); err != nil {
		fmt.Fprintln(os.Stdout, wakeFailed+strings.ReplaceAll(err.Error(), "\n", ": "))
	}
}

var neighborLine = regexp.MustCompile(`\((\d+\.\d+\.\d+\.\d+)\) at ([0-9a-fA-F:]+) on \S+(.*)`)

// readNeighbors reads what `basecamp wake` and `arp -an` print. Addresses nobody answered for
// ("incomplete") are left out.
func readNeighbors(r io.Reader) (list []neighbor, wakeErr, err error) {
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		if msg, failed := strings.CutPrefix(lines.Text(), wakeFailed); failed {
			wakeErr = errors.New(msg)
			continue
		}
		m := neighborLine.FindStringSubmatch(lines.Text())
		if m == nil {
			continue
		}
		ip, ipErr := netip.ParseAddr(m[1])
		mac := parseMAC(m[2])
		if ipErr != nil || mac == nil {
			continue
		}
		list = append(list, neighbor{IP: ip, MAC: mac, Permanent: strings.Contains(m[3], "permanent")})
	}
	return list, wakeErr, lines.Err()
}

// parseMAC reads an address the way arp prints it: "a:b:c" for 0a:0b:0c.
func parseMAC(s string) net.HardwareAddr {
	parts := strings.Split(s, ":")
	if len(parts) != 6 {
		return nil
	}
	mac := make(net.HardwareAddr, 6)
	for i, p := range parts {
		n, err := strconv.ParseUint(p, 16, 8)
		if err != nil {
			return nil
		}
		mac[i] = byte(n)
	}
	return mac
}

// homeDevices picks the devices out of the neighbor list. Only the home network counts: link-local,
// broadcast and multicast entries are left out, and so are addresses nobody answered for. A device
// on both Ethernet and Wi-Fi is listed twice there and once here. The devices behind an extender
// (one in the list, or a hardware address with several home addresses) come separately.
func homeDevices(list []neighbor, home homeNetwork, extenders []string) (found map[string]seenDevice, behind []seenDevice) {
	list = slices.DeleteFunc(slices.Clone(list), func(n neighbor) bool {
		return !home.Prefix.Contains(n.IP) || !deviceMAC(n.MAC)
	})
	own := map[string]bool{}
	for _, n := range list {
		if n.Permanent {
			own[n.MAC.String()] = true
		}
	}
	slices.SortStableFunc(list, func(a, b neighbor) int { return a.IP.Compare(b.IP) })
	found = map[string]seenDevice{}
	ips := map[string][]string{} // by id
	for _, n := range list {
		mac, ip := n.MAC.String(), n.IP.String()
		id := mac
		if own[id] {
			id = thisMacID
		}
		d, dup := found[id]
		if !dup {
			d = seenDevice{MAC: mac, IP: ip}
		}
		if n.IP == home.Router {
			d.IP, d.Router = ip, true
		}
		found[id] = d
		if !slices.Contains(ips[id], ip) {
			ips[id] = append(ips[id], ip)
		}
	}
	for mac, d := range found {
		if mac != thisMacID && !d.Router && (len(ips[mac]) >= extenderMin || slices.Contains(extenders, mac)) {
			delete(found, mac)
			for _, ip := range ips[mac] {
				behind = append(behind, seenDevice{IP: ip, Extender: mac})
			}
		}
	}
	// A device that just moved can be listed both ways for a while. It is there once.
	behind = slices.DeleteFunc(behind, func(b seenDevice) bool {
		for id := range found {
			if slices.Contains(ips[id], b.IP) {
				return true
			}
		}
		return false
	})
	slices.SortFunc(behind, func(a, b seenDevice) int { return strings.Compare(a.IP+a.Extender, b.IP+b.Extender) })
	return found, behind
}

// deviceMAC refuses group addresses and empty ones.
func deviceMAC(mac net.HardwareAddr) bool {
	return len(mac) == 6 && mac[0]&1 == 0 && mac.String() != "00:00:00:00:00:00"
}

// privateMAC says whether a device made its address up, as phones do. It then has no maker.
func privateMAC(mac string) bool {
	n, err := strconv.ParseUint(mac[:min(2, len(mac))], 16, 8)
	return err == nil && n&2 != 0
}
