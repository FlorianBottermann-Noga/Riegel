"use strict";

// Bereich „Verlauf“: welche Websites die eigenen Geräte an einem Tag aufgerufen haben, mit der
// Unterseite #/verlauf/einstellungen. Die Besuche zeigt Riegel nur in der geschützten Ansicht
// (Passwort, fünf Minuten).
// Riegel selbst sieht nur Websites; die Dauer ist geschätzt (docs/verlauf.md). Suchen, Videos
// und Seiten aus Chrome holt Riegel auf Wunsch aus dem Google-Konto.

// Gewählter Tag, gewähltes Gerät und „Alle Anfragen zeigen“ bleiben beim Neuzeichnen erhalten.
const verlaufWahl = { tag: "", geraet: "", alle: false, alleGoogle: false };
const VERLAUF_GOOGLE_ERST = 100;

async function seiteVerlauf(ctx) {
  const titel = seitenkopf({ titel: "Verlauf", text: "Welche Websites deine Geräte aufrufen.",
    aktion: knopfMit("Verlauf einstellen", "gear", { href: "#/verlauf/einstellungen" }) });
  const e = await api("verlauf/einstellungen");
  if (!filterAnsichtOffen()) {
    ctx.fertig(titel, e.an ? null : verlaufAusHinweis(),
      filterSperrKarte(zeigeSeite, { titel: "Besuche", knopf: "Verlauf anzeigen", symbol: "verlauf" }));
    return;
  }
  const q = new URLSearchParams();
  if (verlaufWahl.tag) q.set("tag", verlaufWahl.tag);
  if (verlaufWahl.geraet) q.set("geraet", verlaufWahl.geraet);
  const d = await api("verlauf" + (q.size ? "?" + q : ""));
  if (!ctx.aktuell()) return;
  // „Heute“ bleibt ohne festes Datum: Nach Mitternacht zeigt die Seite von selbst den neuen Tag.
  verlaufWahl.tag = d.tag === d.heute ? "" : d.tag;
  if (verlaufWahl.geraet && !d.geraete.some((g) => g.id === verlaufWahl.geraet)) verlaufWahl.geraet = "";
  const geraete = new Map(d.geraete.map((g) => [g.id, g]));
  const sichtbar = d.besuche.filter((b) => verlaufWahl.alle || !b.hintergrund);
  ctx.fertig(titel,
    d.einstellung.an ? null : verlaufAusHinweis(),
    verlaufAuswahl(d),
    verlaufKennzahlen(sichtbar),
    verlaufMeiste(sichtbar),
    verlaufGoogle(d),
    verlaufBesuche(d, sichtbar, geraete));
}

/** Vier Zahlen zum Tag: Websites, Einträge, gesperrt und die geschätzte Zeit. */
function verlaufKennzahlen(besuche) {
  if (!besuche.length) return null;
  const offen = besuche.filter((b) => !b.gesperrt);
  const zeit = offen.reduce((s, b) => s + b.dauer_s, 0);
  const gesperrt = besuche.length - offen.length;
  const zahlKachel = (titel, wert, art) => h("div", { class: "kennzahl", dataset: art ? { art } : {} },
    h("dt", { text: titel }), h("dd", { text: wert }));
  return h("dl", { class: "kennzahlen", "aria-label": "Der Tag in Zahlen" },
    zahlKachel("Websites", zahl(new Set(offen.map((b) => b.website)).size)),
    zahlKachel("Einträge", zahl(besuche.length)),
    zahlKachel("Gesperrt", zahl(gesperrt), gesperrt ? "aus" : null),
    zahlKachel("Geschätzte Zeit", zeit < 60 ? "–" : verlaufDauer(zeit).replace(/^ca\. /, "")));
}

/** Hinweis, solange der Verlauf aus ist. „Einschalten“ führt zu den Einstellungen mit dem Hinweis zur Privatsphäre. */
function verlaufAusHinweis() {
  const knopf = knopfMit("Einschalten", "play", { class: "btn btn-small", href: "#/verlauf/einstellungen" });
  return h("div", { class: "notice notice-warn hinweis-zeile", role: "status" },
    h("span", { text: "Der Verlauf ist aus. Riegel zeichnet nichts auf." }), knopf);
}

/** Oben: Tag mit Blättern, Gerät und der Schalter für Dienste im Hintergrund. */
function verlaufAuswahl(d) {
  const waehle = (neu) => { Object.assign(verlaufWahl, { alleGoogle: false }, neu); zeigeSeite(); };
  const frueher = d.tage.filter((t) => t < d.tag).at(-1) || "";
  const spaeter = d.tage.find((t) => t > d.tag && t <= d.heute) || (d.tag < d.heute ? d.heute : "");
  // Die ids halten den Fokus auf dem Bedienelement, wenn die Seite danach neu entsteht.
  const tag = h("input", { type: "date", id: "verlauf-tag", value: d.tag, max: d.heute, min: d.tage[0] && d.tage[0] < d.tag ? d.tage[0] : d.tag });
  tag.addEventListener("change", () => { if (/^\d{4}-\d{2}-\d{2}$/.test(tag.value) && tag.value <= d.heute) waehle({ tag: tag.value }); });
  const geraet = h("select", { id: "verlauf-geraet" },
    h("option", { value: "", text: "Alle Geräte" }),
    d.geraete.map((g) => h("option", { value: g.id, text: g.name })));
  geraet.value = verlaufWahl.geraet;
  geraet.addEventListener("change", () => waehle({ geraet: geraet.value }));
  const alle = h("input", { type: "checkbox", id: "verlauf-alle", checked: verlaufWahl.alle });
  alle.addEventListener("change", () => waehle({ alle: alle.checked }));
  tag.setAttribute("aria-label", "Tag");
  geraet.setAttribute("aria-label", "Gerät");
  return h("section", { class: "tafel", "aria-labelledby": "verlauf-titel" },
    tafelKopf("verlauf-titel", "verlauf", verlaufTagText(d.tag, d.heute), null),
    h("div", { class: "verlauf-leiste" },
      h("div", { class: "tag-wahl" },
        symbolKnopf("Früherer Tag", "chevron-left", { id: "verlauf-frueher", disabled: !frueher, onclick: () => waehle({ tag: frueher }) }),
        tag,
        symbolKnopf("Späterer Tag", "chevron-right", { id: "verlauf-spaeter", disabled: !spaeter, onclick: () => waehle({ tag: spaeter }) })),
      geraet,
      h("label", { class: "regel-check" }, alle, "Auch Dienste im Hintergrund zeigen (Apple, Google, Werbung)")));
}

/** Die meistbesuchten Websites des Tages mit Balken, nach geschätzter Dauer. */
function verlaufMeiste(besuche) {
  const summe = new Map();
  for (const b of besuche) {
    if (b.gesperrt) continue;
    const s = summe.get(b.website) || { website: b.website, dauer: 0, besuche: 0 };
    s.dauer += b.dauer_s;
    s.besuche += 1;
    summe.set(b.website, s);
  }
  const liste = [...summe.values()].sort((a, b) => b.dauer - a.dauer || b.besuche - a.besuche).slice(0, 5);
  if (!liste.length) return null;
  const groesste = Math.max(1, ...liste.map((s) => s.dauer));
  // Die Breite über CSSOM: Die Sicherheitsrichtlinie erlaubt keine style-Attribute.
  const balken = (anteil) => { const b = h("span"); b.style.width = Math.max(3, Math.round(anteil * 100)) + "%"; return b; };
  return h("section", { class: "tafel", "aria-labelledby": "verlauf-meiste" },
    tafelKopf("verlauf-meiste", "clock", "Am meisten besucht", "Die Dauer ist geschätzt."),
    h("ol", { class: "verlauf-meiste" }, liste.map((s) => h("li", {},
      h("span", { class: "verlauf-meiste-name", text: s.website }),
      h("span", { class: "verlauf-balken", "aria-hidden": "true" }, balken(s.dauer / groesste)),
      h("span", { class: "verlauf-meiste-wert", text: verlaufDauer(s.dauer) })))));
}

const VERLAUF_AKTIV_ART = {
  suche: ["suche", "Google-Suche"],
  "youtube-suche": ["suche", "YouTube-Suche"],
  video: ["play", "YouTube-Video"],
  seite: ["globe", "Seite"],
  aktivitaet: ["info", "Aktivität"],
};

/** Suchen, Videos und Seiten aus dem Google-Konto, neueste zuerst. */
function verlaufGoogle(d) {
  const liste = d.aktivitaeten || [];
  if (!liste.length && !d.google) return null;
  const zaehle = (arten) => liste.filter((a) => arten.includes(a.art)).length;
  const teile = [[zaehle(["suche", "youtube-suche"]), "Suche", "Suchen"], [zaehle(["seite"]), "Seite", "Seiten"], [zaehle(["video"]), "Video", "Videos"]]
    .filter(([n]) => n).map(([n, eins, mehr]) => zahl(n) + " " + (n === 1 ? eins : mehr));
  const satz = teile.length ? teile.join(" · ") + "." : "";
  const zeigen = verlaufWahl.alleGoogle ? liste : liste.slice(0, VERLAUF_GOOGLE_ERST);
  const zeit = (t) => new Date(t).toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
  const zeile = (a) => {
    const [symbol, artText] = VERLAUF_AKTIV_ART[a.art] || VERLAUF_AKTIV_ART.aktivitaet;
    const quelle = a.quelle === "chrome" ? "Chrome" : a.quelle === "youtube" ? "YouTube" : "Google";
    const unter = [a.art === "seite" ? "Seite in " + quelle : artText, a.website].filter(Boolean).join(" · ");
    const inhalt = [h("strong", { text: a.text || a.website || a.url || artText }), h("small", { text: unter })];
    return h("li", { class: "verlauf-aktiv" },
      h("span", { class: "verlauf-zeit", text: zeit(a.zeit) }),
      kachel(symbol, "geraet-symbol"),
      /^https?:\/\//.test(a.url || "")
        ? h("a", { class: "verlauf-text", href: a.url, target: "_blank", rel: "noopener noreferrer" }, inhalt)
        : h("span", { class: "verlauf-text" }, inhalt));
  };
  const leer = "Für diesen Tag noch nichts. Riegel holt einmal am Tag, meist nachts.";
  return h("section", { class: "tafel", "aria-labelledby": "verlauf-google" },
    tafelKopf("verlauf-google", "suche", "Aus deinem Google-Konto", satz || "Suchen, Videos und Seiten aus Chrome, über alle Geräte."),
    liste.length ? h("ul", { class: "verlauf-gliste" }, zeigen.map(zeile)) : h("p", { class: "muted", text: leer }),
    zeigen.length < liste.length
      ? h("div", { class: "aktionen" }, knopfMit("Alle " + zahl(liste.length) + " zeigen", "chevron-down", {
        id: "verlauf-google-alle", class: "btn btn-small", onclick: () => { verlaufWahl.alleGoogle = true; zeigeSeite(); } }))
      : null);
}

/** Alle Besuche, neueste zuerst; ein Klick zeigt Zeitraum, Anfragen und Namen. */
function verlaufBesuche(d, besuche, geraete) {
  const gesperrt = besuche.filter((b) => b.gesperrt).length;
  const satz = !besuche.length ? "" : zahl(besuche.length) + (besuche.length === 1 ? " Eintrag" : " Einträge")
    + (gesperrt ? ", davon " + zahl(gesperrt) + " gesperrt" : "") + ".";
  const leer = d.besuche.length ? "Nur Dienste im Hintergrund. Oben lassen sie sich zeigen." : "An diesem Tag gibt es keine Einträge.";
  return h("section", { class: "tafel", "aria-labelledby": "verlauf-besuche" },
    tafelKopf("verlauf-besuche", "globe", "Besuche", satz),
    besuche.length ? h("ul", { class: "verlauf-liste" }, besuche.map((b) => verlaufZeile(b, geraete))) : h("p", { class: "muted", text: leer }),
    h("p", { class: "klein muted", text: d.google ? "Riegel selbst sieht nur Websites. Einzelne Seiten stehen oben, soweit Google sie kennt."
      : "Riegel sieht nur Websites, keine einzelnen Seiten." }));
}

let verlaufZeilenNr = 0;

/**
 * Ein Besuch: links Zeit, Gerät und Website (ein Klick zeigt Zeitraum, Anfragen und Namen),
 * rechts, ob die Website jetzt gesperrt ist, sonst „Erweitert sperren“.
 */
function verlaufZeile(b, geraete) {
  const g = geraete.get(b.geraet);
  const geraetName = g ? g.name : "Entferntes Gerät";
  const zu = new Date(b.von), bis = new Date(b.bis);
  const zeit = (t) => t.toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" });
  // „schutz“ ist der eingebaute Umgehungsschutz: gesperrt, ohne Eintrag in der Sperrliste.
  const jetztGesperrt = ["normal", "key", "schutz"].includes(b.sperre);
  const unter = [verlaufWahl.geraet ? null : geraetName, b.gesperrt ? (jetztGesperrt ? null : "war gesperrt") : verlaufDauer(b.dauer_s),
    b.kurz ? "kurz geöffnet" : null, b.unterwegs ? "unterwegs" : "zu Hause"].filter(Boolean).join(" · ");
  const id = "verlauf-mehr-" + ++verlaufZeilenNr;
  const mehr = h("div", { class: "verlauf-mehr", id, hidden: true }, zustandsliste(
    ["Zeit", zeit(zu) + (bis - zu >= 60000 ? " bis " + zeit(bis) : "") + " Uhr"],
    ["Gerät", geraetName],
    ["Anfragen", zahl(b.anfragen)],
    ["Namen", (b.namen || []).join(", ") || b.website]),
  // Eine normale Sperre lässt sich hier zur erweiterten machen.
  b.sperre === "normal" ? h("div", { class: "aktionen" }, verlaufSperrKnopf(b.website, false)) : null);
  const auf = h("button", { type: "button", class: "verlauf-auf", "aria-expanded": "false", "aria-controls": id },
    h("span", { class: "verlauf-zeit", text: zeit(zu) }),
    kachel(ART_SYMBOL[g?.art] || "globe", "geraet-symbol"),
    h("span", { class: "verlauf-text" }, h("strong", { text: b.website }), h("small", { text: unter })));
  auf.addEventListener("click", () => {
    mehr.hidden = !mehr.hidden;
    auf.setAttribute("aria-expanded", String(!mehr.hidden));
  });
  // „Immer erlauben“ gilt vor jeder Sperre: Dort hilft kein Knopf, sondern nur der Eintrag in der Liste.
  const rechts = b.sperre === "key" ? verlaufGesperrtPille()
    : b.sperre === "erlaubt" ? h("span", { class: "pille verlauf-zustand", title: "Steht in „Immer erlauben“", text: "Immer erlaubt" })
    : b.sperre ? pille(["Gesperrt", "aus"]) : verlaufSperrKnopf(b.website, true);
  return h("li", { class: "verlauf-besuch", dataset: { website: b.website } },
    h("div", { class: "verlauf-kopf" }, auf, rechts), mehr);
}

function verlaufGesperrtPille() {
  return h("span", { class: "pille verlauf-zustand", dataset: { art: "aus" }, text: "Erweitert gesperrt" });
}

/**
 * „Erweitert sperren“: sperrt die Website mit allen Subdomains auf allen Geräten, ohne
 * „Kurz erlauben“. Aufheben geht nur mit dem Einrichtungsschlüssel. kompakt: am Handy nur das Symbol.
 */
function verlaufSperrKnopf(website, kompakt) {
  const text = "Erweitert sperren";
  const knopf = h("button", { type: "button", class: "btn btn-small verlauf-sperren", title: kompakt ? text : null },
    ikon("shield-check"), h("span", { class: kompakt ? "knopf-text" : null, text }));
  knopf.addEventListener("click", () => beschaeftigt(knopf, async () => {
    let p;
    try {
      p = await regelAPI("ziele/pruefen", { ziel_typ: "domain", wert: website, subdomains: true });
    } catch (err) {
      if (!(err instanceof AbgemeldetFehler)) toast(err.message);
      return;
    }
    const wert = p.ziel.wert;
    const treffer = p.entscheidung?.treffende_regeln || [];
    const deckt = (z) => z?.subdomains && (wert === z.wert || wert.endsWith("." + z.wert));
    if (treffer.some((t) => t.schutz === "key" && deckt(t.ziel))) {
      verlaufAlsGesperrt(website, knopf);
      toast(wert + " ist schon erweitert gesperrt.");
      return;
    }
    const andere = treffer.map((t) => t.name);
    const erlaubt = p.entscheidung?.erlaubnis;
    frage({
      titel: "Erweitert sperren?",
      text: wert + " mit allen Subdomains auf allen Geräten sperren. Aufheben nur mit dem Einrichtungsschlüssel, ohne „Kurz erlauben“."
        + (andere.length ? " Schon gesperrt durch: " + andere.join(", ") + "." : "")
        + (erlaubt ? " Steht in „Immer erlauben“: Die Sperre wirkt erst, wenn du den Eintrag dort entfernst." : ""),
      knopf: "Erweitert sperren",
      aktion: async () => {
        await regelAPI("regeln", { ...p.ziel, erwarteter_stand: p.stand, vorschau_hash: p.vorschau_hash, schutz: "key",
          aktiv: true, bestaetigt: true, kurz_minuten: 0, idempotenz: regelID(), schluessel: "" });
        verlaufAlsGesperrt(website, knopf);
        toast(wert + " ist jetzt auf allen Geräten erweitert gesperrt.");
      },
    });
  }));
  return knopf;
}

/**
 * Zeigt alle Einträge dieser Website als erweitert gesperrt. Der Fokus springt auf den Eintrag,
 * dessen Knopf weggefallen ist, auch wenn sich danach die Rückfrage schließt.
 */
function verlaufAlsGesperrt(website, ausloeser) {
  let fokus = null;
  for (const li of document.querySelectorAll(".verlauf-besuch")) {
    if (li.dataset.website !== website) continue;
    if (li.contains(ausloeser)) fokus ||= li.querySelector(".verlauf-auf");
    li.querySelector(".verlauf-kopf").lastElementChild.replaceWith(verlaufGesperrtPille());
    li.querySelector(".verlauf-mehr .aktionen")?.remove();
  }
  if (!fokus) return;
  fokus.focus();
  if ($("d-frage").open) $("d-frage").addEventListener("close", () => fokus.focus(), { once: true });
}

/** Geschätzte Dauer in Worten. */
function verlaufDauer(sekunden) {
  if (sekunden < 60) return "unter 1 Min.";
  const min = Math.round(sekunden / 60);
  if (min < 60) return "ca. " + min + " Min.";
  return "ca. " + Math.floor(min / 60) + " Std." + (min % 60 ? " " + (min % 60) + " Min." : "");
}

/** „Heute“, „Gestern“ oder der Tag ausgeschrieben. */
function verlaufTagText(tag, heute) {
  const datum = (t) => new Date(t + "T12:00:00");
  const tage = Math.round((datum(heute) - datum(tag)) / 86400000);
  if (tage === 0) return "Heute";
  if (tage === 1) return "Gestern";
  return datum(tag).toLocaleDateString("de-DE", { weekday: "long", day: "numeric", month: "long", year: "numeric" });
}

function verlaufLoeschen() {
  frage({
    titel: "Ganzen Verlauf löschen?",
    text: "Alle gespeicherten Tage aller Geräte. Das lässt sich nicht rückgängig machen.",
    knopf: "Löschen", gefahr: true,
    aktion: async () => {
      await api("verlauf/loeschen", {});
      toast("Der Verlauf ist gelöscht.");
      zeigeSeite();
    },
  });
}

/** Gefahrenzone: Löschen braucht die geschützte Ansicht; ist sie zu, fragt die Tafel nach dem Passwort. */
function verlaufLoeschenTafel() {
  const knopf = knopfMit("Löschen …", "trash", { class: "btn btn-danger", "aria-label": "Ganzen Verlauf löschen" });
  const kopf = tafelKopf("verlauf-loeschen-titel", "trash", "Ganzen Verlauf löschen", "Alle gespeicherten Tage aller Geräte.");
  const tafel = h("section", { class: "tafel tafel-gefahr", id: "verlauf-loeschen", "aria-labelledby": "verlauf-loeschen-titel" }, kopf);
  if (filterAnsichtOffen()) {
    knopf.addEventListener("click", verlaufLoeschen);
    tafel.append(h("div", { class: "aktionen" }, knopf));
    return tafel;
  }
  knopf.type = "submit";
  const passwort = h("input", { type: "password", autocomplete: "current-password", maxlength: 200, required: true });
  const fehler = h("p", { class: "meldung", role: "alert" });
  const form = h("form", { class: "stack", novalidate: true }, feldzeile(feld("verlauf-loeschen-passwort", "Passwort", passwort), knopf), fehler);
  filterPasswortFormular(form, passwort, fehler, knopf, async () => verlaufLoeschen());
  tafel.append(form);
  return tafel;
}

// ---------- Verlauf › Einstellungen ----------

const VERLAUF_PRIVATSPHAERE = "Damit siehst du den Verlauf aller verbundenen Geräte: welche Websites wann und ungefähr wie lange aufgerufen wurden. "
  + "Achte darauf, dass du die Privatsphäre anderer Personen nicht verletzt. Hole die ausdrückliche Einwilligung aller Betroffenen ein, bevor du den Verlauf einschaltest.";
const VERLAUF_ZUSICHERUNG = "Ich stelle sicher, dass die Privatsphäre betroffener Personen geschützt ist, und beabsichtige keine heimliche Überwachung des Internetverlaufs Dritter.";

async function seiteVerlaufEinstellungen(ctx) {
  const e = await api("verlauf/einstellungen");
  // Einschalten geht nur mit der Zusicherung, und zwar jedes Mal neu; das prüft auch der Dienst.
  const zusicherung = h("input", { type: "checkbox", id: "verlauf-zusicherung" });
  const zusicherungZeile = h("label", { class: "regel-check" }, zusicherung, VERLAUF_ZUSICHERUNG);
  const schalter = h("button", { type: "button", id: "verlauf-schalter" });
  const zustandAn = h("div", { "aria-live": "polite" });
  const zeigeSchalter = () => {
    zustandAn.replaceChildren(pille(e.an ? ["An", "an"] : ["Aus", ""]));
    zusicherungZeile.hidden = e.an;
    if (e.an) zusicherung.checked = false;
    schalter.className = "btn" + (e.an ? "" : " btn-primary");
    schalter.textContent = e.an ? "Verlauf ausschalten" : "Verlauf einschalten";
    schalter.disabled = !e.an && !zusicherung.checked;
  };
  const frist = h("select", {}, e.fristen.map((m) => h("option", { value: String(m), text: m + " Monaten" })));
  frist.value = String(e.monate);
  const speichern = async (neu, text) => {
    try {
      Object.assign(e, await api("verlauf/einstellungen", neu));
      toast(text);
    } catch (err) {
      if (!(err instanceof AbgemeldetFehler)) toast(err.message);
    }
    frist.value = String(e.monate);
    stand.replaceChildren(verlaufStand(e.stand));
    void google.laden();
  };
  zusicherung.addEventListener("change", zeigeSchalter);
  schalter.addEventListener("click", async () => {
    await beschaeftigt(schalter, () => e.an ? speichern({ an: false }, "Der Verlauf ist aus.")
      : speichern({ an: true, zusicherung: zusicherung.checked }, "Der Verlauf ist an."));
    zeigeSchalter();
    if (!schalter.disabled) schalter.focus(); else zusicherung.focus();
  });
  zeigeSchalter();
  frist.addEventListener("change", () => {
    const monate = Number(frist.value);
    const text = "Löschen nach " + monate + " Monaten.";
    if (monate >= e.monate || !e.stand.tage) { void speichern({ monate }, text); return; }
    frist.value = String(e.monate);
    frage({
      titel: "Frist verkürzen?",
      text: "Einträge, die älter als " + monate + " Monate sind, löscht Riegel sofort.",
      knopf: "Verkürzen", gefahr: true,
      aktion: () => speichern({ monate }, text),
    });
  });
  const stand = h("div", {}, verlaufStand(e.stand));
  const google = googleKarte();
  ctx.fertig(
    seitenkopf({ titel: "Verlauf einstellen", text: "Aufzeichnen, automatisch löschen und Google.", zurueck: ["verlauf", "Verlauf"] }),
    karte("verlauf-aufzeichnen", "verlauf", "Aufzeichnen", "Gilt für alle deine Geräte. Gespeichert wird nur auf diesem Rechner.",
      { rechts: zustandAn },
      h("div", { class: "notice notice-warn" }, h("span", { text: VERLAUF_PRIVATSPHAERE })),
      zusicherungZeile,
      h("div", { class: "aktionen" }, schalter),
      feld("verlauf-frist", "Automatisch löschen nach", frist),
      stand,
      h("p", { class: "klein muted", text: "Riegel sieht nur Websites, keine einzelnen Seiten. Die Dauer ist geschätzt." })),
    google.karte,
    google.aktivKarte,
    verlaufLoeschenTafel());
  await google.laden();
}

// ---------- Google Drive: Riegel lädt den Verlauf hoch ----------

// Google leitet nach der Anmeldung mit ?state=…&code=… auf die Startseite zurück. Das wird hier
// sofort aus der Adresszeile genommen und nach dem Entsperren an Riegel weitergereicht.
const GOOGLE_RUECKKEHR = "riegel-google-rueckkehr";
const GOOGLE_ART = "riegel-google-art"; // welche Verbindung gerade bei Google angemeldet wird
(() => {
  const q = new URLSearchParams(location.search);
  if (!q.has("state") || !(q.has("code") || q.has("error"))) return;
  sessionStorage.setItem(GOOGLE_RUECKKEHR, JSON.stringify({ state: q.get("state"), code: q.get("code") || "", fehler: q.get("error") || "" }));
  history.replaceState(null, "", "/#/verlauf/einstellungen");
})();

function googleKarte() {
  const inhalt = h("div", { class: "stack" }, h("p", { class: "muted", text: "Wird geladen …" }));
  const karteEl = karte("google", "cloud", "Google Drive", "Riegel lädt den Verlauf alle 10 Minuten in einen Ordner deines Google Drive.", inhalt);
  const aktivInhalt = h("div", { class: "stack" }, h("p", { class: "muted", text: "Wird geladen …" }));
  const aktivKarte = karte("google-aktivitaeten", "suche", "Suchen und Chrome-Verlauf",
    "Riegel holt einmal am Tag deine Suchen bei Google und YouTube und die Seiten aus Chrome. Sie stehen dann im Verlauf und in der Datei in Google Drive.",
    aktivInhalt);
  let g = null;
  let zugangZeigen = false;

  const fehler = fehlerkasten();
  const aktivFehler = fehlerkasten();
  const melde = (err) => { if (!(err instanceof AbgemeldetFehler)) zeigeFehler(fehler, err.message); };
  const meldeAktiv = (err) => { if (!(err instanceof AbgemeldetFehler)) zeigeFehler(aktivFehler, err.message); };
  const neu = (daten, text) => { g = daten; zeigeFehler(fehler, ""); zeigeFehler(aktivFehler, ""); if (text) toast(text); zeige(); };

  function passwortZeile(id, knopfText, symbol, aktion, kasten = fehler, meldung = melde) {
    const pw = h("input", { type: "password", autocomplete: "current-password", placeholder: "Passwort", maxlength: 200 });
    const knopf = knopfMit(knopfText, symbol, { type: "submit", class: "btn" + (symbol === "x" ? "" : " btn-primary") });
    const form = h("form", { class: "feldzeile", novalidate: true }, feld(id, "Passwort", pw), knopf);
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      if (!pw.value) { zeigeFehler(kasten, "Bitte dein Passwort eingeben."); pw.focus(); return; }
      const passwort = pw.value;
      pw.value = "";
      await beschaeftigt(knopf, () => aktion(passwort).catch(meldung));
    });
    return form;
  }

  function zugangFormular() {
    const id = h("input", { autocomplete: "off", spellcheck: "false", placeholder: "…apps.googleusercontent.com", value: g.client_id || "" });
    const geheim = h("input", { type: "password", autocomplete: "off", spellcheck: "false", placeholder: "GOCSPX-…" });
    const knopf = knopfMit("Speichern", "check", { type: "submit", class: "btn btn-primary" });
    const form = h("form", { class: "feldzeile", novalidate: true },
      feld("google-client-id", "Client-ID", id), feld("google-client-secret", "Clientschlüssel", geheim), knopf);
    form.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      await beschaeftigt(knopf, async () => {
        try {
          zugangZeigen = false;
          neu(await api("google/zugang", { client_id: id.value, client_secret: geheim.value }), "Zugang gespeichert.");
        } catch (err) { zugangZeigen = true; melde(err); }
      });
    });
    const link = h("a", { href: "https://console.cloud.google.com/", target: "_blank", rel: "noopener noreferrer", text: "console.cloud.google.com" });
    return [
      h("p", { text: "Riegel braucht einmal einen eigenen Zugang bei Google. Er gehört nur dir." }),
      h("details", { class: "filter-section" }, h("summary", { text: "So bekommst du den Zugang (etwa 10 Minuten)" }),
        h("ol", { class: "unterwegs-schritte" },
          h("li", {}, link, " öffnen, mit deinem Google-Konto anmelden und ein neues Projekt „Riegel“ anlegen."),
          h("li", { text: "„Google Drive API“ suchen und aktivieren." }),
          h("li", { text: "„Google Auth Platform“ öffnen: App-Name „Riegel“ und deine E-Mail eintragen, Zielgruppe „Extern“." }),
          h("li", { text: "Unter „Zielgruppe“ auf „App veröffentlichen“ klicken. Sonst endet die Verbindung nach 7 Tagen. Geht das nicht, dich dort als Testnutzer eintragen; Riegel warnt dann, wenn du neu verbinden musst." }),
          h("li", { text: "Unter „Clients“ einen Client anlegen: Typ „Desktop-App“, Name „Riegel“." }),
          h("li", { text: "Client-ID und Clientschlüssel hier einfügen. Den Schlüssel zeigt Google nur einmal." }))),
      form,
      g.zugang ? h("div", { class: "aktionen" }, knopfMit("Abbrechen", "x", { class: "btn btn-small", onclick: () => { zugangZeigen = false; zeige(); } })) : null,
    ];
  }

  function nichtVerbunden() {
    const ordner = h("input", { value: g.ordner, maxlength: 80, autocomplete: "off" });
    const verbinden = passwortZeile("google-passwort", "Mit Google verbinden", "cloud", async (passwort) => {
      if (ordner.value.trim() !== g.ordner) g = await api("google/ordner", { ordner: ordner.value });
      const { url } = await api("google/verbinden", { passwort });
      sessionStorage.removeItem(GOOGLE_ART);
      location.assign(url);
    });
    return [
      feld("google-ordner", "Ordner in Google Drive", ordner, "Riegel legt ihn selbst an und sieht nur seine eigenen Dateien."),
      verbinden,
      h("p", { class: "klein muted", text: "Google fragt dann nach deinem Konto und der Erlaubnis für Google Drive." }),
      h("div", { class: "aktionen" }, knopfMit("Zugang ändern", "key", { class: "btn btn-small", onclick: () => { zugangZeigen = true; zeige(); } })),
    ];
  }

  function verbunden() {
    const ordnerWert = g.ordner_url
      ? h("a", { href: g.ordner_url, target: "_blank", rel: "noopener noreferrer", text: g.ordner })
      : g.ordner;
    const hochgeladen = g.laeuft ? "läuft gerade …"
      : g.dateien ? (g.zuletzt ? uhrzeit(g.zuletzt) + " · " : "") + zahl(g.dateien) + (g.dateien === 1 ? " Tag" : " Tage")
      : "noch nicht";
    const ordner = h("input", { value: g.ordner, maxlength: 80, autocomplete: "off" });
    const umbenennen = knopfMit("Umbenennen", "check", { type: "submit", class: "btn" });
    const ordnerForm = h("form", { class: "feldzeile", novalidate: true }, feld("google-ordner", "Ordner", ordner), umbenennen);
    ordnerForm.addEventListener("submit", async (ev) => {
      ev.preventDefault();
      await beschaeftigt(umbenennen, async () => {
        try { neu(await api("google/ordner", { ordner: ordner.value }), "Ordner umbenannt."); } catch (err) { melde(err); }
      });
    });
    const jetzt = knopfMit("Jetzt hochladen", "refresh", { class: "btn btn-small" });
    jetzt.addEventListener("click", () => beschaeftigt(jetzt, async () => {
      try {
        neu(await api("google/hochladen", {}), "Riegel lädt hoch.");
        setTimeout(() => { if (karteEl.isConnected) void laden(); }, 4000);
      } catch (err) { melde(err); }
    }));
    return [
      zustandsliste(
        ["Konto", [g.konto || "verbunden", g.fehler ? "warn" : "an"]],
        ["Ordner", ordnerWert],
        ["Hochgeladen", hochgeladen]),
      g.verlauf_an ? null : h("div", { class: "notice notice-warn", text: "Der Verlauf ist aus. Riegel lädt nichts Neues hoch." }),
      ordnerForm,
      h("div", { class: "aktionen" }, jetzt),
      passwortZeile("google-trennen-passwort", "Trennen", "x", async (passwort) => {
        neu(await api("google/trennen", { passwort }), "Google ist getrennt. Die Dateien bleiben in Google Drive.");
      }),
    ];
  }

  // ---------- Suchen und Chrome-Verlauf: zweite Verbindung (google_aktivitaet.go) ----------

  const AKTIV_NAMEN = { "myactivity.search": "Google-Suchen", "myactivity.youtube": "YouTube", "chrome.history": "Chrome-Verlauf" };

  function aktivEinrichten() {
    const link = h("a", { href: "https://console.cloud.google.com/apis/library/dataportability.googleapis.com", target: "_blank", rel: "noopener noreferrer", text: "Data Portability API" });
    return h("details", { class: "filter-section" }, h("summary", { text: "Einmal bei Google einrichten (etwa 5 Minuten)" }),
      h("ol", { class: "unterwegs-schritte" },
        h("li", {}, "In der Google Cloud Console im Projekt „Riegel“ die ", link, " aktivieren."),
        h("li", {}, "„Google Auth Platform“ › „Datenzugriff“ › „Bereiche hinzufügen“: ",
          h("code", { text: "dataportability.myactivity.search" }), ", ", h("code", { text: "dataportability.myactivity.youtube" }), " und ",
          h("code", { text: "dataportability.chrome.history" }), " eintragen und speichern."),
        h("li", { text: "In Chrome auf jedem Gerät mit deinem Google-Konto anmelden und die Synchronisierung einschalten, ohne eigene Passphrase." }),
        h("li", { text: "In deinem Google-Konto „Web- & App-Aktivitäten“ und den YouTube-Verlauf eingeschaltet lassen." }),
        h("li", { text: "Hier verbinden. Bei Google alle Häkchen setzen und, falls gefragt, „180 Tage“ wählen." })));
  }

  function aktivTeile() {
    const a = g.aktivitaeten || {};
    if (!g.zugang) return [h("p", { class: "muted", text: "Erst oben bei „Google Drive“ den Zugang eintragen. Beide nutzen denselben." })];
    if (!a.verbunden) {
      return [
        aktivEinrichten(),
        passwortZeile("google-aktiv-passwort", "Mit Google verbinden", "suche", async (passwort) => {
          const { url } = await api("google/verbinden", { passwort, art: "aktivitaeten" });
          sessionStorage.setItem(GOOGLE_ART, "aktivitaeten");
          location.assign(url);
        }, aktivFehler, meldeAktiv),
        h("p", { class: "klein muted", text: "Das ist eine zweite Anmeldung bei Google: Google erlaubt diese Daten nicht zusammen mit Google Drive." }),
      ];
    }
    const namen = (a.ressourcen || []).map((r) => AKTIV_NAMEN[r] || r).join(", ");
    const geholt = a.laeuft ? "läuft gerade …" : a.geholt ? "bis " + uhrzeit(a.geholt) : "noch nicht";
    return [
      zustandsliste(
        ["Zugriff", [namen || "verbunden", a.fehler ? "warn" : "an"]],
        a.bis ? ["Gilt bis", new Date(a.bis).toLocaleDateString("de-DE", { day: "numeric", month: "long", year: "numeric" })] : null,
        ["Geholt", geholt],
        a.zuletzt ? ["Zuletzt", uhrzeit(a.zuletzt) + " · " + zahl(a.neu || 0) + (a.neu === 1 ? " neuer Eintrag" : " neue Einträge")] : null),
      g.verlauf_an ? null : h("div", { class: "notice notice-warn", text: "Der Verlauf ist aus. Riegel holt nichts." }),
      a.verschluesselt ? h("div", { class: "notice notice-warn", text: "Dein Chrome-Verlauf ist mit einer eigenen Passphrase verschlüsselt. Google kann ihn nicht herausgeben." }) : null,
      a.einmalig ? h("div", { class: "notice notice-warn", text: "Google erlaubt nur einen Abruf. Für jeden Tag bitte trennen, neu verbinden und „180 Tage“ wählen." }) : null,
      h("p", { class: "klein muted", text: "Riegel holt einmal am Tag, meist nachts. Neues steht deshalb am nächsten Morgen im Verlauf." }),
      passwortZeile("google-aktiv-trennen-passwort", "Trennen", "x", async (passwort) => {
        neu(await api("google/aktivitaeten/trennen", { passwort }), "Getrennt. Was schon geholt ist, bleibt im Verlauf.");
      }, aktivFehler, meldeAktiv),
    ];
  }

  function zeige() {
    const teile = !g.zugang || zugangZeigen ? zugangFormular() : g.verbunden ? verbunden() : nichtVerbunden();
    if (g.fehler && !zugangZeigen) zeigeFehler(fehler, g.fehler);
    inhalt.replaceChildren(fehler, ...teile.filter(Boolean));
    const af = g.aktivitaeten && g.aktivitaeten.fehler;
    if (af) zeigeFehler(aktivFehler, af);
    aktivInhalt.replaceChildren(aktivFehler, ...aktivTeile().filter(Boolean));
  }

  async function laden() {
    try {
      const roh = sessionStorage.getItem(GOOGLE_RUECKKEHR);
      if (roh) {
        sessionStorage.removeItem(GOOGLE_RUECKKEHR);
        const aktiv = sessionStorage.getItem(GOOGLE_ART) === "aktivitaeten";
        sessionStorage.removeItem(GOOGLE_ART);
        try {
          g = await api("google/rueckruf", JSON.parse(roh));
          toast(aktiv ? "Verbunden. Riegel holt jetzt deine Suchen und den Chrome-Verlauf." : "Riegel ist mit Google verbunden.");
          if (aktiv) setTimeout(() => aktivKarte.scrollIntoView({ block: "start" }), 0);
        } catch (err) {
          g = await api("google");
          zeige();
          (aktiv ? meldeAktiv : melde)(err);
          return;
        }
      } else {
        g = await api("google");
      }
      zeige();
    } catch (err) {
      melde(err);
      inhalt.replaceChildren(fehler);
      aktivInhalt.replaceChildren();
    }
  }

  return { karte: karteEl, aktivKarte, laden };
}

function verlaufStand(s) {
  const groesse = s.bytes < 1024 * 1024 ? Math.max(1, Math.round(s.bytes / 1024)) + " KB"
    : (s.bytes / 1024 / 1024).toLocaleString("de-DE", { maximumFractionDigits: 1 }) + " MB";
  return zustandsliste(
    ["Gespeichert", s.tage ? zahl(s.tage) + (s.tage === 1 ? " Tag" : " Tage") + " · " + groesse : "Noch nichts"],
    s.aeltester ? ["Ältester Tag", new Date(s.aeltester + "T12:00:00").toLocaleDateString("de-DE")] : null);
}
