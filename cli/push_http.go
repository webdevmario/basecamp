package main

import (
	"encoding/json"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

// PushReport is what the Phone alerts dialog shows. The phones' addresses and keys stay on this Mac.
type PushReport struct {
	PublicKey string      `json:"publicKey"`
	Address   string      `json:"address"` // basecamp's https address, empty until push-config.json has it
	Phones    []PushPhone `json:"phones"`
}

type PushPhone struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	AddedAt string `json:"addedAt"`
	Stopped bool   `json:"stopped"`
}

type PushTestResult struct {
	Sent   int      `json:"sent"`
	Failed []string `json:"failed"` // names of the phones it didn't reach
}

const phoneNameMax = 40

// registerPushRoutes serves the Phone alerts dialog. Changes need the X-Basecamp header.
//
//	GET    /api/push              the phones with alerts on, and what a phone needs to turn them on
//	POST   /api/push/phones       {"name", "endpoint", "keys": {"p256dh", "auth"}} turns them on for one
//	DELETE /api/push/phones/{id}  turns them off for one
//	POST   /api/push/test         sends a test to every phone
//
// Phones only take alerts from an https page, and that address is personal, so it is read from
// push-config.json in dataDir: { "address": "https://..." }
func registerPushRoutes(mux *http.ServeMux, dataDir string, client *http.Client) {
	change := func(h func(w http.ResponseWriter, r *http.Request) error) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("X-Basecamp") == "" {
				http.Error(w, "missing X-Basecamp header", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
			if err := h(w, r); err != nil {
				log.Printf("phone alerts: %v", err)
				http.Error(w, err.Error(), http.StatusInternalServerError)
			}
		}
	}
	report := func(w http.ResponseWriter) error {
		rep, err := buildPushReport(dataDir)
		if err == nil {
			dotWriteJSON(w, http.StatusOK, rep)
		}
		return err
	}

	mux.HandleFunc("GET /api/push", func(w http.ResponseWriter, r *http.Request) {
		if err := report(w); err != nil {
			log.Printf("phone alerts: %v", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
		}
	})

	mux.HandleFunc("POST /api/push/phones", change(func(w http.ResponseWriter, r *http.Request) error {
		phone, ok := readPushPhone(r)
		if !ok {
			http.Error(w, "expected a phone's name and its push subscription", http.StatusBadRequest)
			return nil
		}
		err := editPush(dataDir, func(s *pushStore) error {
			s.Phones = append(slices.DeleteFunc(s.Phones, func(p pushPhone) bool { return p.ID == phone.ID }), phone)
			return nil
		})
		if err != nil {
			return err
		}
		return report(w)
	}))

	mux.HandleFunc("DELETE /api/push/phones/{id}", change(func(w http.ResponseWriter, r *http.Request) error {
		err := editPush(dataDir, func(s *pushStore) error {
			s.Phones = slices.DeleteFunc(s.Phones, func(p pushPhone) bool { return p.ID == r.PathValue("id") })
			return nil
		})
		if err != nil {
			return err
		}
		return report(w)
	}))

	mux.HandleFunc("POST /api/push/test", change(func(w http.ResponseWriter, r *http.Request) error {
		res, err := testPhones(dataDir, client)
		if err == nil {
			dotWriteJSON(w, http.StatusOK, res)
		}
		return err
	}))
}

func readPushPhone(r *http.Request) (pushPhone, bool) {
	var body struct {
		Name     string `json:"name"`
		Endpoint string `json:"endpoint"`
		Keys     struct {
			P256dh string `json:"p256dh"`
			Auth   string `json:"auth"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		return pushPhone{}, false
	}
	name := strings.TrimSpace(body.Name)
	_, _, err := parsePhoneKeys(body.Keys.P256dh, body.Keys.Auth)
	if name == "" || utf8.RuneCountInString(name) > phoneNameMax || !validPushEndpoint(body.Endpoint) || err != nil {
		return pushPhone{}, false
	}
	return pushPhone{ID: phoneID(body.Endpoint), Name: name, Endpoint: body.Endpoint,
		Key: body.Keys.P256dh, Auth: body.Keys.Auth, AddedAt: fmtTime(time.Now())}, true
}

func buildPushReport(dataDir string) (PushReport, error) {
	store, err := loadWatchFile[pushStore](pushPath(dataDir))
	if err == nil && store.PrivateKey == "" { // the first look makes the signing key
		err = editPush(dataDir, func(s *pushStore) error {
			if s.PrivateKey == "" {
				key, err := newPushKey()
				if err != nil {
					return err
				}
				s.PrivateKey = key
			}
			store = *s
			return nil
		})
	}
	if err != nil {
		return PushReport{}, err
	}
	key, err := parsePushKey(store.PrivateKey)
	if err != nil {
		return PushReport{}, err
	}
	rep := PushReport{Phones: []PushPhone{}}
	if rep.PublicKey, err = pushPublicKey(key); err != nil {
		return PushReport{}, err
	}
	config, err := loadWatchFile[struct {
		Address string `json:"address"`
	}](filepath.Join(dataDir, "push-config.json"))
	if err != nil {
		return PushReport{}, err
	}
	if strings.HasPrefix(config.Address, "https://") {
		rep.Address = config.Address
	}
	for _, p := range store.Phones {
		rep.Phones = append(rep.Phones, PushPhone{ID: p.ID, Name: p.Name, AddedAt: p.AddedAt, Stopped: p.Stopped})
	}
	return rep, nil
}

// testPhones sends right away and doesn't try again later: the user is looking at the phone.
func testPhones(dataDir string, client *http.Client) (PushTestResult, error) {
	res := PushTestResult{Failed: []string{}}
	store, err := loadWatchFile[pushStore](pushPath(dataDir))
	if err != nil {
		return res, err
	}
	key, err := parsePushKey(store.PrivateKey)
	if err != nil {
		return res, err
	}
	var gone []string
	for _, p := range store.Phones {
		if p.Stopped {
			continue
		}
		msg := pushMessage{Title: "Test from basecamp", Body: "Alerts work on this phone", URL: "/#devices"}
		err := sendPush(client, key, p, msg, time.Now())
		if err == nil {
			res.Sent++
			continue
		}
		log.Printf("phone alerts: test to %s: %v", p.Name, err)
		res.Failed = append(res.Failed, p.Name)
		if phoneGone(err, p, time.Now()) {
			gone = append(gone, p.ID)
		}
	}
	if len(gone) == 0 {
		return res, nil
	}
	return res, editPush(dataDir, func(s *pushStore) error {
		markPhonesGone(s, gone)
		return nil
	})
}
