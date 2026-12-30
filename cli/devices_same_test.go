package main

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

const (
	extenderMAC = "02:00:5e:00:00:99"
	idMoved     = extenderMAC + "@10.0.0.40" // the phone behind the extender, at another home address
)

// phoneAtHome is a network with an extender, where the phone gives a name and is the user's.
func phoneAtHome(t *testing.T, called string) *fakeNetwork {
	t.Helper()
	f := newFakeNetwork(t)
	f.list = append(behindExtender("10.0.0.31", "10.0.0.32", "10.0.0.33"), phone)
	f.details = map[string]deviceDetails{"10.0.0.30": {Called: called}, "10.0.0.40": {Called: called}}
	f.check()
	f.edit(`{"id":"`+idPhone+`","name":"Phone","mine":true}`, http.StatusOK)
	return f
}

func (f *fakeNetwork) edit(body string, want int) DevicesReport {
	f.t.Helper()
	code, rep := f.request("PATCH", body, true)
	if code != want {
		f.t.Fatalf("%s: %d, want %d", body, code, want)
	}
	return rep
}

func (f *fakeNetwork) lists(id string) bool {
	_, rep := f.request("GET", "", false)
	for _, d := range rep.Devices {
		if d.ID == id {
			return true
		}
	}
	return false
}

func TestDeviceThatMovedIsTheSameOne(t *testing.T) {
	f := phoneAtHome(t, "Example-9")
	// Its old address is still in the Mac's list at first.
	f.list = append(behindExtender("10.0.0.40"), phone)
	if sent := f.check(); len(sent) != 0 {
		t.Errorf("it waits to see if both stay: %v", sent)
	}
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 0 || f.lists(idMoved) {
		t.Errorf("still a device of its own, sent %v", sent)
	}
	d := f.device(idPhone)
	if d.Name != "Phone" || !d.Connected || !d.Extender || d.IP != "10.0.0.40" || len(d.Addresses) != 2 {
		t.Errorf("phone: %+v", d)
	}
	if a := d.Addresses; a[0].ID != idPhone || a[0].Connected || a[1].ID != idMoved || !a[1].Connected {
		t.Errorf("addresses: %+v", a)
	}
	// And back again.
	f.list = []neighbor{router, mac, tv, phone}
	if sent := f.check(); len(sent) != 0 || f.device(idPhone).IP != "10.0.0.30" {
		t.Errorf("sent %v, phone %+v", sent, f.device(idPhone))
	}
}

func TestDeviceThatLeavesWhileItMoves(t *testing.T) {
	f := phoneAtHome(t, "Example-9")
	f.list = append(behindExtender("10.0.0.40"), phone)
	f.check()
	f.list = []neighbor{router, mac, tv}
	if sent := f.check(); len(sent) != 0 || f.lists(idMoved) {
		t.Errorf("both never stayed, sent %v", sent)
	}
}

func TestSameNameStaysTwoDevices(t *testing.T) {
	f := phoneAtHome(t, "Example-9")
	f.list = append(behindExtender("10.0.0.40"), phone)
	var sent []string
	for range 3 {
		sent = append(sent, f.check()...)
	}
	if len(sent) != 1 || !strings.Contains(sent[0], "10.0.0.40") || !f.device(idMoved).New {
		t.Errorf("both stayed, so it is new: %v", sent)
	}
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 0 || !f.lists(idMoved) || f.device(idPhone).Connected {
		t.Errorf("it can't become the phone later, sent %v", sent)
	}
}

// A visitor's phone joined while the user's was away. Then the user comes home.
func TestJoinedDeviceThatIsAnotherOne(t *testing.T) {
	f := phoneAtHome(t, "Example-9")
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 0 || f.lists(idMoved) {
		t.Errorf("taken for the phone, sent %v", sent)
	}
	f.list = append(behindExtender("10.0.0.40"), phone)
	var sent []string
	for range 3 {
		sent = append(sent, f.check()...)
	}
	if len(sent) != 1 || !f.device(idMoved).New || len(f.device(idPhone).Addresses) != 1 {
		t.Errorf("two devices after all, sent %v", sent)
	}
}

func TestNamesThatDontMatchADevice(t *testing.T) {
	for _, called := range []string{"", "Linux", "iPhone", "iPhone-2", "android", "MacBook-Pro"} {
		f := phoneAtHome(t, called)
		f.list = behindExtender("10.0.0.40")
		if sent := f.check(); len(sent) != 1 || !f.lists(idMoved) {
			t.Errorf("%q says too little, sent %v", called, sent)
		}
	}
	for _, called := range []string{"Pixel-9", "Example-iPhone", "ESP-00AA11", "Living-Room-TV"} {
		if !tellsApart(called) {
			t.Errorf("%q tells a device apart", called)
		}
	}

	// Not marked as the user's, so it can't vouch for another.
	f := phoneAtHome(t, "Example-9")
	f.edit(`{"id":"`+idPhone+`","mine":false}`, http.StatusOK)
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 1 || !f.lists(idMoved) {
		t.Errorf("sent %v", sent)
	}
	// Once it is, the one already listed joins it.
	f.edit(`{"id":"`+idPhone+`","mine":true}`, http.StatusOK)
	if f.check(); f.lists(idMoved) {
		t.Error("the duplicate is still there")
	}

	// Two devices already give that name.
	f = phoneAtHome(t, "Example-9")
	f.details["10.0.0.20"] = deviceDetails{Called: "example-9"}
	f.check()
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 1 || !f.lists(idMoved) {
		t.Errorf("it could be either, sent %v", sent)
	}
}

func TestJoinAndTakeOutByHand(t *testing.T) {
	f := phoneAtHome(t, "")
	f.list = behindExtender("10.0.0.40")
	f.check()
	join := `{"id":"` + idMoved + `","sameAs":"` + idPhone + `"}`
	for body, want := range map[string]int{
		`{"id":"` + idMoved + `","sameAs":"nothing"}`:                     http.StatusNotFound,
		`{"id":"` + idMoved + `","sameAs":"` + thisMacID + `"}`:           http.StatusBadRequest,
		`{"id":"` + idMoved + `","sameAs":"` + idTV + `"}`:                http.StatusConflict, // not the user's
		`{"id":"` + idPhone + `","sameAs":"` + idPhone + `"}`:             http.StatusBadRequest,
		`{"id":"` + idMoved + `","sameAs":""}`:                            http.StatusConflict,
		`{"id":"` + idMoved + `","sameAs":"` + idPhone + `","mine":true}`: http.StatusBadRequest,
	} {
		f.edit(body, want)
	}
	f.edit(join, http.StatusOK)
	if d := f.device(idPhone); f.lists(idMoved) || d.IP != "10.0.0.40" || d.Name != "Phone" {
		t.Errorf("phone: %+v", d)
	}
	f.edit(`{"id":"`+idMoved+`","name":"Too late"}`, http.StatusConflict)

	// A device brings its addresses along.
	f.edit(`{"id":"`+idTV+`","mine":true}`, http.StatusOK)
	f.edit(`{"id":"`+idPhone+`","sameAs":"`+idTV+`"}`, http.StatusOK)
	if d := f.device(idTV); len(d.Addresses) != 3 {
		t.Errorf("TV: %+v", d)
	}
	f.edit(`{"id":"`+idPhone+`","sameAs":""}`, http.StatusOK)
	if d := f.device(idPhone); d.Name != "Phone" || !d.Mine {
		t.Errorf("what it was before comes back: %+v", d)
	}

	// Taken out, it is new again, stays out, and isn't announced: the user knows.
	f.edit(`{"id":"`+idMoved+`","sameAs":""}`, http.StatusOK)
	f.details["10.0.0.30"], f.details["10.0.0.40"] = deviceDetails{Called: "Example-9"}, deviceDetails{Called: "Example-9"}
	f.list = append(f.list, phone)
	f.check()
	f.list = behindExtender("10.0.0.40")
	if sent := f.check(); len(sent) != 0 || !f.device(idMoved).New {
		t.Errorf("sent %v", sent)
	}
}

func TestOwnerNeverGoesRound(t *testing.T) {
	all := map[string]seenDevice{"a": {SameAs: "b"}, "b": {SameAs: "a"}, "c": {SameAs: "gone"}}
	done := make(chan string, 2)
	go func() { done <- (devicesNamed{}).owner("a", all); done <- (devicesNamed{}).owner("c", all) }()
	for _, want := range []string{"", "c"} {
		select {
		case got := <-done:
			if want != "" && got != want {
				t.Errorf("got %q, want %q", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("still going")
		}
	}
}
