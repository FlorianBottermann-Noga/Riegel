package main

import (
	"encoding/json"
	"net/http"
	"strings"
)

// These routes change who can use the app and acquire the exclusive access lock. Other
// protected requests hold the read lock through the last read or write of user data.
func appZugangsWechsel(r *http.Request) bool {
	if r.Method != http.MethodPost {
		return false
	}
	switch r.URL.Path {
	case "/api/app/sperren", "/api/app/entsperren", "/api/konto/zuruecksetzen", uebernehmenPfad:
		return true
	}
	return false
}

func appZugangOeffentlich(r *http.Request) bool {
	return (r.Method == http.MethodGet && r.URL.Path == "/api/app/zugang") ||
		(r.Method == http.MethodPost && r.URL.Path == "/api/app/entsperren")
}

func appZugangFehler(rw http.ResponseWriter, gesperrt bool) {
	status, code, text := http.StatusForbidden, "app_rechte", "Diese Funktion ist der Administration vorbehalten."
	if gesperrt {
		status, code, text = http.StatusUnauthorized, "app_gesperrt", "Riegel ist gesperrt. Bitte melde dich an."
	}
	rw.Header().Set("Cache-Control", "no-store")
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(status)
	_ = json.NewEncoder(rw).Encode(map[string]string{"code": code, "fehler": text})
}

// Access is local to this installation; DNS and paired enforcement agents keep their
// independently authenticated service interfaces.
func (w *Web) appZugangsGrenze(next http.Handler) http.Handler {
	return http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if !strings.HasPrefix(p, "/api/") {
			next.ServeHTTP(rw, r)
			return
		}
		if appZugangsWechsel(r) {
			// Each transition handler validates the previous session under this lock.
			w.zugang.gate.Lock()
			defer w.zugang.gate.Unlock()
			next.ServeHTTP(rw, r)
			return
		}
		w.zugang.gate.RLock()
		defer w.zugang.gate.RUnlock()
		if !w.sp.appGesichert() || appZugangOeffentlich(r) ||
			(r.Method == http.MethodGet && (p == "/api/start" || p == "/api/bereit" || p == "/api/hinweise")) ||
			(browserAgentPfad(p) && w.browserAuth(r) != "") {
			next.ServeHTTP(rw, r)
			return
		}
		rolle, _ := w.appRolle(r)
		if rolle == appAdmin {
			next.ServeHTTP(rw, r)
			return
		}
		appZugangFehler(rw, rolle == appGesperrt)
	})
}
