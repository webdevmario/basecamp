package main

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

const idStranger = "02:00:5e:00:00:40"

var stranger = answered("10.0.0.40", idStranger, false)

// checks runs this many checks with only these devices home, besides the router, this Mac and the TV.
func (f *fakeNetwork) checks(n int, home ...neighbor) []string {
	f.t.Helper()
	f.list = append([]neighbor{router, mac, tv}, home...)
	var sent []string
	for range n {
		sent = append(sent, f.check()...)
	}
	return sent
}

func TestUnnamedDeviceThatComesBack(t *testing.T) {
	f := newFakeNetwork(t)
	f.details = map[string]deviceDetails{"10.0.0.40": {Called: "Example-Tablet"}}
	f.checks(1)
	if sent := f.checks(2, stranger); len(sent) != 1 || !strings.HasPrefix(sent[0], "New device") {
		t.Fatalf("new: %q", sent)
	}
	f.checks(3)
	if sent := f.checks(1, stranger); len(sent) != 0 {
		t.Errorf("gone for less than an hour isn't a return: %q", sent)
	}
	f.checks(13)
	f.sendErr = errors.New("offline")
	if sent := f.checks(2, stranger); len(sent) != 2 {
		t.Errorf("a failed notification is tried again: %q", sent)
	}
	f.sendErr = nil
	sent := f.checks(3, stranger)
	if len(sent) != 1 || !strings.HasPrefix(sent[0], "Unnamed device is back on your network: ") ||
		!strings.Contains(sent[0], "called Example-Tablet (10.0.0.40), last here ") {
		t.Errorf("back: %q", sent)
	}
	f.edit(`{"id":"`+idStranger+`","name":"Guest tablet"}`, 200)
	f.checks(13)
	if sent := f.checks(1, stranger); len(sent) != 0 {
		t.Errorf("a named device can come and go: %q", sent)
	}
}

func TestTimeWithoutChecksIsNotBeingGone(t *testing.T) {
	f := newFakeNetwork(t)
	f.checks(1)
	f.checks(3, stranger)
	f.env.Now = f.env.Now.Add(12 * time.Hour)
	if sent := f.checks(4, stranger); len(sent) != 0 {
		t.Errorf("got %q", sent)
	}
	d := f.device(idStranger)
	if len(d.Stays) != 2 {
		t.Errorf("nobody knows whether it was home in between: %v", d.Stays)
	}
	if _, rep := f.request("GET", "", false); len(rep.Checks) != 2 {
		t.Errorf("checks: %v", rep.Checks)
	}
}

func TestMissedCheckAfterAnOutageIsNotAReturn(t *testing.T) {
	f := newFakeNetwork(t)
	f.checks(1)
	f.checks(3, stranger)
	f.env.Now = f.env.Now.Add(12 * time.Hour)
	f.checks(1)
	if sent := f.checks(1, stranger); len(sent) != 0 {
		t.Errorf("it was missing for one check: %q", sent)
	}
}

func TestSeparatedDeviceThatComesBack(t *testing.T) {
	f := newFakeNetwork(t)
	f.details = map[string]deviceDetails{"10.0.0.30": {Called: "Example-Tablet"}, "10.0.0.40": {Called: "Example-Tablet"}}
	f.checks(2, phone)
	f.edit(`{"id":"`+idPhone+`","name":"Tablet","mine":true}`, 200)
	if sent := f.checks(2, stranger); len(sent) != 0 {
		t.Fatalf("it joins the tablet by name: %q", sent)
	}
	f.edit(`{"id":"`+idStranger+`","sameAs":""}`, 200)
	f.checks(13)
	if sent := f.checks(1, stranger); len(sent) != 1 || !strings.HasPrefix(sent[0], "Unnamed device is back") {
		t.Errorf("back: %q", sent)
	}
}

func companionIDs(list []companion) []string {
	ids := []string{}
	for _, c := range list {
		ids = append(ids, c.ID)
	}
	return ids
}

func TestDevicesThatComeAndGoTogether(t *testing.T) {
	f := newFakeNetwork(t)
	f.checks(4, phone)
	f.edit(`{"id":"`+idPhone+`","name":"Phone","mine":true}`, 200)
	f.edit(`{"id":"`+idTV+`","name":"TV","mine":true}`, 200)
	for range 2 {
		f.checks(8)
		f.checks(1, phone)
		f.checks(8, phone, stranger)
	}
	f.checks(8)
	d := f.device(idStranger)
	if len(d.Stays) != 2 || len(d.With) != 1 || d.With[0] != (companion{idPhone, 4, 4}) || len(d.Turns) != 0 {
		t.Errorf("stays %v with %v turns %v", d.Stays, d.With, d.Turns)
	}
	if d := f.device(idTV); len(d.With) != 0 || len(d.Stays) != 1 {
		t.Errorf("the TV never left: %v %v", d.Stays, d.With)
	}
}

func TestDeviceThatSwitchesToTheExtender(t *testing.T) {
	f := newFakeNetwork(t)
	f.checks(4, phone)
	f.edit(`{"id":"`+idPhone+`","name":"Watch","mine":true}`, 200)
	for range 2 {
		f.checks(8, stranger)
		f.checks(8, phone)
	}
	d := f.device(idStranger)
	if got := companionIDs(d.Turns); !slices.Equal(got, []string{idPhone}) || len(d.With) != 0 {
		t.Errorf("turns %v with %v", d.Turns, d.With)
	}
	f.edit(`{"id":"`+idStranger+`","sameAs":"`+idPhone+`"}`, 200)
	if d := f.device(idPhone); len(d.Stays) != 1 {
		t.Errorf("once joined, switching isn't leaving: %v", d.Stays)
	}
}

func TestOldStaysAreForgotten(t *testing.T) {
	now := time.Now()
	stays := extendStays(nil, now.Add(-31*24*time.Hour))
	stays = extendStays(stays, now.Add(-10*24*time.Hour))
	stays = extendStays(stays, now)
	if len(stays) != 2 {
		t.Errorf("got %v", stays)
	}
	if recent := recentStays(stays, fmtTime(now)); len(recent) != 1 {
		t.Errorf("the page gets a week: %v", recent)
	}
}
