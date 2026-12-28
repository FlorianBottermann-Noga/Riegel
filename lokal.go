package main

import (
	"errors"
	"flag"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"

	"github.com/kardianos/service"
)

func parseLokal(args []string) (filterOptionen, error) {
	o := filterOptionen{web: "127.0.0.1:8053", dns: "aus", upstream: "9.9.9.9,149.112.112.112"}
	fs := flag.NewFlagSet("lokal", flag.ContinueOnError)
	fs.StringVar(&o.daten, "daten", lokaleDaten(), "Lokaler Datenordner")
	fs.StringVar(&o.web, "web", o.web, "Numerische Loopback-Adresse")
	fs.StringVar(&o.dns, "dns", o.dns, "aus oder numerische Loopback-Adresse")
	fs.StringVar(&o.upstream, "upstream", o.upstream, "Resolver für lokale Filter")
	fs.StringVar(&o.agentKopplung, "agent-kopplung", "", "Kopplungsdatei für den Durchsetzungsdienst dieses Rechners")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() != 0 {
		return o, errors.New("unbekannte lokale Argumente")
	}
	if !loopbackListener(o.web) || (o.dns != "aus" && !loopbackListener(o.dns)) {
		return o, errors.New("lokaler Betrieb erlaubt ausschließlich numerische Loopback-Listener")
	}
	if o.agentKopplung != "" && !filepath.IsAbs(o.agentKopplung) {
		return o, errors.New("--agent-kopplung verlangt einen absoluten Pfad")
	}
	var err error
	o.daten, err = filepath.Abs(o.daten)
	return o, err
}

func loopbackListener(address string) bool {
	host, port, err := net.SplitHostPort(address)
	if err != nil || port == "" {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func lokaleDaten() string {
	if runtime.GOOS == "windows" && !service.Interactive() {
		_, data := systemPfade()
		return filepath.Join(data, "Core")
	}
	root, err := os.UserConfigDir()
	if err != nil {
		return "sainfra-daten"
	}
	return filepath.Join(root, "SlowAutomatics Infrastructure", "Webfilter")
}

func (w *Web) lokaleRouten(mux *http.ServeMux) {
	if w.heimnetz != nil {
		mux.HandleFunc("GET /api/heimnetz", w.heimnetzHolen)
		mux.HandleFunc("POST /api/heimnetz", w.heimnetzSpeichern)
	}
	if w.anschluss != nil {
		w.anschlussRouten(mux)
	}
	if w.doh != nil && w.anschluss != nil {
		w.dohRouten(mux)
	}
}

// lokaleGrenze lässt nur Anfragen von diesem Rechner an die Verwaltung durch.
func (w *Web) lokaleGrenze(rw http.ResponseWriter, r *http.Request) bool {
	host, port, err := net.SplitHostPort(r.Host)
	_, wantPort, _ := net.SplitHostPort(w.localHost)
	if err != nil || port != wantPort || (host != "localhost" && !net.ParseIP(host).IsLoopback()) || !remoteIP(r).IsLoopback() {
		fehler(rw, http.StatusForbidden, "Diese Oberfläche ist nur auf diesem Rechner erreichbar.")
		return false
	}
	return true
}
