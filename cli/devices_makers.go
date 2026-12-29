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

// The first half of a hardware address says who made the device. The IEEE publishes the list. It is
// downloaded whole (about 4 MB) and searched here, so no address ever leaves this Mac.

const (
	makersURL    = "https://standards-oui.ieee.org/oui/oui.csv"
	makersMaxAge = 90 * 24 * time.Hour
	makersRetry  = 24 * time.Hour
)

func downloadMakers() ([]byte, error) {
	client := http.Client{Timeout: 45 * time.Second}
	req, err := http.NewRequest("GET", makersURL, nil)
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
	path := filepath.Join(dataDir, "makers.csv")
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
		failed = err
	}

	var missing []string
	for id, d := range snap.Devices {
		if d.Maker == "" && d.MAC != "" && !privateMAC(d.MAC) {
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
		d.Maker = makers[strings.ToUpper(strings.ReplaceAll(d.MAC[:8], ":", ""))]
		snap.Devices[id] = d
	}
	return failed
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
		if len(row) >= 3 && row[2] != "Private" {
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
