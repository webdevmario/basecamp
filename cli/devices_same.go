package main

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"time"
)

// One device can use several addresses: a Wi-Fi extender hides its hardware address, and phones change
// theirs. devices.json keeps an entry per address, and an entry can belong to another one, the device.
// Two things join them, and the user's choice always wins:
//
//	seenDevice.SameAs    the check: a new address gives the same name as one of the user's devices
//	devicesNamed.SameAs  the user, on the Devices page; "" says it is a device of its own
//
// Nothing is merged, so taking an address out again gives back exactly what was there.

// A device that moved can stay in the Mac's list under its old address for 20 minutes. Two addresses
// both there for longer than this are two devices.
const moveTakes = 25 * time.Minute

// Names many devices give, so they don't tell one from another.
var commonName = regexp.MustCompile(`(?i)^(linux|android|localhost|iphone|ipad|ipod|watch|apple-?watch|mac|macbook|macbook-?(air|pro)|imac|mac-?mini|apple-?tv|windows|desktop|laptop|pc|phone|tablet|galaxy|esp|espressif|wlan0?|device|dsldevice)([-_ ]?\(?\d{1,2}\)?)?$`)

func tellsApart(called string) bool { return called != "" && !commonName.MatchString(called) }

// owner is the device an address belongs to, itself when nothing joined it to another.
func (n devicesNamed) owner(id string, all map[string]seenDevice) string {
	for range len(all) { // never round in circles
		next, chosen := n.SameAs[id]
		if !chosen {
			next = all[id].SameAs
		}
		if _, known := all[next]; !known || next == id {
			break
		}
		id = next
	}
	return id
}

// canJoin says whether an entry is an ordinary device: this Mac and the router stand on their own.
func canJoin(id string, d seenDevice) bool { return id != thisMacID && !d.Router }

// matchDevices joins a new address to the user's device that gives the same name. It returns the ones
// to wait for before notifying: they look like a device of the user's that is still in the list under
// its old address. When both stay, they are two devices, also when they were joined before.
//
// An address is only compared with the ones known before it.
func matchDevices(snap *devicesSnapshot, named devicesNamed, now time.Time) map[string]bool {
	ids := make([]string, 0, len(snap.Devices))
	for id := range snap.Devices {
		ids = append(ids, id)
	}
	slices.SortFunc(ids, func(a, b string) int {
		x, _ := time.Parse(time.RFC3339, snap.Devices[a].FirstSeen) // an unreadable time sorts first
		y, _ := time.Parse(time.RFC3339, snap.Devices[b].FirstSeen)
		return cmp.Or(x.Compare(y), strings.Compare(a, b))
	})
	wait := map[string]bool{}
	for i, id := range ids {
		d := snap.Devices[id]
		_, chosen := named.SameAs[id]
		n := named.Devices[id]
		if d.Baseline || d.Apart || chosen || n.Mine || n.Name != "" || !canJoin(id, d) {
			continue
		}
		device := d.SameAs
		if device == "" {
			device = sameName(d.Called, ids[:i], snap.Devices, named)
		}
		both := d.LastSeen == snap.CheckedAt && slices.ContainsFunc(ids[:i], func(other string) bool {
			return snap.Devices[other].LastSeen == snap.CheckedAt && named.owner(other, snap.Devices) == device
		})
		mine := named.Devices[device].Mine
		since, err := time.Parse(time.RFC3339, d.Beside)
		switch {
		case device == "" || !both:
			d.Beside = ""
			if mine {
				d.SameAs = device
			}
		case err != nil: // not both here at the last check
			d.Beside = fmtTime(now)
			wait[id] = mine
		case now.Sub(since) < moveTakes:
			wait[id] = mine
		default:
			d.Notified = d.Notified && d.SameAs == ""
			d.SameAs, d.Beside, d.Apart = "", "", true
		}
		snap.Devices[id] = d
	}
	return wait
}

// sameName finds the device that gives this name, empty when none or several do.
func sameName(called string, among []string, all map[string]seenDevice, named devicesNamed) string {
	if !tellsApart(called) {
		return ""
	}
	found := ""
	for _, id := range among {
		if !strings.EqualFold(all[id].Called, called) {
			continue
		}
		device := named.owner(id, all)
		if found != "" && device != found {
			return ""
		}
		found = device
	}
	if !canJoin(found, all[found]) {
		return ""
	}
	return found
}
