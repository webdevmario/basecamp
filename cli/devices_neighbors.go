package main

import (
	"net"
	"net/netip"
	"slices"
	"strconv"
	"syscall"
)

// neighbor is one entry in the Mac's own list of devices it has talked to on the local network.
type neighbor struct {
	IP        netip.Addr
	MAC       net.HardwareAddr // empty when nobody answered
	Permanent bool             // one of this Mac's own addresses
}

// readNeighbors asks macOS for the list directly. `arp -an` shows the same list in Terminal, but
// prints nothing, without an error, when basecamp starts it. macOS leaves the IPv4 entries out for a
// program without the Local Network permission.
func readNeighbors() ([]neighbor, error) {
	//lint:ignore SA1019 the replacement is a separate module, and the CLI has no dependencies
	rib, err := syscall.RouteRIB(syscall.NET_RT_FLAGS, syscall.RTF_LLINFO)
	if err != nil {
		return nil, err
	}
	//lint:ignore SA1019 same
	msgs, err := syscall.ParseRoutingMessage(rib)
	if err != nil {
		return nil, err
	}
	var list []neighbor
	for _, m := range msgs {
		//lint:ignore SA1019 same
		route, ok := m.(*syscall.RouteMessage)
		if !ok {
			continue
		}
		//lint:ignore SA1019 same
		addrs, err := syscall.ParseRoutingSockaddr(route)
		if err != nil || len(addrs) <= syscall.RTAX_GATEWAY {
			continue
		}
		dst, ok := addrs[syscall.RTAX_DST].(*syscall.SockaddrInet4)
		link, ok2 := addrs[syscall.RTAX_GATEWAY].(*syscall.SockaddrDatalink)
		if !ok || !ok2 {
			continue
		}
		list = append(list, neighbor{
			IP:        netip.AddrFrom4(dst.Addr),
			MAC:       linkAddress(link),
			Permanent: route.Header.Rmx.Expire == 0,
		})
	}
	return list, nil
}

// linkAddress takes the hardware address out of an entry, where it follows the port's name.
func linkAddress(link *syscall.SockaddrDatalink) net.HardwareAddr {
	from, to := int(link.Nlen), int(link.Nlen)+int(link.Alen)
	if link.Alen != 6 || to > len(link.Data) {
		return nil
	}
	mac := make(net.HardwareAddr, 0, 6)
	for _, b := range link.Data[from:to] {
		mac = append(mac, byte(b))
	}
	return mac
}

// homeDevices picks the devices out of the neighbor list. Only the home network counts: link-local,
// broadcast and multicast entries are left out, and so are addresses nobody answered for. A device
// on both Ethernet and Wi-Fi is listed twice there and once here.
func homeDevices(list []neighbor, home homeNetwork) map[string]seenDevice {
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
	found := map[string]seenDevice{}
	for _, n := range list {
		id := n.MAC.String()
		if own[id] {
			id = thisMacID
		}
		d, dup := found[id]
		if !dup {
			d = seenDevice{MAC: n.MAC.String(), IP: n.IP.String()}
		}
		if n.IP == home.Router {
			d.IP, d.Router = n.IP.String(), true
		}
		found[id] = d
	}
	return found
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
