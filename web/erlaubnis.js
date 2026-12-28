"use strict";

// Erlauben trotz Sperre: „Immer erlauben“ gilt vor allen Sperren, eine Ausnahme nur für ihre
// eigene Sperre. Beide nutzen denselben Baustein: Feld mit Knopf, Vorschau, Liste.

/** Name ohne „*.“; ein eingefügter Link wird zu seiner Domain. */
function erlaubnisEingabe(wert) {
  const roh = wert.trim().toLowerCase();
  if (roh.startsWith("*.")) return { wert: websiteHost(roh.slice(2)), subdomains: true };
  return { wert: websiteHost(roh), subdomains: null };
}

function erlaubnisText(x) {
  return x.subdomains ? "Mit allen Subdomains" : "Nur genau diese Adresse";
}

/**
 * Feld, Vorschau und Liste für erlaubte Adressen.
 * quelle: { regelID?, nurBaeume?, knopf, laden() -> {eintraege, stand}, hinzufuegen(ziel, vorschau, schluessel),
 *           entfernen(eintrag, stand), nachher()? }
 */
function erlaubnisEditor(quelle) {
  const id = "erlaubnis-" + regelID();
  const input = h("input", { type: "text", id, inputmode: "url", autocomplete: "off", spellcheck: "false",
    placeholder: "z. B. " + (quelle.platzhalter || "accountscenter.meta.com"), "aria-label": quelle.feldName, "aria-describedby": id + "-status" });
  const sub = h("input", { type: "checkbox", checked: !!quelle.nurBaeume, disabled: !!quelle.nurBaeume });
  const knopf = knopfMit(quelle.knopf, "plus", { type: "submit", class: "btn btn-primary", disabled: true });
  const status = h("p", { id: id + "-status", class: "wf-preview", role: "status", "aria-live": "polite" });
  const hinweise = h("div", { class: "filter-help" });
  const fehler = h("p", { class: "meldung", role: "alert" });
  const liste = h("ul", { class: "liste-schlicht erlaubnis-liste", "aria-label": quelle.listenName });
  let stand = 0, vorschau = null, nr = 0, timer, controller;

  const ziel = () => {
    const e = erlaubnisEingabe(input.value);
    if (e.subdomains) sub.checked = true;
    return { ziel_typ: "domain", wert: e.wert, subdomains: sub.checked };
  };
  async function pruefe() {
    clearTimeout(timer);
    const meins = ++nr;
    controller?.abort();
    controller = new AbortController();
    vorschau = null; knopf.disabled = true; hinweise.replaceChildren();
    input.removeAttribute("aria-invalid");
    if (!input.value.trim()) { status.textContent = ""; return null; }
    status.textContent = "Wird geprüft …";
    try {
      const p = await regelAPI("erlaubnisse/pruefen", { ...ziel(), ...(quelle.regelID ? { regel_id: quelle.regelID } : {}) }, "POST", controller.signal);
      if (meins !== nr) return null;
      vorschau = p;
      status.replaceChildren(quelle.regelID ? "Nimmt " : "Erlaubt ", h("strong", { text: p.ziel.wert }),
        p.ziel.subdomains ? " mit allen Subdomains" : "", quelle.regelID ? " aus dieser Sperre aus." : " immer.");
      hinweise.replaceChildren(...p.warnungen.map(text => h("p", {}, ikon(text.includes("Einrichtungsschlüssel") ? "key" : "info"), text)));
      knopf.disabled = false;
      return p;
    } catch (err) {
      if (err.name === "AbortError" || meins !== nr) return null;
      input.setAttribute("aria-invalid", "true");
      status.textContent = err.message;
      return null;
    }
  }
  const planen = () => {
    ++nr; controller?.abort(); clearTimeout(timer);
    vorschau = null; knopf.disabled = true; meldung(fehler, "");
    timer = setTimeout(pruefe, 350);
  };
  input.addEventListener("input", planen);
  // Enter speichert auch in der kurzen Prüfpause nach dem Tippen, in der der Knopf noch aus ist.
  input.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && !e.isComposing) { e.preventDefault(); form.requestSubmit(); }
  });
  sub.addEventListener("change", planen);

  function zeile(x) {
    const name = (x.subdomains ? "*." : "") + x.wert;
    const aufgehoben = x.aufgehobene_regeln;
    const satz = aufgehoben === undefined ? erlaubnisText(x)
      : erlaubnisText(x) + " · " + (aufgehoben.length ? "hebt auf: " + aufgehoben.map(t => t.name).join(", ") : "keine Sperre betroffen");
    const weg = symbolKnopf(x.wert + " entfernen", "trash", { class: "icon-btn icon-btn-danger" });
    weg.addEventListener("click", () => frage({
      titel: quelle.regelID ? "Ausnahme entfernen?" : "Erlaubnis entfernen?",
      text: name + " ist dann wieder gesperrt, wenn eine Sperre die Adresse erfasst.",
      knopf: "Entfernen", gefahr: true,
      aktion: async () => { await quelle.entfernen(x, stand); await laden(); await quelle.nachher?.(); toast("Entfernt."); },
    }));
    return h("li", {}, kachel("erlaubt", "geraet-symbol"),
      h("div", { class: "geraet-text" }, h("strong", { text: x.wert }), h("small", { text: satz })),
      h("div", { class: "geraet-knoepfe" }, weg));
  }
  async function laden() {
    const daten = await quelle.laden();
    stand = daten.stand;
    liste.replaceChildren(...daten.eintraege.map(zeile));
    if (!daten.eintraege.length) liste.append(h("li", { class: "wf-empty", text: quelle.leer }));
  }

  const form = h("form", { class: "wf-rule-form erlaubnis-form", novalidate: true },
    h("div", { class: "wf-password-row" }, input, knopf),
    h("label", { class: "regel-check" }, sub, quelle.nurBaeume ? "Mit allen Subdomains (im Browser nur so möglich)" : "Mit allen Subdomains"),
    status, hinweise, fehler);
  let speichert = false;
  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    if (speichert) return;
    meldung(fehler, "");
    const p = await pruefe();
    if (!p) return;
    const speichern = async (schluessel = "") => {
      try {
        await quelle.hinzufuegen(p.ziel, p, schluessel, stand);
      } catch (err) { meldung(fehler, err.message); throw err; }
      input.value = ""; status.textContent = ""; hinweise.replaceChildren(); vorschau = null; knopf.disabled = true;
      if (!quelle.nurBaeume) sub.checked = false;
      await laden();
      await quelle.nachher?.();
      toast(quelle.regelID ? "Ausnahme gespeichert." : "Erlaubt.");
    };
    if (p.schluessel_noetig) {
      frageSchluessel({ titel: "Erweiterte Sperre aufheben?",
        text: p.ziel.wert + (quelle.regelID ? " wird aus einer erweiterten Sperre ausgenommen." : " wird immer erlaubt. Das betrifft eine erweiterte Sperre."),
        knopf: quelle.knopf, aktion: speichern });
    } else {
      speichert = true;
      try { await beschaeftigt(knopf, async () => { try { await speichern(); } catch { /* oben gezeigt */ } }); }
      finally { speichert = false; }
      knopf.disabled = !vorschau;
    }
  });
  return { form, liste, laden, stop: () => { ++nr; clearTimeout(timer); controller?.abort(); } };
}

/** Tafel „Immer erlauben“ auf der Startseite; nur sichtbar, solange die Sperrliste offen ist. */
function erlaubnisTafel(ctx, nachher) {
  const editor = erlaubnisEditor({
    nachher,
    knopf: "Erlauben", feldName: "Adresse, die immer erlaubt ist", listenName: "Immer erlauben",
    leer: "Noch nichts erlaubt.",
    laden: async () => {
      const j = await regelAPI("erlaubnisse", undefined, "GET");
      return { eintraege: j.erlaubnisse, stand: j.stand };
    },
    hinzufuegen: (z, p, schluessel) => regelAPI("erlaubnisse", { ...z, erwarteter_stand: p.stand, vorschau_hash: p.vorschau_hash, schluessel }),
    entfernen: (x, stand) => regelAPI("erlaubnisse/" + encodeURIComponent(x.id), { erwarteter_stand: stand }, "DELETE"),
  });
  zustand.aufraeumen.push(editor.stop);
  const fehler = h("p", { class: "meldung", role: "alert" });
  const element = h("section", { class: "tafel wf-erlaubt", "aria-labelledby": "wf-erlaubt-titel" },
    tafelKopf("wf-erlaubt-titel", "erlaubt", "Immer erlauben", "Diese Adressen sperrt Riegel nie, egal welche Sperre sie erfasst."),
    editor.form, editor.liste, fehler);
  const laden = async () => {
    try { await editor.laden(); }
    catch (err) { if (ctx.aktuell() && !(err instanceof PrivatGesperrtFehler)) meldung(fehler, err.message); }
  };
  return { element, laden };
}

/** Fenster „Ausnahmen“ einer Sperre: Adressen, die nur diese Sperre freigibt. */
function ausnahmenDialog(e, stand, danach) {
  let regel = e, aktuell = stand;
  const patch = async (ausnahmen, schluessel = "") => {
    const j = await regelAPI("regeln/" + regel.id, { erwarteter_stand: aktuell, schutz: regel.schutz, schluessel, ausnahmen }, "PATCH");
    aktuell = j.stand;
    if (j.regel) regel = j.regel;
  };
  const ohneTyp = (x) => ({ ziel_typ: "domain", wert: x.wert, subdomains: !!x.subdomains });
  const editor = erlaubnisEditor({
    regelID: e.id, nurBaeume: e.art === "url", knopf: "Hinzufügen",
    platzhalter: e.art === "domain" ? "hilfe." + e.wert : "hilfe.example.org",
    feldName: "Adresse, die diese Sperre freigibt", listenName: "Ausnahmen dieser Sperre",
    leer: "Noch keine Ausnahmen.",
    laden: async () => ({ eintraege: regel.ausnahmen || [], stand: aktuell }),
    hinzufuegen: (z, _p, schluessel) => patch([...(regel.ausnahmen || []).map(ohneTyp), z], schluessel),
    entfernen: (x) => patch((regel.ausnahmen || []).filter(a => !(a.wert === x.wert && !!a.subdomains === !!x.subdomains)).map(ohneTyp)),
  });
  const dlg = regelDialog("Ausnahmen",
    h("p", { class: "muted" }, "Diese Adressen gibt nur ", h("strong", { text: e.bezeichnung || e.wert }), " frei. Andere Sperren gelten weiter."),
    editor.form, editor.liste);
  dlg.addEventListener("close", () => { editor.stop(); void danach(); }, { once: true });
  void editor.laden();
}
