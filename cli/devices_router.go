package main

import (
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// An AT&T router lists every device with how it is connected: by cable, or which Wi-Fi network and
// frequency. That page needs no sign-in, and basecamp only reads it. Other routers don't have it (404),
// and then nothing is shown. The router can't tell for a device behind a Wi-Fi extender.

const routerDevicesPath = "/cgi-bin/devices.ha"

// deviceLink is how a device is connected to the router.
type deviceLink struct {
	Wired   bool   `json:"wired,omitempty"`
	Network string `json:"network,omitempty"` // the Wi-Fi network's name
	Band    string `json:"band,omitempty"`    // such as "5 GHz"
	Name    string `json:"name,omitempty"`    // what the router calls the device. Often a guess, so never used to match devices
}

// readRouterLinks asks the router how each device is connected, by hardware address.
func readRouterLinks(router netip.Addr) (map[string]deviceLink, error) {
	return fetchRouterLinks("http://" + router.String() + routerDevicesPath)
}

func fetchRouterLinks(url string) (map[string]deviceLink, error) {
	client := http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true}, // straight to the router, never through a proxy
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // a sign-in page isn't the list
		},
	}
	resp, err := client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the router answered %s", resp.Status)
	}
	page, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	links := parseRouterLinks(string(page))
	if len(links) == 0 {
		return nil, errors.New("no devices on the router's page")
	}
	return links, nil
}

var (
	routerRow  = regexp.MustCompile(`(?is)<th[^>]*>([^<]*)</th>\s*<td[^>]*>(.*?)</td>`)
	routerLine = regexp.MustCompile(`(?i)<br\s*/?>|\n`)
	routerTag  = regexp.MustCompile(`<[^>]*>`)
	routerBand = regexp.MustCompile(`^\d+(\.\d+)? GHz`)
)

// parseRouterLinks reads the page's rows, where each device starts with its hardware address. A device
// whose connection can't be made out is left out.
func parseRouterLinks(page string) map[string]deviceLink {
	links := map[string]deviceLink{}
	mac, name := "", ""
	for _, row := range routerRow.FindAllStringSubmatch(page, -1) {
		switch strings.TrimSpace(row[1]) {
		case "MAC Address":
			mac, name = "", ""
			if hw, err := net.ParseMAC(strings.TrimSpace(row[2])); err == nil {
				mac = hw.String()
			}
		case "Name":
			name = routerName(row[2])
		case "IPv4 Address / Name":
			_, after, _ := strings.Cut(row[2], "/")
			name = routerName(after)
		case "Connection Type":
			if link := parseRouterLink(row[2]); mac != "" && link != (deviceLink{}) {
				link.Name = name
				links[mac] = link
			}
		}
	}
	return links
}

func routerName(cell string) string {
	return cleanCalled(strings.TrimSpace(html.UnescapeString(routerTag.ReplaceAllString(cell, ""))))
}

func parseRouterLink(cell string) deviceLink {
	var link deviceLink
	for _, line := range routerLine.Split(cell, -1) {
		line = strings.TrimSpace(html.UnescapeString(routerTag.ReplaceAllString(line, "")))
		if strings.HasPrefix(line, "Ethernet") {
			return deviceLink{Wired: true}
		}
		if band := routerBand.FindString(line); band != "" {
			link.Band = band
		}
		if name, ok := strings.CutPrefix(line, "Name:"); ok {
			link.Network = strings.TrimSpace(strings.Map(func(c rune) rune {
				if !unicode.IsPrint(c) {
					return -1
				}
				return c
			}, name))
		}
	}
	return link
}

// addLinks notes how the devices that are here now are connected. When the router doesn't answer, what
// it said last stays. It remembers a device that left, so one without a name can still get it.
func addLinks(env devicesEnv, home homeNetwork, snap *devicesSnapshot) {
	links, err := env.Links(home.Router)
	if err != nil {
		fmt.Fprintln(os.Stderr, "devices: how they are connected:", err)
	}
	for id, d := range snap.Devices {
		if d.LastSeen != snap.CheckedAt {
			if name := links[d.MAC].Name; name != "" && d.Extender == "" && !d.Router {
				d.Link.Name = name
				snap.Devices[id] = d
			}
			continue
		}
		if d.Extender != "" || d.Router {
			d.Link = deviceLink{}
		} else if err == nil {
			d.Link = links[d.MAC]
		}
		snap.Devices[id] = d
	}
}
