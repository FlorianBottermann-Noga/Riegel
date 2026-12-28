package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBrowserPolicyBindungUndCache(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	g, token, err := s.GeraetKoppeln("Testprofil", "browser")
	if err != nil || token == "" || strings.Contains(g.TokenHash, token) {
		t.Fatal("invalid pairing", err)
	}
	k := BrowserKonfig{ID: g.ID, Token: token, Zentrale: s.OeffentlicherSchluessel(), URL: "http://127.0.0.1:8053"}
	e := s.SignierteBrowserPolicy(g.ID)
	if _, err := browserPolicyPruefen(e, k, 0); err != nil {
		t.Fatal(err)
	}
	k.ID = "anderes-geraet"
	if _, err := browserPolicyPruefen(e, k, 0); err == nil {
		t.Fatal("device binding missing")
	}
	k.ID = g.ID
	if _, err := browserPolicyPruefen(e, k, 100); err == nil {
		t.Fatal("rollback accepted")
	}
	e.Hash = strings.Repeat("0", 64)
	if _, err := browserPolicyPruefen(e, k, 0); err == nil {
		t.Fatal("tampering accepted")
	}
	s2, err := LadeSpeicher(s.Ordner())
	if err != nil || len(s2.z.BrowserGeraete) != 1 || s2.z.BrowserGeraete[0].TokenHash != g.TokenHash {
		t.Fatal("pairing lost", err)
	}
	for _, addr := range []string{"http://192.168.1.2:8053", "https://user:secret@example.org", "file:///etc/passwd", "https://example.org/#x"} {
		k.URL = addr
		if pruefeBrowserKonfig(k) == nil {
			t.Fatal(addr)
		}
	}
}

func TestBrowserNativeFraming(t *testing.T) {
	var b bytes.Buffer
	_ = binary.Write(&b, binary.LittleEndian, uint32(19))
	b.WriteString("{\"aktion\":\"policy\"}")
	m, err := liesBrowserNachricht(&b)
	if err != nil || m.Aktion != "policy" {
		t.Fatal(m, err)
	}
	b.Reset()
	_ = binary.Write(&b, binary.LittleEndian, uint32(32<<10))
	if _, err := liesBrowserNachricht(&b); err == nil {
		t.Fatal("oversize frame accepted")
	}
	if _, err := liesBrowserNachricht(strings.NewReader("xx")); err != io.ErrUnexpectedEOF {
		t.Fatal(err)
	}
	b.Reset()
	if err := schreibeBrowserAntwort(&b, browserAntwort{OK: true}); err != nil {
		t.Fatal(err)
	}
	n := binary.LittleEndian.Uint32(b.Next(4))
	if int(n) != b.Len() || !json.Valid(b.Bytes()) {
		t.Fatal("invalid native output")
	}
	if browserHost("chrome-extension://wrong/", nil, nil) == nil {
		t.Fatal("foreign extension accepted")
	}
}

func TestBrowserAnwendungNurMitAktuellerBestaetigung(t *testing.T) {
	s, _ := LadeSpeicher(t.TempDir())
	g, token, _ := s.GeraetKoppeln("Test", "browser")
	w := NeuesWeb(s, NeuerDNSFilter(s, []string{"9.9.9.9:53"}), nil)
	if w.browserBereit() {
		t.Fatal("unpaired ready")
	}
	p := s.SignierteBrowserPolicy(g.ID)
	w.browserStaende = map[string]BrowserStatus{g.ID: {Zeit: time.Now(), Hash: p.Hash, Faehigkeiten: []string{"dnr_url_v1", "domain_exceptions_v1"}}}
	if !w.browserBereit() {
		t.Fatal("valid acknowledgement not ready")
	}
	neueV2Regel(t, s, "example.org", "normal", false)
	if w.browserBereit() {
		t.Fatal("old acknowledgement accepted for new policy")
	}
	req := httptest.NewRequest("GET", "/api/v2/browser/policy", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	if w.browserAuth(req) != g.ID {
		t.Fatal("valid device token rejected")
	}
	req.Header.Set("Authorization", "Bearer wrong")
	if w.browserAuth(req) != "" {
		t.Fatal("bad token accepted")
	}
	req = httptest.NewRequest("POST", "/api/v2/browser/status", strings.NewReader("{\"hash\":\"wrong\",\"stand\":0,\"faehigkeiten\":[]}"))
	req.Header.Set("Authorization", "Bearer "+token)
	rw := httptest.NewRecorder()
	w.browserStatus(rw, req)
	if rw.Code != http.StatusConflict {
		t.Fatal(rw.Code, rw.Body)
	}
}

func TestBrowserAtomareDatei(t *testing.T) {
	p := t.TempDir() + "/cache"
	if err := browserDateiSchreiben(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := browserDateiSchreiben(p, []byte("two")); err != nil {
		t.Fatal("replacement failed", err)
	}
}
