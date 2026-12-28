package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/xml"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
)

func dohBasis(host string, port int) string {
	if port == 443 {
		return "https://" + host
	}
	return "https://" + net.JoinHostPort(host, strconv.Itoa(port))
}

// dohAdresse ist die geheime Adresse eines Geräts, z. B. https://meinname.duckdns.org/dns-query/….
func dohAdresse(host string, port int, g DoHGeraet) string {
	return dohBasis(host, port) + dohPfad + g.Token
}

// dohProfilAdresse steht im QR-Code: Unter ihr lädt das Gerät kurzzeitig sein Profil.
func dohProfilAdresse(host string, port int, code string) string {
	return dohBasis(host, port) + dohProfilPfad + code
}

// schreibeProfil sendet das Profil als Datei, die iPhone und iPad zur Installation anbieten.
func schreibeProfil(rw http.ResponseWriter, host string, port int, g DoHGeraet) {
	datei := strings.Map(func(c rune) rune {
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' {
			return c
		}
		return '-'
	}, g.Name)
	rw.Header().Set("Content-Type", "application/x-apple-aspen-config")
	rw.Header().Set("Content-Disposition", `attachment; filename="Riegel-`+datei+`.mobileconfig"`)
	rw.Header().Set("Cache-Control", "no-store")
	_, _ = rw.Write(dohProfil(host, port, g))
}

// profilUUID ist je Gerät und Teil fest. Ein erneut geladenes Profil ersetzt so das alte.
func profilUUID(geraet, teil string) string {
	s := sha256.Sum256([]byte("riegel-doh|" + geraet + "|" + teil))
	s[6] = s[6]&0x0f | 0x40
	s[8] = s[8]&0x3f | 0x80
	return fmt.Sprintf("%X-%X-%X-%X-%X", s[0:4], s[4:6], s[6:8], s[8:10], s[10:16])
}

// dohProfil erzeugt das Konfigurationsprofil (.mobileconfig) für iPhone und iPad. Es enthält
// nur die DNS-Einstellung, kein Zertifikat: Das Zertifikat von Let's Encrypt ist dem Gerät
// bereits vertraut. Ohne Regeln für bestimmte Netze gilt es in jedem WLAN und im Mobilfunk.
func dohProfil(host string, port int, g DoHGeraet) []byte {
	kennung := "riegel.webfilter." + g.ID
	dnsTeil := plistDict{
		{"DNSSettings", plistDict{
			{"DNSProtocol", "HTTPS"},
			{"ServerURL", dohAdresse(host, port, g)},
		}},
		{"PayloadDescription", "Leitet die Namensauflösung dieses Geräts über Riegel auf dem Rechner zu Hause. Gesperrte Websites sind dann nicht erreichbar."},
		{"PayloadDisplayName", "Riegel Webfilter"},
		{"PayloadIdentifier", kennung + ".dns"},
		{"PayloadType", "com.apple.dnsSettings.managed"},
		{"PayloadUUID", profilUUID(g.ID, "dns")},
		{"PayloadVersion", 1},
	}
	profil := plistDict{
		{"PayloadContent", []any{dnsTeil}},
		{"PayloadDescription", "Riegel-Webfilter für „" + g.Name + "“. Gilt im WLAN und im Mobilfunk."},
		{"PayloadDisplayName", "Riegel – " + g.Name},
		{"PayloadIdentifier", kennung},
		{"PayloadOrganization", "Riegel"},
		{"PayloadRemovalDisallowed", false},
		{"PayloadType", "Configuration"},
		{"PayloadUUID", profilUUID(g.ID, "profil")},
		{"PayloadVersion", 1},
	}
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString(`<plist version="1.0">` + "\n")
	schreibePlist(&b, profil, 0)
	b.WriteString("</plist>\n")
	return b.Bytes()
}

type plistEintrag struct {
	Schluessel string
	Wert       any
}

type plistDict []plistEintrag

func schreibePlist(b *bytes.Buffer, v any, tiefe int) {
	einzug := func(t int) {
		for range t {
			b.WriteByte('\t')
		}
	}
	text := func(tag, s string) {
		b.WriteString("<" + tag + ">")
		_ = xml.EscapeText(b, []byte(s))
		b.WriteString("</" + tag + ">\n")
	}
	einzug(tiefe)
	switch w := v.(type) {
	case plistDict:
		b.WriteString("<dict>\n")
		for _, e := range w {
			einzug(tiefe + 1)
			text("key", e.Schluessel)
			schreibePlist(b, e.Wert, tiefe+1)
		}
		einzug(tiefe)
		b.WriteString("</dict>\n")
	case []any:
		b.WriteString("<array>\n")
		for _, e := range w {
			schreibePlist(b, e, tiefe+1)
		}
		einzug(tiefe)
		b.WriteString("</array>\n")
	case string:
		text("string", w)
	case int:
		text("integer", strconv.Itoa(w))
	case bool:
		if w {
			b.WriteString("<true/>\n")
		} else {
			b.WriteString("<false/>\n")
		}
	default:
		panic(fmt.Sprintf("plist: Typ %T", v))
	}
}
