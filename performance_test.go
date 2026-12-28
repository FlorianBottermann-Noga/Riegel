package main

import (
	"fmt"
	"os"
	"runtime"
	"sort"
	"testing"
	"time"
)

func TestPolicyLastprofil(t *testing.T) {
	if os.Getenv("SAINFRA_LASTTEST") != "1" {
		t.Skip("Dedizierter CI-Lasttest; nicht in jeder Race-Matrix wiederholen.")
	}
	for _, n := range []int{100000, 1000000} {
		t.Run(fmt.Sprint(n), func(t *testing.T) {
			runtime.GC()
			var vorher, nachher runtime.MemStats
			runtime.ReadMemStats(&vorher)
			start := time.Now()
			ziele := make([]Ziel, n)
			for i := range ziele {
				ziele[i] = Ziel{Typ: "domain", Wert: fmt.Sprint(i) + ".example.org", Subdomains: true}
			}
			e := Eintrag{ID: "feed", Art: "gruppe", Wert: "lasttest", Schutz: "key", Aktiv: true, Ziele: ziele}
			p := bauePolicy(zustand{Eintraege: []Eintrag{e}})
			aufbau := time.Since(start)
			if schwaechtRegel(e, e, false) {
				t.Fatal("identical million-entry rule considered weaker")
			}
			runtime.GC()
			runtime.ReadMemStats(&nachher)
			const anfragen = 10000
			zeiten := make([]time.Duration, anfragen)
			treffer := 0
			for i := range anfragen {
				host := fmt.Sprintf("deep.%d.example.org", i%n)
				if i%2 == 0 {
					host = "not-listed.example.net"
				}
				start := time.Now()
				d := p.entscheide(host, false, start, true)
				zeiten[i] = time.Since(start)
				if d.Gesperrt {
					treffer++
				}
			}
			if treffer != anfragen/2 {
				t.Fatal(treffer)
			}
			sort.Slice(zeiten, func(i, j int) bool { return zeiten[i] < zeiten[j] })
			p95 := zeiten[anfragen*95/100]
			t.Logf("Ziele=%d Aufbau=%s HeapDeltaMiB=%.1f Matcher-p95=%s", n, aufbau, float64(nachher.HeapAlloc-vorher.HeapAlloc)/(1<<20), p95)
			if p95 >= time.Millisecond {
				t.Fatalf("Matcher-p95 %s überschreitet 1 ms", p95)
			}
			runtime.KeepAlive(p)
		})
	}
}
