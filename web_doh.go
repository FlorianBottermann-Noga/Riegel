package main

import (
	"encoding/base64"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strings"
	"time"

	"rsc.io/qr"
)

func (w *Web) dohRouten(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/doh", w.dohHolen)
	mux.HandleFunc("POST /api/doh", w.dohSpeichern)
	mux.HandleFunc("POST /api/doh/geraete", w.dohGeraetNeu)
	mux.HandleFunc("POST /api/doh/geraete/{id}/entfernen", w.dohGeraetEntfernen)
	mux.HandleFunc("GET /api/doh/geraete/{id}/profil", w.dohProfilLaden)
	mux.HandleFunc("POST /api/doh/geraete/{id}/qr", w.dohQR)
	mux.HandleFunc("POST /api/doh/geraete/{id}/linux", w.dohLinux)
	mux.HandleFunc("POST /api/doh/geraete/{id}/windows", w.dohWindows)
	mux.HandleFunc("POST /api/doh/geraete/{id}/chromebook", w.dohChromebook)
	mux.HandleFunc("POST /api/doh/geraete/{id}/android", w.dohAndroid)
}

func (w *Web) dohAnsicht() map[string]any {
	e, u := w.sp.DoH(), w.sp.Anschluss()
	geraete := make([]map[string]any, 0, len(e.Geraete))
	for _, g := range e.Geraete {
		eintrag := map[string]any{"id": g.ID, "name": g.Name, "art": g.dohArt(), "erstellt": g.Erstellt}
		if s, ok := w.doh.GeraetStand(g.ID); ok {
			if !s.Gesehen.IsZero() {
				eintrag["gesehen"], eintrag["anfragen"], eintrag["weg"] = s.Gesehen, s.Anfragen, s.Weg
			}
			if !s.Profil.IsZero() {
				eintrag["profil_geladen"] = s.Profil
			}
		}
		geraete = append(geraete, eintrag)
	}
	return map[string]any{
		"aktiv":       e.Aktiv,
		"port":        e.port(),
		"port_aussen": e.portAussen(),
		"port_dot":    dohDoTPortAussen,
		"endpunkt":    u.Endpunkt,
		"duckdns":     map[string]any{"name": duckdnsName(u.Endpunkt), "token_gesetzt": u.DuckDNSToken != ""},
		"status":      w.doh.Status(),
		"geraete":     geraete,
	}
}

func (w *Web) dohHolen(rw http.ResponseWriter, r *http.Request) {
	json200(rw, w.dohAnsicht())
}

func (w *Web) dohSpeichern(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Aktiv      bool `json:"aktiv"`
		Port       int  `json:"port"`
		PortAussen int  `json:"port_aussen"`
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	u := w.sp.Anschluss()
	_, err := w.sp.AendereDoH(func(e *DoHEinstellung) error {
		if in.Port != 0 {
			if err := pruefeDoHPort(in.Port); err != nil {
				return err
			}
			e.Port = in.Port
		}
		if in.PortAussen != 0 {
			if pruefeDoHPort(in.PortAussen) != nil {
				return errors.New("Bitte als Port im Router 443 oder einen Port von 1024 bis 65535 angeben.")
			}
			e.PortAussen = in.PortAussen
		}
		if in.Aktiv && (duckdnsName(u.Endpunkt) == "" || u.DuckDNSToken == "") {
			return errors.New("Bitte zuerst oben einen DuckDNS-Namen mit Token speichern.")
		}
		e.Aktiv = in.Aktiv
		return nil
	})
	if err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	w.doh.Anwenden()
	w.doh.ZertifikatNeuVersuchen()
	w.anschluss.Anwenden() // DuckDNS-Namen gleich auf die aktuelle Adresse setzen
	log.Printf("DoH: %s (von %s)", map[bool]string{true: "eingeschaltet", false: "ausgeschaltet"}[in.Aktiv], remoteIP(r))
	json200(rw, w.dohAnsicht())
}

var reGeraetename = regexp.MustCompile(`^[\p{L}\p{N} ._'-]{1,40}$`)

func (w *Web) dohGeraetNeu(rw http.ResponseWriter, r *http.Request) {
	var in struct {
		Name string `json:"name"`
		Art  string `json:"art"` // "ios" (Vorgabe), "linux", "windows", "chromebook", "android" oder "android-tablet"
	}
	if !liesStrikt(rw, r, &in) {
		return
	}
	name := strings.TrimSpace(in.Name)
	art := ""
	switch in.Art {
	case "", "ios":
	case dohArtLinux, dohArtWindows, dohArtChromebook, dohArtAndroid, dohArtAndroidTablet:
		art = in.Art
	default:
		fehler(rw, http.StatusBadRequest, "Unbekannte Geräteart.")
		return
	}
	var neu DoHGeraet
	_, err := w.sp.AendereDoH(func(e *DoHEinstellung) error {
		if !e.Aktiv {
			return errors.New("Bitte den Zugang zuerst einschalten.")
		}
		if !reGeraetename.MatchString(name) {
			return errors.New("Bitte einen Gerätenamen mit höchstens 40 Zeichen angeben, z. B. iPhone.")
		}
		if len(e.Geraete) >= dohMaxGeraete {
			return errors.New("Es sind bereits 20 Geräte eingerichtet.")
		}
		token, err := neuerDoHToken()
		if err != nil {
			return err
		}
		neu = DoHGeraet{ID: neueID(), Name: name, Art: art, Token: token, Erstellt: time.Now().UTC().Truncate(time.Second)}
		if neu.istAndroid() {
			if neu.DoT, err = neueDoTKennung(); err != nil {
				return err
			}
		}
		e.Geraete = append(e.Geraete, neu)
		return nil
	})
	if err != nil {
		fehler(rw, http.StatusBadRequest, err.Error())
		return
	}
	w.doh.Anwenden()
	if neu.istAndroid() && !w.doh.zertifikatFuerAndroid() {
		w.doh.ZertifikatNeuVersuchen() // das Zertifikat muss jetzt auch die Namen der Android-Geräte abdecken
	}
	log.Printf("DoH: Gerät „%s“ eingerichtet.", neu.Name)
	json200(rw, map[string]any{"id": neu.ID, "name": neu.Name, "art": neu.dohArt()})
}

func (w *Web) dohGeraetEntfernen(rw http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	gefunden := false
	_, err := w.sp.AendereDoH(func(e *DoHEinstellung) error {
		rest := e.Geraete[:0]
		for _, g := range e.Geraete {
			if g.ID == id {
				gefunden = true
				continue
			}
			rest = append(rest, g)
		}
		e.Geraete = rest
		return nil
	})
	if err != nil || !gefunden {
		fehler(rw, http.StatusNotFound, "Gerät nicht gefunden.")
		return
	}
	w.doh.Anwenden()
	json200(rw, map[string]bool{"ok": true})
}

func (w *Web) dohProfilLaden(rw http.ResponseWriter, r *http.Request) {
	e, u := w.sp.DoH(), w.sp.Anschluss()
	for _, g := range e.Geraete {
		if g.ID != r.PathValue("id") || g.dohArt() != "ios" {
			continue
		}
		if duckdnsName(u.Endpunkt) == "" {
			fehler(rw, http.StatusConflict, "Bitte zuerst oben einen DuckDNS-Namen speichern.")
			return
		}
		schreibeProfil(rw, u.Endpunkt, e.portAussen(), g)
		return
	}
	fehler(rw, http.StatusNotFound, "Gerät nicht gefunden.")
}

// einrichtungsCode legt für ein Gerät der passenden Art einen kurzlebigen Code an.
func (w *Web) einrichtungsCode(rw http.ResponseWriter, r *http.Request, art string) (DoHEinstellung, AnschlussEinstellung, DoHGeraet, string, time.Time, bool) {
	e, u := w.sp.DoH(), w.sp.Anschluss()
	if !e.Aktiv || duckdnsName(u.Endpunkt) == "" {
		fehler(rw, http.StatusConflict, "Bitte zuerst den DuckDNS-Namen speichern und den Zugang einschalten.")
		return e, u, DoHGeraet{}, "", time.Time{}, false
	}
	for _, g := range e.Geraete {
		if g.ID != r.PathValue("id") {
			continue
		}
		if einrichtungsArt(g.dohArt()) != art {
			fehler(rw, http.StatusConflict, "Dieses Gerät ist für eine andere Geräteart eingerichtet.")
			return e, u, g, "", time.Time{}, false
		}
		code, bis, err := w.doh.ProfilCode(g.ID)
		if err != nil {
			fehler(rw, http.StatusInternalServerError, "Der Code konnte nicht erzeugt werden.")
			return e, u, g, "", time.Time{}, false
		}
		return e, u, g, code, bis, true
	}
	fehler(rw, http.StatusNotFound, "Gerät nicht gefunden.")
	return e, u, DoHGeraet{}, "", time.Time{}, false
}

// dohQR liefert einen QR-Code mit einer kurzlebigen Adresse, unter der das iPhone sein Profil
// über den öffentlichen Zugang lädt: mit der Kamera scannen statt die Datei zu verschicken.
func (w *Web) dohQR(rw http.ResponseWriter, r *http.Request) {
	e, u, _, code, bis, ok := w.einrichtungsCode(rw, r, "ios")
	if !ok {
		return
	}
	adresse := dohProfilAdresse(u.Endpunkt, e.portAussen(), code)
	bild, err := qr.Encode(adresse, qr.M)
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Der QR-Code konnte nicht erzeugt werden.")
		return
	}
	bild.Scale = 6
	rw.Header().Set("Cache-Control", "no-store")
	json200(rw, map[string]any{"adresse": adresse, "bis": bis,
		"bild": "data:image/png;base64," + base64.StdEncoding.EncodeToString(bild.PNG())})
}

// dohLinux liefert den Befehl für einen Linux-Rechner: Er lädt das Einrichtungsskript über
// den öffentlichen Zugang und führt es mit Administratorrechten aus.
func (w *Web) dohLinux(rw http.ResponseWriter, r *http.Request) {
	e, u, _, code, bis, ok := w.einrichtungsCode(rw, r, dohArtLinux)
	if !ok {
		return
	}
	adresse := dohLinuxAdresse(u.Endpunkt, e.portAussen(), code)
	curl, wget := dohLinuxBefehle(adresse)
	rw.Header().Set("Cache-Control", "no-store")
	json200(rw, map[string]any{"adresse": adresse, "bis": bis, "befehl": curl, "befehl_wget": wget,
		"entfernen": "sudo " + dohLinuxEntfernen})
}

// dohWindows liefert den Befehl für einen Windows-Rechner: Er lädt das Einrichtungsskript über
// den öffentlichen Zugang in einer PowerShell als Administrator.
func (w *Web) dohWindows(rw http.ResponseWriter, r *http.Request) {
	e, u, _, code, bis, ok := w.einrichtungsCode(rw, r, dohArtWindows)
	if !ok {
		return
	}
	adresse := dohWindowsAdresse(u.Endpunkt, e.portAussen(), code)
	rw.Header().Set("Cache-Control", "no-store")
	json200(rw, map[string]any{"adresse": adresse, "bis": bis, "befehl": dohWindowsBefehl(adresse),
		"app": dohWindowsName, "entfernen": dohWindowsEntfernen})
}

// dohChromebook liefert den Link für ein Chromebook: Er öffnet über den öffentlichen Zugang eine
// Seite mit der geheimen Adresse des Geräts und den Schritten in den Einstellungen.
func (w *Web) dohChromebook(rw http.ResponseWriter, r *http.Request) {
	e, u, _, code, bis, ok := w.einrichtungsCode(rw, r, dohArtChromebook)
	if !ok {
		return
	}
	adresse := dohChromebookAdresse(u.Endpunkt, e.portAussen(), code)
	rw.Header().Set("Cache-Control", "no-store")
	json200(rw, map[string]any{"adresse": adresse, "bis": bis})
}

// dohAndroid liefert den Namen für „Privates DNS“ eines Android-Geräts und einen QR-Code mit einem
// kurzlebigen Link zu einer Seite, auf der man den Namen am Gerät kopiert.
func (w *Web) dohAndroid(rw http.ResponseWriter, r *http.Request) {
	e, u, g, code, bis, ok := w.einrichtungsCode(rw, r, dohArtAndroid)
	if !ok {
		return
	}
	name := dohDoTName(u.Endpunkt, g)
	if !reSichererDoTName.MatchString(name) {
		fehler(rw, http.StatusConflict, "Dieses Gerät hat noch keinen Namen für „Privates DNS“. Bitte entfernen und neu hinzufügen.")
		return
	}
	adresse := dohAndroidAdresse(u.Endpunkt, e.portAussen(), code)
	bild, err := qr.Encode(adresse, qr.M)
	if err != nil {
		fehler(rw, http.StatusInternalServerError, "Der QR-Code konnte nicht erzeugt werden.")
		return
	}
	bild.Scale = 6
	rw.Header().Set("Cache-Control", "no-store")
	json200(rw, map[string]any{"dot_name": name, "adresse": adresse, "bis": bis,
		"bild":   "data:image/png;base64," + base64.StdEncoding.EncodeToString(bild.PNG()),
		"bereit": w.doh.zertifikatFuerAndroid(), "port": e.port(), "port_dot": dohDoTPortAussen})
}
