package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Phone alerts, sent the way websites send them (web push). basecamp encrypts each alert for one phone and
// hands it to the push service that phone's browser named, which is Apple's or Google's. They see when an
// alert is sent and to which phone, never what it says. push_store.go keeps the phones and the alerts still to send.

var b64 = base64.RawURLEncoding

// pushMessage is what web/public/sw.js shows. URL is the page a tap opens.
type pushMessage struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"`
}

// errPhoneGone means the push service no longer knows the phone: alerts were turned off there, or basecamp
// was removed from its Home Screen.
var errPhoneGone = errors.New("the phone no longer takes alerts")

const (
	pushKeepFor    = 24 * time.Hour // how long an alert is worth delivering
	pushTimeout    = 10 * time.Second
	pushRecordSize = 4096
)

// pushServices are the only places alerts are sent, so nobody can have this Mac call another address.
var pushServices = []string{"push.apple.com", "fcm.googleapis.com", "push.services.mozilla.com"}

func validPushEndpoint(endpoint string) bool {
	u, err := url.Parse(endpoint)
	if err != nil || u.Scheme != "https" || u.User != nil || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	for _, s := range pushServices {
		if u.Hostname() == s || strings.HasSuffix(u.Hostname(), "."+s) {
			return true
		}
	}
	return false
}

func newPushClient() *http.Client {
	return &http.Client{
		Timeout:       pushTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

// sendPush delivers one alert to one phone.
func sendPush(client *http.Client, key *ecdsa.PrivateKey, phone pushPhone, msg pushMessage, now time.Time) error {
	text, err := json.Marshal(msg)
	if err != nil {
		return err
	}
	body, err := encryptPush(phone.Key, phone.Auth, text)
	if err != nil {
		return err
	}
	auth, err := pushAuthorization(key, phone.Endpoint, now)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, phone.Endpoint, bytes.NewReader(body))
	if err != nil {
		return errors.New("the phone's push address can't be used")
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", fmt.Sprint(int(pushKeepFor.Seconds())))
	req.Header.Set("Urgency", "high")
	resp, err := client.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err // without the address: whoever has it can send to the phone
		}
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusGone:
		return errPhoneGone
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		why, _ := io.ReadAll(io.LimitReader(resp.Body, 200)) // only adds detail to the error
		return fmt.Errorf("the push service answered %s %s", resp.Status, bytes.TrimSpace(why))
	}
	return nil
}

func newPushKey() (string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalECPrivateKey(key)
	return b64.EncodeToString(der), err
}

func parsePushKey(s string) (*ecdsa.PrivateKey, error) {
	der, err := b64.DecodeString(s)
	if err != nil {
		return nil, err
	}
	return x509.ParseECPrivateKey(der)
}

// pushPublicKey is the form browsers and push services expect.
func pushPublicKey(key *ecdsa.PrivateKey) (string, error) {
	pub, err := key.PublicKey.ECDH()
	if err != nil {
		return "", err
	}
	return b64.EncodeToString(pub.Bytes()), nil
}

// pushAuthorization signs who is sending (RFC 8292), so nobody else can send to a phone that signed up here.
func pushAuthorization(key *ecdsa.PrivateKey, endpoint string, now time.Time) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", errors.New("the phone's push address can't be used")
	}
	claims, err := json.Marshal(map[string]any{
		"aud": u.Scheme + "://" + u.Host,
		"exp": now.Add(12 * time.Hour).Unix(),
		"sub": "mailto:alerts@example.com", // Apple wants a contact; this one says nothing about the user
	})
	if err != nil {
		return "", err
	}
	token := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(claims)
	hash := sha256.Sum256([]byte(token))
	r, s, err := ecdsa.Sign(rand.Reader, key, hash[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	pub, err := pushPublicKey(key)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("vapid t=%s.%s, k=%s", token, b64.EncodeToString(sig), pub), nil
}

func encryptPush(phoneKey, phoneAuth string, text []byte) ([]byte, error) {
	once, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	return encryptPushWith(phoneKey, phoneAuth, text, once, salt)
}

// encryptPushWith is RFC 8291: only the phone's browser can read the result. once and salt are new for
// every alert; the test passes in the ones from the standard's own example.
func encryptPushWith(phoneKey, phoneAuth string, text []byte, once *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	pub, auth, err := parsePhoneKeys(phoneKey, phoneAuth)
	if err != nil {
		return nil, err
	}
	if len(text) > pushRecordSize-103 { // the rest of the record: header, end mark and seal
		return nil, errors.New("the alert is too long")
	}
	shared, err := once.ECDH(pub)
	if err != nil {
		return nil, err
	}
	mine := once.PublicKey().Bytes()
	info := append([]byte("WebPush: info\x00"), pub.Bytes()...)
	secret := deriveKey(auth, shared, append(info, mine...), 32)
	contentKey := deriveKey(salt, secret, []byte("Content-Encoding: aes128gcm\x00"), 16)
	nonce := deriveKey(salt, secret, []byte("Content-Encoding: nonce\x00"), 12)

	block, err := aes.NewCipher(contentKey)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := bytes.Clone(salt)
	out = binary.BigEndian.AppendUint32(out, pushRecordSize)
	out = append(out, byte(len(mine)))
	out = append(out, mine...)
	return gcm.Seal(out, nonce, append(bytes.Clone(text), 2), nil), nil // 2 marks the last record
}

func parsePhoneKeys(phoneKey, phoneAuth string) (*ecdh.PublicKey, []byte, error) {
	raw, err := b64.DecodeString(phoneKey)
	if err != nil {
		return nil, nil, errors.New("the phone's key can't be read")
	}
	pub, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, nil, errors.New("the phone's key can't be read")
	}
	auth, err := b64.DecodeString(phoneAuth)
	if err != nil || len(auth) != 16 {
		return nil, nil, errors.New("the phone's secret can't be read")
	}
	return pub, auth, nil
}

// deriveKey is HKDF-SHA-256 (RFC 5869) for up to 32 bytes.
func deriveKey(salt, secret, info []byte, size int) []byte {
	mac := func(key []byte, parts ...[]byte) []byte {
		h := hmac.New(sha256.New, key)
		for _, p := range parts {
			h.Write(p)
		}
		return h.Sum(nil)
	}
	return mac(mac(salt, secret), info, []byte{1})[:size]
}
