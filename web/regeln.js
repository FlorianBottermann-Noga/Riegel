"use strict";

/** Zustand des Filters in einem Wort und einer Farbe: aktiv, pausiert, aus oder wartet. */
function filterZustand(status) {
  if (!status) return { art: "wartet", text: "Wird geprüft" };
  if (status.dns?.aktiv === false) return { art: "aus", text: "Filter aus" };
  if (status.pause?.aktiv) return { art: "pausiert", text: "Pausiert bis " + uhrzeit(status.pause.bis) };
  return { art: "aktiv", text: "Schutz aktiv" };
}


function regelID() {
  return Array.from(crypto.getRandomValues(new Uint8Array(16)), x => x.toString(16).padStart(2, "0")).join("");
}

async function regelAPI(path, data, method = "POST", signal) {
  const ansichtToken = filterAnsichtToken;
  let response, result = {};
  try {
    response = await fetch("/api/v2/" + path, {
      method, signal,
      headers: { "Content-Type": "application/json", "X-SAInfra": "1", ...filterAnsichtKopf() },
      body: data === undefined ? undefined : JSON.stringify(data),
    });
  } catch (err) {
    if (err.name === "AbortError") throw err;
    throw new Error("Der Webfilter ist nicht erreichbar.");
  }
  try { result = await response.json(); } catch { /* leer */ }
  filterAntwortPruefen(response, result, ansichtToken);
  if (response.status === 401) { abgemeldet(); throw new AbgemeldetFehler(); }
  if (!response.ok) {
    const error = new Error(result.fehler || "Anfrage fehlgeschlagen.");
    error.status = response.status;
    throw error;
  }
  return result;
}

function regelDialog(title, ...content) {
  const dialog = h("dialog", { class: "sheet regel-dialog", "aria-label": title });
  const close = h("button", { type: "button", class: "sheet-close", "aria-label": "Schließen", onclick: () => dialog.close() }, ikon("x"));
  dialog.append(h("div", { class: "sheet-head" }, h("h2", { class: "sheet-title", text: title }), close), h("div", { class: "sheet-body stack" }, content));
  dialog.addEventListener("close", () => dialog.remove(), { once: true });
  document.body.append(dialog);
  dialog.showModal();
  return dialog;
}

function schutzAuswahl(value = "normal") {
  return h("select", { "aria-label": "Schutzart" },
    new Option("Normal", "normal", false, value === "normal"),
    new Option("Erweitert (Aufheben nur mit Einrichtungsschlüssel)", "key", false, value === "key"));
}

// A pasted link is a website by default. An exact URL is an explicit advanced choice.
function websiteHost(eingabe) {
  const value = eingabe.trim();
  if (!value) return "";
  if (/[\u0000-\u001f\u007f]/.test(eingabe)) throw new Error("Bitte eine Adresse ohne Steuerzeichen eingeben.");
  let url;
  try { url = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(value) ? value : "https://" + value); }
  catch { throw new Error("Bitte eine Website wie example.com oder einen vollständigen Link eingeben."); }
  if (!["http:", "https:"].includes(url.protocol) || url.username || url.password) throw new Error("Bitte einen HTTP- oder HTTPS-Link ohne Zugangsdaten eingeben.");
  return url.hostname;
}

function regelFormular({ initial = "", regel = null, fertig }) {
  const draftKey = "sainfra.website.entwurf";
  let draft = null;
  if (!regel && !initial) {
    try { draft = JSON.parse(sessionStorage.getItem(draftKey)); initial = draft?.wert || ""; } catch { /* optional */ }
  }
  const merkeEntwurf = () => {
    if (regel) return;
    try {
      const candidate = new URL(/^[a-z][a-z0-9+.-]*:\/\//i.test(input.value) ? input.value : "https://" + input.value);
      if (candidate.username || candidate.password) { sessionStorage.removeItem(draftKey); return; }
    } catch { /* unfinished website draft */ }
    try { sessionStorage.setItem(draftKey, JSON.stringify({ wert: input.value, art: typ.value, subdomains: sub.checked, unterpfade: pfade.checked, aktiv: aktiv.checked, kurz: kurz.value })); } catch { /* optional */ }
  };
  const input = h("input", { type: "text", id: "website-" + regelID(), inputmode: "url", value: regel ? regel.wert : initial, autocomplete: "off", spellcheck: "false",
    placeholder: "z. B. instagram.com", "aria-label": "Website oder Link" });
  const typ = h("select", {},
    new Option("Ganze Website", "domain"), new Option("Nur diese Adresse (mit Browser-Erweiterung)", "url"));
  typ.value = regel ? regel.art : "domain";
  // Neue Sperren gelten für die ganze Website samt www und allen anderen Subdomains.
  const sub = h("input", { type: "checkbox", checked: regel ? regel.subdomains : draft?.subdomains !== false });
  const pfade = h("input", { type: "checkbox", checked: regel ? regel.pfad_modus === "unterpfade" : draft?.unterpfade });
  if (draft?.art) typ.value = draft.art;
  const aktiv = h("input", { type: "checkbox", checked: regel ? regel.aktiv : draft?.aktiv !== false });
  // „Kurz erlauben“: so viele Minuten am Tag lässt sich die Sperre öffnen, etwa für eine Anmeldung.
  const kurz = h("select", { "aria-label": "Kurz erlauben" },
    ...[0, 5, 10, 15, 30, 60].map(m => new Option(m ? m + " Minuten am Tag" : "Nein", String(m))));
  kurz.value = String(regel ? regel.kurz_minuten || 0 : Number(draft?.kurz) || 0);
  const kurzFeld = h("label", { class: "field" }, "Kurz erlauben", kurz);
  // Bearbeiten: Kästchen für den Schutz. Neu: „Erweiterte Sperre“ im Menü des Knopfs „Website sperren“.
  const schutz = regel ? h("input", { type: "checkbox", checked: regel.schutz === "key" }) : null;
  let erweitertGewaehlt = false;
  const statusID = "ziel-pruefung-" + regelID();
  input.setAttribute("aria-describedby", statusID);
  const status = h("div", { id: statusID, class: "regel-vorschau wf-preview", role: "status", "aria-live": "polite" });
  const error = h("p", { class: "meldung", role: "alert" });
  const save = h("button", { type: "submit", class: "btn btn-primary" + (regel ? "" : " split-haupt"), text: regel ? "Speichern" : "Website sperren", disabled: true });
  const menue = regel ? null : sperrMenue(() => { erweitertGewaehlt = true; form.requestSubmit(); });
  const sperrbar = (an) => { save.disabled = !an; menue?.sperrbar(an); };
  const pathLabel = h("label", { class: "regel-check" }, pfade, " Mit Unterseiten dieser Adresse");
  let sequence = 0, controller, timer, preview = null;
  // Eine einzelne Adresse braucht ein Schema; ohne Angabe gilt https.
  const mitSchema = (v) => (!v.trim() || /^[a-z][a-z0-9+.-]*:\/\//i.test(v.trim()) ? v.trim() : "https://" + v.trim());
  const ziel = () => {
    const z = { ziel_typ: typ.value, wert: typ.value === "domain" ? websiteHost(input.value) : mitSchema(input.value), subdomains: sub.checked };
    if (typ.value === "url") { z.pfad_modus = pfade.checked ? "unterpfade" : "exakt"; z.query_modus = "exakt"; }
    return z;
  };
  async function pruefe() {
    clearTimeout(timer);
    const current = ++sequence;
    if (controller) controller.abort();
    controller = new AbortController();
    preview = null; sperrbar(false); hinweise.replaceChildren();
    pathLabel.hidden = typ.value !== "url";
    kurzFeld.hidden = typ.value === "url";
    input.removeAttribute("aria-invalid");
    if (!input.value.trim()) { status.textContent = "Website oder Link eingeben."; return null; }
    status.textContent = "Wird geprüft …";
    try {
      const p = await regelAPI("ziele/pruefen", ziel(), "POST", controller.signal);
      if (current !== sequence) return null;
      preview = p;
      const host = h("strong", { text: p.ziel.wert });
      if (!aktiv.checked) status.replaceChildren("Wird inaktiv gespeichert: ", host, ".");
      else if (typ.value === "url") status.replaceChildren("Sperrt ", host,
        p.ziel.pfad_modus === "unterpfade" ? " mit Unterseiten, nur im Browser mit Erweiterung." : ", nur im Browser mit Erweiterung.");
      else status.replaceChildren("Sperrt ", p.ziel.subdomains ? "" : "nur genau ", host,
        p.ziel.subdomains ? " mit allen Subdomains." : " (ohne Subdomains).",
        Number(kurz.value) ? " Kurz erlauben: " + kurz.value + " Minuten am Tag." : "");
      hinweise.replaceChildren(...(p.warnungen || []).map(text => h("p", { text })));
      const ursachen = p.entscheidung?.treffende_regeln || [];
      if (filterAnsichtOffen() && ursachen.length) hinweise.append(h("p", { text: "Weitere Sperren: " + ursachen.map(x => x.name).join(", ") }));
      const erlaubt = p.entscheidung?.erlaubnis;
      if (erlaubt) hinweise.append(h("p", { class: "wf-key-hint", text: "Steht in „Immer erlauben“ (" + (erlaubt.subdomains ? "*." : "") + erlaubt.wert + "). Dort wirkt die Sperre erst, wenn du den Eintrag entfernst." }));
      sperrbar(true);
      return p;
    } catch (err) {
      if (err.name === "AbortError" || current !== sequence) return null;
      input.setAttribute("aria-invalid", "true");
      status.textContent = err.message;
      return null;
    }
  }
  function planen() {
    merkeEntwurf();
    if (!input.value.trim()) status.textContent = "Website oder Link eingeben.";
    ++sequence;
    if (controller) controller.abort();
    clearTimeout(timer);
    preview = null; sperrbar(false);
    timer = setTimeout(pruefe, 350);
  }
  input.addEventListener("input", planen);
  // Enter sperrt auch in der kurzen Prüfpause nach dem Tippen, in der der Knopf noch aus ist.
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); form.requestSubmit(); }
  });
  for (const element of [typ, sub, pfade, aktiv, kurz]) element.addEventListener("change", planen);
  const hinweise = h("div", { class: "filter-help" });
  // Beim Bearbeiten sind die Optionen gleich offen, auch „Kurz erlauben“.
  const umfang = h("div", { class: "wf-options stack", id: "umfang-" + regelID(), hidden: !regel },
    h("label", { class: "field" }, "Was sperren?", typ),
    h("label", { class: "regel-check" }, sub, "Mit allen Subdomains"), pathLabel, kurzFeld,
    h("label", { class: "regel-check" }, aktiv, "Aktiv"), hinweise);
  const options = knopfMit("Optionen", "sliders", { class: "btn btn-quiet btn-small wf-optionen",
    "aria-controls": umfang.id, "aria-expanded": String(!umfang.hidden) });
  options.addEventListener("click", () => {
    umfang.hidden = !umfang.hidden;
    options.setAttribute("aria-expanded", String(!umfang.hidden));
    if (!umfang.hidden) typ.focus();
  });
  const keyHint = regel ? h("p", { class: "wf-key-hint", hidden: !schutz.checked,
    text: "Aufheben nur mit dem Einrichtungsschlüssel." }) : null;
  schutz?.addEventListener("change", () => { keyHint.hidden = !schutz.checked; });
  const form = h("form", { class: "wf-rule-form", novalidate: true },
    regel ? h("label", { class: "wf-input-title", for: input.id, text: "Website oder Link" }) : null,
    h("div", { class: "wf-url-row" }, h("div", { class: "wf-input-wrap" }, input),
      menue ? h("div", { class: "split" }, save, menue.knopf, menue.liste) : save),
    h("div", { class: "wf-status-zeile" }, status, regel ? null : options),
    error, regel ? h("label", { class: "wf-protection" }, schutz, "Erweiterte Sperre") : null, keyHint, umfang);
  let speichert = false;
  form.addEventListener("submit", async event => {
    event.preventDefault(); meldung(error, "");
    if (speichert) return;
    const erweitert = regel ? schutz.checked : erweitertGewaehlt;
    erweitertGewaehlt = false;
    menue?.schliessen();
    const p = await pruefe(); // Enter uses the same current validation.
    if (!p) return;
    const body = { ...p.ziel, erwarteter_stand: p.stand, vorschau_hash: p.vorschau_hash,
      schutz: erweitert ? "key" : "normal", aktiv: aktiv.checked, bestaetigt: erweitert,
      kurz_minuten: typ.value === "domain" ? Number(kurz.value) : 0, idempotenz: regel ? "" : regelID() };
    const entwurf = () => JSON.stringify([ziel(), aktiv.checked, kurz.value]);
    const submitted = entwurf();
    const run = async (schluessel = "") => {
      try {
        const result = await regelAPI(regel ? "regeln/" + regel.id : "regeln", { ...body, schluessel }, regel ? "PATCH" : "POST");
        if (entwurf() === submitted) {
          const inaktiv = !aktiv.checked;
          input.value = "";
          if (!regel) {
            // Die nächste Sperre beginnt wieder mit den üblichen Einstellungen.
            typ.value = "domain"; sub.checked = aktiv.checked = true; pfade.checked = false; kurz.value = "0";
            pathLabel.hidden = true; kurzFeld.hidden = false;
            try { sessionStorage.removeItem(draftKey); } catch { /* optional */ }
          }
          preview = null; sperrbar(false); hinweise.replaceChildren();
          status.textContent = inaktiv ? "Gespeichert, aber inaktiv." : "Gesperrt.";
        } else {
          await pruefe(); // A new draft typed during the request belongs to the next rule.
        }
        await fertig(result);
      } catch (err) { meldung(error, err.message); throw err; }
    };
    if (regel && regel.schutz === "key") {
      frageSchluessel({ titel: "Erweiterte Sperre ändern", knopf: "Speichern", aktion: run });
    } else if (erweitert) {
      frage({ titel: "Erweitert sperren?", text: p.ziel.wert + " lässt sich dann nur mit dem Einrichtungsschlüssel freigeben.", knopf: "Erweitert sperren", aktion: run });
    } else {
      speichert = true;
      try { await beschaeftigt(save, async () => { try { await run(); } catch { /* shown above */ } }); }
      finally { speichert = false; }
      sperrbar(!!preview);
    }
  });
  pruefe();
  return { element: form, stop: () => { ++sequence; clearTimeout(timer); if (controller) controller.abort(); menue?.schliessen(); } };
}

// Pfeil rechts am Knopf „Website sperren“: öffnet „Erweiterte Sperre“ als zweite Art zu sperren.
function sperrMenue(waehlen) {
  const liste = h("div", { class: "split-menue", id: "sperrart-" + regelID(), role: "menu", hidden: true });
  const knopf = h("button", { type: "button", class: "btn btn-primary split-pfeil", disabled: true, title: "Weitere Arten zu sperren",
    "aria-label": "Weitere Arten zu sperren", "aria-haspopup": "menu", "aria-expanded": "false", "aria-controls": liste.id }, ikon("chevron-down"));
  const eintrag = h("button", { type: "button", class: "menue-eintrag", role: "menuitem" },
    ikon("shield-check"), h("span", {}, h("strong", { text: "Erweiterte Sperre" }), h("small", { text: "Aufheben nur mit dem Einrichtungsschlüssel" })));
  const aussen = (e) => { if (!liste.contains(e.target) && !knopf.contains(e.target)) schliessen(); };
  function schliessen(fokus = false) {
    if (liste.hidden) return;
    liste.hidden = true;
    knopf.setAttribute("aria-expanded", "false");
    document.removeEventListener("pointerdown", aussen, true);
    if (fokus) knopf.focus();
  }
  function oeffnen() {
    liste.hidden = false;
    knopf.setAttribute("aria-expanded", "true");
    document.addEventListener("pointerdown", aussen, true);
    eintrag.focus();
  }
  knopf.addEventListener("click", () => (liste.hidden ? oeffnen() : schliessen()));
  knopf.addEventListener("keydown", (e) => { if (e.key === "ArrowDown") { e.preventDefault(); oeffnen(); } });
  liste.addEventListener("keydown", (e) => { if (e.key === "Escape" || e.key === "Tab") { e.preventDefault(); schliessen(true); } });
  eintrag.addEventListener("click", () => { schliessen(); waehlen(); });
  liste.append(eintrag);
  return { knopf, liste, schliessen, sperrbar: (an) => { knopf.disabled = !an; if (!an) schliessen(); } };
}

function oeffneRegel(initial = "", regel = null, danach) {
  let dialog;
  const form = regelFormular({ initial, regel, fertig: async () => {
    dialog.close();
    toast(regel ? "Gespeichert." : "Gesperrt.");
    if (danach) await danach();
  } });
  dialog = regelDialog(regel ? "Sperre bearbeiten" : "Website sperren", form.element);
  dialog.addEventListener("close", form.stop, { once: true });
}

function filterRegelZeile(e, stand, laden) {
  const name = e.bezeichnung || e.wert;
  const erweitert = e.schutz === "key";
  const aendern = async (method, schluessel = "") => {
    const data = { erwarteter_stand: stand, schutz: e.schutz, schluessel, bestaetigt: true };
    if (method === "PATCH") data.aktiv = !e.aktiv;
    const antwort = await regelAPI("regeln/" + e.id, data, method);
    await laden();
    if (!filterAnsichtOffen()) return;
    const was = method === "DELETE" ? "Sperre aufgehoben." : e.aktiv ? "Sperre deaktiviert." : "Sperre aktiviert.";
    const weiter = antwort.entscheidung?.gesperrt && (method === "DELETE" || e.aktiv);
    toast(weiter ? was + " Andere Sperren gelten weiter für diese Website." : was);
  };
  // „Kurz erlauben“: offen, noch Minuten übrig oder heute verbraucht.
  const kurzOffen = !!e.kurz_bis && new Date(e.kurz_bis) > Date.now();
  const kurzMinuten = e.kurz_rest_s == null ? 0 : Math.ceil(e.kurz_rest_s / 60);
  const kurzText = kurzOffen ? "Offen bis " + uhrzeit(e.kurz_bis)
    : e.kurz_rest_s == null ? "" : kurzMinuten ? "Kurz erlauben: noch " + kurzMinuten + " Min. heute" : "Kurz erlauben: heute verbraucht";
  const kurzAendern = async (method) => {
    const antwort = await regelAPI("regeln/" + e.id + "/kurz", { erwarteter_stand: stand }, method);
    await laden();
    toast(method === "DELETE" ? "Wieder gesperrt."
      : antwort.entscheidung?.gesperrt ? "Geöffnet. Andere Sperren gelten weiter für diese Website."
        : "Offen bis " + uhrzeit(antwort.kurz.bis) + ". Danach sperrt Riegel von selbst.");
  };
  const kurzOeffnen = () => frage({ titel: "Kurz öffnen?", knopf: "Kurz öffnen", aktion: () => kurzAendern("POST"),
    text: name + " ist dann " + kurzMinuten + " Minuten lang auf allen Geräten erreichbar. Danach sperrt Riegel von selbst wieder." });
  const aufheben = () => {
    const frageDaten = { titel: "Sperre aufheben?", text: name + " ist danach wieder erreichbar, wenn keine andere Sperre greift.",
      knopf: "Sperre aufheben", gefahr: true, aktion: key => aendern("DELETE", key) };
    if (erweitert) frageSchluessel(frageDaten);
    else frage(frageDaten);
  };
  function verwalten() {
    // Jede Handlung eine Zeile: Symbol, Name und ein Satz, was sie bewirkt.
    const aktion = (text, symbol, satz, fn, gefahr) => h("li", {}, h("button", { type: "button", class: "listen-zeile" + (gefahr ? " gefahr" : ""),
      onclick: () => { dialog.close(); fn(); } }, kachel(symbol),
      h("span", { class: "zeile-haupt" }, h("strong", { text }), h("small", { text: satz })),
      h("span", { class: "zeile-ende" }, ikon("chevron-right", "pfeil"))));
    const umschalten = () => {
      const text = e.aktiv ? "Deaktivieren" : "Aktivieren";
      const fragen = { titel: "Sperre " + text.toLowerCase() + "?", text: name, knopf: text, aktion: key => aendern("PATCH", key) };
      if (erweitert && e.aktiv) frageSchluessel(fragen);
      else frage(fragen);
    };
    const dialog = regelDialog("Sperre verwalten", h("div", { class: "sperre-kopf" }, h("strong", { text: name }),
      h("p", { class: "muted", text: (e.aktiv ? "Aktiv" : "Inaktiv") + " · " + (erweitert ? "Erweitert" : "Normal")
        + (e.subdomains ? " · mit Subdomains" : e.art === "domain" ? " · nur genau diese Adresse" : "")
        + (e.kurz_minuten ? " · Kurz erlauben: " + e.kurz_minuten + " Min. am Tag" : "") }),
      e.art === "url" ? h("p", { class: "muted", text: "Wirkt nur im Browser mit Erweiterung." }) : null,
      e.festgehalten ? h("p", { class: "muted", text: e.festgehalten + " entfernte Domains bleiben gesperrt." }) : null),
      h("ul", { class: "liste aktions-liste" },
        kurzOffen ? aktion("Wieder sperren", "lock", kurzText + ".", () => kurzAendern("DELETE").catch(err => toast(err.message)))
          : kurzMinuten ? aktion("Kurz öffnen", "clock", "Heute noch " + kurzMinuten + " Minuten, etwa für eine Anmeldung.", kurzOeffnen)
            : e.kurz_rest_s == null ? null : h("li", {}, h("p", { class: "aktions-hinweis" }, ikon("clock"), "Kurz erlauben ist für heute verbraucht.")),
        ["domain", "url"].includes(e.art) ? aktion("Bearbeiten", "sliders", "Adresse, Subdomains, Kurz erlauben und Schutz.", () => oeffneRegel("", e, laden)) : null,
        e.aktiv ? aktion("Deaktivieren", "pause", "Bleibt in der Liste, sperrt aber nicht.", umschalten)
          : aktion("Aktivieren", "play", "Sperrt wieder.", umschalten),
        aktion("Ausnahmen" + (e.ausnahmen?.length ? " (" + e.ausnahmen.length + ")" : ""), "erlaubt", "Adressen, die diese Sperre freigibt.", () => ausnahmenDialog(e, stand, laden)),
        aktion("Falsch gesperrt?", "alert", "Eine Notiz für dich. Ändert keine Sperre.", () => korrekturFormular(e)),
        aktion(erweitert ? "Mit Schlüssel aufheben" : "Sperre aufheben", erweitert ? "key" : "lock-open", "Entfernt die Sperre aus der Liste.", aufheben, true)));
    dialog.classList.add("sheet-liste");
  }
  // Der Name öffnet „Sperre verwalten“; der Pfeil zeigt, dass dahinter mehr steckt.
  const ziel = h("button", { type: "button", class: "wf-domain", title: name + " verwalten",
    "aria-label": name + " verwalten", onclick: verwalten }, ikon("globe"), h("strong", { text: name }), ikon("chevron-right", "pfeil"));
  const schutz = h("span", { class: "wf-type" + (erweitert ? " wf-extended" : "") },
    ikon(erweitert ? "shield-check" : "shield"), erweitert ? "Erweitert" : "Normal");
  return h("tr", { class: "regel-zeile" },
    h("th", { scope: "row" }, ziel, !e.aktiv ? h("small", { class: "wf-inactive", text: "Inaktiv" }) : null,
      e.art === "domain" && !e.subdomains ? h("small", { class: "wf-note", text: "Nur genau diese Adresse" }) : null,
      kurzText ? h("small", { class: "wf-note" + (kurzOffen ? " wf-note-offen" : ""), text: kurzText }) : null),
    h("td", {}, schutz),
    h("td", {}, h("button", { class: "wf-action", type: "button", onclick: aufheben,
      "aria-label": (erweitert ? "Mit Schlüssel aufheben" : "Sperre aufheben") + ": " + name },
      ikon(erweitert ? "key" : "lock-open"), h("span", { text: erweitert ? "Mit Schlüssel aufheben" : "Sperre aufheben" }))));
}

// nachAenderung lädt nach jeder Änderung auch „Immer erlauben“ neu: Beide teilen einen Stand.
function offeneSperrliste(ctx, nachAenderung) {
  const errors = h("p", { class: "meldung", role: "alert" });
  const rows = h("tbody");
  const counter = h("p", { class: "klein", role: "status" });
  const search = h("input", { type: "search", "aria-label": "Sperren durchsuchen", placeholder: "Suchen" });
  const active = h("select", { "aria-label": "Aktivstatus" }, new Option("Aktiv und inaktiv", ""), new Option("Aktiv", "true"), new Option("Inaktiv", "false"));
  const protection = h("select", { "aria-label": "Nach Schutz filtern" }, new Option("Alle Sperrarten", ""), new Option("Normal", "normal"), new Option("Erweitert", "key"));
  const art = h("select", { "aria-label": "Nach Typ filtern" }, new Option("Alle Typen", ""), new Option("Website", "domain"), new Option("Adresse", "url"), new Option("Gruppe oder Dienst", "gruppe"), new Option("App", "app"), new Option("Muster", "muster"), new Option("Sichere Suche", "funktion"));
  const more = h("button", { type: "button", class: "btn wf-mehr", text: "Mehr anzeigen", hidden: true });
  let offset = 0, generation = 0;
  async function laden(reset = true) {
    const nr = ++generation;
    if (reset) offset = 0;
    errors.textContent = "";
    more.disabled = true;
    try {
      const p = new URLSearchParams({ suche: search.value, aktiv: active.value, schutz: protection.value, art: art.value, offset, limit: 50 });
      const result = await regelAPI("regeln?" + p, undefined, "GET");
      if (nr !== generation || !ctx.aktuell() || !filterAnsichtOffen()) return;
      if (reset) rows.replaceChildren();
      for (const e of result.regeln) rows.append(filterRegelZeile(e, result.stand, geaendert));
      if (reset && !result.regeln.length) rows.append(h("tr", {}, h("td", { colspan: 3, class: "wf-empty",
        text: search.value || active.value || protection.value || art.value ? "Keine passenden Sperren gefunden." : "Deine Sperrliste ist noch leer." })));
      offset += result.regeln.length;
      more.hidden = offset >= result.gesamt;
      counter.textContent = result.gesamt + (result.gesamt === 1 ? " Sperre" : " Sperren");
    } catch (err) {
      if (ctx.aktuell() && nr === generation && !(err instanceof PrivatGesperrtFehler)) meldung(errors, err.message);
    } finally { if (nr === generation) more.disabled = false; }
  }
  async function geaendert() { await laden(); await nachAenderung?.(); }
  for (const element of [search, active, protection, art]) element.addEventListener("input", () => laden());
  more.addEventListener("click", () => laden(false));
  const rest = h("span", { role: "timer", "aria-live": "off" });
  const anzeigen = () => {
    const sek = Math.ceil((filterAnsichtBis - Date.now()) / 1000);
    if (sek <= 0) { filterPrivatSperren(); return; }
    rest.textContent = "Noch " + Math.floor(sek / 60) + ":" + String(sek % 60).padStart(2, "0") + " Min. sichtbar";
  };
  const timer = setInterval(anzeigen, 500);
  zustand.aufraeumen.push(() => { clearInterval(timer); ++generation; });
  const suche = h("div", { class: "wf-tools stack", id: "wf-suche", hidden: true },
    h("div", { class: "regel-filter" }, search, active, protection, art), counter);
  const suchknopf = symbolKnopf("Suchen und filtern", "suche", { "aria-controls": suche.id, "aria-expanded": "false" });
  suchknopf.addEventListener("click", () => {
    suche.hidden = !suche.hidden;
    suchknopf.setAttribute("aria-expanded", String(!suche.hidden));
    if (!suche.hidden) search.focus();
  });
  // Jedes Werkzeug klappt an Ort und Stelle auf und lädt seinen Inhalt erst dann.
  function werkzeug(titel, satz, inhalt) {
    const platz = h("div", { class: "stack werkzeug-inhalt" });
    const details = h("details", { class: "werkzeug" },
      h("summary", {}, h("span", { class: "zeile-haupt" }, h("strong", { text: titel }), h("small", { text: satz })), ikon("chevron-down", "pfeil")), platz);
    let geladen = false;
    details.addEventListener("toggle", async () => {
      if (!details.open || geladen || !filterAnsichtOffen() || !ctx.aktuell()) return;
      geladen = true;
      try { await inhalt(platz); }
      catch (err) { geladen = false; if (ctx.aktuell()) platz.textContent = err.message; }
    });
    return details;
  }
  const werkzeuge = h("section", { class: "tafel tafel-liste wf-werkzeuge", "aria-labelledby": "wf-werkzeuge-titel" },
    tafelKopf("wf-werkzeuge-titel", "sliders", "Weitere Werkzeuge", "Ganze Dienste sperren, Listen nutzen, Sperren prüfen."),
    werkzeug("Dienste und Gruppen", "Ganze Dienste oder eigene Gruppen auf einmal sperren.", platz => katalogAnsicht(platz, geaendert)),
    werkzeug("Warum ist eine Website gesperrt?", "Zeigt, welche Sperre eine Adresse erfasst.", platz => platz.replaceChildren(entscheidungsFormular())),
    werkzeug("Filterlisten", "Fertige Listen aus dem Netz prüfen und übernehmen.", platz => feedAnsicht(platz, geaendert)),
    werkzeug("Browser-Erweiterung", "Einzelne Adressen statt ganzer Websites sperren.", browserAnsicht),
    werkzeug("Korrekturen", "Deine Notizen zu falsch gesperrten Websites.", korrekturAnsicht));
  const element = h("section", { class: "tafel wf-open", "aria-labelledby": "wf-list-title" },
    tafelKopf("wf-list-title", "lock-open", "Sperrliste", null, suchknopf,
      knopfMit("Liste ausblenden", "eye-off", { class: "btn", onclick: () => {
        filterPrivatSperren(); document.getElementById("filter-passwort")?.focus({ preventScroll: true });
      } })),
    h("p", { class: "wf-countdown" }, ikon("clock"), rest), suche, errors,
    h("div", { class: "wf-table-frame" }, h("table", { class: "wf-table", "aria-label": "Sperrliste" },
      h("thead", {}, h("tr", {}, h("th", { scope: "col", text: "Website" }),
        h("th", { scope: "col", text: "Sperrart" }), h("th", { scope: "col", text: "Aktion" }))), rows)),
    more, h("p", { class: "wf-list-end", text: "Erweiterte Sperren hebt nur der Einrichtungsschlüssel auf." }));
  anzeigen();
  return { element, laden, werkzeuge };
}

// Die Startseite: Seitenkopf, darunter gleich breite Tafeln: Website sperren und die Sperrliste.
// Ist die Liste offen, folgt „Immer erlauben“. Zustand und Pausieren stehen oben in der Kopfleiste.
function sperrverwaltung(ctx) {
  let liste = null, erlaubt = null;
  if (filterAnsichtOffen()) {
    liste = offeneSperrliste(ctx, () => erlaubt.laden());
    erlaubt = erlaubnisTafel(ctx, () => liste.laden());
  }
  const form = regelFormular({ fertig: async () => {
    if (liste && filterAnsichtOffen()) await Promise.all([liste.laden(), erlaubt.laden()]);
  } });
  zustand.aufraeumen.push(form.stop);
  ctx.fertig(seitenkopfWebfilter(),
    h("section", { class: "tafel wf-add", "aria-labelledby": "wf-neu-titel" },
      tafelKopf("wf-neu-titel", "globe", "Website sperren", null),
      form.element),
    liste ? liste.element : filterSperrKarte(), erlaubt?.element, liste?.werkzeuge);
  if (liste) return Promise.all([liste.laden(), erlaubt.laden()]);
}

/** Kopf einer Tafel: Symbol und Titel, darunter ein Satz; rechts optional eine Handlung. */
function tafelKopf(id, symbol, titel, satz, ...rechts) {
  return h("div", { class: "tafel-kopf" },
    h("div", { class: "tafel-titel" }, h("h2", { class: "wf-section-title", id }, ikon(symbol), titel), satz ? h("p", { text: satz }) : null),
    rechts.length ? h("div", { class: "tafel-rechts" }, rechts) : null);
}

function entscheidungsFormular() {
  const input = h("input", { type: "text", "aria-label": "Adresse zur Sperrdiagnose", placeholder: "example.org" });
  const out = h("div", { class: "stack", role: "status", "aria-live": "polite" });
  const form = h("form", { class: "stack" }, h("div", { class: "feldzeile" }, h("div", { class: "field" }, input), h("button", { class: "btn", type: "submit", text: "Prüfen" })), out);
  form.addEventListener("submit", async event => {
    event.preventDefault();
    try {
      const e = await regelAPI("entscheidung", { ziel_typ: /^https?:\/\//i.test(input.value) ? "url" : "domain", wert: input.value, subdomains: false });
      const regel = t => h("p", { text: t.name + " · " + (t.schutz === "key" ? "Erweitert" : "Normal") + ((t.ziel.gruppenpfad || []).length ? " · " + t.ziel.gruppenpfad.join(" → ") : "") });
      const e2 = e.erlaubnis;
      out.replaceChildren(
        h("p", { text: e.gesperrt ? "Gesperrt durch:" : e2 ? "Erlaubt durch „Immer erlauben“: " + (e2.subdomains ? "*." : "") + e2.wert : "Nicht gesperrt." }),
        ...e.treffende_regeln.map(regel),
        ...(e.aufgehobene_regeln?.length ? [h("p", { class: "muted", text: "Hebt auf:" }), ...e.aufgehobene_regeln.map(regel)] : []),
        ...(e.ausnahmen || []).map(a => h("p", { class: "muted", text: "Ausnahme in „" + a.name + "“: " + (a.ausnahme.subdomains ? "*." : "") + a.ausnahme.wert })),
        ...(e.kurz_offen || []).map(k => h("p", { class: "muted", text: "Kurz geöffnet: " + k.name + " bis " + uhrzeit(k.bis) })));
    } catch (err) { out.textContent = err.message; }
  });
  return form;
}

async function katalogAnsicht(container, danach) {
  const k = await regelAPI("katalog?limit=200", undefined, "GET");
  const g = await regelAPI("gruppen", undefined, "GET");
  const search = h("input", { type: "search", "aria-label": "Dienste durchsuchen", placeholder: "Dienst oder Domain" });
  const cards = h("div", { class: "regel-katalog" });
  async function sperreGruppe(ref, name) {
    const p = await regelAPI("gruppen/vorschau", { gruppe_id: ref });
    const protect = schutzAuswahl();
    const status = h("p", { role: "alert", class: "meldung" });
    const save = h("button", { type: "button", class: "btn btn-primary", text: "Sperren", disabled: p.ziele.length === 0 });
    const dlg = regelDialog(name,
      p.ziele.length
        ? h("p", { text: p.domains_gesamt + " Domains mit Subdomains." + (p.ausstehend.length ? " " + p.ausstehend.length + " Dienste sind noch ungeprüft und bleiben außen vor." : "") })
        : h("p", { text: "Hier ist noch kein Dienst geprüft. Prüfe zuerst einzelne Dienste unter „Alle Dienste“ › „Details“." }),
      h("p", { class: "klein", text: "Apps können andere Wege nutzen. Katalog " + p.katalog_stand.slice(0, 12) + "." }),
      h("details", { class: "filter-section" }, h("summary", { text: "Domains anzeigen" }), p.ziele.map(z => h("p", { text: z.wert + " · " + z.gruppenpfad.join(" → ") }))),
      h("div", { class: "feldzeile" }, h("div", { class: "field" }, h("label", { text: "Schutz" }), protect), save), status);
    save.addEventListener("click", async () => {
      const run = async () => {
        try {
          await regelAPI("gruppensperren", { gruppe_id: ref, bezeichnung: name, schutz: protect.value, aktiv: true,
            erwarteter_stand: p.stand, katalog_stand: p.katalog_stand, bestaetigt: protect.value === "key", idempotenz: regelID() });
          dlg.close(); toast(name + " ist gesperrt."); await danach();
        } catch (err) { meldung(status, err.message); throw err; }
      };
      if (protect.value === "key") frage({ titel: "Erweitert sperren?", text: name + " lässt sich dann nur mit dem Einrichtungsschlüssel ändern.", knopf: "Erweitert sperren", aktion: run });
      else await run().catch(() => {});
    });
  }
  async function serviceDetails(d) {
    const aktuell = await regelAPI("katalog?id=" + encodeURIComponent(d.id), undefined, "GET");
    const pruefStand = aktuell.stand;
    const f = k.freigaben[d.id];
    const dossier = h("textarea", { rows: 4, "aria-label": "Was hast du getestet?", placeholder: "Was hast du getestet, und was blieb erreichbar?" });
    const beleg = { existing_repository: "eigener Eintrag von Riegel", maintainer_catalog: "aus dem Riegel-Katalog",
      publisher_page: "von der Seite des Anbieters", verification_pending: "noch offen" }[d.evidence] || "unbekannt";
    const confirmed = h("input", { type: "checkbox" });
    const msg = h("p", { class: "meldung", role: "alert" });
    const approve = h("button", { type: "button", class: "btn btn-primary", text: "Prüfung speichern", disabled: d.evidence === "verification_pending" });
    const dlg = regelDialog(d.name,
      h("p", { text: d.seed_domains.join(", ") + ", jeweils mit Subdomains." }),
      h("p", { class: "klein", text: "Herkunft der Domains: " + beleg + ". Erfasst sind nur diese Domains; Apps und weitere Server können andere nutzen." }),
      h("p", { text: f ? "Geprüft: " + f.pruefdossier : "Noch nicht geprüft." }),
      ...d.source_urls.map(url => h("a", { href: url, target: "_blank", rel: "noopener noreferrer", text: url })),
      dossier, h("label", { class: "regel-check" }, confirmed, " Ich habe das selbst getestet."),
      msg, h("div", { class: "aktionen" }, approve));
    approve.addEventListener("click", async () => {
      try {
        await regelAPI("katalog/freigaben", { dienst_id: d.id, katalog_stand: k.katalog_stand, erwarteter_stand: pruefStand,
          pruefdossier: dossier.value, netz_getestet: confirmed.checked });
        dlg.close(); await katalogAnsicht(container, danach);
      } catch (err) { meldung(msg, err.message); }
    });
  }
  const create = knopfMit("Eigene Gruppe erstellen", "plus", { onclick: () => gruppenEditor(null, k, g, container, danach) });
  function zeichne() {
    const query = search.value.toLowerCase();
    cards.replaceChildren(...k.dienste.filter(d => (d.name + " " + d.seed_domains.join(" ")).toLowerCase().includes(query)).map(d =>
      h("article", { class: "regel-dienst" }, h("h3", { text: d.name }),
        h("p", { class: "klein" }, wertPunkt([d.seed_domains.length + " Domains · " + (k.freigaben[d.id] ? "geprüft" : "ungeprüft"), k.freigaben[d.id] ? "an" : ""])),
        h("div", { class: "aktionen" },
          h("button", { type: "button", class: "btn btn-small", text: "Details", onclick: () => serviceDetails(d) }),
          h("button", { type: "button", class: "btn btn-small", text: "Sperren …", disabled: !k.freigaben[d.id], onclick: () => sperreGruppe("dienst:" + d.id, d.name) })))));
  }
  const profiles = h("div", { class: "chips" }, k.profile.map(p => h("button", { class: "chip", type: "button", text: p.name, onclick: () => sperreGruppe("profil:" + p.id, p.name) })));
  const categories = h("select", { "aria-label": "Kategorie auswählen" }, new Option("Kategorie sperren …", ""), k.kategorien.map(c => new Option(c.name, c.id)));
  categories.addEventListener("change", () => {
    if (!categories.value) return;
    const [ref, name] = ["kategorie:" + categories.value, categories.selectedOptions[0].textContent];
    categories.value = ""; // die Auswahl ist ein Befehl, kein Zustand
    sperreGruppe(ref, name);
  });
  container.replaceChildren(h("p", { class: "muted", text: "Sperren lassen sich nur geprüfte Dienste. Die Kategorien sind nicht vollständig." }),
    profiles, categories, h("div", { class: "aktionen" }, create),
    h("details", { class: "filter-section" }, h("summary", { text: "Sichere Suche und YouTube" }),
      h("p", { class: "muted", text: "Erzwingt die sichere Suche bei diesen Diensten." }),
      ...(k.funktionen || []).map(f => h("div", { class: "regel-dienst" },
        h("h3", { text: f.name }), h("p", { class: "klein", text: f.hosts.join(", ") }),
        h("button", { type: "button", class: "btn", text: f.name + " aktivieren", onclick: async () => {
          const p = await regelAPI("ziele/pruefen", { ziel_typ: "funktion", wert: f.id });
          const protect = schutzAuswahl();
          const msg = h("p", { class: "meldung", role: "alert" });
          const apply = h("button", { type: "button", class: "btn btn-primary", text: "Aktivieren" });
          const dlg = regelDialog(f.name, h("div", { class: "feldzeile" }, h("div", { class: "field" }, h("label", { text: "Schutz" }), protect), apply), msg);
          apply.addEventListener("click", () => {
            const run = async () => {
              try {
                await regelAPI("regeln", { ...p.ziel, erwarteter_stand: p.stand, vorschau_hash: p.vorschau_hash,
                  schutz: protect.value, bestaetigt: protect.value === "key", aktiv: true, bezeichnung: f.name });
                dlg.close(); toast(f.name + " ist aktiv."); await danach();
              } catch (err) { meldung(msg, err.message); throw err; }
            };
            if (protect.value === "key") frage({ titel: "Erweitert aktivieren?", text: "Aufheben nur mit dem Einrichtungsschlüssel.", knopf: "Aktivieren", aktion: run });
            else run().catch(() => {});
          });
        } })))),

    ...(g.gruppen || []).map(gr => h("div", { class: "zeile" },
      h("div", { class: "zeile-text" }, h("strong", { text: gr.name })),
      h("div", { class: "aktionen" },
        h("button", { class: "btn btn-small", type: "button", text: gr.name + " sperren …", onclick: () => sperreGruppe("gruppe:" + gr.id, gr.name) }),
        h("button", { class: "btn btn-small", type: "button", text: "Bearbeiten", onclick: () => gruppenEditor(gr, k, g, container, danach) })))),
    h("details", { class: "filter-section" }, h("summary", { text: "Alle Dienste" }), search, cards));
  search.addEventListener("input", zeichne);
  zeichne();
}

async function gruppenEditor(gr, k, g, container, danach) {
  g = await regelAPI("gruppen", undefined, "GET");
  if (gr) gr = (g.gruppen || []).find(x => x.id === gr.id) || gr;
  const name = h("input", { type: "text", "aria-label": "Gruppenname", value: gr ? gr.name : "" });
  const choices = [...k.profile.map(x => ["profil:" + x.id, x.name]), ...k.kategorien.map(x => ["kategorie:" + x.id, x.name]),
    ...k.dienste.map(x => ["dienst:" + x.id, x.name]), ...(g.gruppen || []).map(x => ["gruppe:" + x.id, x.name])];
  const checks = choices.map(([id, label]) => ({ id, input: h("input", { type: "checkbox", checked: gr && gr.mitglieder.includes(id) }), label }));
  const domains = h("textarea", { rows: 4, "aria-label": "Eigene Domains", placeholder: "Weitere Domains, eine pro Zeile", value: gr ? (gr.eigene_regeln || []).map(x => x.wert).join("\n") : "" });
  const error = h("p", { class: "meldung", role: "alert" });
  const save = h("button", { type: "button", class: "btn btn-primary", text: "Gruppe speichern" });
  const dlg = regelDialog(gr ? "Gruppe bearbeiten" : "Eigene Gruppe", h("label", { class: "field" }, "Name", name),
    h("div", { class: "regel-mitglieder" }, checks.map(c => h("label", { class: "regel-check" }, c.input, " " + c.label))),
    domains, error, h("div", { class: "aktionen" }, save));
  save.addEventListener("click", () => {
    const body = { name: name.value, mitglieder: checks.filter(c => c.input.checked).map(c => c.id),
      eigene_regeln: domains.value.split("\n").map(x => x.trim()).filter(Boolean).map(wert => ({ ziel_typ: "domain", wert, subdomains: true })),
      erwarteter_stand: g.stand };
    const run = async (schluessel = "") => {
      try {
        await regelAPI(gr ? "gruppen/" + gr.id : "gruppen", { ...body, schluessel }, gr ? "PATCH" : "POST");
        dlg.close(); toast("Gruppe gespeichert."); await katalogAnsicht(container, danach); await danach();
      } catch (err) { meldung(error, err.message); throw err; }
    };
    run().catch(err => {
      if (err.status === 403) frageSchluessel({ titel: "Gruppe ändern", text: "Eine erweiterte Sperre nutzt diese Gruppe.", knopf: "Speichern", aktion: run });
    });
  });
}

async function feedAnsicht(container, danach) {
  const data = await regelAPI("feeds", undefined, "GET");
  container.replaceChildren(h("p", { class: "muted", text: "Erst prüfen, dann übernehmen, dann als Gruppe sperren. Bei Fehlern bleibt der letzte Stand." }));
  for (const quelle of data.quellen) {
    const current = data.staende.find(x => x.quelle_id === quelle.id);
    const status = h("p", { class: "klein", role: "status" });
    const check = knopfMit(current ? "Auf neuen Stand prüfen" : "Prüfen", "refresh");
    const block = h("button", { class: "btn", type: "button", text: "Als Gruppe sperren", disabled: !current });
    block.addEventListener("click", async () => {
      const p = await regelAPI("gruppen/vorschau", { gruppe_id: "feed:" + quelle.id });
      const protect = schutzAuswahl();
      const button = h("button", { type: "button", class: "btn btn-primary", text: "Sperren" });
      const msg = h("p", { class: "meldung", role: "alert" });
      const dlg = regelDialog(quelle.name, h("p", { text: p.anzahl + " Domains. Einzelne können falsch zugeordnet sein." }),
        h("div", { class: "feldzeile" }, h("div", { class: "field" }, h("label", { text: "Schutz" }), protect), button), msg);
      button.addEventListener("click", () => {
        const run = async () => {
          try {
            await regelAPI("gruppensperren", { gruppe_id: "feed:" + quelle.id, katalog_stand: p.katalog_stand,
              erwarteter_stand: p.stand, schutz: protect.value, bestaetigt: protect.value === "key", bezeichnung: quelle.name });
            dlg.close(); toast(quelle.name + " ist gesperrt."); await danach();
          } catch (err) { meldung(msg, err.message); throw err; }
        };
        if (protect.value === "key") frage({ titel: "Erweitert sperren?", text: "Aufheben nur mit dem Einrichtungsschlüssel.", knopf: "Erweitert sperren", aktion: run });
        else run().catch(() => {});
      });
    });
    check.addEventListener("click", () => beschaeftigt(check, async () => {
      status.textContent = "Wird geprüft …";
      try {
        const p = await regelAPI("feeds/pruefen", { quelle_id: quelle.id });
        const remove = h("input", { type: "checkbox" });
        const auto = h("input", { type: "checkbox", checked: current && current.automatisch });
        const take = h("button", { type: "button", class: "btn btn-primary", text: "Übernehmen" });
        const msg = h("p", { role: "alert", class: "meldung" });
        const dlg = regelDialog("Neuen Stand prüfen",
          h("p", { text: p.anzahl + " Domains · +" + p.hinzu + " / −" + p.entfernt + (p.verworfen ? " · " + p.verworfen + " ungültig verworfen" : "") }),
          h("p", { class: "klein", text: "Version " + p.version + " · " + quelle.lizenz + " · " + quelle.url }),
          h("p", { class: "klein mono", text: "SHA-256 " + p.hash }),
          h("details", { class: "filter-section" }, h("summary", { text: "Beispiele" }),
            ...p.beispiele.map(x => h("p", { text: x.wert })),
            ...p.quarantaene.map(text => h("p", { text }))),
          h("label", { class: "regel-check" }, remove, " Entfernte Domains auch aus erweiterten Sperren nehmen (Einrichtungsschlüssel)"),
          h("label", { class: "regel-check" }, auto, " Kleine Änderungen täglich von selbst übernehmen"),
          msg, h("div", { class: "aktionen" }, take));
        take.addEventListener("click", () => {
          const run = async (schluessel = "") => {
            try {
              await regelAPI("feeds/uebernehmen", { hash: p.hash, erwarteter_stand: p.stand, bestaetigt: true,
                entfernungen_freigeben: remove.checked, automatisch: auto.checked, schluessel });
              dlg.close(); toast("Der neue Stand gilt."); await feedAnsicht(container, danach); await danach();
            } catch (err) { meldung(msg, err.message); throw err; }
          };
          if (remove.checked) frageSchluessel({ titel: "Domains freigeben", text: "Entfernte Domains verlassen erweiterte Sperren.", knopf: "Übernehmen", aktion: run });
          else run().catch(() => {});
        });
        status.textContent = "Geprüft. Jetzt übernehmen oder abbrechen.";
      } catch (err) { status.textContent = err.message; }
    }));
    container.append(h("article", { class: "regel-dienst" }, h("h3", { text: quelle.name }),
      h("p", { class: "klein" }, wertPunkt(current ? [current.anzahl + " Domains · Version " + current.version, "an"] : ["Noch nicht geprüft", ""])),
      h("div", { class: "aktionen" }, check, block), status));
  }
}

async function browserAnsicht(container) {
  const result = await regelAPI("browser", undefined, "GET");
  const name = h("input", { type: "text", "aria-label": "Browsergerät benennen", placeholder: "z. B. Chrome am Laptop", maxlength: 100 });
  const error = h("p", { role: "alert", class: "meldung" });
  const art = h("select", { "aria-label": "Art der Kopplung" }, new Option("Browser (Chrome, Edge)", "browser"), new Option("Hosts-Datei (eingeschränkt)", "hosts"));
  const pair = knopfMit("Koppeln", "download", { class: "btn btn-primary" });
  const refresh = symbolKnopf("Aktualisieren", "refresh", { onclick: () => browserAnsicht(container) });
  pair.addEventListener("click", () => beschaeftigt(pair, async () => {
    try {
      const config = await regelAPI("browser/koppeln", { name: name.value, art: art.value });
      const url = URL.createObjectURL(new Blob([JSON.stringify(config, null, 2)], { type: "application/json" }));
      const link = h("a", { href: url, download: art.value === "hosts" ? "sainfra-hosts-kopplung.json" : "sainfra-browser-kopplung.json" });
      document.body.append(link); link.click(); link.remove(); setTimeout(() => URL.revokeObjectURL(url), 30000);
      await browserAnsicht(container);
    } catch (err) { meldung(error, err.message); }
  }));
  container.replaceChildren(
    h("p", { class: "muted", text: "Nur nötig, um einzelne Adressen statt ganzer Websites zu sperren." }),
    h("details", { class: "filter-section" }, h("summary", { text: "So richtest du es ein" }), h("ol", { class: "unterwegs-schritte" },
      h("li", { text: "Hier einen Namen eintragen und „Koppeln“ wählen. Riegel lädt eine Kopplungsdatei." }),
      h("li", {}, "Auf dem Rechner mit dem Browser ausführen: ", h("code", { text: "sainfra browser-installieren --konfig sainfra-browser-kopplung.json" })),
      h("li", {}, "Die Browser-Erweiterung aus dem Riegel-Paket entpacken. Unter ", h("code", { text: "chrome://extensions" }), " oder ",
        h("code", { text: "edge://extensions" }), " den Entwicklermodus einschalten und „Entpackte Erweiterung laden“ wählen."),
      h("li", { text: "In der Erweiterung „Jetzt abgleichen“ wählen, dann hier aktualisieren." }),
      h("li", { text: "Die Kopplungsdatei löschen." }))),
    h("div", { class: "feldzeile" }, h("div", { class: "field" }, art), h("div", { class: "field" }, name), pair, refresh), error,
    h("p", { class: "klein", text: "Die Datei enthält einen Geräteschlüssel. Nach der Installation löschen." }),
    result.hinweis ? h("p", { class: "klein", text: result.hinweis }) : null,
    ...result.geraete.map(g => h("article", { class: "regel-dienst" }, h("h3", { text: g.name + (g.art === "hosts" ? " · Hosts-Datei" : " · Browser") }),
      h("p", {}, wertPunkt(!g.online ? ["Offline", ""] : g.angewandt ? ["Aktuell", "an"] : ["Wartet auf den neuen Stand", "warn"])),
      g.status.fehler ? h("p", { role: "status", text: g.status.fehler }) : null)));
}

function korrekturFormular(regel) {
  const domain = h("input", { type: "text", "aria-label": "Betroffene Domain", placeholder: "Domain", value: regel.art === "domain" ? regel.wert : "" });
  const reason = h("textarea", { rows: 3, "aria-label": "Begründung der Korrektur", placeholder: "Was ist falsch gesperrt?" });
  const error = h("p", { class: "meldung", role: "alert" });
  const save = h("button", { type: "button", class: "btn btn-primary", text: "Notieren" });
  const dlg = regelDialog("Falsch gesperrt?", h("p", { class: "muted", text: "Eine Notiz zu „" + (regel.bezeichnung || regel.wert) + "“. Sie bleibt auf diesem Rechner und ändert keine Sperre." }),
    domain, reason, error, h("div", { class: "aktionen" }, save));
  save.addEventListener("click", () => beschaeftigt(save, async () => {
    try {
      await regelAPI("korrekturen", { regel_id: regel.id, ziel: domain.value, begruendung: reason.value });
      dlg.close(); toast("Notiert.");
    } catch (err) { meldung(error, err.message); }
  }));
}

async function korrekturAnsicht(container) {
  const data = await regelAPI("korrekturen?limit=200", undefined, "GET");
  container.replaceChildren(
    h("div", { class: "zeile" }, h("div", { class: "zeile-text" }, h("small", { text: "Notizen zu falsch gesperrten Domains. Sie bleiben auf diesem Rechner." })),
      symbolKnopf("Aktualisieren", "refresh", { onclick: () => korrekturAnsicht(container) })),
    data.meldungen.length ? null : h("p", { class: "muted", text: "Keine Notizen." }),
    ...data.meldungen.map(k => h("article", { class: "regel-dienst" }, h("h3", { text: k.ziel }),
      h("p", {}, wertPunkt([k.ursprung + " · " + (k.erledigt ? "Erledigt" : "Offen"), k.erledigt ? "an" : "warn"])), h("p", { text: k.begruendung }),
      h("button", { type: "button", class: "btn btn-small", text: k.erledigt ? "Wieder öffnen" : "Erledigt", onclick: async () => {
        await regelAPI("korrekturen/" + k.id, { erledigt: !k.erledigt }, "PATCH");
        await korrekturAnsicht(container);
      } }))));
}
