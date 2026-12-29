package main

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The start of a hardware address says who made the device. The IEEE publishes the lists: most makers
// have the first 6 digits, and small ones share those and have 7 or 9 of their own. They are
// downloaded whole (about 6 MB) and searched here, so no address ever leaves this Mac.

var makersURLs = []string{
	"https://standards-oui.ieee.org/oui/oui.csv",
	"https://standards-oui.ieee.org/oui28/mam.csv",
	"https://standards-oui.ieee.org/oui36/oui36.csv",
}

const (
	// sharedMaker stands in the 6 digit list for addresses the IEEE divides between small makers.
	sharedMaker  = "IEEE Registration Authority"
	makersFile   = "makers-all.csv"
	makersMaxAge = 90 * 24 * time.Hour
	makersRetry  = 24 * time.Hour
)

// downloadMakers puts the lists in one file, one after the other.
func downloadMakers() ([]byte, error) {
	var all []byte
	for _, url := range makersURLs {
		list, err := downloadList(url)
		if err == nil {
			_, err = parseMakers(list)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", url, err)
		}
		all = append(append(all, bytes.TrimSpace(list)...), '\n')
	}
	return all, nil
}

func downloadList(url string) ([]byte, error) {
	client := http.Client{Timeout: 45 * time.Second}
	req, err := http.NewRequest("GET", url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "basecamp")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("the IEEE answered %s", resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, 20<<20))
}

// addMakers fills in who made each device. The list is refreshed every 90 days; after a failed
// download the old one stays in use and the next try is a day later.
func addMakers(dataDir string, env devicesEnv, snap *devicesSnapshot) error {
	path := filepath.Join(dataDir, makersFile)
	var failed error
	info, err := os.Stat(path)
	stale := err != nil || env.Now.Sub(info.ModTime()) > makersMaxAge
	tried, _ := time.Parse(time.RFC3339, snap.MakersTried) // empty reads as long ago
	if stale && env.Now.Sub(tried) >= makersRetry {
		snap.MakersTried = env.Now.UTC().Format(time.RFC3339)
		data, err := env.GetMakers()
		if err == nil {
			_, err = parseMakers(data)
		}
		if err == nil {
			err = writeFileMode(path, data, 0o600)
		}
		if err == nil {
			os.Remove(filepath.Join(dataDir, "makers.csv")) // the download from before the small makers; usually gone
		}
		failed = err
	}

	var missing []string
	for id, d := range snap.Devices {
		if (d.Maker == "" || d.Maker == sharedMaker) && d.MAC != "" && !privateMAC(d.MAC) {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return failed
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return failed // never downloaded, and failed says why when it was tried now
		}
		return errors.Join(failed, err)
	}
	makers, err := parseMakers(data)
	if err != nil {
		return errors.Join(failed, err)
	}
	for _, id := range missing {
		d := snap.Devices[id]
		d.Maker = makerOf(makers, d.MAC)
		snap.Devices[id] = d
	}
	return failed
}

// makerOf looks for the longest match, because the small makers' digits start with shared ones.
func makerOf(makers map[string]string, mac string) string {
	digits := strings.ToUpper(strings.ReplaceAll(mac, ":", ""))
	for _, n := range []int{9, 7, 6} {
		if maker := makers[digits[:min(n, len(digits))]]; maker != "" {
			return maker
		}
	}
	return ""
}

// parseMakers reads the IEEE's CSV into "A1B2C3" -> "Example".
func parseMakers(data []byte) (map[string]string, error) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	head, err := r.Read()
	if err != nil || len(head) < 3 || head[1] != "Assignment" {
		return nil, errors.New("that isn't the list of makers")
	}
	makers := map[string]string{}
	for {
		row, err := r.Read()
		if err == io.EOF {
			return makers, nil
		}
		if err != nil {
			return nil, err
		}
		if len(row) >= 3 && row[2] != "Private" && row[2] != sharedMaker {
			makers[row[1]] = shortMaker(row[2])
		}
	}
}

// shortMaker drops the legal ending: "Example Devices, Inc." reads as "Example Devices".
func shortMaker(name string) string {
	name = strings.TrimSpace(name)
	for {
		cut := strings.TrimRight(name, " .,")
		i := strings.LastIndexAny(cut, " ,")
		if i <= 0 {
			return cut
		}
		switch strings.ToLower(strings.ReplaceAll(cut[i+1:], ".", "")) {
		case "inc", "llc", "ltd", "limited", "corp", "corporation", "co", "gmbh", "ag", "bv", "company":
			name = cut[:i]
		default:
			return cut
		}
	}
}
