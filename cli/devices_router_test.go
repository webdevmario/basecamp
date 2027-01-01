package main

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"
)

const routerPage = `<table>
<tr><th scope="row">MAC Address</th><td class="col2">
00:00:5E:00:00:20
</td></tr>
<tr><th scope="row">Name</th><td class="col2">
Example-TV
</td></tr>
<tr><th scope="row">Connection Type</th>
<td class="col2"><pre class="column">Wi-Fi <img src="/5.png" alt="Wi-Fi 5 bars" />&nbsp; <br />5 GHz Radio-2<br />Type: Home<br />Name: Tom &amp; Jo
</pre></td></tr>
<tr><td colspan="2"><hr /></td></tr>
<tr><th scope="row">MAC Address</th><td class="col2">
00:00:5e:00:00:30
</td></tr>
<tr><th scope="row">IPv4 Address / Name</th><td class="col2">
10.0.0.30
 / Tom &amp; Jo&#39;s phone
</td></tr>
<tr><th scope="row">Connection Type</th>
<td class="col2"><pre class="column">Wi-Fi<br />2.4 GHz<br />Type: Home<br />Name: Example
</pre></td></tr>
<tr><th scope="row">MAC Address</th><td class="col2">
00:00:5e:00:00:02
</td></tr>
<tr><th scope="row">IPv4 Address / Name</th><td class="col2">10.0.0.2 / unknown00005e000002</td></tr>
<tr><th scope="row">Connection Type</th>
<td class="col2"><pre class="column">Ethernet LAN-1
</pre></td></tr>
<tr><th scope="row">MAC Address</th><td class="col2">unreadable</td></tr>
<tr><th scope="row">Connection Type</th><td class="col2">Ethernet LAN-2</td></tr>
<tr><th scope="row">MAC Address</th><td class="col2">00:00:5e:00:00:40</td></tr>
<tr><th scope="row">Connection Type</th><td class="col2"></td></tr>
</table>`

func TestRouterLinks(t *testing.T) {
	got := parseRouterLinks(routerPage)
	want := map[string]deviceLink{
		"00:00:5e:00:00:20": {Network: "Tom & Jo", Band: "5 GHz", Name: "Example-TV"},
		"00:00:5e:00:00:30": {Network: "Example", Band: "2.4 GHz", Name: "Tom & Jo's phone"},
		"00:00:5e:00:00:02": {Wired: true},
	}
	if len(got) != len(want) {
		t.Errorf("got %+v", got)
	}
	for mac, link := range want {
		if got[mac] != link {
			t.Errorf("%s: got %+v, want %+v", mac, got[mac], link)
		}
	}
}

func TestFetchRouterLinks(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/list", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(routerPage)) })
	mux.HandleFunc("/empty", func(http.ResponseWriter, *http.Request) {})
	mux.Handle("/moved", http.RedirectHandler("/list", http.StatusFound))
	srv := httptest.NewServer(mux)
	defer srv.Close()
	if links, err := fetchRouterLinks(srv.URL + "/list"); err != nil || len(links) != 3 {
		t.Errorf("list: %v, %v", links, err)
	}
	if links, err := fetchRouterLinks(srv.URL + "/another-router"); err != nil || links != nil {
		t.Errorf("a router without the page isn't an error: %v, %v", links, err)
	}
	for _, path := range []string{"/empty", "/moved"} {
		if _, err := fetchRouterLinks(srv.URL + path); err == nil {
			t.Errorf("%s: expected an error", path)
		}
	}
}

func TestDeviceLinks(t *testing.T) {
	f := newFakeNetwork(t)
	links := map[string]deviceLink{idTV: {Network: "Example", Band: "5 GHz"}}
	var linksErr error
	f.env.Links = func(netip.Addr) (map[string]deviceLink, error) { return links, linksErr }
	f.check()
	if d := f.device(idTV); d.Network != "Example" || d.Band != "5 GHz" || d.Wired {
		t.Errorf("got %+v", d)
	}
	linksErr = errors.New("no answer")
	f.check()
	if d := f.device(idTV); d.Network != "Example" {
		t.Errorf("the router didn't answer, so what it said last stays, got %+v", d)
	}
	links, linksErr = map[string]deviceLink{idTV: {Wired: true}}, nil
	f.check()
	if d := f.device(idTV); !d.Wired || d.Network != "" || d.Band != "" {
		t.Errorf("now by cable, got %+v", d)
	}
	links = nil
	f.check()
	if d := f.device(idTV); d.Wired {
		t.Errorf("the router doesn't list it, got %+v", d)
	}
}

func TestRouterNameForDeviceThatLeft(t *testing.T) {
	f := newFakeNetwork(t)
	links := map[string]deviceLink{idTV: {Network: "Example", Band: "5 GHz"}}
	f.env.Links = func(netip.Addr) (map[string]deviceLink, error) { return links, nil }
	f.check()
	f.list = []neighbor{router, mac}
	links = map[string]deviceLink{idTV: {Network: "Another", Name: "Example-TV"}}
	f.check()
	if d := f.device(idTV); d.Connected || d.RouterName != "Example-TV" || d.Called != "" || d.Network != "Example" {
		t.Errorf("only the name is new for a device that left, got %+v", d)
	}
}
