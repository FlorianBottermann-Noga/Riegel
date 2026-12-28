"use strict";

// Passwords stay in the form until the local service has checked the account.
// Only a signal to re-check the service travels between windows.
let appZugang = null;
let appPruefung = null;
let appWechselt = false;
let appAnfrage = false;
let appNachPasswortSperren = false;
const appSperrmarke = "riegel.sperren.ausstehend";
function appSperreAusstehend() {
  try { return localStorage.getItem(appSperrmarke) === "1"; } catch { return false; }
}
function appSperreMerken(offen) {
  try {
    if (offen) localStorage.setItem(appSperrmarke,"1");
    else localStorage.removeItem(appSperrmarke);
  } catch { /* The local backend remains authoritative when storage is disabled. */ }
}
const appKanal = typeof BroadcastChannel === "function" ? new BroadcastChannel("riegel-app-zugang") : null;

function appNurZugangsfenster() {
  return !!window.chrome?.webview && new URLSearchParams(location.search).get("zugang") === "1";
}
function appZugangSetzen(state) {
  appZugang = state;
  document.documentElement.dataset.appRolle = state.rolle;
  zustand.passwortFestgelegt = state.passwort_festgelegt;
}
async function appDienst(path, data) {
  return lokalerDienst("/api/app/" + path, data);
}
async function lokalerDienst(url, data) {
  const options = {cache:"no-store", credentials:"same-origin", headers:{"X-SAInfra":"1"}};
  if (data !== undefined) {
    options.method = "POST";
    options.body = JSON.stringify(data);
    options.headers["Content-Type"] = "application/json";
  }
  let response;
  try {
    if (url === "/api/app/zugang") options.signal = AbortSignal.timeout(5000);
    response = await fetch(url, options);
  } catch {
    throw new Error("Der lokale Riegel-Dienst ist nicht erreichbar.");
  }
  let result;
  try { result = await response.json(); } catch { throw new Error("Der lokale Riegel-Dienst antwortet nicht."); }
  if (!response.ok) throw new Error(result?.fehler || "Der Vorgang konnte nicht abgeschlossen werden.");
  return result;
}
async function appZugangLesen() {
  const state = await appDienst("zugang");
  if (!state || !["gesperrt","admin"].includes(state.rolle) || typeof state.gesichert !== "boolean") {
    throw new Error("Die Zugangsprüfung ist nicht verfügbar.");
  }
  return state;
}
function appIdentisch(a,b) {
  return a.rolle === b.rolle && a.konto_id === b.konto_id && a.sitzung === b.sitzung;
}
function appTeilen() {
  if (appKanal) appKanal.postMessage("pruefen");
}
function appFilterEntwuerfeSchliessen() {
  try {
    for (const key of Object.keys(sessionStorage)) {
      if (key.startsWith("sainfra.website.entwurf")) sessionStorage.removeItem(key);
    }
  } catch { /* Browser storage can be disabled. */ }
}
function appPrivatesSchliessen() {
  ++zustand.seitenNr;
  appFilterEntwuerfeSchliessen();
  stoppeAlles();
  filterPrivatSperren(false);
  for (const dialog of document.querySelectorAll("dialog[open]")) dialog.close();
  for (const field of document.querySelectorAll('input[type="password"]')) field.value = "";
  for (const id of ["druck","toast","w-schluessel","d-f-text"]) $(id)?.replaceChildren();
  zustand.frageAktion = zustand.schluesselAktion = null;
  document.documentElement.removeAttribute("data-app-prueft");
  $("app").replaceChildren();
}
function appNeuLaden() {
  if (appWechselt) return;
  appWechselt = true;
  appPrivatesSchliessen();
  location.reload();
}
function appOeffnet() {
  $("app").replaceChildren(h("p",{class:"laden",role:"status",text:"Riegel wird geöffnet …"}));
}
// A renderer must not continue to display the previous session after a lock or login.
// Discarding the entire document also drops late callbacks, module caches and timers.
async function appZugangPruefen() {
  if (!appZugang || appWechselt || appAnfrage || document.hidden) return;
  if (appPruefung) return appPruefung;
  appPruefung = (async () => {
    try {
      const current = await appZugangLesen();
      if (appAnfrage || appWechselt) return;
      if (appSperreAusstehend() && current.rolle !== "gesperrt") return appSperren();
      if (!appIdentisch(appZugang,current)) return appNeuLaden();
      appZugangSetzen(current);
      document.documentElement.removeAttribute("data-app-prueft");
    } catch {
      if (appWechselt || appAnfrage) return;
      appPrivatesSchliessen();
      appZugang = null;
      document.documentElement.dataset.appRolle = "gesperrt";
      appSperrRahmen("Verbindung unterbrochen",
        h("p",{text:"Der Riegel-Dienst antwortet nicht. Bitte gleich noch einmal versuchen."}),
        h("button",{type:"button",class:"btn btn-primary",text:"Erneut prüfen",onclick:appNeuLaden}));
    } finally { appPruefung = null; }
  })();
  return appPruefung;
}
window.appZugangPruefen = appZugangPruefen;
window.addEventListener("storage",event => {
  if (event.key === appSperrmarke && event.newValue === "1" && appZugang && !appAnfrage) {
    // Cover other windows immediately. The initiating tab carries out the transition.
    document.documentElement.dataset.appPrueft = "1";
    void appZugangPruefen();
  }
});
appKanal?.addEventListener("message", () => { void appZugangPruefen(); });
window.addEventListener("pageshow",event => { if (event.persisted && appZugang) appNeuLaden(); });
window.addEventListener("focus",appZugangPruefen);
document.addEventListener("visibilitychange",() => {
  if (!appZugang) return;
  if (document.hidden && appZugang.gesichert) document.documentElement.dataset.appPrueft = "1";
  if (!document.hidden) void appZugangPruefen();
});
setInterval(appZugangPruefen,2500);

function appSperrknopf() {
  return symbolKnopf("Riegel sperren","lock",{id:"app-sperren",onclick:appSperren});
}
async function appSperren() {
  if (appAnfrage || appWechselt || !appZugang) return;
  if (appZugang.rolle === "admin" && !appZugang.passwort_festgelegt) {
    appNachPasswortSperren = true;
    geheZu("einstellungen/passwort");
    toast("Zum Sperren erst ein Passwort festlegen.");
    return;
  }
  appAnfrage = true;
  appSperreMerken(true);
  // Hide the previous screen before the network round-trip.
  appPrivatesSchliessen();
  appSperrRahmen("Riegel wird gesperrt", h("p",{role:"status",text:"Einen Moment …"}));
  try {
    await appDienst("sperren",{});
    appSperreMerken(false);
    appTeilen();
    appNeuLaden();
  } catch (error) {
    // Another window may already have completed the pending lock.
    try {
      if ((await appZugangLesen()).rolle === "gesperrt") {
        appSperreMerken(false);
        return appNeuLaden();
      }
    } catch { /* The retry below keeps the screen closed while offline. */ }
    appSperrRahmen("Sperren ausstehend",h("p",{role:"alert",text:error.message}),
      h("button",{type:"button",class:"btn btn-primary",text:"Erneut sperren",onclick:appSperren}));
  } finally { appAnfrage = false; }
}
function appSperrRahmen(title,...children) {
  document.title = title + " · Riegel";
  $("app").replaceChildren(h("main",{class:"app-lock-screen","data-app-locked":""},
    h("section",{class:"app-lock-panel","aria-labelledby":"app-sperr-titel"},
      h("div",{class:"app-lock-brand"},marke()),
      h("div",{class:"app-lock-heading"},ikon("lock"),h("h1",{id:"app-sperr-titel",text:title})),
      ...children)));
}
function appSperrfenster() {
  appSperreMerken(false);
  const password = h("input",{type:"password",autocomplete:"current-password",required:true,maxlength:200});
  const warning = h("p",{class:"meldung",role:"alert"});
  const submit = h("button",{id:"app-entsperren",type:"submit",class:"btn btn-primary",text:"Entsperren"});
  const vergessen = h("button",{id:"app-vergessen",type:"button",class:"link-knopf",text:"Passwort vergessen?",
    onclick:() => appSperrRahmen("Neues Passwort",passwortVergessenFormular({zurueck:appSperrfenster}))});
  const form = h("form",{class:"stack",novalidate:true},
    feldzeile(feld("app-passwort","Passwort",password),submit),
    warning,vergessen);
  form.addEventListener("submit",async event => {
    event.preventDefault();
    if (appAnfrage) return;
    warning.textContent = "";
    if (!password.value) { warning.textContent = "Bitte dein Passwort eingeben."; return password.focus(); }
    appAnfrage = true;
    submit.disabled = true;
    try {
      await appDienst("entsperren",{passwort:password.value});
      password.value = "";
      appTeilen();
      appNeuLaden();
    } catch (error) {
      warning.textContent = error.message;
      password.value = "";
      password.focus();
    } finally { submit.disabled = false; appAnfrage = false; }
  });
  appFilterEntwuerfeSchliessen();
  appSperrRahmen("Riegel ist gesperrt",form);
  password.focus();
}

// Vergessenes Adminpasswort: Mit dem Einrichtungsschlüssel legt man hier am Rechner ein neues
// fest. Riegel beendet dabei alle bisherigen Sitzungen und meldet dieses Fenster neu an.
function passwortVergessenFormular({zurueck, fertig}) {
  const schluessel = h("input",{type:"text",class:"schluesselfeld",autocomplete:"off",autocapitalize:"characters",
    spellcheck:"false",maxlength:40,required:true,placeholder:"XXXXX-XXXXX-XXXXX-XXXXX-XXXXX"});
  const neu = h("input",{type:"password",autocomplete:"new-password",maxlength:200,required:true});
  const wieder = h("input",{type:"password",autocomplete:"new-password",maxlength:200,required:true});
  const warning = h("p",{class:"meldung",role:"alert"});
  neu.placeholder = "mindestens 10 Zeichen";
  const submit = h("button",{id:"vergessen-speichern",type:"submit",class:"btn btn-primary",text:"Festlegen"});
  const form = h("form",{class:"stack",novalidate:true},
    h("button",{type:"button",class:"btn btn-quiet btn-zurueck",onclick:zurueck},ikon("chevron-left"),h("span",{text:"Zurück"})),
    h("p",{text:"Mit deinem Einrichtungsschlüssel legst du ein neues Passwort fest."}),
    feld("vergessen-schluessel","Einrichtungsschlüssel",schluessel),
    feldzeile(feld("vergessen-neu","Neues Passwort",neu),feld("vergessen-wieder","Wiederholen",wieder),submit),
    warning);
  form.addEventListener("submit",async event => {
    event.preventDefault();
    if (appAnfrage) return;
    warning.textContent = "";
    if (!schluessel.value.trim()) { warning.textContent = "Bitte den Einrichtungsschlüssel eingeben."; return schluessel.focus(); }
    if (Array.from(neu.value).length < 10) { warning.textContent = PASSWORT_ZU_KURZ; return neu.focus(); }
    if (neu.value !== wieder.value) { warning.textContent = PASSWORT_VERSCHIEDEN; return wieder.focus(); }
    appAnfrage = true;
    submit.disabled = true;
    try {
      await lokalerDienst("/api/konto/zuruecksetzen",{schluessel:schluessel.value,neu:neu.value});
      schluessel.value = neu.value = wieder.value = "";
      if (fertig) return await fertig();
      appTeilen();
      appNeuLaden();
    } catch (error) {
      warning.textContent = error.message;
      schluessel.focus();
    } finally { submit.disabled = false; appAnfrage = false; }
  });
  setTimeout(() => schluessel.focus());
  return form;
}
