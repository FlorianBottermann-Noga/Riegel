"use strict";

/*
 * Einstellungen › Sicherung und Umzug: alle Daten als eine verschlüsselte Datei herunterladen und
 * auf einem anderen oder neu eingerichteten Rechner wieder hochladen. Auf einem frischen Rechner
 * steht das Hochladen schon neben dem Einrichtungsschlüssel.
 */

const SICHERUNG_MAX = 64 * 1024 * 1024; // wie maxSicherung im Dienst

const passwortEingabe = () => h("input", { type: "password", autocomplete: "current-password", maxlength: 200, required: true });

async function sicherungHolen(passwort) {
  let antwort;
  try {
    antwort = await fetch("/api/sicherung", {
      method: "POST", cache: "no-store", headers: { "Content-Type": "application/json", "X-SAInfra": "1" },
      body: JSON.stringify({ passwort }),
    });
  } catch {
    throw new Error("Der Webfilter ist nicht erreichbar.");
  }
  if (!antwort.ok) {
    const j = await antwort.json().catch(() => ({}));
    if (antwort.status === 401) { abgemeldet(); throw new AbgemeldetFehler(j.fehler); }
    throw new Error(j.fehler || "Fehler " + antwort.status);
  }
  const name = /filename="([^"]+)"/.exec(antwort.headers.get("Content-Disposition") || "");
  return { blob: await antwort.blob(), name: name ? name[1] : "Riegel-Sicherung.riegel" };
}

function herunterladenFormular() {
  const passwort = passwortEingabe();
  const warnung = h("p", { class: "meldung", role: "alert" });
  const knopf = h("button", { type: "submit", class: "btn btn-primary" }, ikon("download"), h("span", { text: "Herunterladen" }));
  const form = h("form", { class: "stack", novalidate: true }, feldzeile(feld("sicherung-passwort", "Passwort", passwort), knopf), warnung);
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    meldung(warnung, "");
    if (!passwort.value) { meldung(warnung, "Bitte dein Passwort eingeben."); return passwort.focus(); }
    await beschaeftigt(knopf, async () => {
      try {
        const { blob, name } = await sicherungHolen(passwort.value);
        const a = h("a", { href: URL.createObjectURL(blob), download: name });
        document.body.append(a);
        a.click(); a.remove();
        setTimeout(() => URL.revokeObjectURL(a.href), 60000);
        toast("Die Sicherung liegt bei deinen Downloads.");
      } catch (err) {
        if (!(err instanceof AbgemeldetFehler)) meldung(warnung, err.message);
      }
      passwort.value = "";
    });
  });
  return form;
}

/** Dateiinhalt als Base64. */
function dateiLesen(datei) {
  return new Promise((fertig, fehler) => {
    const leser = new FileReader();
    leser.onload = () => fertig(String(leser.result).replace(/^[^,]*,/, ""));
    leser.onerror = () => fehler(new Error("Die Datei lässt sich nicht lesen."));
    leser.readAsDataURL(datei);
  });
}

/** Formular zum Hochladen. Ist Riegel schon eingerichtet, fragt es auch nach dessen Einrichtungsschlüssel. */
function uebernehmenFormular({ mitSchluessel, klasse = "stack" }) {
  const datei = h("input", { type: "file", accept: ".riegel", required: true });
  const passwort = passwortEingabe();
  const schluessel = mitSchluessel ? schluesselEingabe({ maxlength: 40 }) : null;
  const warnung = h("p", { class: "meldung", role: "alert" });
  const knopf = h("button", { type: "submit", class: "btn btn-primary", text: "Übernehmen" });
  const form = h("form", { class: klasse, novalidate: true },
    feld("uebernehmen-datei", "Sicherung", datei),
    schluessel ? feld("uebernehmen-schluessel", "Einrichtungsschlüssel dieses Rechners", schluessel) : null,
    feldzeile(feld("uebernehmen-passwort", "Passwort der Sicherung", passwort), knopf),
    h("p", { class: "klein", text: "Das ist dein Riegel-Passwort von dem Tag, an dem du die Datei heruntergeladen hast." }),
    warnung);
  const senden = () => beschaeftigt(knopf, async () => {
    // Die laufende Prüfung des Zugangs hielte den Neustart sonst für eine Störung.
    appAnfrage = true;
    try {
      await api("sicherung/uebernehmen", {
        datei: await dateiLesen(datei.files[0]), passwort: passwort.value, schluessel: schluessel ? schluessel.value : "",
      });
      passwort.value = "";
      if (schluessel) schluessel.value = "";
      await sicherungNeustart();
    } catch (err) {
      appAnfrage = false;
      if (!(err instanceof AbgemeldetFehler)) meldung(warnung, err.message);
    }
  });
  form.addEventListener("submit", (event) => {
    event.preventDefault();
    meldung(warnung, "");
    const gewaehlt = datei.files[0];
    if (!gewaehlt) { meldung(warnung, "Bitte die Datei auswählen."); return datei.focus(); }
    if (gewaehlt.size > SICHERUNG_MAX) return meldung(warnung, "Die Datei ist zu groß für eine Sicherung von Riegel.");
    if (schluessel && !schluessel.value.trim()) { meldung(warnung, "Bitte den Einrichtungsschlüssel eingeben."); return schluessel.focus(); }
    if (!passwort.value) { meldung(warnung, "Bitte das Passwort der Sicherung eingeben."); return passwort.focus(); }
    if (!mitSchluessel) return void senden();
    frage({
      titel: "Sicherung übernehmen?",
      text: "Sperrliste, Passwort, Geräte, Einstellungen und Verlauf auf diesem Rechner werden ersetzt.",
      knopf: "Übernehmen", gefahr: true, aktion: async () => { void senden(); },
    });
  });
  return form;
}

/** Riegel startet mit den neuen Daten. Warten, bis es wieder antwortet. */
async function sicherungNeustart() {
  zustand.shell = false;
  clearTimeout(zustand.statusTimer);
  ++zustand.seitenNr;
  filterPrivatSperren(false);
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  const kopf = (text) => h("div", { class: "auth-head" }, h("div", { class: "auth-brand" }, marke()), h("h1", { class: "visually-hidden", text: "Riegel" }),
    h("p", { class: "auth-claim", role: "status", text }));
  const oeffnen = () => { appTeilen(); location.hash = "#/webfilter"; appNeuLaden(); };
  authAnsicht(kopf("Riegel startet mit deinen Daten neu. Das dauert einige Sekunden …"));
  const warte = (ms) => new Promise((r) => setTimeout(r, ms));
  await warte(1500);
  for (const ende = Date.now() + 120000; Date.now() < ende; await warte(1000)) {
    try {
      if (!(await fetch("/api/start", { cache: "no-store", signal: AbortSignal.timeout(5000) })).ok) continue;
    } catch { continue; }
    authAnsicht(kopf("Alles ist wieder da."),
      h("ul", { class: "auth-points" },
        h("li", {}, h("strong", { text: "Router prüfen." }), " Die Portfreigaben (443, für Android auch 853) müssen auf diesen Rechner zeigen."),
        h("li", {}, h("strong", { text: "Geräte" }), " musst du nicht neu einrichten."),
        h("li", {}, h("strong", { text: "Nur einmal betreiben." }), " Läuft Riegel noch auf dem alten Rechner, entferne es dort.")),
      h("button", { type: "button", class: "btn btn-primary", text: "Riegel öffnen", onclick: oeffnen }));
    return;
  }
  authAnsicht(kopf("Riegel meldet sich nicht. Starte den Rechner neu und öffne Riegel dann wieder."),
    h("button", { type: "button", class: "btn btn-primary", text: "Erneut prüfen", onclick: oeffnen }));
}

/** Auf einem frischen Rechner: statt der Einrichtung eine Sicherung übernehmen. */
function sicherungStattEinrichtung() {
  authAnsicht(h("div", { class: "auth-head" }, h("div", { class: "auth-brand" }, marke()), h("h1", { class: "visually-hidden", text: "Riegel" }),
    h("p", { class: "auth-claim", text: "Lade die Datei hoch, die du auf dem alten Rechner heruntergeladen hast." })),
  uebernehmenFormular({ mitSchluessel: false, klasse: "auth-form stack" }),
  h("button", { type: "button", class: "link-knopf", text: "Ohne Sicherung einrichten", onclick: start }));
  $("uebernehmen-datei").focus();
}

async function seiteSicherung(ctx) {
  const konto = await api("konto");
  ctx.fertig(
    karte("sicherung-holen", "download", "Sicherung herunterladen",
      "Eine Datei mit Sperrliste, Passwort, Einrichtungsschlüssel, Geräten, Einstellungen und Verlauf.",
      konto.passwort_festgelegt ? herunterladenFormular()
        : h("p", { class: "notice" }, "Riegel verschlüsselt die Datei mit deinem Passwort. Dafür erst ein ",
          h("a", { href: "#/einstellungen/passwort", text: "Passwort festlegen" }), "."),
      h("p", { class: "klein", text: "Die Datei ist mit deinem Passwort verschlüsselt. Ohne das Passwort hilft sie niemandem, auch dir nicht. Bewahre sie nicht nur auf diesem Rechner auf." })),
    karte("sicherung-uebernehmen", "refresh", "Sicherung übernehmen",
      "Ersetzt alle Daten auf diesem Rechner. Deine Geräte musst du danach nicht neu einrichten.",
      uebernehmenFormular({ mitSchluessel: true })));
}
