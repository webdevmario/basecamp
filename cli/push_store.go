package main

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"
)

// push.json holds the phones with alerts on, the key that signs alerts, and the alerts still to send. The
// server adds and removes phones and the background job sends, so every change goes through editPush.

type pushPhone struct {
	ID       string `json:"id"` // a hash of the endpoint, so a page can tell which phone it is on
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"` // secret: with it and the keys, anyone holding PrivateKey can send
	Key      string `json:"p256dh"`
	Auth     string `json:"auth"`
	AddedAt  string `json:"addedAt"`
	Stopped  bool   `json:"stopped,omitempty"` // the push service says the phone is gone
}

type waitingPush struct {
	Phone    string      `json:"phone"`
	Message  pushMessage `json:"message"`
	QueuedAt string      `json:"queuedAt"`
}

type pushStore struct {
	PrivateKey string        `json:"privateKey"`
	Phones     []pushPhone   `json:"phones"`
	Waiting    []waitingPush `json:"waiting,omitempty"`
}

func pushPath(dataDir string) string { return filepath.Join(dataDir, "push.json") }

func phoneID(endpoint string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(endpoint)))
}

// editPush changes push.json while no other basecamp process can.
func editPush(dataDir string, edit func(*pushStore) error) error {
	lock, err := os.OpenFile(filepath.Join(dataDir, "push.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close() // closing releases the lock
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return err
	}
	store, err := loadWatchFile[pushStore](pushPath(dataDir))
	if err != nil {
		return err
	}
	if err := edit(&store); err != nil {
		return err
	}
	return saveWatchFile(pushPath(dataDir), store)
}

// alertPhonesToo sends an alert on the Mac and to every phone. An alert for a phone is saved before it is
// sent, so one that can't go out now goes with a later check. The alert only counts as failed, and is made
// again by the caller, when the Mac couldn't show it and no phone will get it.
func alertPhonesToo(dataDir, page string, client *http.Client, mac func(title, body string) error) func(title, body string) error {
	return func(title, body string) error {
		macErr := mac(title, body)
		queued, err := queuePush(dataDir, pushMessage{Title: title, Body: body, URL: page}, time.Now())
		if err != nil {
			fmt.Fprintln(os.Stderr, "phone alerts:", err)
		}
		if queued == 0 {
			return macErr
		}
		if macErr != nil {
			fmt.Fprintln(os.Stderr, "notification failed on this Mac, sent to phones only:", macErr)
		}
		sendWaitingPushes(dataDir, client, time.Now())
		return nil
	}
}

func queuePush(dataDir string, msg pushMessage, now time.Time) (int, error) {
	if !fileExists(pushPath(dataDir)) {
		return 0, nil // no phone has ever been added
	}
	n := 0
	err := editPush(dataDir, func(s *pushStore) error {
		for _, p := range s.Phones {
			if !p.Stopped {
				s.Waiting = append(s.Waiting, waitingPush{Phone: p.ID, Message: msg, QueuedAt: fmtTime(now)})
				n++
			}
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return n, nil
}

// sendWaitingPushes sends what is waiting. What can't be sent stays for the next check, for a day.
func sendWaitingPushes(dataDir string, client *http.Client, now time.Time) {
	store, err := loadWatchFile[pushStore](pushPath(dataDir))
	if err != nil {
		fmt.Fprintln(os.Stderr, "phone alerts:", err)
		return
	}
	if len(store.Waiting) == 0 {
		return
	}
	key, err := parsePushKey(store.PrivateKey)
	if err != nil {
		fmt.Fprintln(os.Stderr, "phone alerts: the signing key can't be read:", err)
		return
	}
	var done []waitingPush
	var gone []string
	for _, w := range store.Waiting {
		i := slices.IndexFunc(store.Phones, func(p pushPhone) bool { return p.ID == w.Phone })
		queued, err := time.Parse(time.RFC3339, w.QueuedAt)
		if i < 0 || slices.Contains(gone, w.Phone) {
			done = append(done, w) // removed, or found gone a moment ago
			continue
		}
		if err != nil || now.Sub(queued) > pushKeepFor {
			fmt.Fprintf(os.Stderr, "phone alerts: gave up after a day on %q for %s\n", w.Message.Title, store.Phones[i].Name)
			done = append(done, w)
			continue
		}
		switch err := sendPush(client, key, store.Phones[i], w.Message, now); {
		case phoneGone(err, store.Phones[i], now):
			gone = append(gone, w.Phone)
			done = append(done, w)
		case err != nil:
			fmt.Fprintf(os.Stderr, "phone alerts: %s: %v; trying again at the next check\n", store.Phones[i].Name, err)
		default:
			done = append(done, w)
		}
	}
	err = editPush(dataDir, func(s *pushStore) error {
		s.Waiting = slices.DeleteFunc(s.Waiting, func(w waitingPush) bool { return slices.Contains(done, w) })
		markPhonesGone(s, gone)
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "phone alerts:", err)
	}
}

// phoneGone is whether an error means the phone is gone for good. Right after a phone signs up, its push
// service can still answer that it doesn't know it (seen with Google's, 2026-12-29), so that one is tried again.
func phoneGone(err error, phone pushPhone, now time.Time) bool {
	added, timeErr := time.Parse(time.RFC3339, phone.AddedAt)
	return errors.Is(err, errPhoneGone) && (timeErr != nil || now.Sub(added) > 10*time.Minute)
}

func markPhonesGone(s *pushStore, gone []string) {
	for i := range s.Phones {
		if slices.Contains(gone, s.Phones[i].ID) {
			s.Phones[i].Stopped = true
		}
	}
}
