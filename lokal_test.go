package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestLokalerStartNurLoopback(t *testing.T) {
	o, err := parseLokal([]string{"--daten", t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	if o.web != "127.0.0.1:8053" || o.dns != "aus" {
		t.Fatalf("%+v", o)
	}
	for _, address := range []string{":8053", "0.0.0.0:8053", "[::]:8053", "localhost:8053", "192.168.1.1:8053"} {
		if _, err := parseLokal([]string{"--web", address}); err == nil {
			t.Fatal(address)
		}
	}
}

func TestLokaleHTTPGrenze(t *testing.T) {
	w := &Web{localHost: "127.0.0.1:8053"}
	for _, tc := range []struct {
		host, remote, path string
		allowed            bool
	}{
		{"127.0.0.1:8053", "127.0.0.1:123", "/api/status", true},
		{"localhost:8053", "127.0.0.1:123", "/api/status", true},
		{"evil.local:8053", "127.0.0.1:123", "/api/status", false},
		{"127.0.0.1:8054", "127.0.0.1:123", "/api/status", false},
		{"127.0.0.1:8053", "192.168.1.2:123", "/api/status", false},
	} {
		req := httptest.NewRequest(http.MethodGet, "http://"+tc.host+tc.path, nil)
		req.RemoteAddr = tc.remote
		if got := w.lokaleGrenze(httptest.NewRecorder(), req); got != tc.allowed {
			t.Fatalf("%+v: %v", tc, got)
		}
	}
}

func TestLokaleKonfigIgnoriertImportierteRouterwerte(t *testing.T) {
	sp, err := LadeSpeicher(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	setzeTestEinstellungen(sp, Einstellungen{Router: "192.168.1.1", Adresse: "192.168.1.2"})
	filter := NeuerDNSFilter(sp, upstreamListe("9.9.9.9"))
	k := &Konfig{sp: sp, f: filter, grund: Grundwerte{Upstream: upstreamListe("9.9.9.9")}}
	k.Anwenden()
	if filter.Router() != "" || k.Wirksam().Adresse != "127.0.0.1" {
		t.Fatal("LAN-Zustand angewendet")
	}
	if sp.Einstellungen().Router != "192.168.1.1" {
		t.Fatal("Importdaten verändert")
	}
}
