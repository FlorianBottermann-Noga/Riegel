package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

// PolicyV2 preserves scope and origin. Agents must pin the key during pairing.
type PolicyV2 struct {
	GeraetID string    `json:"geraet_id,omitempty"`
	Version  int       `json:"version"`
	Stand    uint64    `json:"stand"`
	Regeln   []Eintrag `json:"regeln"`
	// Liste „Immer erlauben“; ältere Agenten kennen sie nicht und sperren dann strenger.
	Erlaubnisse []Erlaubnis `json:"erlaubnisse,omitempty"`
	// „Kurz erlauben“: geöffnete Sperren (Regel-ID) bis zu diesem Zeitpunkt.
	KurzBis      map[string]time.Time `json:"kurz_bis,omitempty"`
	PauseBis     time.Time            `json:"pause_bis"`
	KeyPauseBis  time.Time            `json:"key_pause_bis"`
	Faehigkeiten []string             `json:"faehigkeiten"`
}

type SigniertePolicy struct {
	Inhalt   string `json:"inhalt"`
	Hash     string `json:"hash"`
	Signatur string `json:"signatur"`
	Zentrale string `json:"zentrale"`
}

func signierePolicy(p PolicyV2, priv ed25519.PrivateKey) SigniertePolicy {
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	return SigniertePolicy{Inhalt: base64.StdEncoding.EncodeToString(b), Hash: hex.EncodeToString(h[:]),
		Signatur: base64.StdEncoding.EncodeToString(ed25519.Sign(priv, b)),
		Zentrale: base64.StdEncoding.EncodeToString(priv.Public().(ed25519.PublicKey))}
}

func PruefePolicy(e SigniertePolicy, zentrale string, letzterStand uint64) (PolicyV2, error) {
	var p PolicyV2
	pub, err := base64.StdEncoding.DecodeString(zentrale)
	if err != nil || len(pub) != ed25519.PublicKeySize || zentrale != e.Zentrale {
		return p, errors.New("Policy stammt nicht von der gekoppelten Zentrale.")
	}
	b, err := base64.StdEncoding.DecodeString(e.Inhalt)
	if err != nil || len(b) > 32<<20 {
		return p, errors.New("Ungültige Policy-Größe.")
	}
	sig, err := base64.StdEncoding.DecodeString(e.Signatur)
	h := sha256.Sum256(b)
	if err != nil || hex.EncodeToString(h[:]) != e.Hash || !ed25519.Verify(pub, b, sig) {
		return p, errors.New("Policy-Signatur oder Hash ist ungültig.")
	}
	if err := json.Unmarshal(b, &p); err != nil || p.Version != 2 || p.Stand < letzterStand {
		return PolicyV2{}, errors.New("Policy-Schema oder Stand ist ungültig.")
	}
	for _, r := range p.Regeln {
		if r.Schutz != "normal" && r.Schutz != "key" {
			return PolicyV2{}, errors.New("Unbekannte Schutzart.")
		}
	}
	if len(p.Erlaubnisse) > erlaubnisGrenze {
		return PolicyV2{}, errors.New("Zu viele Einträge in „Immer erlauben“.")
	}
	for _, e := range p.Erlaubnisse {
		if n, err := NormalisiereZiel(e.Ziel()); err != nil || n.Wert != e.Wert || n.Subdomains != e.Subdomains {
			return PolicyV2{}, errors.New("Ungültiger Eintrag in „Immer erlauben“.")
		}
	}
	if len(p.KurzBis) > len(p.Regeln) {
		return PolicyV2{}, errors.New("Ungültige Angaben zu „Kurz erlauben“.")
	}
	return p, nil
}
