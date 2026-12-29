package main

import (
	"context"
	"net"
	"net/netip"
	"strings"
	"sync"
	"time"
	"unicode"
)

// Many devices give themselves a name that says what they are, such as a phone's model. Apple devices
// and some others answer for it themselves (Bonjour), and most others told the router when they
// joined. Small gadgets often have a settings page as well. Every question stays on the home network.

const (
	lookupTimeout = 3 * time.Second
	calledMax     = 64
)

// deviceDetails is what a device says about itself.
type deviceDetails struct {
	Called string // the name it gives itself, empty when nobody knows one
	Page   bool   // it has a web page
}

// lookUpDevices asks about all of them at once, so it takes as long as the slowest one.
func lookUpDevices(router netip.Addr, ips []string) map[string]deviceDetails {
	found := make([]deviceDetails, len(ips))
	var wg sync.WaitGroup
	for i, ip := range ips {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), lookupTimeout)
			defer cancel()
			var own, fromRouter string
			var asked sync.WaitGroup
			asked.Add(3)
			go func() { defer asked.Done(); own = askName(ctx, net.JoinHostPort(ip, "5353"), ip) }()
			go func() { defer asked.Done(); fromRouter = askName(ctx, net.JoinHostPort(router.String(), "53"), ip) }()
			go func() { defer asked.Done(); found[i].Page = hasPage(ctx, ip) }()
			asked.Wait()
			found[i].Called = own
			if own == "" {
				found[i].Called = fromRouter
			}
		}()
	}
	wg.Wait()
	all := make(map[string]deviceDetails, len(ips))
	for i, ip := range ips {
		all[ip] = found[i]
	}
	return all
}

// askName asks one server what a home address is called. Most devices don't answer, which is fine.
func askName(ctx context.Context, server, ip string) string {
	r := net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
		var d net.Dialer
		return d.DialContext(ctx, network, server)
	}}
	names, err := r.LookupAddr(ctx, ip)
	if err != nil {
		return ""
	}
	for _, n := range names {
		if called := cleanCalled(n); called != "" {
			return called
		}
	}
	return ""
}

func hasPage(ctx context.Context, ip string) bool {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp4", net.JoinHostPort(ip, "80"))
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

// cleanCalled keeps the device's part of a network name: "Example-TV.local." is "Example-TV". Routers
// make up "unknown" and the hardware address for a device that gave no name, and that says nothing.
func cleanCalled(name string) string {
	name, _, _ = strings.Cut(name, ".")
	if len(name) > calledMax || strings.HasPrefix(strings.ToLower(name), "unknown") ||
		strings.ContainsFunc(name, func(c rune) bool { return !unicode.IsPrint(c) }) {
		return ""
	}
	return name
}

// addDetails notes what the devices that are here now say about themselves. A device that is asleep
// doesn't answer, so the last name it gave stays.
func addDetails(env devicesEnv, home homeNetwork, snap *devicesSnapshot) {
	var ips []string
	for _, d := range snap.Devices {
		if d.LastSeen == snap.CheckedAt {
			ips = append(ips, d.IP)
		}
	}
	details := env.LookUp(home.Router, ips)
	for id, d := range snap.Devices {
		if d.LastSeen != snap.CheckedAt {
			continue
		}
		got := details[d.IP]
		if got.Called != "" {
			d.Called = got.Called
		}
		d.Page = d.Page || got.Page
		snap.Devices[id] = d
	}
}
