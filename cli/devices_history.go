package main

import (
	"cmp"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

// Each check notes which devices are home, so the page can show when a device was there and which of the
// user's devices come and go with it. A device that isn't named yet is announced again when it comes back.
//
// Everything works on whole devices, not on addresses: one that switches between the router and a Wi-Fi
// extender stays home once its addresses are joined (devices_same.go). When they aren't, the two take
// turns, and the page says so.

const (
	historyKept = 30 * 24 * time.Hour
	historySent = 8 * 24 * time.Hour // what the page gets: seven days, whatever the time zone
	// A device that misses a check or two, such as a phone that is asleep, didn't leave.
	missedChecks = 45 * time.Minute
	// Two devices came or left together when it was this close.
	sameMoment = 30 * time.Minute
	// How long an unnamed device has to be gone before its return is worth a notification.
	goneLong = 3 * time.Hour
)

// stay is a stretch of time a device was home, or the checks ran.
type stay struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// companion is one of the user's devices that moved at the same moment as another device.
type companion struct {
	ID    string `json:"id"`
	Times int    `json:"times"`
	Of    int    `json:"of"` // how often the other device came or left
}

func parseTime(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s) // an unreadable time counts as long ago
	return t
}

// extendStays adds now to the last stay, or starts one, and forgets the ones that ended long ago.
func extendStays(stays []stay, now time.Time) []stay {
	if n := len(stays); n > 0 && now.Sub(parseTime(stays[n-1].To)) <= missedChecks {
		stays[n-1].To = fmtTime(now)
	} else {
		stays = append(stays, stay{fmtTime(now), fmtTime(now)})
	}
	return slices.DeleteFunc(stays, func(s stay) bool { return now.Sub(parseTime(s.To)) > historyKept })
}

func recordStays(snap *devicesSnapshot, now time.Time) {
	snap.Checks = extendStays(snap.Checks, now)
	for id, d := range snap.Devices {
		if d.LastSeen == snap.CheckedAt {
			d.Stays = extendStays(d.Stays, now)
			snap.Devices[id] = d
		}
	}
}

// joinStays puts the stays of a device's addresses together.
func joinStays(lists ...[]stay) []stay {
	all := slices.Concat(lists...)
	slices.SortFunc(all, func(a, b stay) int { return parseTime(a.From).Compare(parseTime(b.From)) })
	joined := []stay{}
	for _, s := range all {
		n := len(joined)
		if n == 0 || parseTime(s.From).Sub(parseTime(joined[n-1].To)) > missedChecks {
			joined = append(joined, s)
		} else if parseTime(s.To).After(parseTime(joined[n-1].To)) {
			joined[n-1].To = s.To
		}
	}
	return joined
}

// lastSeenBy says when each device was last seen, at any of its addresses.
func lastSeenBy(snap devicesSnapshot, named devicesNamed) map[string]string {
	last := map[string]string{}
	for id, d := range snap.Devices {
		device := named.owner(id, snap.Devices)
		if last[device] == "" || parseTime(d.LastSeen).After(parseTime(last[device])) {
			last[device] = d.LastSeen
		}
	}
	return last
}

// checkedTime is how much of the time between two moments the checks covered.
func checkedTime(checks []stay, from, to time.Time) time.Duration {
	var sum time.Duration
	for _, c := range checks {
		start, end := parseTime(c.From), parseTime(c.To)
		if start.Before(from) {
			start = from
		}
		if end.After(to) {
			end = to
		}
		sum += max(0, end.Sub(start))
	}
	return sum
}

// markReturns notes the unnamed devices that came back. before is when each was last seen until now, and
// checked is the check before this one: time without checks doesn't count as being gone.
func markReturns(snap *devicesSnapshot, named devicesNamed, before map[string]string, checked string) {
	now := lastSeenBy(*snap, named)
	for id, d := range snap.Devices {
		n := named.Devices[id]
		_, chosen := named.SameAs[id] // the user has seen it, so it was never announced as new
		switch {
		case named.owner(id, snap.Devices) != id, !canJoin(id, d), n.Mine, n.Name != "", now[id] != snap.CheckedAt:
			d.Back = ""
		case !d.Baseline && !d.Notified && !chosen: // it is announced as new
		case before[id] != "" && checkedTime(snap.Checks, parseTime(before[id]), parseTime(checked)) >= goneLong:
			d.Back = before[id]
		}
		snap.Devices[id] = d
	}
}

// notifyReturns announces the devices that came back. One that couldn't be sent is tried again on the
// next check, as long as the device is still there.
func notifyReturns(snap *devicesSnapshot, send func(title, body string) error) {
	var back []string
	for id, d := range snap.Devices {
		if d.Back != "" {
			back = append(back, id)
		}
	}
	if len(back) == 0 || send == nil {
		return
	}
	slices.Sort(back)
	n := notification{title: "Unnamed device is back on your network"}
	if len(back) == 1 {
		d := snap.Devices[back[0]]
		n.body = fmt.Sprintf("%s, last here %s", describeDevices(back, snap.Devices), parseTime(d.Back).Format("Jan 2"))
	} else {
		n.title = fmt.Sprintf("%d unnamed devices are back on your network", len(back))
		n.body = describeDevices(back, snap.Devices)
	}
	if err := send(n.title, n.body); err != nil {
		fmt.Fprintln(os.Stderr, "notification failed:", err)
		return
	}
	for _, id := range back {
		d := snap.Devices[id]
		d.Back = ""
		snap.Devices[id] = d
	}
}

// moves is when a device came and when it left.
type moves struct{ came, left []time.Time }

// movesOf leaves out what the checks didn't see: a device that was there when they started didn't come then.
func movesOf(stays, checks []stay) moves {
	watched := func(from, to time.Time) bool {
		return slices.ContainsFunc(checks, func(c stay) bool {
			return !parseTime(c.From).After(from) && !parseTime(c.To).Before(to)
		})
	}
	var m moves
	for _, s := range stays {
		if from := parseTime(s.From); watched(from.Add(-missedChecks), from) {
			m.came = append(m.came, from)
		}
		if to := parseTime(s.To); watched(to, to.Add(missedChecks)) {
			m.left = append(m.left, to)
		}
	}
	return m
}

// matching counts the moments in a that have one close by in b.
func matching(a, b []time.Time) int {
	n := 0
	for _, x := range a {
		if slices.ContainsFunc(b, func(y time.Time) bool { return x.Sub(y).Abs() <= sameMoment }) {
			n++
		}
	}
	return n
}

// addCompanions finds which of the user's devices come and go with each device, and which take turns with
// it: one leaves as the other comes, as a device does when it moves between the router and an extender.
func addCompanions(devices []Device, checks []stay) {
	var watched time.Duration
	for _, c := range checks {
		watched += parseTime(c.To).Sub(parseTime(c.From))
	}
	all := make([]moves, len(devices))
	for i, d := range devices {
		all[i] = movesOf(d.Stays, checks)
	}
	for i := range devices {
		d, m := &devices[i], all[i]
		d.With, d.Turns = []companion{}, []companion{}
		if d.Kind != "device" {
			continue
		}
		of := len(m.came) + len(m.left)
		for j, other := range devices {
			o := all[j]
			often := time.Duration(len(o.came)+len(o.left)) * 2 * sameMoment
			if i == j || !other.Mine || other.Kind != "device" || often > watched/2 { // always moving: a match says nothing
				continue
			}
			enough := func(n int) bool { return n >= 2 && n*3 >= of*2 }
			if n := matching(m.came, o.came) + matching(m.left, o.left); enough(n) {
				d.With = append(d.With, companion{other.ID, n, of})
			}
			if n := matching(m.came, o.left) + matching(m.left, o.came); enough(n) {
				d.Turns = append(d.Turns, companion{other.ID, n, of})
			}
		}
		d.With, d.Turns = bestCompanions(d.With), bestCompanions(d.Turns)
	}
}

func bestCompanions(list []companion) []companion {
	slices.SortFunc(list, func(a, b companion) int {
		return cmp.Or(cmp.Compare(b.Times, a.Times), strings.Compare(a.ID, b.ID))
	})
	return list[:min(3, len(list))]
}

// recentStays is the part the page shows.
func recentStays(stays []stay, checkedAt string) []stay {
	recent := []stay{}
	for _, s := range stays {
		if parseTime(checkedAt).Sub(parseTime(s.To)) <= historySent {
			recent = append(recent, s)
		}
	}
	return recent
}
