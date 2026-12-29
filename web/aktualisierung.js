"use strict";

/*
 * Einstellungen › Aktualisieren: Ein Klick fragt GitHub nach der neuesten Version. Gibt es eine,
 * installiert Riegel sie nach einer Rückfrage selbst. Ohne den Klick fragt Riegel nie nach.
 */

const NEUERUNGEN = "https://github.com/FlorianBottermann-Noga/Riegel/blob/main/NEUERUNGEN.md";
const UPDATE_GESCHEITERT = "Die Aktualisierung ist nicht gelungen. Die bisherige Version läuft weiter.";

async function seiteAktualisieren(ctx) {
  const stand = await api("aktualisierung");
  const warnung = h("p", { class: "meldung", role: "alert" });
  const antwort = h("p", { class: "meldung gut", role: "status" });
  const knopf = h("button", { type: "button", id: "aktualisieren", class: "btn btn-primary" }, ikon("refresh"), h("span", { text: "Jetzt aktualisieren" }));
  meldung(warnung, stand.fehler);
  knopf.addEventListener("click", () => beschaeftigt(knopf, async () => {
    meldung(warnung, ""); meldung(antwort, "", true);
    try {
      const s = await api("aktualisierung/suchen", {});
      if (!s.neuer) { meldung(antwort, "Riegel ist auf dem neuesten Stand.", true); return; }
      frage({
        titel: "Auf Riegel " + s.neueste + " aktualisieren?",
        text: "Riegel sichert den bisherigen Stand und startet neu. Das dauert ein bis zwei Minuten. So lange laden eingerichtete Geräte keine Seiten.",
        knopf: "Aktualisieren",
        aktion: async () => {
          await api("aktualisierung/starten", {});
          void aktualisierungVerfolgen(stand.version, s.neueste);
        },
      });
    } catch (err) {
      if (!(err instanceof AbgemeldetFehler)) meldung(warnung, err.message);
    }
  }));
  ctx.fertig(filterDetailKarte("aktualisieren", null,
    h("dl", { class: "angaben" }, h("dt", { text: "Installiert" }), h("dd", { text: "Riegel " + stand.version })),
    stand.moeglich ? h("div", { class: "aktionen" }, knopf)
      : h("p", { class: "notice" }, h("span", {}, "Hier geht das nur mit dem Installationsbefehl. Er steht in der ",
        h("a", { href: "https://github.com/FlorianBottermann-Noga/Riegel#installieren", target: "_blank", rel: "noopener noreferrer", text: "Anleitung" }), ".")),
    antwort, warnung,
    h("p", { class: "klein" }, "Beim Klick fragt Riegel GitHub nach der neuesten Version. Von selbst sucht es nie. ",
      h("a", { href: NEUERUNGEN, target: "_blank", rel: "noopener noreferrer", text: "Was ist neu?" }))));
}

/** Zeigt den Fortschritt, bis die neue Version antwortet oder der Dienst einen Fehler meldet. */
async function aktualisierungVerfolgen(alt, neu) {
  appAnfrage = true; // Die laufende Prüfung des Zugangs hielte den Neustart sonst für eine Störung.
  zustand.shell = false;
  clearTimeout(zustand.statusTimer);
  ++zustand.seitenNr;
  filterPrivatSperren(false);
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  const zeige = (text, ...mehr) => authAnsicht(h("div", { class: "auth-head" }, h("div", { class: "auth-brand" }, marke()),
    h("h1", { class: "visually-hidden", text: "Riegel" }), h("p", { class: "auth-claim", role: "status", text })), ...mehr);
  const oeffnen = (ziel) => () => { appTeilen(); location.hash = "#/" + ziel; appNeuLaden(); };
  const weiter = (text, ziel) => h("button", { type: "button", class: "btn btn-primary", text, onclick: oeffnen(ziel) });
  const gescheitert = (text) => zeige(text, weiter("Zurück zu Riegel", "einstellungen/aktualisieren"));
  zeige("Riegel " + neu + " wird geladen und installiert. Lass dieses Fenster offen.");
  const hole = async (pfad) => {
    try {
      const r = await fetch("/api/" + pfad, { cache: "no-store", signal: AbortSignal.timeout(5000) });
      return { da: true, daten: r.ok ? await r.json() : null };
    } catch { return { da: false, daten: null }; }
  };
  let wieder = 0, weg = false; // wieder: seit wann die alte Version nach einer Pause zurück ist
  for (const ende = Date.now() + 15 * 60000; Date.now() < ende; await new Promise((f) => setTimeout(f, 1000))) {
    const start = await hole("start");
    if (!start.da) { weg = true; wieder = 0; continue; }
    if (start.daten && start.daten.version !== alt) {
      zeige("Fertig. Riegel " + start.daten.version + " läuft.", weiter("Riegel öffnen", "webfilter"));
      return;
    }
    const stand = (await hole("aktualisierung")).daten;
    if (stand?.fehler) return gescheitert(stand.fehler);
    // Mit gesperrter App sagt der Dienst den Grund erst nach dem Entsperren.
    if (weg) { wieder ||= Date.now(); if (Date.now() - wieder > 60000) return gescheitert(UPDATE_GESCHEITERT); }
  }
  gescheitert("Riegel meldet kein Ergebnis. Öffne Riegel und sieh nach, welche Version läuft.");
}
