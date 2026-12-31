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
// shell runs `basecamp wake`, then `arp -an` and `arp -anl`, and hands what they print to `basecamp jobs`.
//
// A device that left can stay in the list, above all under the network port the wake-up packets don't
// use (they go out on Ethernet or Wi-Fi, never both). Only `arp -anl` tells: it says "expired" for an
// address that hasn't answered lately, and right after a wake every device that is there has.

// wakeFailed starts the line `basecamp wake` prints when nothing could be sent.
const wakeFailed = "wake failed: "

// runWake makes quiet devices show up in the neighbor list.
func runWake() {
	home, err := findHomeNetwork()
	if err == nil {
		err = wakeDevices(home)
	}
	if err != nil { // always said, or readNeighbors takes quiet devices for gone
		fmt.Fprintln(os.Stdout, wakeFailed+strings.ReplaceAll(err.Error(), "\n", ": "))
	}
}

var (
	// from `arp -an`: address, hardware address, port, the rest
	neighborLine = regexp.MustCompile(`\((\d+\.\d+\.\d+\.\d+)\) at ([0-9a-fA-F:]+) on (\S+)(.*)`)
	// from `arp -anl`: address, port. The first of its two times is the address's own; the second is
	// shared by everything on one hardware address, so an extender keeps it fresh for devices that left.
	expiredLine = regexp.MustCompile(`^(\d+\.\d+\.\d+\.\d+)\s+[0-9a-fA-F:]+\s+expired\s+\S+\s+(\S+)`)
)

// readNeighbors reads what `basecamp wake`, `arp -an` and `arp -anl` print. Addresses nobody answered
// for ("incomplete") are left out, and so are expired ones, unless nothing was woken: then quiet devices
// that are still there expire too.
func readNeighbors(r io.Reader) (current []neighbor, wakeErr, err error) {
	var list []neighbor
	type entry struct{ ip, port string }
	var entries []entry // of list, in the same order
	expired := map[entry]bool{}
	lines := bufio.NewScanner(r)
	for lines.Scan() {
		if msg, failed := strings.CutPrefix(lines.Text(), wakeFailed); failed {
			wakeErr = errors.New(msg)
			continue
		}
		if m := expiredLine.FindStringSubmatch(lines.Text()); m != nil {
			expired[entry{m[1], m[2]}] = true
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
		list = append(list, neighbor{IP: ip, MAC: mac, Permanent: strings.Contains(m[4], "permanent")})
		entries = append(entries, entry{m[1], m[3]})
	}
	for i, n := range list {
		if wakeErr != nil || !expired[entries[i]] {
			current = append(current, n)
		}
	}
	return current, wakeErr, lines.Err()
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
