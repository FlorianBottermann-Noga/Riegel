package main

import (
	"time"
)

// A fresh report is only evidence for the layer the agent actually tested.
// Never include rule values, raw device messages, addresses or credentials here.
type FilterHealth struct {
	Erwartet  uint64     `json:"erwartet"`
	Angewandt *uint64    `json:"angewandt,omitempty"`
	Pruefzeit *time.Time `json:"pruefzeit,omitempty"`
	DNS       string     `json:"dns"`
	NRPT      string     `json:"nrpt"`
	Browser   string     `json:"browser"`
	Heimnetz  string     `json:"heimnetz"`
	DoH       string     `json:"doh"`
	Grund     string     `json:"grund,omitempty"`
}

func (w *Web) filterHealth(now time.Time) FilterHealth {
	h := FilterHealth{Erwartet: w.sp.Stand(), DNS: "ungeprüft", NRPT: "ungeprüft", Browser: "kein aktuelles Browserprofil bestätigt", Heimnetz: "aus", DoH: "aus"}
	id := w.sp.LokalerAgent()
	w.browserMu.Lock()
	st := w.browserStaende[id]
	w.browserMu.Unlock()
	fresh := id != "" && !st.Zeit.IsZero() && !st.Zeit.After(now) && now.Sub(st.Zeit) < 2*time.Minute
	if !st.Zeit.IsZero() {
		h.Pruefzeit = &st.Zeit
	}
	switch {
	case !fresh:
		h.Grund = "Der Riegel-Dienst auf diesem Rechner hat sich noch nicht gemeldet."
	case st.Stand != h.Erwartet || st.Hash != w.sp.SignierteGeraetePolicy(id).Hash:
		h.Grund = "Die neuesten Sperren sind auf diesem Rechner noch nicht bestätigt."
	default:
		if st.DNSProbe != nil {
			if *st.DNSProbe {
				h.DNS = "bestätigt"
			} else {
				h.DNS = "nicht erreichbar"
			}
		}
		if st.NRPT != nil {
			if !*st.NRPT {
				h.NRPT = "abweichend"
			} else if !st.NRPTZeit.After(now) && now.Sub(st.NRPTZeit) < 2*time.Minute {
				h.NRPT = "bestätigt"
			}
		}
		// Ohne Namensauflösungsregel (Linux, macOS) pflegt der Agent nur die Hosts-Datei.
		hostsDatei := st.NRPT == nil && st.DNSProbe == nil
		if hostsDatei {
			h.NRPT = "Hosts-Datei"
		}
		if st.Fehler == "" && (hostsDatei || (h.NRPT == "bestätigt" && h.DNS == "bestätigt")) {
			h.Angewandt = &st.Stand
		} else {
			h.Grund = "Die Sperren sind auf diesem Rechner noch nicht vollständig bestätigt."
		}
	}
	if w.browserBereit() {
		h.Browser = "aktuelles gekoppeltes Profil bestätigt"
	}
	if w.heimnetz != nil {
		s := w.heimnetz.Status()
		if s.Aktiv {
			h.Heimnetz = "DNS-Listener bereit"
		} else if s.Adresse != "" {
			h.Heimnetz = "Listener nicht bereit"
		}
	}
	if w.doh != nil && w.sp.DoH().Aktiv {
		h.DoH = "Zugang nicht bereit"
		if s := w.doh.Status(); s.Aktiv {
			h.DoH = "Zugang bereit"
		}
	}
	return h
}
