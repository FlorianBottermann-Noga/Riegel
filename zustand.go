package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

func dekodiereZustand(daten []byte, z *zustand) error {
	var kopf struct {
		Version int `json:"version"`
	}
	if err := json.Unmarshal(daten, &kopf); err != nil {
		return err
	}
	if kopf.Version != 2 {
		return errors.New("Nicht unterstützte Zustandsversion; Datei bleibt unverändert.")
	}
	var roh map[string]json.RawMessage
	if err := json.Unmarshal(daten, &roh); err != nil {
		return err
	}
	var regeln []map[string]json.RawMessage
	if err := json.Unmarshal(roh["regeln_v2"], &regeln); err != nil {
		return errors.New("Regeln fehlen oder sind beschädigt.")
	}
	for _, r := range regeln {
		for _, feld := range []string{"aktiv", "subdomains"} {
			v := string(bytes.TrimSpace(r[feld]))
			if v != "true" && v != "false" {
				return fmt.Errorf("Sicherheitsfeld %s muss ein boolescher Wert sein", feld)
			}
		}
		for _, feld := range []string{"aktiv", "schutz", "subdomains", "ursprung_id"} {
			if _, ok := r[feld]; !ok {
				return fmt.Errorf("Sicherheitsfeld %s fehlt", feld)
			}
		}
	}
	return json.Unmarshal(daten, z)
}

func pruefeRegelbestand(z zustand) error {
	ids := map[string]bool{}
	for _, e := range z.Eintraege {
		if ids[e.ID] || e.Wert == "" {
			return errors.New("Doppelte ID oder leeres Regelziel.")
		}
		ids[e.ID] = true
		switch e.Art {
		case "domain", "url", "muster", "app", "gruppe", "funktion":
		default:
			return errors.New("Unbekannte Regelart.")
		}
		if e.Art == "url" && (e.QueryModus != "exakt" || (e.PfadModus != "exakt" && e.PfadModus != "unterpfade")) {
			return errors.New("Ungültige URL-Sicherheitsoptionen.")
		}
		if e.Schutz != "normal" && e.Schutz != "key" {
			return errors.New("Unbekannte Schutzart; Start abgebrochen.")
		}
		if e.ID == "" || e.UrsprungID == "" || (e.Schutz == "key" && e.SchluesselRef != "master") {
			return errors.New("Ungültige Regelherkunft oder Schlüsselreferenz.")
		}
	}
	return nil
}
