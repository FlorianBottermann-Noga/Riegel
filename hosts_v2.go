package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func starteAgent(ctx context.Context, o agentOptionen) error {
	if o.kopplung == "" {
		return errors.New("Der anonyme Listenexport ist geschlossen. Bitte den Agenten in der passwortgeschützten Verwaltung neu koppeln und mit --kopplung betreiben. Bestehende lokale Sperren bleiben erhalten.")
	}
	for {
		err := AgentV2(ctx, o)
		if !errors.Is(err, errKopplungNeu) {
			return err
		}
		log.Print("V2-Hosts-Agent: Neue Kopplung mit dem Webfilter dieses Rechners.")
	}
}

// errKopplungNeu: Der Webfilter dieses Rechners hat eine andere Kopplung geschrieben, etwa nach dem
// Übernehmen einer Sicherung. Der Agent beginnt dann mit ihr von vorn.
var errKopplungNeu = errors.New("neue Kopplung")

// kopplungGeaendert meldet nur eine lesbare und gültige andere Kopplung; sonst bleibt die bisherige.
func kopplungGeaendert(pfad string, k BrowserKonfig) bool {
	b, err := os.ReadFile(pfad)
	if err != nil {
		return false
	}
	var neu BrowserKonfig
	return json.Unmarshal(b, &neu) == nil && neu != k && pruefeBrowserKonfig(neu) == nil
}

func ladeGeraeteKopplung(pfad, daten string, folgen bool) (BrowserKonfig, error) {
	var k BrowserKonfig
	ziel := filepath.Join(daten, "geraet-v2.json")
	b, err := os.ReadFile(pfad)
	if errors.Is(err, os.ErrNotExist) {
		b, err = os.ReadFile(ziel)
	}
	if err != nil {
		return k, err
	}
	if err = json.Unmarshal(b, &k); err != nil {
		return k, err
	}
	if err = pruefeBrowserKonfig(k); err != nil {
		return k, err
	}
	if alt, err := os.ReadFile(ziel); err == nil {
		var vorher BrowserKonfig
		// Mit --kopplung-folgen ist die Datei maßgeblich: Sie stammt vom Webfilter-Dienst
		// desselben Rechners und liegt in dessen geschütztem Ordner.
		if (json.Unmarshal(alt, &vorher) != nil || vorher != k) && !folgen {
			return k, errors.New("Vorhandene Gerätekopplung stimmt nicht überein; bewusster Wechsel erforderlich.")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return k, err
	}
	if err = browserDateiSchreiben(ziel, b); err != nil {
		return k, err
	}
	return k, nil
}

func pruefeHostsPolicy(e SigniertePolicy, k BrowserKonfig, stand uint64) (*PolicySnapshot, error) {
	p, err := PruefePolicy(e, k.Zentrale, stand)
	if err != nil {
		return nil, err
	}
	if p.GeraetID != k.ID {
		return nil, errors.New("Policy gehört zu einem anderen Gerät.")
	}
	anzahl := 0
	for _, r := range p.Regeln {
		for _, z := range r.RegelZiele() {
			anzahl++
			if anzahl > 200000 {
				return nil, errors.New("Hosts-Agent unterstützt höchstens 200000 Ziele; für größere Feeds DNS verwenden.")
			}
			switch z.Typ {
			case "domain", "url", "funktion":
				n, err := NormalisiereZiel(z)
				if err != nil || n.Wert != z.Wert {
					return nil, errors.New("Ungültiges Policy-Ziel.")
				}
			case "muster":
				if z.Wert == "" {
					return nil, errors.New("Leeres Legacy-Muster.")
				}
			default:
				return nil, errors.New("Unbekannter Regeltyp.")
			}
		}
	}
	var kurz map[string]KurzStand
	for id, bis := range p.KurzBis {
		if kurz == nil {
			kurz = map[string]KurzStand{}
		}
		kurz[id] = KurzStand{Bis: bis}
	}
	return bauePolicy(zustand{Stand: p.Stand, Eintraege: p.Regeln, Erlaubnisse: p.Erlaubnisse, Kurz: kurz, PauseBis: p.PauseBis, KeyPauseBis: p.KeyPauseBis}), nil
}

func AgentV2(ctx context.Context, o agentOptionen) error {
	k, err := ladeGeraeteKopplung(o.kopplung, o.daten, o.kopplungFolgen)
	if err != nil {
		return err
	}
	pfad := filepath.Join(o.daten, "policy-v2.json")
	if o.kopplungFolgen {
		// Bei neuer Kopplung (neuer Schlüssel) passt der alte Cache nicht mehr.
		if b, err := os.ReadFile(pfad); err == nil {
			var alt SigniertePolicy
			passt := json.Unmarshal(b, &alt) == nil && alt.Zentrale == k.Zentrale
			if passt {
				_, err := pruefeHostsPolicy(alt, k, 0)
				passt = err == nil
			}
			if !passt {
				_ = os.Remove(pfad)
			}
		}
	}
	var cache SigniertePolicy
	var policy *PolicySnapshot
	if b, err := os.ReadFile(pfad); err == nil {
		if err := json.Unmarshal(b, &cache); err != nil {
			return err
		}
		policy, err = pruefeHostsPolicy(cache, k, 0)
		if err != nil {
			return err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	faehigkeiten := []string{"exact_host", "domain_tree_partial", "origin_exceptions", "scheduled_pause"}
	if o.nrpt != "" {
		faehigkeiten = []string{"domain_tree", "origin_exceptions", "scheduled_pause", "nrpt"}
	}
	var nrptZeit time.Time
	angewendet := "\x00" // noch nichts angewendet
	filterBereit := true // zuletzt beobachteter Zustand des lokalen DNS-Filters (nur fürs Protokoll)
	var naechsterAbruf time.Time
	var abrufStand error // Ergebnis des letzten Abrufs; gilt bis zum nächsten
	runde := func() error {
		var abrufFehler error
		if time.Now().After(naechsterAbruf) {
			naechsterAbruf = time.Now().Add(o.intervall)
			var e SigniertePolicy
			abrufFehler = browserAnfrage(k, "/api/v2/agent/policy", nil, &e)
			if abrufFehler == nil {
				stand := uint64(0)
				if policy != nil {
					stand = policy.Stand
				}
				var neu *PolicySnapshot
				neu, abrufFehler = pruefeHostsPolicy(e, k, stand)
				if abrufFehler == nil {
					b, _ := json.Marshal(e)
					abrufFehler = browserDateiSchreiben(pfad, b)
					if abrufFehler == nil {
						cache, policy = e, neu
					}
				}
			}
			abrufStand = abrufFehler
		}
		if policy == nil {
			if abrufStand != nil {
				return abrufStand
			}
			return errors.New("Noch keine gültige Hosts-Policy.")
		}
		var err error
		status := BrowserStatus{Stand: policy.Stand, Hash: cache.Hash, Faehigkeiten: faehigkeiten}
		if o.nrpt != "" {
			// Namensauflösung: gesperrte Domains samt Subdomains gehen an den lokalen DNS-Filter.
			jetzt := time.Now()
			raeume, vollstaendig := policy.nrptNamensraeume(jetzt)
			// Die Regel setzt der Agent jede Minute neu, falls jemand sie entfernt hat. Ins
			// Protokoll kommt das nur, wenn sich die Namensräume geändert haben.
			kennung := strings.Join(raeume, "\n")
			if setzen, melden := nrptFaellig(kennung, angewendet, time.Since(nrptZeit)); setzen {
				if err = WendeNRPTAn(raeume, o.nrpt); err == nil {
					angewendet = kennung
					nrptZeit = jetzt
					if melden {
						log.Printf("Namensauflösungsregel aktualisiert: %d Namensräume", len(raeume))
					}
				}
			}
			// Antwortet der Filter nicht (z. B. Port 53 von einem anderen DNS-Server belegt), laufen die
			// umgeleiteten Namen ins Leere und bleiben gesperrt. Die Hosts-Datei beantwortet die
			// gesperrten Hosts dann sofort mit 0.0.0.0; läuft der Filter wieder, wird sie geräumt.
			bereit := dnsFilterAntwortet(o.nrpt)
			status.DNSProbe = &bereit
			nrptOK := err == nil && vollstaendig
			status.NRPT = &nrptOK
			status.NRPTZeit = nrptZeit
			if bereit != filterBereit {
				filterBereit = bereit
				if bereit {
					log.Print("Lokaler DNS-Filter antwortet wieder; Hosts-Abschnitt wird entfernt.")
				} else {
					log.Printf("Lokaler DNS-Filter antwortet nicht auf %s:53; gesperrte Hosts zusätzlich über die Hosts-Datei.", o.nrpt)
				}
			}
			var ersatz []string
			if !bereit {
				ersatz = policy.hosts(jetzt)
			}
			if len(ersatz) > 0 || hostsHatAbschnitt(o.hostsDatei) {
				if _, herr := WendeAufHostsAn(o.hostsDatei, ersatz); herr != nil && err == nil {
					err = herr
				}
			}
			switch {
			case err != nil:
				status.Fehler = "Namensauflösungsregel oder Hosts-Datei konnte nicht gesetzt werden."
			case !bereit:
				status.Fehler = "Lokaler DNS-Filter nicht erreichbar (Port 53 belegt?). Gesperrte Domains lösen nicht auf; Ausnahmen innerhalb gesperrter Domains wirken nicht."
			case !vollstaendig:
				status.Fehler = "Zu viele Domains für die Namensauflösungsregel; nur ein Teil wirkt."
			}
		} else {
			_, err = WendeAufHostsAn(o.hostsDatei, policy.hosts(time.Now()))
			if err != nil {
				status.Fehler = "Hosts-Datei konnte nicht aktualisiert werden."
			}
		}
		if err == nil && abrufFehler != nil {
			status.Fehler = "Zentrale nicht erreichbar oder Policy ungültig; letzter gültiger Stand bleibt aktiv."
		}
		// Bestätigung erst nach tatsächlich erfolgreicher Anwendung (Hosts-Datei bzw. Namensauflösung).
		if abrufFehler == nil {
			_ = browserAnfrage(k, "/api/v2/agent/status", status, &map[string]any{})
		}
		if err != nil {
			return err
		}
		// Zwischen zwei Abrufen gilt das Ergebnis des letzten weiter.
		return abrufStand
	}
	if o.einmal {
		return runde()
	}
	takt := o.takt
	if takt <= 0 {
		takt = 5 * time.Second
	}
	ticker := time.NewTicker(takt)
	defer ticker.Stop()
	if o.kopplungFolgen {
		if a := neuerAktualisierer(o.daten); a != nil {
			lauf, stopp := context.WithCancel(ctx)
			fertig := make(chan struct{})
			go func() { defer close(fertig); a.laufe(lauf, k) }()
			defer func() { stopp(); <-fertig }()
		}
	}
	var melder fehlerMelder
	for {
		if o.kopplungFolgen && kopplungGeaendert(o.kopplung, k) {
			return errKopplungNeu
		}
		if zeile := melder.melde(runde()); zeile != "" {
			log.Print("V2-Hosts-Agent: ", zeile)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// nrptFaellig sagt, ob der Agent die Namensauflösungsregel jetzt setzt (geänderte Namensräume
// oder eine Minute seit dem letzten Mal) und ob das ins Protokoll gehört (nur bei Änderung).
func nrptFaellig(kennung, angewendet string, seit time.Duration) (setzen, melden bool) {
	geaendert := kennung != angewendet
	return geaendert || seit >= time.Minute, geaendert
}

// fehlerMelder hält das Protokoll des Agenten klein: Ein Fehler, der bleibt, steht dort einmal
// und nicht alle fünf Sekunden; ebenso einmal, dass er behoben ist. Die Protokolldatei wächst
// sonst bei einer länger nicht erreichbaren Zentrale ohne Grenze.
type fehlerMelder struct{ zuletzt string }

// melde liefert die Zeile für das Protokoll oder "", wenn sich nichts geändert hat.
func (m *fehlerMelder) melde(err error) string {
	text := ""
	if err != nil {
		text = err.Error()
	}
	if text == m.zuletzt {
		return ""
	}
	m.zuletzt = text
	if text == "" {
		return "Wieder in Ordnung."
	}
	return text
}
