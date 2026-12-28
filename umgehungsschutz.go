package main

// umgehungsschutz wird im Netzwerk immer gesperrt. Er verhindert, dass Browser und
// Geräte am Filter vorbei über verschlüsseltes DNS (DoH) oder iCloud Private Relay fragen.
var umgehungsschutz = NeueSperrliste([]string{
	// Signal an Firefox: automatisches DoH in diesem Netz abschalten.
	"use-application-dns.net",
	// Signal an Apple-Geräte: iCloud Private Relay in diesem Netz nicht nutzen. mask-api liefert
	// Privat-Relay Zugangsdaten und Konfiguration (Apple: „Use Apple products on enterprise networks“).
	"mask.icloud.com", "mask-h2.icloud.com", "mask-api.icloud.com",
	// Bekannte DoH-Anbieter.
	"dns.google", "dns.google.com", "cloudflare-dns.com", "one.one.one.one",
	"dns.quad9.net", "dns9.quad9.net", "dns10.quad9.net", "dns11.quad9.net", "dns12.quad9.net",
	"doh.opendns.com", "doh.familyshield.opendns.com",
	"dns.adguard.com", "dns.adguard-dns.com", "unfiltered.adguard-dns.com", "family.adguard-dns.com",
	"dns-unfiltered.adguard.com", "dns-family.adguard.com",
	"dns.nextdns.io", "doh.cleanbrowsing.org", "doh.dns.sb", "dns.mullvad.net",
})

// signalNamen bekommen immer NXDOMAIN: Firefox und Apple werten genau diese Antwort aus.
var signalNamen = NeueSperrliste([]string{"use-application-dns.net", "mask.icloud.com", "mask-h2.icloud.com", "mask-api.icloud.com"})
