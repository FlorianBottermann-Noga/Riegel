"use strict";

// A separate, short-lived capability for this page; no cookie/localStorage/sessionStorage persistence.
let filterAnsichtToken = "", filterAnsichtTimer, filterAnsichtBis = 0, filterGeneration = 0;
class PrivatGesperrtFehler extends Error {}
function filterAnsichtOffen() { return !!filterAnsichtToken; }
function filterAnsichtKopf() { return filterAnsichtToken ? { "X-SAInfra-Ansicht": filterAnsichtToken } : {}; }

function filterFreigabeWiderrufen(token) {
  if (!token) return;
  fetch("/api/filteransicht/sperren", {
    method: "POST", headers: { "Content-Type": "application/json", "X-SAInfra": "1", "X-SAInfra-Ansicht": token },
    body: "{}", keepalive: true,
  }).catch(() => {});
}

function filterPrivatSperren(erneuern = true) {
  ++filterGeneration; // Also invalidate an inline password request still in flight.
  const eingabe = document.getElementById("filter-passwort");
  if (eingabe) eingabe.value = "";
  if (!filterAnsichtToken) return;
  const token = filterAnsichtToken;
  filterAnsichtToken = "";
  filterAnsichtBis = 0;
  clearTimeout(filterAnsichtTimer);
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  zustand.frageAktion = null;
  zustand.schluesselAktion = null;
  const toast = document.getElementById("toast");
  if (toast) { toast.textContent = ""; toast.classList.remove("zeigen"); }
  for (const id of ["d-f-text", "d-e-unter"]) {
    const element = document.getElementById(id);
    if (element) element.textContent = "";
  }
  if (erneuern !== false && zustand.shell && document.getElementById("seite")) privatesNeuZeichnen();
  filterFreigabeWiderrufen(token);
}

function filterAntwortPruefen(antwort, daten, token) {
  if (token && token !== filterAnsichtToken) throw new PrivatGesperrtFehler("Die geschützte Ansicht wurde geschlossen.");
  if (antwort.status === 403 && daten.code === "privat_gesperrt") {
    filterPrivatSperren();
    throw new PrivatGesperrtFehler(daten.fehler);
  }
}

// Sperrliste und Verlauf teilen sich dieselbe kurze Freigabe des Dienstes.
function filterPasswortFormular(form, input, error, button, freigegeben) {
  form.addEventListener("submit", async event => {
    event.preventDefault();
    if (button.disabled) return;
    if (!input.value) { error.textContent = "Bitte dein Passwort eingeben."; input.focus(); return; }
    const generation = ++filterGeneration;
    const password = input.value;
    input.value = "";
    button.disabled = true;
    error.textContent = "";
    try {
      const response = await fetch("/api/filteransicht/oeffnen", {
        method: "POST", headers: { "Content-Type": "application/json", "X-SAInfra": "1" },
        body: JSON.stringify({ passwort: password }),
      });
      const data = await response.json();
      if (generation !== filterGeneration || !form.isConnected || (form.closest("dialog") && !form.closest("dialog").open) || document.hidden) {
        if (response.ok) filterFreigabeWiderrufen(data.token);
        return;
      }
      if (response.status === 401) { abgemeldet(); throw new AbgemeldetFehler(); }
      if (!response.ok) throw new Error(data.fehler || "Die Liste konnte nicht geöffnet werden.");
      const bis = Math.min(Date.parse(data.bis), Date.now() + 5 * 60 * 1000);
      if (!Number.isFinite(bis) || bis <= Date.now()) {
        filterFreigabeWiderrufen(data.token);
        throw new Error("Die Freigabe ist abgelaufen. Gib dein Passwort erneut ein.");
      }
      filterAnsichtToken = data.token;
      filterAnsichtBis = bis;
      clearTimeout(filterAnsichtTimer);
      filterAnsichtTimer = setTimeout(filterPrivatSperren, bis - Date.now());
      await freigegeben();
    } catch (err) {
      if (form.isConnected && generation === filterGeneration) { error.textContent = err.message; input.focus(); }
    } finally { button.disabled = false; }
  });
}

/** Tafel mit Passwortfeld vor geschützten Inhalten: die Sperrliste oder der Verlauf. */
function filterSperrKarte(danach = zeigeSeite, { titel = "Sperrliste", knopf = "Liste anzeigen", symbol = "lock" } = {}) {
  if (!zustand.passwortFestgelegt) return h("section", { class: "tafel filter-locked", "aria-labelledby": "wf-list-title" },
    tafelKopf("wf-list-title", symbol, titel, "Erst ein Passwort festlegen."),
    h("div", { class: "aktionen" }, knopfMit("Passwort festlegen", "passwort", { href: "#/einstellungen/passwort" })));
  const input = h("input", { id: "filter-passwort", type: "password", autocomplete: "current-password",
    placeholder: "Passwort", "aria-label": "Passwort", "aria-describedby": "wf-passwort-hinweis", maxlength: 200, required: true });
  const button = knopfMit(knopf, "eye", { type: "submit" });
  const error = h("p", { class: "meldung", role: "alert" });
  const form = h("form", { class: "wf-password-form", novalidate: true }, h("div", { class: "wf-password-row" }, input, button), error);
  filterPasswortFormular(form, input, error, button, danach);
  const kopf = tafelKopf("wf-list-title", symbol, titel, "Mit deinem Passwort fünf Minuten sichtbar.");
  kopf.querySelector("p").id = "wf-passwort-hinweis";
  return h("section", { class: "tafel filter-locked", "aria-labelledby": "wf-list-title" }, kopf, form);
}

window.addEventListener("blur", () => filterPrivatSperren());
window.addEventListener("pagehide", filterPrivatSperren);
window.addEventListener("focus", () => { if (filterAnsichtToken && Date.now() >= filterAnsichtBis) filterPrivatSperren(); });
document.addEventListener("visibilitychange", () => { if (document.hidden) filterPrivatSperren(); });
