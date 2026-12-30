package main

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"
)

func unb64(t *testing.T, s string) []byte {
	t.Helper()
	b, err := b64.DecodeString(s)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The standard's own example (RFC 8291, section 5): same keys in, same bytes out.
func TestEncryptPushMatchesTheStandard(t *testing.T) {
	once, err := ecdh.P256().NewPrivateKey(unb64(t, "yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := encryptPushWith(
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		"BTBZMqHH6r4Tts7J_aSIgg", []byte("When I grow up, I want to be a watermelon"), once, unb64(t, "DGv6ra1nlYgDCS1FRnbzlw"))
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if b64.EncodeToString(got) != want {
		t.Errorf("got %s", b64.EncodeToString(got))
	}
}

func TestPushEndpoints(t *testing.T) {
	for endpoint, want := range map[string]bool{
		"https://web.push.apple.com/abc":                         true,
		"https://fcm.googleapis.com/fcm/send/abc":                true,
		"https://updates.push.services.mozilla.com/wpush/v2/abc": true,
		"http://web.push.apple.com/abc":                          false,
		"https://web.push.apple.com:8443/abc":                    false,
		"https://web.push.apple.com.example.com/abc":             false,
		"https://evilpush.apple.com/abc":                         false,
		"https://user@web.push.apple.com/abc":                    false,
		"https://127.0.0.1/abc":                                  false,
		"":                                                       false,
	} {
		if got := validPushEndpoint(endpoint); got != want {
			t.Errorf("%s: got %v", endpoint, got)
		}
	}
}

// fakePush stands in for Apple's push service and for the phones, which decrypt what they get.
type fakePush struct {
	t      *testing.T
	data   string
	mux    *http.ServeMux
	client *http.Client
	phones map[string]fakePhone // by endpoint
	answer map[string]int       // by endpoint, 201 when missing
	down   bool
	calls  int
	got    map[string][]pushMessage
}

type fakePhone struct {
	key  *ecdh.PrivateKey
	auth []byte
}

func (f *fakePush) RoundTrip(r *http.Request) (*http.Response, error) {
	f.calls++
	if f.down {
		return nil, errors.New("no internet")
	}
	endpoint := r.URL.String()
	code := f.answer[endpoint]
	if code == 0 {
		code = http.StatusCreated
	}
	if code == http.StatusCreated {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Fatal(err)
		}
		f.checkSignature(r)
		f.got[endpoint] = append(f.got[endpoint], f.decrypt(f.phones[endpoint], body))
	}
	return &http.Response{StatusCode: code, Status: http.StatusText(code), Body: http.NoBody, Request: r}, nil
}

func (f *fakePush) checkSignature(r *http.Request) {
	f.t.Helper()
	token, public, ok := strings.Cut(strings.TrimPrefix(r.Header.Get("Authorization"), "vapid t="), ", k=")
	parts := strings.Split(token, ".")
	if !ok || len(parts) != 3 {
		f.t.Fatalf("authorization: %q", r.Header.Get("Authorization"))
	}
	if public != f.report().PublicKey {
		f.t.Error("signed with a key the phone wasn't given")
	}
	raw, err := ecdh.P256().NewPublicKey(unb64(f.t, public))
	if err != nil {
		f.t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(raw)
	if err != nil {
		f.t.Fatal(err)
	}
	parsed, err := x509.ParsePKIXPublicKey(der)
	if err != nil {
		f.t.Fatal(err)
	}
	pub, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		f.t.Fatalf("a %T, not a signing key", parsed)
	}
	hash, sig := sha256.Sum256([]byte(parts[0]+"."+parts[1])), unb64(f.t, parts[2])
	if len(sig) != 64 || !ecdsa.Verify(pub, hash[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		f.t.Error("the signature doesn't match")
	}
	var claims struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
	}
	if err := json.Unmarshal(unb64(f.t, parts[1]), &claims); err != nil {
		f.t.Fatal(err)
	}
	left := time.Until(time.Unix(claims.Exp, 0))
	if claims.Aud != "https://web.push.apple.com" || left <= 0 || left > 24*time.Hour {
		f.t.Errorf("claims %+v", claims)
	}
}

func (f *fakePush) decrypt(p fakePhone, body []byte) pushMessage {
	f.t.Helper()
	salt, sender, sealed := body[:16], body[21:86], body[86:]
	pub, err := ecdh.P256().NewPublicKey(sender)
	if err != nil {
		f.t.Fatal(err)
	}
	shared, err := p.key.ECDH(pub)
	if err != nil {
		f.t.Fatal(err)
	}
	info := slices.Concat([]byte("WebPush: info\x00"), p.key.PublicKey().Bytes(), sender)
	secret := deriveKey(p.auth, shared, info, 32)
	block, err := aes.NewCipher(deriveKey(salt, secret, []byte("Content-Encoding: aes128gcm\x00"), 16))
	if err != nil {
		f.t.Fatal(err)
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		f.t.Fatal(err)
	}
	text, err := gcm.Open(nil, deriveKey(salt, secret, []byte("Content-Encoding: nonce\x00"), 12), sealed, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	var msg pushMessage
	if err := json.Unmarshal(bytes.TrimSuffix(text, []byte{2}), &msg); err != nil {
		f.t.Fatal(err)
	}
	return msg
}

func newFakePush(t *testing.T) *fakePush {
	f := &fakePush{t: t, data: t.TempDir(), mux: http.NewServeMux(),
		phones: map[string]fakePhone{}, answer: map[string]int{}, got: map[string][]pushMessage{}}
	f.client = &http.Client{Transport: f}
	registerPushRoutes(f.mux, f.data, f.client)
	return f
}

func (f *fakePush) request(method, path, body string, header bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	if header {
		r.Header.Set("X-Basecamp", "1")
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w
}

func (f *fakePush) report() PushReport {
	f.t.Helper()
	w := f.request("GET", "/api/push", "", false)
	var rep PushReport
	if err := json.Unmarshal(w.Body.Bytes(), &rep); err != nil {
		f.t.Fatalf("%d %s", w.Code, w.Body)
	}
	return rep
}

func (f *fakePush) add(name string) (endpoint string) {
	f.t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		f.t.Fatal(err)
	}
	endpoint = "https://web.push.apple.com/" + name
	f.phones[endpoint] = fakePhone{key: key, auth: []byte("0123456789abcdef")}
	body, err := json.Marshal(map[string]any{"name": name, "endpoint": endpoint, "keys": map[string]string{
		"p256dh": b64.EncodeToString(key.PublicKey().Bytes()), "auth": b64.EncodeToString([]byte("0123456789abcdef"))}})
	if err != nil {
		f.t.Fatal(err)
	}
	if w := f.request("POST", "/api/push/phones", string(body), true); w.Code != http.StatusOK {
		f.t.Fatalf("adding %s: %d %s", name, w.Code, w.Body)
	}
	return endpoint
}

func (f *fakePush) alert(macErr error) error {
	return alertPhonesToo(f.data, "/#devices", f.client, func(string, string) error { return macErr })("New device", "Example")
}

func TestAlertReachesEveryPhone(t *testing.T) {
	f := newFakePush(t)
	one, two := f.add("one"), f.add("two")
	if err := f.alert(nil); err != nil {
		t.Fatal(err)
	}
	want := pushMessage{Title: "New device", Body: "Example", URL: "/#devices"}
	for _, p := range []string{one, two} {
		if got := f.got[p]; !slices.Equal(got, []pushMessage{want}) {
			t.Errorf("%s got %+v", p, got)
		}
	}
	sendWaitingPushes(f.data, f.client, time.Now())
	if f.calls != 2 {
		t.Errorf("sent %d times, not once to each phone", f.calls)
	}
}

func TestAlertWaitsForTheInternet(t *testing.T) {
	f := newFakePush(t)
	one := f.add("one")
	f.down = true
	if err := f.alert(errors.New("no permission")); err != nil {
		t.Errorf("a saved alert counts as made, or the Mac's next check makes it twice: %v", err)
	}
	f.down = false
	sendWaitingPushes(f.data, f.client, time.Now().Add(15*time.Minute))
	if len(f.got[one]) != 1 {
		t.Errorf("got %+v", f.got[one])
	}

	f.down = true
	if err := f.alert(nil); err != nil {
		t.Fatal(err)
	}
	f.down = false
	sendWaitingPushes(f.data, f.client, time.Now().Add(25*time.Hour))
	if len(f.got[one]) != 1 {
		t.Error("a day-old alert was still sent")
	}
	sendWaitingPushes(f.data, f.client, time.Now())
	if len(f.got[one]) != 1 {
		t.Error("an alert it gave up on came back")
	}
}

func TestAlertWithoutPhones(t *testing.T) {
	f := newFakePush(t)
	failed := errors.New("no permission")
	if err := f.alert(failed); !errors.Is(err, failed) {
		t.Errorf("nobody was told, so it has to be tried again: %v", err)
	}
	if fileExists(pushPath(f.data)) {
		t.Error("an alert made push.json")
	}
}

func TestPhoneThatIsGone(t *testing.T) {
	f := newFakePush(t)
	one, two := f.add("one"), f.add("two")
	f.answer[one] = http.StatusGone
	if err := f.alert(nil); err != nil {
		t.Fatal(err)
	}
	if f.report().Phones[0].Stopped {
		t.Error("a phone added a moment ago gets another try")
	}
	sendWaitingPushes(f.data, f.client, time.Now().Add(15*time.Minute))
	rep := f.report()
	if !rep.Phones[0].Stopped || rep.Phones[1].Stopped {
		t.Errorf("phones %+v", rep.Phones)
	}
	if len(f.got[two]) != 1 {
		t.Error("the other phone got it again")
	}
	calls := f.calls
	if err := f.alert(nil); err != nil {
		t.Fatal(err)
	}
	if f.calls != calls+1 || len(f.got[two]) != 2 {
		t.Error("only the phone that is still there gets the next one")
	}
	f.answer[one] = 0
	f.add("one") // turned on again
	if rep := f.report(); len(rep.Phones) != 2 || rep.Phones[1].Stopped {
		t.Errorf("phones %+v", rep.Phones)
	}
}

func TestPushRoutes(t *testing.T) {
	f := newFakePush(t)
	if first := f.report().PublicKey; first != f.report().PublicKey {
		t.Error("the key changed, which would cut off every phone")
	}
	for _, r := range [][2]string{{"POST", "/api/push/phones"}, {"DELETE", "/api/push/phones/x"}, {"POST", "/api/push/test"}} {
		if w := f.request(r[0], r[1], "{}", false); w.Code != http.StatusForbidden {
			t.Errorf("%s %s without the header: %d", r[0], r[1], w.Code)
		}
	}
	for _, body := range []string{"", "{}", `{"name":"x","endpoint":"https://web.push.apple.com/x","keys":{"p256dh":"AA","auth":"AA"}}`} {
		if w := f.request("POST", "/api/push/phones", body, true); w.Code != http.StatusBadRequest {
			t.Errorf("%q: %d", body, w.Code)
		}
	}
	one := f.add("one")
	f.answer[f.add("two")] = http.StatusInternalServerError
	w := f.request("GET", "/api/push", "", false)
	if strings.Contains(w.Body.String(), "web.push.apple.com") {
		t.Error("the report gives away a phone's address")
	}
	w = f.request("POST", "/api/push/test", "", true)
	if got := strings.TrimSpace(w.Body.String()); got != `{"sent":1,"failed":["two"]}` {
		t.Errorf("test answered %s", got)
	}
	f.request("DELETE", "/api/push/phones/"+phoneID(one), "", true)
	if rep := f.report(); len(rep.Phones) != 1 || rep.Phones[0].Name != "two" {
		t.Errorf("phones %+v", rep.Phones)
	}
}
