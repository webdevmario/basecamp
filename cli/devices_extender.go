package main

import (
	"slices"
	"time"
)

// A Wi-Fi extender can answer for the devices behind it with a hardware address of its own, so in the
// Mac's list several home addresses share one. Those devices are told apart by their home address
// instead: the router hands a device the same one each time it comes back.

const (
	// Two addresses on one hardware address can be a device whose address just changed.
	extenderMin = 3
	// How long a home address is taken to still belong to the device last seen there.
	addressKept = 7 * 24 * time.Hour
)

// learnExtenders remembers the extenders seen for the first time. Until now each looked like one
// device, and that entry goes, unless it has a name. It is returned, by hardware address, because the
// devices behind it aren't new: they were there all along, listed as one.
func learnExtenders(snap *devicesSnapshot, behind []seenDevice, named devicesNamed) map[string]seenDevice {
	stoodFor := map[string]seenDevice{}
	for _, b := range behind {
		if slices.Contains(snap.Extenders, b.Extender) {
			continue
		}
		snap.Extenders = append(snap.Extenders, b.Extender)
		if d, ok := snap.Devices[b.Extender]; ok {
			stoodFor[b.Extender] = d
			if named.Devices[b.Extender].Name == "" {
				delete(snap.Devices, b.Extender)
			}
		}
	}
	return stoodFor
}

// recordDevices adds one check to the list of devices. found are the ones that answered for
// themselves, by id, and behind are the ones an extender answered for.
//
// A device that moves behind an extender keeps its entry, and so its name, as long as it keeps its home
// address. The other way round is never guessed: a hardware address not seen before gets an entry of
// its own, so a stranger can't take over a name. matchDevices (devices_same.go) then looks at the name
// the device gives.
func recordDevices(snap *devicesSnapshot, found map[string]seenDevice, behind []seenDevice, stoodFor map[string]seenDevice, now time.Time) {
	first := !snap.Started
	at := fmtTime(now)
	seen := map[string]bool{}
	put := func(id string, f seenDevice) {
		d, known := snap.Devices[id]
		if !known {
			d = seenDevice{FirstSeen: at, Baseline: first}
			if s, ok := stoodFor[f.Extender]; ok {
				d.FirstSeen, d.Baseline, d.Notified = s.FirstSeen, s.Baseline, s.Notified
			}
		}
		if f.MAC != "" {
			d.MAC = f.MAC
		}
		d.IP, d.Router, d.Extender, d.LastSeen = f.IP, f.Router, f.Extender, at
		snap.Devices[id] = d
		seen[id] = true
	}
	for id, f := range found {
		put(id, f)
	}
	for _, f := range behind {
		id := f.Extender + "@" + f.IP
		best := ""
		for known, d := range snap.Devices {
			last, err := time.Parse(time.RFC3339, d.LastSeen)
			if d.IP != f.IP || seen[known] || known == thisMacID || d.Router || slices.Contains(snap.Extenders, d.MAC) ||
				err != nil || now.Sub(last) > addressKept {
				continue
			}
			if d.LastSeen > best || (d.LastSeen == best && known < id) {
				id, best = known, d.LastSeen
			}
		}
		put(id, f)
	}
}
