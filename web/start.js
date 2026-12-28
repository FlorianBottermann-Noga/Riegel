"use strict";

// Startseite „Webfilter“: Website sperren und die Sperrliste. Ob die Sperren wirken, zeigt die
// Pille oben rechts in der Kopfleiste; daneben steht „Pausieren“.
async function seiteStart(ctx) {
  return sperrverwaltung(ctx);
}

const seitenkopfWebfilter = () => seitenkopf({ titel: "Webfilter", text: "Sperre Websites auf allen deinen Geräten." });

// Pause mit einem Klick auf die Dauer. Ist die Sperrliste zu, fragt das Fenster nach dem
// Passwort; erweiterte Sperren pausiert nur der Einrichtungsschlüssel.
function oeffnePause() {
  const alle = h("input", { type: "checkbox" });
  // Ohne festgelegtes Passwort pausiert nur der Einrichtungsschlüssel.
  const ohnePasswort = !filterAnsichtOffen() && !zustand.passwortFestgelegt;
  const passwort = filterAnsichtOffen() || ohnePasswort ? null : h("input", { type: "password", autocomplete: "current-password", maxlength: 200 });
  const passwortFeld = passwort ? feld("pause-passwort", "Passwort", passwort)
    : ohnePasswort ? h("p", { class: "notice" }, "Zum Pausieren erst ein ", h("a", { href: "#/einstellungen/passwort", text: "Passwort festlegen" }),
      ". Mit dem Einrichtungsschlüssel geht es auch ohne.") : null;
  const fehler = h("p", { class: "meldung", role: "alert" });
  alle.addEventListener("change", () => { if (passwortFeld) passwortFeld.hidden = alle.checked; });
  let dialog;
  const fertig = async (bis) => {
    toast("Pausiert bis " + uhrzeit(bis) + ".");
    await ladeStatus();
  };
  const knoepfe = [["15 Minuten", "15m"], ["1 Stunde", "1h"], ["4 Stunden", "4h"], ["Bis morgen, 6:00 Uhr", "morgen"]].map(([text, dauer]) => {
    const knopf = h("button", { type: "button", class: "btn", text });
    knopf.addEventListener("click", () => {
      meldung(fehler, "");
      if (alle.checked) {
        dialog.close();
        frageSchluessel({
          titel: "Alle Sperren pausieren",
          text: "Auch erweiterte Sperren, " + text + ". Dafür braucht es den Einrichtungsschlüssel.",
          knopf: "Pausieren",
          aktion: async (schluessel) => fertig((await api("pause", { dauer, umfang: "alle", schluessel })).bis),
        });
        return;
      }
      if (ohnePasswort) { meldung(fehler, "Erst ein Passwort festlegen oder „Auch erweiterte Sperren“ wählen."); return; }
      if (passwort && !passwort.value) { meldung(fehler, "Bitte dein Passwort eingeben."); passwort.focus(); return; }
      void beschaeftigt(knopf, async () => {
        try {
          const j = await api("pause", { dauer, umfang: "normal", ...(passwort ? { passwort: passwort.value } : {}) });
          dialog.close();
          await fertig(j.bis);
        } catch (err) {
          if (err instanceof AbgemeldetFehler) return;
          meldung(fehler, err.message);
          if (passwort) { passwort.value = ""; passwort.focus(); }
        }
      });
    });
    return knopf;
  });
  dialog = regelDialog("Sperren pausieren",
    h("p", { class: "muted", text: "Wie lange? Jede Pause endet von selbst." }),
    passwortFeld,
    h("div", { class: "pause-dauern" }, knoepfe),
    h("label", { class: "regel-check" }, alle, "Auch erweiterte Sperren (Einrichtungsschlüssel)"),
    fehler);
  dialog.addEventListener("close", () => { if (passwort) passwort.value = ""; });
  (passwort || knoepfe[1]).focus();
}
