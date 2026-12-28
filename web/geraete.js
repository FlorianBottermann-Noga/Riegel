"use strict";

// Bereich „Geräte“: ein Ort für alles, was mit Geräten zu tun hat.
//   #/geraete            die eigenen Geräte, darunter dieser Rechner, Heimnetz und Zugang
//   #/geraete/neu        Gerät hinzufügen
//   #/geraete/<id>       ein Gerät: Zustand, Einrichtung, Entfernen (…/einrichten zeigt den Code gleich)
//   #/geraete/rechner    was der Riegel-Dienst auf diesem Rechner bestätigt hat
//   #/geraete/heimnetz   dieselben Sperren für Geräte im WLAN
//   #/geraete/zugang     DuckDNS-Name, Port und Zertifikat für den Zugang von unterwegs

const GERAETE_UNTERSEITEN = { neu: "Gerät hinzufügen", rechner: "Dieser Rechner", heimnetz: "Heimnetz", zugang: "Zugang von unterwegs" };
const ZURUECK_GERAETE = ["geraete", "Geräte"];
const DOH_ART = { ios: "iPhone oder iPad", android: "Android-Smartphone", "android-tablet": "Android-Tablet", linux: "Linux-Laptop", windows: "Windows-PC", chromebook: "Chromebook" };
const istAndroid = (art) => art === "android" || art === "android-tablet";
const DOH_WEG_KURZ = { internet: "unterwegs", heimnetz: "zu Hause" };

function seiteGeraete(ctx) {
  const unter = ctx.teile[1];
  if (!unter) return geraeteUebersicht(ctx);
  if (unter === "rechner") return seiteRechner(ctx);
  if (unter === "heimnetz") return seiteHeimnetz(ctx);
  if (unter === "zugang") return seiteZugang(ctx);
  if (unter === "neu") return seiteGeraetNeu(ctx);
  return seiteGeraet(ctx, unter, ctx.teile[2] === "einrichten");
}

/** Verweis unten in einer Tafel, etwa zu einer anderen Seite. */
function tafelVerweis(href, text, eig = {}) {
  return h("a", { class: "tafel-verweis", href, ...eig }, h("span", { text }), ikon("chevron-right"));
}

// ---------- Übersicht ----------

async function geraeteUebersicht(ctx) {
  const meine = h("section", { class: "tafel tafel-liste", id: "geraete-meine", "aria-labelledby": "geraete-meine-titel" });
  const zuhause = h("ul", { class: "liste" });
  let heim = null, doh = null; // null: wird geprüft; Error: keine Antwort
  let gezeigt = "";
  const zeichne = () => {
    if (!ctx.aktuell()) return;
    const wert = (d, f) => d instanceof Error ? ["Unbekannt", "warn"] : d ? f(d) : ["Wird geprüft …", ""];
    // Alle 15 Sekunden kommt ein neuer Zustand; neu gezeichnet wird nur, wenn sich etwas zeigt.
    const stand = JSON.stringify([doh instanceof Error ? doh.message : doh && [doh.aktiv, doh.geraete],
      rechnerWert(zustand.status), wert(heim, heimnetzWert), wert(doh, zugangWert)]);
    if (stand === gezeigt) return;
    gezeigt = stand;
    ersetze(meine, meineGeraete(doh));
    ersetze(zuhause,
      listenZeile({ href: "#/geraete/rechner", id: "geraete-rechner", symbol: "pc", titel: "Dieser Rechner",
        text: "Hier läuft Riegel.", ende: pille(rechnerWert(zustand.status)) }),
      listenZeile({ href: "#/geraete/heimnetz", id: "geraete-heimnetz", symbol: "wifi", titel: "Heimnetz",
        text: "Geräte im WLAN.", ende: pille(wert(heim, heimnetzWert)) }),
      listenZeile({ href: "#/geraete/zugang", id: "geraete-zugang", symbol: "globe", titel: "Zugang von unterwegs",
        text: "So erreichen deine Geräte Riegel.", ende: pille(wert(doh, zugangWert)) }));
  };
  if (!ctx.fertig(
    seitenkopf({ titel: "Geräte", text: "Hier wirken deine Sperren.",
      aktion: knopfMit("Gerät hinzufügen", "plus", { id: "geraete-hinzufuegen", class: "btn btn-primary", href: "#/geraete/neu" }) }),
    gruppeTitel("Meine Geräte", "geraete-meine-titel"), meine,
    gruppeTitel("Zu Hause und unterwegs", "geraete-zuhause-titel"),
    h("section", { class: "tafel tafel-liste", "aria-labelledby": "geraete-zuhause-titel" }, zuhause))) return;
  zeichne();

  let laedt = false;
  async function lade() {
    if (laedt || document.hidden || !ctx.aktuell()) return;
    laedt = true;
    const hole = (pfad) => api(pfad).catch((err) => err instanceof AbgemeldetFehler ? null : err);
    try {
      [heim, doh] = await Promise.all([hole("heimnetz"), hole("doh")]);
      zeichne();
    } finally { laedt = false; }
  }
  void lade();
  window.addEventListener("riegel-filterstatus", zeichne);
  document.addEventListener("visibilitychange", lade);
  const timer = setInterval(lade, 60000);
  zustand.aufraeumen.push(() => {
    clearInterval(timer);
    window.removeEventListener("riegel-filterstatus", zeichne);
    document.removeEventListener("visibilitychange", lade);
  });
}

/** Die eigenen Geräte als Liste; ohne Gerät ein leerer Zustand mit „Gerät hinzufügen“. */
function meineGeraete(doh) {
  if (!doh) return h("div", { class: "leer" }, h("p", { text: "Wird geprüft …" }));
  if (doh instanceof Error) return h("div", { class: "leer" }, h("p", { text: doh.message }));
  if (!doh.geraete.length) {
    return h("div", { class: "leer" }, kachel("geraete", "akzent"),
      h("strong", { text: "Noch kein Gerät" }),
      h("p", { text: "iPhone, Android, Laptop oder Chromebook: ohne App, in wenigen Minuten." }),
      doh.aktiv ? knopfMit("Gerät hinzufügen", "plus", { href: "#/geraete/neu" })
        : knopfMit("Zugang einrichten", "chevron-right", { href: "#/geraete/zugang" }));
  }
  return h("ul", { class: "liste", "aria-label": "Eingerichtete Geräte" }, doh.geraete.map((g) =>
    listenZeile({ href: "#/geraete/" + g.id, symbol: ART_SYMBOL[g.art] || ART_SYMBOL.ios, titel: g.name,
      text: geraetUnterzeile(g), ende: pille(geraetZustand(g, doh)) })));
}

function geraetUnterzeile(g) {
  return [DOH_ART[g.art] || DOH_ART.ios, g.gesehen ? DOH_WEG_KURZ[g.weg] : null,
    g.gesehen ? zahl(g.anfragen) + " Anfragen" : null].filter(Boolean).join(" · ");
}

function geraetZustand(g, doh) {
  if (!doh.aktiv) return ["Zugang aus", "aus"];
  if (!g.gesehen) return ["Noch keine Anfrage", "warn"];
  return ["Zuletzt " + uhrzeit(g.gesehen), "an"];
}

// ---------- Dieser Rechner: was der Riegel-Dienst zuletzt bestätigt hat ----------

/** Ein Wort für diesen Rechner: wirkt der Filter, und hat der Riegel-Dienst es bestätigt? */
function rechnerWert(s) {
  if (!s) return zustand.statusFehler ? ["Unbekannt", "warn"] : ["Wird geprüft …", ""];
  const art = filterZustand(s).art;
  if (art === "aus") return ["Aus", "aus"];
  if (art === "pausiert") return ["Pausiert", "warn"];
  return s.filter_health?.angewandt != null ? ["Aktiv", "an"] : ["Nicht bestätigt", "warn"];
}

function seiteRechner(ctx) {
  const tafel = h("section", { class: "tafel", id: "bereich-rechner", "aria-labelledby": "seitentitel" });
  const zeichne = () => tafel.replaceChildren(...rechnerInhalt(zustand.status));
  if (!ctx.fertig(seitenkopf({ titel: "Dieser Rechner", text: "Hier läuft Riegel. Alle deine Geräte fragen hier nach.",
    zurueck: ZURUECK_GERAETE, symbol: "pc" }), tafel)) return Promise.resolve();
  zeichne();
  window.addEventListener("riegel-filterstatus", zeichne);
  zustand.aufraeumen.push(() => window.removeEventListener("riegel-filterstatus", zeichne));
  return Promise.resolve();
}

function rechnerInhalt(s) {
  if (!s) return [h("p", { class: "muted", text: zustand.statusFehler ? "Riegel antwortet gerade nicht." : "Wird geprüft …" })];
  const f = s.filter_health || {};
  const art = filterZustand(s).art;
  const bestaetigt = f.angewandt != null;
  const satz = art === "aus" ? ["Der Filter läuft nicht. Riegel startet ihn neu.", "notice-error"]
    : art === "pausiert" ? [(s.pause.erweitert ? "Alle Sperren pausieren bis " : "Normale Sperren pausieren bis ") + uhrzeit(s.pause.bis) + ".", "notice-warn"]
    : !bestaetigt ? [f.grund || "Der Riegel-Dienst hat sich noch nicht gemeldet.", "notice-warn"]
    : null;
  // Drei Wörter reichen: bestätigt, abweichend oder noch offen.
  const probe = (t) => wertPunkt(t === "bestätigt" ? ["Bestätigt", "an"] : t === "abweichend" ? ["Weicht ab", "warn"] : ["Noch offen", ""]);
  const hosts = f.nrpt === "Hosts-Datei";
  return [
    satz ? h("div", { class: "notice " + satz[1], role: "status", text: satz[0] }) : null,
    h("div", { class: "zeilen" },
      zeile("Filter", "Beantwortet die Anfragen aller Geräte.",
        wertPunkt(s.dns.aktiv ? [zahl(s.dns.anfragen) + " Anfragen, " + zahl(s.dns.gesperrt) + " gesperrt", "an"] : ["Aus", "aus"])),
      zeile("Stand der Sperren", f.pruefzeit ? "Zuletzt geprüft " + uhrzeit(f.pruefzeit) + "." : "Noch nicht geprüft.",
        wertPunkt(bestaetigt ? ["Bestätigt", "an"] : ["Wartet", "warn"])),
      hosts ? zeile("Sperren auf diesem Rechner", "Stehen in der Hosts-Datei des Systems.", wertPunkt(bestaetigt ? ["Eingetragen", "an"] : ["Noch offen", ""]))
        : zeile("Sperren auf diesem Rechner", "Der Rechner fragt gesperrte Namen bei Riegel nach.", probe(f.nrpt)),
      hosts ? null : zeile("Probe", "Riegel testet sich mit einem gesperrten Namen.", probe(f.dns)),
      zeile("Browser-Erweiterung", "Nur nötig, um einzelne Adressen zu sperren.",
        f.browser === "aktuelles gekoppeltes Profil bestätigt" ? "Gekoppelt" : "Nicht gekoppelt")),
  ].filter(Boolean);
}

// ---------- Heimnetz: dieselben Sperren für Geräte, deren DNS über diesen Rechner läuft ----------

function heimnetzWert(d) {
  const s = d.status || {};
  if (s.aktiv) return ["Aktiv", "an"];
  if (s.fehler) return ["Prüfung nötig", "warn"];
  return s.adresse ? ["Startet", "warn"] : ["Aus", ""];
}

/** Zustand des Heimnetz-Filters als Wort und Farbe. */
function heimnetzZustand(s) {
  if (!s || !s.adresse) return ["Aus", ""];
  if (s.aktiv) return ["An · " + zahl(s.anfragen) + " Anfragen seit dem Start", "an"];
  return ["Wartet: " + (s.fehler || "startet …"), "warn"];
}

async function seiteHeimnetz(ctx) {
  const kopf = seitenkopf({ titel: "Heimnetz", text: "Dieselben Sperren für alle Geräte im WLAN.", zurueck: ZURUECK_GERAETE, symbol: "wifi" });
  const zeichne = async () => ctx.fertig(kopf, heimnetzKarte(await api("heimnetz"), zeichne));
  await zeichne();
}

function heimnetzKarte(d, neuLaden) {
  const g = d.gespeichert || {};
  const trenn = g.adresse ? g.adresse.lastIndexOf(":") : -1;
  const gIp = trenn > 0 ? g.adresse.slice(0, trenn) : "", gPort = trenn > 0 ? g.adresse.slice(trenn + 1) : "";
  const an = h("input", { type: "checkbox", id: "hn-an", checked: !!g.adresse });
  const ip = h("select", {}, (d.adressen.length ? d.adressen : [""]).map((a) => new Option(a || "keine Adresse gefunden", a)));
  ip.value = gIp || d.empfohlen || "";
  const port = h("input", { inputmode: "numeric", autocomplete: "off", value: gPort || (d.port53_frei ? "53" : "5300") });
  const router = h("input", { inputmode: "decimal", autocomplete: "off", spellcheck: "false", value: g.router || "", placeholder: "z. B. 192.168.178.1" });
  const anleitung = h("p", { class: "notice" });
  const zeichneAnleitung = () => {
    const p = port.value.trim();
    anleitung.textContent = !ip.value ? "Dieser Rechner hat gerade keine Adresse im Heimnetz."
      : p === "53" ? "Danach im Router " + ip.value + " als DNS-Server eintragen." + (d.port53_frei ? "" : " Achtung: Port 53 ist auf diesem Rechner gerade belegt.")
      : "Danach muss der DNS-Server deines Heimnetzes alle Anfragen an " + ip.value + ":" + (p || "?") + " weiterleiten. Ein Router allein kann das nur mit Port 53.";
  };
  ip.addEventListener("change", zeichneAnleitung);
  port.addEventListener("input", zeichneAnleitung);
  zeichneAnleitung();

  const status = h("dd", {}, wertPunkt(heimnetzZustand(d.status)));
  const meldeZeile = h("p", { class: "meldung", role: "alert" });
  const knopf = h("button", { type: "submit", class: "btn btn-primary", text: "Speichern" });
  const form = h("form", { class: "stack", novalidate: true },
    h("label", { class: "check", for: "hn-an" }, an, h("span", {}, "Heimnetz-Sperren einschalten",
      h("small", { text: "Geräte im WLAN bekommen dieselben Sperren wie hier." }))),
    feldzeile(
      feld("hn-ip", "Adresse dieses Rechners", ip),
      h("div", { class: "field field-schmal" }, h("label", { for: "hn-port", text: "Port" }), Object.assign(port, { id: "hn-port" })),
      feld("hn-router", "Router-Adresse (optional)", router),
      knopf),
    meldeZeile, anleitung,
    h("dl", { class: "angaben" }, h("dt", { text: "Zustand" }), status),
    h("p", { class: "klein" }, "Gilt nur zu Hause. Die Router-Adresse braucht Riegel nur für Namen wie fritz.box. Für unterwegs gibt es den ",
      h("a", { href: "#/geraete/zugang", text: "Zugang von unterwegs" }), "."));
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    meldung(meldeZeile, "");
    await beschaeftigt(knopf, async () => {
      try {
        const j = await api("heimnetz", an.checked
          ? { adresse: ip.value + ":" + port.value.trim(), router: router.value.trim() }
          : { adresse: "", router: "" });
        status.replaceChildren(wertPunkt(heimnetzZustand(j.status)));
        meldung(meldeZeile, an.checked ? "Gespeichert." : "Ausgeschaltet.", true);
        setTimeout(() => neuLaden().catch(() => {}), 1500);
      } catch (err) {
        meldung(meldeZeile, err.message);
      }
    });
  });
  return h("section", { class: "tafel", id: "bereich-heimnetz", "aria-labelledby": "seitentitel" }, form);
}

// ---------- Zugang von unterwegs: Anschluss und Zugang ----------

function zugangWert(d) {
  if (!d.aktiv) return ["Aus", ""];
  if (d.status?.fehler) return ["Prüfung nötig", "warn"];
  return d.status?.aktiv ? ["Läuft", "an"] : ["Startet", "warn"];
}

async function seiteZugang(ctx) {
  const kopf = seitenkopf({ titel: "Zugang von unterwegs", text: "So erreichen deine Geräte Riegel, zu Hause und unterwegs.",
    zurueck: ZURUECK_GERAETE, symbol: "globe" });
  const zeichne = async () => {
    const [a, doh] = await Promise.all([api("anschluss"), api("doh")]);
    ctx.fertig(kopf, anschlussKarte(a, zeichne), zugangKarte(doh, zeichne));
  };
  await zeichne();
}

function extern(href, text) {
  return h("a", { href, target: "_blank", rel: "noopener noreferrer", text });
}

// Öffentlicher Name des Heimanschlusses: Unter ihm erreichen die Geräte den Zugang.
function anschlussKarte(d, neuLaden) {
  const endpunkt = h("input", { autocomplete: "off", autocapitalize: "none", spellcheck: "false", value: d.endpunkt || "", placeholder: "meinname.duckdns.org" });
  const token = h("input", { type: "password", autocomplete: "off", spellcheck: "false",
    placeholder: d.duckdns.token_gesetzt ? "gespeichert" : "aus deinem DuckDNS-Konto" });
  const stand = d.duckdns.stand || {};
  const gemeldet = stand.zeit && new Date(stand.zeit).getFullYear() > 2000;
  const duck = !d.duckdns.name ? null
    : !d.duckdns.token_gesetzt ? ["Token fehlt", "warn"]
    : gemeldet ? [stand.ergebnis + " · " + new Date(stand.zeit).toLocaleString("de-DE"), stand.ergebnis === "aktuell" ? "an" : "warn"]
    : ["Wartet auf den Zugang", ""];
  const meldeZeile = h("p", { class: "meldung", role: "alert" });
  const knopf = h("button", { type: "submit", class: "btn btn-primary", text: "Speichern" });
  const form = h("form", { class: "stack", novalidate: true },
    feldzeile(
      feld("uw-endpunkt", "DuckDNS-Name", endpunkt),
      feld("uw-token", "DuckDNS-Token", token),
      knopf),
    meldeZeile);
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    meldung(meldeZeile, "");
    await beschaeftigt(knopf, async () => {
      try {
        const daten = { endpunkt: endpunkt.value.trim() };
        if (token.value.trim()) daten.duckdns_token = token.value.trim();
        await api("anschluss", daten);
        await neuLaden();
        toast("Der Anschluss ist gespeichert.");
      } catch (err) {
        meldung(meldeZeile, err.message);
      }
    });
  });
  return karte("unterwegs-anschluss", "globe", "Dein Anschluss", "Unter diesem Namen finden deine Geräte Riegel.",
    form,
    duck ? zustandsliste(["DuckDNS", duck]) : null,
    h("p", { class: "klein" }, "Name und Token gibt es kostenlos bei ", extern("https://www.duckdns.org/", "DuckDNS"), "."));
}

/** Unter Windows öffnet der Installer die Firewall für den üblichen Port; alles andere macht man selbst. */
function firewallSatz(port) {
  if (zustand.status?.system !== "windows") return " Eine Firewall auf diesem Rechner muss Port " + port + " durchlassen.";
  return port === 8853 ? "" : " In der Windows-Firewall Port " + port + " für Riegel freigeben.";
}

// Der Zugang aus dem Internet: Riegel antwortet dort nur auf die Namensauflösung.
function zugangKarte(doh, neuLaden) {
  const st = doh.status || {};
  const innen = doh.port, aussen = doh.port_aussen;
  const umleitung = aussen === innen ? "TCP-Port " + aussen : "außen TCP-Port " + aussen + ", innen " + innen;
  const schritte = h("details", { class: "filter-section" }, h("summary", { text: "So richtest du es ein" }), h("ol", { class: "unterwegs-schritte" },
    h("li", { text: "Oben DuckDNS-Name und Token speichern." }),
    h("li", { text: "Zugang einschalten. Das Zertifikat kommt nach etwa zwei Minuten." }),
    h("li", { text: "Im Router weiterleiten: " + umleitung + " an diesen Rechner." + firewallSatz(innen) }),
    h("li", { text: "Für Android zusätzlich: außen TCP-Port " + doh.port_dot + ", innen " + innen + "." }),
    h("li", {}, "Unter ", h("a", { href: "#/geraete/neu", text: "Gerät hinzufügen" }), " das Gerät einrichten.")));
  if (!doh.aktiv && !doh.geraete.length) schritte.open = true;

  const an = h("input", { type: "checkbox", id: "doh-an", checked: doh.aktiv });
  const port = h("input", { type: "number", inputmode: "numeric", min: "443", max: "65535", value: String(innen) });
  const portAussen = h("input", { type: "number", inputmode: "numeric", min: "443", max: "65535", value: String(aussen) });
  const zugang = !doh.aktiv ? ["Aus", ""] : st.aktiv ? ["Läuft · " + zahl(st.anfragen) + " Anfragen", "an"] : [st.fehler || "Startet …", "warn"];
  const z = st.zertifikat || {};
  const zertOk = !z.ergebnis || z.ergebnis === "Zertifikat erhalten.";
  const androidFehlt = doh.aktiv && st.gueltig_bis && !st.android && doh.geraete.some((g) => istAndroid(g.art));
  const zert = androidFehlt ? [zertOk || z.laeuft ? "Wird für Android erweitert …" : z.ergebnis, "warn"]
    : st.gueltig_bis
    ? ["Gültig bis " + new Date(st.gueltig_bis).toLocaleDateString("de-DE") + (zertOk ? "" : " · " + z.ergebnis), zertOk ? "an" : "warn"]
    : [z.ergebnis || (doh.aktiv ? "Wird geholt …" : "Noch keines"), doh.aktiv ? "warn" : ""];
  const kontakt = !doh.aktiv ? "–" : (st.kontakt ? "zuletzt " + uhrzeit(st.kontakt) + " " + (DOH_WEG_KURZ[st.kontakt_weg] || "") : "noch keine")
    + (st.abgewiesen ? " · " + zahl(st.abgewiesen) + " abgewiesen" : "");

  const meldeZeile = h("p", { class: "meldung", role: "alert" });
  const knopf = h("button", { type: "submit", class: "btn btn-primary", text: "Speichern" });
  const form = h("form", { class: "stack", novalidate: true },
    h("label", { class: "check", for: "doh-an" }, an, h("span", {}, "Zugang einschalten",
      h("small", { text: "Beim ersten Mal dauert es etwa zwei Minuten." }))),
    feldzeile(
      feld("doh-port", "Port auf diesem Rechner", port),
      feld("doh-port-aussen", "Port im Router", portAussen),
      knopf),
    meldeZeile);
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    meldung(meldeZeile, "");
    await beschaeftigt(knopf, async () => {
      try {
        await api("doh", { aktiv: an.checked, port: Number(port.value) || 0, port_aussen: Number(portAussen.value) || 0 });
        await neuLaden();
        toast(an.checked ? "Der Zugang ist an." : "Der Zugang ist aus.");
      } catch (err) {
        meldung(meldeZeile, err.message);
      }
    });
  });
  return karte("unterwegs-zugang", "shield", "Zugang", "Von außen erreichbar ist nur der Filter, nicht diese Verwaltung.",
    form, zustandsliste(["Zugang", zugang], ["Zertifikat", zert], ["Verbindungen", kontakt]), schritte);
}

/** Hinweis, solange der Zugang aus ist: ohne ihn erreicht kein Gerät Riegel. */
function zugangAusHinweis() {
  return h("div", { class: "notice notice-warn hinweis-zeile", role: "status" },
    h("span", { text: "Erst den Zugang von unterwegs einschalten." }),
    knopfMit("Zugang einrichten", "chevron-right", { class: "btn btn-small", href: "#/geraete/zugang" }));
}

// ---------- Gerät hinzufügen ----------

async function seiteGeraetNeu(ctx) {
  const doh = await api("doh");
  // Erst die Art als Kachel wählen, dann Name und Knopf in einer Zeile.
  const vorschlag = { ios: "iPhone", android: "Smartphone", "android-tablet": "Tablet", linux: "Linux-Laptop", windows: "Windows-PC", chromebook: "Chromebook" };
  const artWahl = h("fieldset", { class: "art-wahl" }, h("legend", { text: "Art" }),
    h("div", { class: "art-kacheln" }, Object.entries(DOH_ART).map(([wert, text]) =>
      h("label", { class: "art-option" },
        h("input", { type: "radio", name: "doh-art", value: wert, checked: wert === "ios" }),
        ikon(ART_SYMBOL[wert]), h("span", { text })))));
  const art = () => artWahl.querySelector("input:checked")?.value || "ios";
  const name = h("input", { autocomplete: "off", value: doh.geraete.length ? "" : "iPhone", placeholder: "z. B. iPhone" });
  artWahl.addEventListener("change", () => {
    if (!name.value.trim() || Object.values(vorschlag).includes(name.value.trim())) name.value = vorschlag[art()];
    name.placeholder = "z. B. " + vorschlag[art()];
  });
  const neuMeldung = h("p", { class: "meldung", role: "alert" });
  const hinzu = knopfMit("Hinzufügen", "plus", { type: "submit", class: "btn btn-primary", disabled: !doh.aktiv });
  // Ein Formular, damit auch Enter im Namensfeld das Gerät hinzufügt.
  const form = h("form", { class: "stack", novalidate: true }, artWahl, feldzeile(feld("doh-name", "Gerätename", name), hinzu), neuMeldung);
  form.addEventListener("submit", (e) => {
    e.preventDefault();
    if (hinzu.disabled) return;
    meldung(neuMeldung, "");
    if (!name.value.trim()) { meldung(neuMeldung, "Bitte einen Namen für das Gerät eingeben."); name.focus(); return; }
    void beschaeftigt(hinzu, async () => {
      try {
        const g = await api("doh/geraete", { name: name.value.trim(), art: art() });
        toast("„" + g.name + "“ ist hinzugefügt.");
        geheZu("geraete/" + g.id + "/einrichten");
      } catch (err) {
        meldung(neuMeldung, err.message);
      }
    });
  });
  if (!ctx.fertig(
    seitenkopf({ titel: "Gerät hinzufügen", text: "Ohne App: Du stellst nur etwas am Gerät ein.", zurueck: ZURUECK_GERAETE }),
    doh.aktiv ? null : zugangAusHinweis(),
    h("section", { class: "tafel", id: "bereich-unterwegs-neu", "aria-labelledby": "seitentitel" }, form))) return;
  artWahl.querySelector("input:checked")?.focus({ preventScroll: true });
}

// ---------- Ein Gerät: Zustand, Einrichtung, Entfernen ----------

const EINRICHTUNG_SATZ = {
  ios: "Das Profil per QR-Code oder als Datei aufs Gerät bringen und installieren.",
  android: "Den QR-Code mit dem Gerät scannen oder den Namen unter „Privates DNS“ eintragen.",
  chromebook: "Den Link am Chromebook in Chrome öffnen.",
  linux: "Den Befehl am Laptop einmal im Terminal ausführen.",
  windows: "Den Befehl am PC einmal als Administrator ausführen.",
};
EINRICHTUNG_SATZ["android-tablet"] = EINRICHTUNG_SATZ.android;

const ENTFERNEN_SATZ = {
  ios: "Danach das Profil auf dem Gerät löschen.",
  linux: "Vorher am Laptop „sudo riegel-browser-entfernen“ ausführen. Sonst laden die Browser dort nichts mehr.",
  windows: "Vorher am PC „Riegel für Browser“ deinstallieren. Sonst laden die Browser dort nichts mehr.",
  chromebook: "Vorher am Chromebook „Sicheres DNS verwenden“ ausschalten. Sonst lädt es nichts mehr.",
  android: "Vorher am Gerät „Privates DNS“ auf „Automatisch“ stellen. Sonst lädt es nichts mehr.",
};
ENTFERNEN_SATZ["android-tablet"] = ENTFERNEN_SATZ.android;

async function seiteGeraet(ctx, id, sofort) {
  const doh = await api("doh");
  const g = doh.geraete.find((x) => x.id === id);
  if (!g) {
    ctx.fertig(seitenkopf({ titel: "Gerät nicht gefunden", zurueck: ZURUECK_GERAETE }),
      h("div", { class: "notice", text: "Dieses Gerät gibt es nicht mehr." }));
    return;
  }
  if (!ctx.aktuell()) return; // inzwischen ist eine andere Seite offen
  if (sofort) history.replaceState(null, "", "#/geraete/" + g.id);
  document.title = g.name + " · Geräte · Riegel";
  const art = DOH_ART[g.art] ? g.art : "ios";
  const einrichtung = geraetEinrichtung(doh, g);
  const verlauf = tafelVerweis("#/verlauf", "Verlauf dieses Geräts", { onclick: () => { verlaufWahl.geraet = g.id; } });
  const entfernen = knopfMit("Entfernen", "trash", { class: "btn btn-danger", onclick: () => frage({
    titel: "„" + g.name + "“ entfernen?",
    text: ENTFERNEN_SATZ[art],
    knopf: "Entfernen", gefahr: true,
    aktion: async () => {
      await api("doh/geraete/" + g.id + "/entfernen", {});
      toast("„" + g.name + "“ ist entfernt.");
      geheZu("geraete");
    },
  }) });
  if (!ctx.fertig(
    seitenkopf({ titel: g.name, text: DOH_ART[art], zurueck: ZURUECK_GERAETE, symbol: ART_SYMBOL[art],
      aktion: pille(!doh.aktiv ? ["Zugang aus", "aus"] : g.gesehen ? ["Verbunden", "an"] : ["Noch keine Anfrage", "warn"]) }),
    doh.aktiv ? null : zugangAusHinweis(),
    karte("geraet-zustand", "clock", "Zustand", null,
      zustandsliste(
        ["Zuletzt", g.gesehen ? [uhrzeit(g.gesehen) + (DOH_WEG_KURZ[g.weg] ? ", " + DOH_WEG_KURZ[g.weg] : ""), "an"] : ["Noch keine Anfrage", "warn"]],
        ["Anfragen", zahl(g.anfragen) + " seit dem Start"],
        ["Einrichtung", g.profil_geladen ? "Geladen " + uhrzeit(g.profil_geladen) : g.gesehen ? "Abgeschlossen" : "Noch nicht geladen"]),
      verlauf),
    einrichtung.element,
    h("section", { class: "tafel tafel-gefahr", id: "geraet-entfernen", "aria-label": "Gerät entfernen" },
      zeile("Gerät entfernen", ENTFERNEN_SATZ[art], entfernen)))) return;
  if (sofort && doh.aktiv) void einrichtung.zeige();
}

// Die Einrichtung: iPhone und iPad (Profil), Android („Privates DNS“), Linux- und Windows-Rechner
// (Richtlinien für ihre Browser) sowie Chromebooks („Sicheres DNS verwenden“). Jedes Gerät hat
// eine eigene geheime Adresse.
function geraetEinrichtung(doh, g) {
  const geraetMeldung = h("p", { class: "meldung", role: "alert" });
  const codePlatz = h("div", { class: "stack einrichtung", id: "doh-einrichtung" });
  const kopierKnopf = (text, wert) => {
    const k = knopfMit(text, "copy", { class: "btn btn-small" });
    k.addEventListener("click", () => kopiere(wert, k));
    return k;
  };
  const zeigeQR = async () => {
    const q = await api("doh/geraete/" + g.id + "/qr", {});
    codePlatz.replaceChildren(
      h("img", { class: "qr", src: q.bild, alt: "QR-Code für „" + g.name + "“" }),
      h("p", { text: "Mit der iPhone-Kamera scannen, das WLAN dabei aus. Dann in den Einstellungen „Profil geladen“ antippen und installieren." }),
      h("p", { class: "klein", text: "Gilt bis " + uhrzeit(q.bis) + "." }));
  };
  const zeigeBefehl = async () => {
    const b = await api("doh/geraete/" + g.id + "/" + g.art, {});
    const windows = g.art === "windows";
    codePlatz.replaceChildren(
      h("p", { text: windows
        ? "Am PC „" + g.name + "“: Rechtsklick auf Start › „Terminal (Administrator)“, dann eingeben:"
        : "Am Laptop „" + g.name + "“ im Terminal eingeben, dann das Passwort des Laptops:" }),
      h("p", { class: "befehl", text: b.befehl }),
      h("div", { class: "aktionen" }, kopierKnopf("Befehl kopieren", b.befehl)),
      h("p", { class: "klein", text: (windows ? "Danach die Browser neu starten." : "Danach Firefox und Chrome neu starten.") + " Gilt bis " + uhrzeit(b.bis) + "." }),
      h("ul", { class: "klein hinweisliste" }, windows ? [
        h("li", { text: "Zurücknehmen: Einstellungen › Apps › „" + b.app + "“ deinstallieren." }),
      ] : [
        h("li", { text: "Steht am Ende „sh~“: das „~“ vor Enter löschen." }),
        h("li", { text: "Kein curl? Dann: " + b.befehl_wget }),
        h("li", { text: "Zurücknehmen: " + b.entfernen }),
      ]));
  };
  const zeigeLink = async () => {
    const b = await api("doh/geraete/" + g.id + "/chromebook", {});
    codePlatz.replaceChildren(
      h("p", { text: "Am Chromebook „" + g.name + "“ in Chrome eingeben:" }),
      h("p", { class: "befehl", text: b.adresse }),
      h("div", { class: "aktionen" }, kopierKnopf("Link kopieren", b.adresse)),
      h("p", { class: "klein", text: "Die Seite zeigt die nächsten Schritte. Gilt bis " + uhrzeit(b.bis) + "." }),
      h("ul", { class: "klein hinweisliste" }, h("li", { text: "Zurücknehmen: „Sicheres DNS verwenden“ ausschalten." })));
  };
  const zeigeAndroid = async () => {
    const b = await api("doh/geraete/" + g.id + "/android", {});
    codePlatz.replaceChildren(
      h("img", { class: "qr", src: b.bild, alt: "QR-Code für „" + g.name + "“" }),
      h("p", { text: "Mit der Kamera von „" + g.name + "“ scannen. Die Seite zeigt den Namen zum Kopieren und die nächsten Schritte." }),
      h("p", { class: "klein", text: "Oder am Gerät unter Einstellungen › „Privates DNS“ diesen Namen eintragen:" }),
      h("p", { class: "befehl", text: b.dot_name }),
      h("div", { class: "aktionen" }, kopierKnopf("Namen kopieren", b.dot_name)),
      b.bereit ? null : h("div", { class: "notice notice-warn", role: "status", text: "Riegel holt gerade das Zertifikat für Android. Das dauert etwa drei Minuten." }),
      h("p", { class: "klein", text: "Der QR-Code gilt bis " + uhrzeit(b.bis) + "." }),
      h("ul", { class: "klein hinweisliste" },
        h("li", { text: "Im Router zusätzlich weiterleiten: außen TCP-Port " + b.port_dot + ", innen " + b.port + "." }),
        h("li", { text: "Zurücknehmen: „Privates DNS“ auf „Automatisch“ stellen." })));
  };
  const zeige = async () => {
    meldung(geraetMeldung, "");
    try {
      await (g.art === "ios" ? zeigeQR() : g.art === "chromebook" ? zeigeLink() : istAndroid(g.art) ? zeigeAndroid() : zeigeBefehl());
      codePlatz.scrollIntoView({ block: "nearest", behavior: "smooth" });
    } catch (err) {
      meldung(geraetMeldung, err.message);
    }
  };
  const knopf = (text, symbol) => knopfMit(text, symbol, { class: "btn btn-primary", disabled: !doh.aktiv, onclick: zeige });
  const knoepfe = g.art === "ios"
    ? [knopf("QR-Code zeigen", "qr"),
      doh.aktiv ? knopfMit("Als Datei", "download", { class: "btn", href: "/api/doh/geraete/" + g.id + "/profil", download: "Riegel-" + g.name + ".mobileconfig" })
        : knopfMit("Als Datei", "download", { class: "btn", disabled: true })]
    : g.art === "chromebook" ? [knopf("Link zeigen", "link")]
    : istAndroid(g.art) ? [knopf("QR-Code zeigen", "qr")]
    : [knopf("Befehl zeigen", "terminal")];
  const symbol = g.art === "chromebook" ? "link" : g.art === "linux" || g.art === "windows" ? "terminal" : "qr";
  const element = karte("unterwegs-doh", symbol, "Einrichten", EINRICHTUNG_SATZ[g.art] || EINRICHTUNG_SATZ.ios,
    h("div", { class: "geraet-aktionen" }, knoepfe),
    geraetMeldung, codePlatz,
    h("p", { class: "klein", text: "Ist der Rechner mit Riegel aus, lädt das Gerät keine Seiten. Dann am Gerät die Einrichtung zurücknehmen. VPN-Apps umgehen die Sperre." }));
  return { element, zeige };
}
