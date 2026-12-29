"use strict";

/*
 * Riegel – Oberfläche des Webfilters.
 *
 * Ohne Rahmenwerk, gestaltet nach docs/gestaltung.md: Einrichtung → Anmeldung →
 * Anwendung mit Kopfleiste (vier Bereiche als Reiter, rechts Zustand, Pause und
 * Sperren), am Handy unten eine Tableiste. Jede Seite beginnt mit einem Seitenkopf;
 * Unterseiten führen mit „‹ Zurück“ eine Ebene hoch. Hell und dunkel folgen dem
 * Betriebssystem.
 */

const $ = (id) => document.getElementById(id);

const zustand = {
  version: "",
  status: null,
  statusFehler: false,
  seitenNr: 0,
  aufraeumen: [],
  schluesselAktion: null,
  frageAktion: null,
  shell: false,
  passwortFestgelegt: false,
  statusTimer: 0,
};

// ---------- Bausteine ----------

/** Element bauen: h("div", { class: "x", text: "…", onclick: fn }, kind, …). */
function h(tag, eig, ...kinder) {
  const e = document.createElement(tag);
  const spaeter = {};
  for (const [k, v] of Object.entries(eig || {})) {
    if (v === null || v === undefined || v === false) continue;
    if (k === "class") e.className = v;
    else if (k === "text") e.textContent = v;
    else if (k === "dataset") Object.assign(e.dataset, v);
    else if (k.startsWith("on") && typeof v === "function") e.addEventListener(k.slice(2), v);
    else if (k === "value" || k === "checked") spaeter[k] = v;
    else e.setAttribute(k, v === true ? "" : v);
  }
  for (const kind of kinder.flat(Infinity)) {
    if (kind === null || kind === undefined || kind === false) continue;
    e.append(kind instanceof Node ? kind : String(kind));
  }
  Object.assign(e, spaeter);
  return e;
}

const SVG = "http://www.w3.org/2000/svg";

// Eigene Symbole im 24er-Raster mit einer feinen Linie (docs/gestaltung.md „Symbole“).
const IKONEN = {
  globe: [["circle", { cx: 12, cy: 12, r: 8.5 }], ["path", { d: "M3.5 12h17" }], ["path", { d: "M12 3.5c2.2 2.4 3.4 5.2 3.4 8.5s-1.2 6.1-3.4 8.5c-2.2-2.4-3.4-5.2-3.4-8.5S9.8 5.9 12 3.5Z" }]],
  gear: [["path", { d: "M10.41 5.59 10.79 3.49h2.42l.38 2.1 1.81.76 1.76-1.23 1.72 1.72-1.23 1.76.76 1.81 2.1.38v2.42l-2.1.38-.76 1.81 1.23 1.76-1.72 1.72-1.76-1.23-1.81.76-.38 2.1h-2.42l-.38-2.1-1.81-.76-1.76 1.23-1.72-1.72 1.23-1.76-.76-1.81-2.1-.38v-2.42l2.1-.38.76-1.81-1.23-1.76 1.72-1.72 1.76 1.23Z" }], ["circle", { cx: 12, cy: 12, r: 2.75 }]],
  lock: [["rect", { x: 5.5, y: 10.5, width: 13, height: 9.5, rx: 2 }], ["path", { d: "M8.5 10.5V8a3.5 3.5 0 0 1 7 0v2.5" }]],
  "lock-open": [["rect", { x: 5.5, y: 10.5, width: 13, height: 9.5, rx: 2 }], ["path", { d: "M8.5 10.5V8a3.5 3.5 0 0 1 6.8-1.2" }]],
  key: [["circle", { cx: 8.5, cy: 15.5, r: 3.5 }], ["path", { d: "m11 13 8-8" }], ["path", { d: "m16 8 2.2 2.2" }], ["path", { d: "m13.6 10.4 1.6 1.6" }]],
  shield: [["path", { d: "M12 3.5 5.5 6v5.5c0 4 2.7 7.3 6.5 8.8 3.8-1.5 6.5-4.8 6.5-8.8V6Z" }]],
  "shield-check": [["path", { d: "M12 3.5 5.5 6v5.5c0 4 2.7 7.3 6.5 8.8 3.8-1.5 6.5-4.8 6.5-8.8V6Z" }], ["path", { d: "m9.2 12.2 2 2 3.8-4" }]],
  "eye-off": [["path", { d: "M6.2 6.9C4.1 8.4 2.9 10.7 2.5 12c.9 2.6 4.3 6.5 9.5 6.5 1.7 0 3.2-.4 4.4-1.1M9.6 5.8c.8-.2 1.6-.3 2.4-.3 5.2 0 8.6 3.9 9.5 6.5-.3.9-1 2.2-2 3.3" }], ["path", { d: "M10 10a2.8 2.8 0 0 0 4 4" }], ["path", { d: "m4 4 16 16" }]],
  clock: [["circle", { cx: 12, cy: 12, r: 8.5 }], ["path", { d: "M12 7.5V12l3 2" }]],
  dots: [["circle", { cx: 6, cy: 12, r: 1 }], ["circle", { cx: 12, cy: 12, r: 1 }], ["circle", { cx: 18, cy: 12, r: 1 }]],
  link: [["path", { d: "M10 14a4 4 0 0 0 5.7 0l2.8-2.8a4 4 0 0 0-5.7-5.7l-1.1 1.1" }], ["path", { d: "M14 10a4 4 0 0 0-5.7 0l-2.8 2.8a4 4 0 0 0 5.7 5.7l1.1-1.1" }]],
  sliders: [["path", { d: "M4.5 8h9M17.5 8h2M4.5 16h2M10.5 16h9" }], ["circle", { cx: 15.5, cy: 8, r: 2 }], ["circle", { cx: 8.5, cy: 16, r: 2 }]],
  "chevron-right": [["path", { d: "m9.5 7 5 5-5 5" }]],
  "chevron-left": [["path", { d: "m14.5 7-5 5 5 5" }]],
  "chevron-down": [["path", { d: "m7 9.5 5 5 5-5" }]],
  geraete: [["rect", { x: 2.5, y: 5, width: 12.5, height: 9, rx: 1.5 }], ["path", { d: "M6.5 18.5h4.5M8.75 14v4.5" }], ["rect", { x: 17, y: 8.5, width: 4.5, height: 10, rx: 1.2 }]],
  x: [["path", { d: "m7 7 10 10M17 7 7 17" }]],
  wifi: [["path", { d: "M4 9.5a11.5 11.5 0 0 1 16 0" }], ["path", { d: "M7 12.8a7.2 7.2 0 0 1 10 0" }], ["path", { d: "M10 16a3 3 0 0 1 4 0" }], ["circle", { cx: 12, cy: 19, r: 0.6 }]],
  // Geräte je Art: so sieht ein typisches Gerät aus.
  iphone: [["rect", { x: 6.5, y: 2.5, width: 11, height: 19, rx: 2.8 }], ["path", { d: "M10.5 5.3h3" }]],
  android: [["rect", { x: 6.5, y: 2.5, width: 11, height: 19, rx: 1.8 }], ["circle", { cx: 12, cy: 5.3, r: 0.7 }]],
  tablet: [["rect", { x: 3.5, y: 3.5, width: 17, height: 17, rx: 2 }], ["circle", { cx: 12, cy: 5.9, r: 0.6 }]],
  laptop: [["rect", { x: 4.5, y: 5, width: 15, height: 10, rx: 1.2 }], ["path", { d: "M2.5 18.5h19" }], ["path", { d: "m8.2 8.3 2.2 1.7-2.2 1.7" }], ["path", { d: "M12 11.7h3.5" }]],
  pc: [["rect", { x: 2.5, y: 4.5, width: 13, height: 9.5, rx: 1.2 }], ["path", { d: "M6.5 18.5h5M9 14v4.5" }], ["rect", { x: 17.5, y: 4.5, width: 4, height: 14, rx: 1 }], ["path", { d: "M19.5 7.5v.01" }]],
  chromebook: [["rect", { x: 4.5, y: 5, width: 15, height: 10, rx: 1.2 }], ["path", { d: "M2.5 18.5h19" }], ["circle", { cx: 12, cy: 10, r: 2.4 }]],
  // Handlungen
  copy: [["rect", { x: 8.5, y: 8.5, width: 11, height: 11, rx: 2 }], ["path", { d: "M15.5 8.5v-2a2 2 0 0 0-2-2h-7a2 2 0 0 0-2 2v7a2 2 0 0 0 2 2h2" }]],
  check: [["path", { d: "m5.5 12.5 4 4 9-9" }]],
  erlaubt: [["circle", { cx: 12, cy: 12, r: 8.5 }], ["path", { d: "m8.5 12.3 2.4 2.4 4.7-4.9" }]],
  qr: [["rect", { x: 4, y: 4, width: 6, height: 6, rx: 1 }], ["rect", { x: 14, y: 4, width: 6, height: 6, rx: 1 }], ["rect", { x: 4, y: 14, width: 6, height: 6, rx: 1 }], ["path", { d: "M14 14h2.5v2.5H14zM17.5 17.5H20V20h-2.5z" }]],
  terminal: [["rect", { x: 3.5, y: 5, width: 17, height: 14, rx: 2 }], ["path", { d: "m7.5 10 2.5 2-2.5 2" }], ["path", { d: "M12.5 14.5h4" }]],
  cloud: [["path", { d: "M7 18.5h10a3.75 3.75 0 0 0 .6-7.45A5.5 5.5 0 0 0 7 9.6a4.45 4.45 0 0 0 0 8.9Z" }], ["path", { d: "M12 16v-5" }], ["path", { d: "m9.75 13.25 2.25-2.25 2.25 2.25" }]],
  download: [["path", { d: "M12 4.5v10" }], ["path", { d: "m7.5 10.5 4.5 4.5 4.5-4.5" }], ["path", { d: "M5 19.5h14" }]],
  trash: [["path", { d: "M5 7h14" }], ["path", { d: "M9.5 7V5.2c0-.4.3-.7.7-.7h3.6c.4 0 .7.3.7.7V7" }], ["path", { d: "m7 7 .8 11.6c.1.8.7 1.4 1.5 1.4h5.4c.8 0 1.4-.6 1.5-1.4L17 7" }], ["path", { d: "M10.5 10.5v6M13.5 10.5v6" }]],
  refresh: [["path", { d: "M19.5 12a7.5 7.5 0 1 1-2.2-5.3" }], ["path", { d: "M19.5 4.5v4h-4" }]],
  verlauf: [["path", { d: "M4.5 12a7.5 7.5 0 1 0 2.2-5.3" }], ["path", { d: "M4.5 4.5v4h4" }], ["path", { d: "M12 8v4.2l2.8 1.8" }]],
  printer: [["path", { d: "M7 9V4.5h10V9" }], ["path", { d: "M7 16.5H5.5a1.5 1.5 0 0 1-1.5-1.5v-4.5A1.5 1.5 0 0 1 5.5 9h13a1.5 1.5 0 0 1 1.5 1.5V15a1.5 1.5 0 0 1-1.5 1.5H17" }], ["rect", { x: 7, y: 13.5, width: 10, height: 6, rx: 0.8 }]],
  pause: [["path", { d: "M9.5 7v10M14.5 7v10" }]],
  play: [["path", { d: "M8.5 6.5v11l9-5.5Z" }]],
  plus: [["path", { d: "M12 6v12M6 12h12" }]],
  eye: [["path", { d: "M2.5 12c.9-2.6 4.3-6.5 9.5-6.5s8.6 3.9 9.5 6.5c-.9 2.6-4.3 6.5-9.5 6.5S3.4 14.6 2.5 12Z" }], ["circle", { cx: 12, cy: 12, r: 2.8 }]],
  // Einstellungen
  passwort: [["rect", { x: 3, y: 7.5, width: 18, height: 9, rx: 2 }], ["circle", { cx: 8, cy: 12, r: 1 }], ["circle", { cx: 12, cy: 12, r: 1 }], ["circle", { cx: 16, cy: 12, r: 1 }]],
  info: [["circle", { cx: 12, cy: 12, r: 8.5 }], ["path", { d: "M12 11v5" }], ["path", { d: "M12 8v.01" }]],
  suche: [["circle", { cx: 10.5, cy: 10.5, r: 6 }], ["path", { d: "m15 15 5 5" }]],
  alert: [["path", { d: "M10.3 4.6 3.2 17a2 2 0 0 0 1.7 3h14.2a2 2 0 0 0 1.7-3L13.7 4.6a2 2 0 0 0-3.4 0Z" }], ["path", { d: "M12 9.5v4" }], ["path", { d: "M12 16.5v.01" }]],
  doc: [["path", { d: "M7 3.5h7l4 4v12a1 1 0 0 1-1 1H7a1 1 0 0 1-1-1v-15a1 1 0 0 1 1-1Z" }], ["path", { d: "M14 3.5v4h4" }], ["path", { d: "M9 12h6M9 15.5h6" }]],
  code: [["path", { d: "m8.5 8-4 4 4 4" }], ["path", { d: "m15.5 8 4 4-4 4" }], ["path", { d: "m13.5 5.5-3 13" }]],
};

/** Symbol je Geräteart. */
const ART_SYMBOL = { ios: "iphone", android: "android", "android-tablet": "tablet", linux: "laptop", windows: "pc", chromebook: "chromebook" };

/** Symbol aus IKONEN; ohne Text daneben braucht der umgebende Knopf ein aria-label. */
function ikon(name, klasse = "") {
  const s = document.createElementNS(SVG, "svg");
  s.setAttribute("viewBox", "0 0 24 24");
  s.setAttribute("aria-hidden", "true");
  s.setAttribute("focusable", "false");
  s.setAttribute("class", ("ikon " + klasse).trim());
  for (const [tag, attr] of IKONEN[name] || []) {
    const p = document.createElementNS(SVG, tag);
    for (const [k, v] of Object.entries(attr)) p.setAttribute(k, v);
    s.append(p);
  }
  return s;
}

/** Das Riegel-Zeichen: gewölbte Tür mit Schiebe-Riegel (wie web/icon.svg). */
function logo() {
  const s = document.createElementNS(SVG, "svg");
  s.setAttribute("viewBox", "0 0 24 24");
  s.setAttribute("aria-hidden", "true");
  s.setAttribute("focusable", "false");
  s.setAttribute("class", "logo");
  const p = document.createElementNS(SVG, "path");
  p.setAttribute("d", "M4.75 20.5V8.25a4.75 4.75 0 0 1 9.5 0v3.5M14.25 14.75v5.75");
  const r = document.createElementNS(SVG, "rect");
  for (const [k, v] of Object.entries({ x: 8.75, y: 11.75, width: 10.5, height: 3, rx: 1.5 })) r.setAttribute(k, v);
  s.append(p, r);
  return s;
}

/** Zeichen auf der blauen Kachel (wie das App-Symbol) mit der Wortmarke „Riegel“. */
function marke(eig = {}) {
  return h(eig.href ? "a" : "div", { class: "brand", href: eig.href, "aria-label": eig.href ? "Riegel – zur Startseite" : null },
    h("span", { class: "logo-kachel" }, logo()),
    h("span", { class: "wortmarke" }, h("span", { class: "markenname", text: "Riegel" })));
}

/**
 * Kopf einer Seite: optional „‹ Zurück“ eine Ebene hoch, dann Titel und höchstens ein Satz,
 * rechts die wichtigste Handlung. Mit symbol steht eine Kachel vor dem Titel (etwa bei Geräten).
 */
function seitenkopf({ titel, text, zurueck, aktion, symbol }) {
  return [
    zurueck ? h("a", { class: "zurueck", href: "#/" + zurueck[0] }, ikon("chevron-left"), h("span", { text: zurueck[1] })) : null,
    h("header", { class: "seitenkopf" + (symbol ? " mit-symbol" : "") },
      symbol ? kachel(symbol) : null,
      h("div", { class: "seitenkopf-text" }, h("h1", { id: "seitentitel", text: titel }), text ? h("p", { text }) : null),
      aktion ? h("div", { class: "seitenkopf-aktionen" }, aktion) : null),
  ];
}

/** Überschrift über einer Gruppe von Tafeln. */
const gruppeTitel = (text, id) => h("h2", { class: "gruppe-titel", id, text });

/** Zeile einer Liste in einer Tafel: Symbol, Titel und ein Satz, rechts Zustand und Pfeil. Sie führt zur Unterseite. */
function listenZeile({ href, id, symbol, titel, text, ende }) {
  return h("li", {}, h("a", { class: "listen-zeile", href, id },
    symbol ? kachel(symbol) : null,
    h("span", { class: "zeile-haupt" }, h("strong", { text: titel }), text ? h("small", { text }) : null),
    h("span", { class: "zeile-ende" }, ende, ikon("chevron-right", "pfeil"))));
}

/** Zustand als getönte Pille: an (grün), warn (Bernstein), aus (rot), sonst grau. */
function pille([text, art]) {
  return h("span", { class: "pille", dataset: art ? { art } : {}, text });
}

// ---------- Schnittstelle ----------

class AbgemeldetFehler extends Error {}

async function api(pfad, daten, nochmal = true) {
  const opt = daten === undefined ? {} : {
    method: "POST",
    headers: { "Content-Type": "application/json", "X-SAInfra": "1" },
    body: JSON.stringify(daten),
  };
  const ansichtToken = filterAnsichtToken;
  opt.headers = { ...(opt.headers || {}), ...filterAnsichtKopf() };
  let antwort;
  try {
    antwort = await fetch("/api/" + pfad, opt);
  } catch {
    throw new Error("Der Webfilter ist nicht erreichbar.");
  }
  let json = {};
  try { json = await antwort.json(); } catch { /* leer */ }
  if ((json.code === "app_gesperrt" || json.code === "app_rechte") && appZugang) {
    void appZugangPruefen();
    throw new AbgemeldetFehler(json.fehler || "Melde dich mit deinem Konto an.");
  }
  filterAntwortPruefen(antwort, json, ansichtToken);
  if (antwort.status === 401 && json.code === "anmelden") {
    abgemeldet();
    throw new AbgemeldetFehler(json.fehler || "Bitte melde dich an.");
  }
  if (antwort.status === 429 && nochmal && /^Bitte kurz warten/.test(json.fehler || "")) {
    // Nach einem falschen Schlüssel bremst der Webfilter eine Sekunde – einmal automatisch wiederholen.
    await new Promise((r) => setTimeout(r, 1100));
    return api(pfad, daten, false);
  }
  if (!antwort.ok) throw new Error(json.fehler || "Fehler " + antwort.status);
  return json;
}

// Läuft die Sitzung ab, landet man wieder auf der Anmeldung statt in leeren Ansichten.
let abmeldungLaeuft = false;
function abgemeldet() {
  if (abmeldungLaeuft) return;
  abmeldungLaeuft = true;
  filterPrivatSperren();
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  setTimeout(() => { abmeldungLaeuft = false; start(); }, 0);
}

// ---------- Hilfen ----------

function meldung(id, text, gut = false) {
  const e = typeof id === "string" ? $(id) : id;
  if (!e) return;
  e.textContent = text || "";
  e.classList.toggle("gut", gut);
}

// Die Meldung liegt als Popover in der obersten Ebene, also auch über einem offenen Fenster.
let toastTimer;
function toast(text) {
  const t = $("toast");
  try { if (t.matches(":popover-open")) t.hidePopover(); t.showPopover(); } catch { /* ohne Popover bleibt sie unter Fenstern */ }
  t.textContent = text;
  t.classList.add("zeigen");
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => t.classList.remove("zeigen"), 2800);
}

// Während der Arbeit steht „Moment …“ im Knopf; danach kommen Symbol und Text zurück.
async function beschaeftigt(knopf, fn) {
  const alt = knopf ? [...knopf.childNodes] : [];
  if (knopf) { knopf.disabled = true; knopf.replaceChildren("Moment …"); }
  try { return await fn(); } finally { if (knopf) { knopf.disabled = false; knopf.replaceChildren(...alt); } }
}

/** Knopf mit Symbol links: knopfMit("Kopieren", "copy", { class: "btn btn-small", onclick }). Mit href ein Link. */
function knopfMit(text, symbol, eig = {}) {
  return h(eig.href ? "a" : "button", { type: eig.href ? null : "button", class: "btn", ...eig },
    symbol ? ikon(symbol) : null, h("span", { text }));
}

/** Knopf nur mit Symbol; Name und Tooltip kommen aus dem Text. */
function symbolKnopf(text, symbol, eig = {}) {
  return h("button", { type: "button", class: "icon-btn", "aria-label": text, title: text, ...eig }, ikon(symbol));
}

/** Felder in einer Zeile, der Knopf am Ende auf Höhe der Eingaben. Schmal rutscht er rechtsbündig darunter. */
const feldzeile = (...teile) => h("div", { class: "feldzeile" }, teile);

/** Symbol in einer ruhigen Kachel, etwa vor einem Titel oder einem Gerät. */
const kachel = (name, klasse = "") => ikon(name, ("symbol-kachel " + klasse).trim());

const zahl = (n) => Number(n || 0).toLocaleString("de-DE");

function uhrzeit(iso) {
  const d = new Date(iso);
  const heute = new Date();
  const morgen = new Date(); morgen.setDate(heute.getDate() + 1);
  const zeit = d.toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" }) + " Uhr";
  if (d.toDateString() === heute.toDateString()) return zeit;
  if (d.toDateString() === morgen.toDateString()) return "morgen, " + zeit;
  return d.toLocaleDateString("de-DE", { weekday: "short", day: "numeric", month: "numeric" }) + ", " + zeit;
}

function feld(id, beschriftung, eingabe, hinweis) {
  eingabe.id = id;
  return h("div", { class: "field" },
    h("label", { for: id, text: beschriftung }),
    eingabe,
    hinweis ? h("p", { class: "field-hint", text: hinweis }) : null);
}

function schluesselEingabe(eig = {}) {
  return h("input", Object.assign({
    class: "schluesselfeld", autocomplete: "off", autocapitalize: "characters", spellcheck: "false",
    placeholder: "XXXXX-XXXXX-XXXXX-XXXXX-XXXXX",
  }, eig));
}

function fehlerkasten() {
  return h("div", { class: "notice notice-error", role: "alert", hidden: true });
}
function zeigeFehler(kasten, text) {
  kasten.textContent = text || "";
  kasten.hidden = !text;
}

// ---------- Schlüssel sichern: kopieren, Datei, drucken ----------

/** Die drei Wege, einen Schlüssel zu sichern; der Schlüssel steht im Element mit der Kennung quelle. */
function schluesselKnoepfe(quelle) {
  return h("div", { class: "aktionen" },
    knopfMit("Kopieren", "copy", { class: "btn btn-small", "data-aktion": "kopieren", "data-quelle": quelle }),
    knopfMit("Als Datei", "download", { class: "btn btn-small", "data-aktion": "datei", "data-quelle": quelle }),
    knopfMit("Drucken", "printer", { class: "btn btn-small", "data-aktion": "drucken", "data-quelle": quelle }));
}

function kopiere(text, knopf) {
  const fertig = () => {
    if (!knopf || knopf.dataset.kopiert) return;
    const alt = [...knopf.childNodes];
    knopf.dataset.kopiert = "1";
    knopf.replaceChildren(ikon("check"), h("span", { text: "Kopiert" }));
    setTimeout(() => { knopf.replaceChildren(...alt); delete knopf.dataset.kopiert; }, 1600);
  };
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(text).then(fertig, () => kopiereAlt(text, knopf) && fertig());
  } else if (kopiereAlt(text, knopf)) {
    fertig();
  } else {
    toast("Kopieren geht hier nicht. Bitte markieren und abschreiben.");
  }
}

// Fallback für http:// im Heimnetz (dort gibt es keine Clipboard-API).
function kopiereAlt(text, knopf) {
  const ta = document.createElement("textarea");
  ta.value = text;
  ta.setAttribute("readonly", "");
  ta.style.position = "fixed";
  ta.style.opacity = "0";
  // Innerhalb eines offenen Dialogs anhängen – außerhalb blockiert der Browser die Auswahl.
  ((knopf && knopf.closest("dialog")) || document.body).appendChild(ta);
  ta.select();
  ta.setSelectionRange(0, text.length);
  let ok = false;
  try { ok = document.execCommand("copy"); } catch { ok = false; }
  ta.remove();
  return ok;
}

function schluesselText(schluessel) {
  return [
    "Riegel – Einrichtungsschlüssel", "", schluessel, "",
    "Erstellt am " + new Date().toLocaleString("de-DE") + " für " + location.host,
    "Für erweiterte Sperren und ein vergessenes Passwort. Dauerhaft behalten.",
    "Sicher und nicht auf diesem Rechner aufbewahren.", "",
  ].join("\n");
}

function speichereDatei(schluessel) {
  const blob = new Blob([schluesselText(schluessel)], { type: "text/plain;charset=utf-8" });
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = "sainfra-einrichtungsschluessel.txt";
  document.body.appendChild(a);
  a.click(); a.remove();
  setTimeout(() => URL.revokeObjectURL(a.href), 2000);
}

function drucke(schluessel) {
  const d = $("druck");
  d.replaceChildren(h("h1", { text: "Riegel – Einrichtungsschlüssel" }),
    h("div", { class: "schluessel", text: schluessel }),
    h("p", { text: "Für erweiterte Sperren und ein vergessenes Passwort. Dauerhaft behalten." }));
  document.body.classList.add("druckt");
  window.print();
}
window.addEventListener("afterprint", () => { document.body.classList.remove("druckt"); $("druck").replaceChildren(); });

document.addEventListener("click", (e) => {
  const knopf = e.target.closest("[data-aktion]");
  if (!knopf) return;
  const quelle = $(knopf.dataset.quelle);
  const schluessel = quelle ? quelle.textContent.trim() : "";
  if (!schluessel) return;
  ({ kopieren: () => kopiere(schluessel, knopf), datei: () => speichereDatei(schluessel), drucken: () => drucke(schluessel) })[knopf.dataset.aktion]();
});

// Die festen Fenster aus index.html bekommen dasselbe Kreuz wie alle anderen.
for (const k of document.querySelectorAll(".sheet-close")) k.replaceChildren(ikon("x"));

document.addEventListener("click", (e) => {
  if (e.target.closest("[data-schliessen]")) e.target.closest("dialog").close();
});

// ---------- Fenster: Schlüssel abfragen, Rückfrage ----------

/** Fragt den Entsperr-Schlüssel ab und führt damit eine Aktion aus. */
function frageSchluessel({ titel, text = "Dafür braucht es den Einrichtungsschlüssel.", knopf = "Bestätigen", aktion }) {
  zustand.schluesselAktion = aktion;
  $("d-e-titel").textContent = titel;
  $("d-e-unter").textContent = text;
  $("d-e-knopf").textContent = knopf;
  $("d-e-eingabe").value = "";
  meldung("d-e-meldung", "");
  $("d-entsperren").showModal();
  $("d-e-eingabe").focus();
}

$("d-e-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  meldung("d-e-meldung", "");
  const aktion = zustand.schluesselAktion;
  if (!aktion) return;
  await beschaeftigt($("d-e-knopf"), async () => {
    try {
      await aktion($("d-e-eingabe").value);
      $("d-e-eingabe").value = "";
      $("d-entsperren").close();
    } catch (err) {
      if (!(err instanceof AbgemeldetFehler)) meldung("d-e-meldung", err.message);
    }
  });
});
$("d-entsperren").addEventListener("close", () => { $("d-e-eingabe").value = ""; zustand.schluesselAktion = null; });

/**
 * Rückfrage vor einer Handlung. Mit gefahr (löschen, entfernen, Schutz aufheben) ist der Knopf rot
 * und der Fokus steht auf „Abbrechen“: Enter bestätigt dann nicht aus Versehen.
 */
function frage({ titel, text, knopf = "OK", aktion, gefahr = false }) {
  zustand.frageAktion = aktion;
  $("d-f-titel").textContent = titel;
  $("d-f-text").textContent = text;
  const bestaetigen = $("d-f-knopf");
  bestaetigen.textContent = knopf;
  bestaetigen.className = "btn " + (gefahr ? "btn-gefahr" : "btn-primary");
  meldung("d-f-meldung", "");
  $("d-frage").showModal();
  (gefahr ? $("d-f-abbrechen") : bestaetigen).focus();
}

$("d-f-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  const aktion = zustand.frageAktion;
  if (!aktion) return;
  await beschaeftigt($("d-f-knopf"), async () => {
    try {
      await aktion();
      $("d-frage").close();
    } catch (err) {
      if (!(err instanceof AbgemeldetFehler)) meldung("d-f-meldung", err.message);
    }
  });
});

$("d-frage").addEventListener("close", () => {
  if (!$("d-frage").open) zustand.frageAktion = null;
});

// ---------- Neuer Einrichtungsschlüssel ----------

// Ohne den bisherigen Schlüssel, aber nur einmal in 30 Tagen. Der neue erscheint genau einmal,
// ohne Kopieren, Datei oder Drucken, und gilt erst, wenn er abgetippt ist.
function oeffneWechsel() {
  $("w-form1").hidden = false;
  $("w-form2").hidden = true;
  $("w-neu").value = "";
  $("w-schluessel").textContent = "";
  meldung("w-meldung1", "");
  meldung("w-meldung2", "");
  $("d-wechsel").showModal();
  $("w-anzeigen").focus();
}

$("d-wechsel").addEventListener("close", () => { $("w-schluessel").textContent = ""; $("w-neu").value = ""; });

$("w-form1").addEventListener("submit", async (e) => {
  e.preventDefault();
  meldung("w-meldung1", "");
  await beschaeftigt($("w-anzeigen"), async () => {
    try {
      const j = await api("schluessel/neu", {});
      $("w-schluessel").textContent = j.schluessel;
      $("w-form1").hidden = true;
      $("w-form2").hidden = false;
      $("w-neu").focus();
    } catch (err) {
      meldung("w-meldung1", err.message);
    }
  });
});

$("w-form2").addEventListener("submit", async (e) => {
  e.preventDefault();
  meldung("w-meldung2", "");
  await beschaeftigt(e.target.querySelector("button[type=submit]"), async () => {
    try {
      await api("schluessel/bestaetigen", { schluessel: $("w-neu").value });
      $("d-wechsel").close();
      toast("Der neue Schlüssel gilt.");
      if (routeTeile().join("/") === "einstellungen/schluessel") zeigeSeite();
    } catch (err) {
      meldung("w-meldung2", err.message);
    }
  });
});

/** Restzeit bis zum nächsten neuen Schlüssel: „noch 29 Tage, 23 Stunden, 59 Minuten“. */
function restzeit(ms) {
  const min = Math.floor(ms / 60000);
  if (min < 1) return "noch unter einer Minute";
  const teil = (n, eins, viele) => n + " " + (n === 1 ? eins : viele);
  const tage = Math.floor(min / 1440), stunden = Math.floor(min % 1440 / 60), minuten = min % 60;
  return "noch " + [tage && teil(tage, "Tag", "Tage"), (tage || stunden) && teil(stunden, "Stunde", "Stunden"),
    teil(minuten, "Minute", "Minuten")].filter(Boolean).join(", ");
}

async function seiteSchluessel(ctx) {
  const stand = await api("schluessel");
  if (stand.moeglich) {
    return ctx.fertig(filterDetailKarte("schluessel", null, h("div", { class: "zeilen" },
      zeile("Schlüssel vergessen?", "Riegel zeigt dir einen neuen. Das geht einmal in 30 Tagen.",
        knopfMit("Neuen Schlüssel anzeigen …", "key", { onclick: oeffneWechsel })))));
  }
  const ab = new Date(stand.ab);
  const rest = h("span", { class: "countdown", id: "schluessel-countdown", role: "timer" });
  const zeigen = () => {
    const ms = ab - Date.now();
    if (ms <= 0) { clearInterval(timer); if (ctx.aktuell()) zeigeSeite(); return; }
    rest.textContent = restzeit(ms);
  };
  const timer = setInterval(zeigen, 15000);
  zustand.aufraeumen.push(() => clearInterval(timer));
  zeigen();
  const datum = ab.toLocaleDateString("de-DE", { day: "numeric", month: "numeric", year: "numeric" }) + ", " +
    ab.toLocaleTimeString("de-DE", { hour: "2-digit", minute: "2-digit" }) + " Uhr";
  ctx.fertig(filterDetailKarte("schluessel", null, h("div", { class: "zeilen" },
    h("div", { class: "zeile" }, h("div", { class: "zeile-text" },
      h("strong", { text: "Nächster neuer Schlüssel" }), rest, h("small", { text: "ab " + datum }))))));
}

// ---------- Start: Konto anlegen → Anmelden → Schlüssel einrichten → Anwendung ----------

function stoppeAlles() {
  for (const f of zustand.aufraeumen) { try { f(); } catch { /* egal */ } }
  zustand.aufraeumen = [];
  clearTimeout(zustand.statusTimer);
  zustand.rahmenObserver?.disconnect();
  zustand.shell = false;
  zustand.status = null;
  zustand.statusFehler = false;
}

async function start() {
  stoppeAlles();
  let s;
  try {
    s = await api("start");
    let access = await appZugangLesen();
    if (!access.gesichert && !s.angemeldet) {
      await api("lokal/sitzung", {});
      [s, access] = await Promise.all([api("start"), appZugangLesen()]);
    }
    appZugangSetzen(access);
    if (access.rolle === "gesperrt") return appSperrfenster();
    if (appSperreAusstehend()) return appSperren();
    if (appNurZugangsfenster() && access.rolle === "admin") return appOeffnet();
  } catch (err) {
    authAnsicht(h("div", { class: "auth-head" }, h("div", { class: "auth-brand" }, marke()), h("h1", { class: "visually-hidden", text: "Riegel" })),
      h("div", { class: "notice notice-error", text: err.message }),
      h("button", { type: "button", class: "btn btn-primary", text: "Erneut versuchen", onclick: start }));
    return;
  }
  zustand.version = s.version || "";
  zustand.passwortFestgelegt = appZugang ? appZugang.passwort_festgelegt : !!s.passwort_festgelegt;
  if (s.eingerichtet === false) return schluesselEinrichtenAnsicht();
  shellAnsicht();
}

function authAnsicht(...inhalt) {
  document.title = "Riegel";
  $("app").replaceChildren(
    h("main", { class: "auth-shell" }, h("div", { class: "auth-box" }, inhalt)));
}

/** Der Kopf über Anmeldung und Einrichtung: Zeichen, ein Satz, drei Punkte. */
function authKopf(zusatz) {
  return h("div", { class: "auth-head" },
    h("div", { class: "auth-brand" }, marke()),
    h("h1", { class: "visually-hidden", text: "Riegel" }),
    h("p", { class: "auth-claim", text: "Websites sperren, auf allen Geräten der Familie. Ohne Cloud." }),
    h("ul", { class: "auth-points" },
      h("li", {}, h("strong", { text: "Sofort gesperrt." }), " Website eintragen, fertig."),
      h("li", {}, h("strong", { text: "Erweiterte Sperren" }), " hebt nur der Einrichtungsschlüssel auf."),
      h("li", {}, h("strong", { text: "Alles bleibt zu Hause." }), " Nur auf diesem Rechner.")),
    zusatz ? h("p", { class: "auth-note", text: zusatz }) : null);
}

async function schluesselEinrichtenAnsicht() {
  let j;
  try {
    j = await api("einrichtung");
  } catch (err) {
    if (err instanceof AbgemeldetFehler) return;
    authAnsicht(authKopf(), h("div", { class: "notice notice-error", text: err.message }),
      h("button", { type: "button", class: "btn", text: "Erneut versuchen", onclick: start }));
    return;
  }
  const fehler = fehlerkasten();
  const eingabe = schluesselEingabe();
  const knopf = h("button", { class: "btn btn-primary", type: "submit", text: "Abschließen" });
  const form = h("form", { class: "auth-form stack", novalidate: true },
    h("div", { class: "karte-kopf-zeile" },
      h("h2", { text: "Dein Einrichtungsschlüssel" }),
      h("p", {}, h("strong", { text: "Nur jetzt sichtbar." }), " Du brauchst ihn für erweiterte Sperren und wenn du dein Passwort vergisst.")),
    h("div", { class: "schluessel", id: "e-schluessel", "aria-label": "Einrichtungsschlüssel", text: j.schluessel }),
    schluesselKnoepfe("e-schluessel"),
    fehler,
    feldzeile(feld("e-eingabe", "Zur Bestätigung eingeben", eingabe), knopf));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    zeigeFehler(fehler, "");
    await beschaeftigt(knopf, async () => {
      try {
        await api("einrichtung", { schluessel: eingabe.value });
        $("e-schluessel").textContent = "";
        toast("Riegel ist eingerichtet.");
        await start();
      } catch (err) {
        zeigeFehler(fehler, err.message);
      }
    });
  });

  authAnsicht(h("div", { class: "auth-head" },
    h("div", { class: "auth-brand" }, marke()),
    h("h1", { class: "visually-hidden", text: "Riegel" }),
    h("p", { class: "auth-claim", text: "Letzter Schritt: dein Einrichtungsschlüssel." })), form,
    h("button", { id: "e-sicherung", type: "button", class: "link-knopf", text: "Von einem anderen Rechner? Sicherung übernehmen", onclick: sicherungStattEinrichtung }));
}

// ---------- Anwendung: Kopfleiste, Tableiste, Seiten ----------

// Vier Bereiche: oben als Reiter, am Handy unten als Tableiste.
// Alte Adressen wie #/uebersicht oder #/sperrliste führen zur Startseite.
const SEITEN = [
  { id: "webfilter", titel: "Webfilter", ikon: "globe" },
  { id: "geraete", titel: "Geräte", ikon: "geraete" },
  { id: "verlauf", titel: "Verlauf", ikon: "verlauf" },
  { id: "einstellungen", titel: "Einstellungen", ikon: "gear" },
];
// Seiten mit Inhalten, die nur die geschützte Ansicht zeigt.
const PRIVATE_SEITEN = ["webfilter", "verlauf"];
const startseite = () => "webfilter";
function aktuelleSeite(teile) {
  return SEITEN.some((s) => s.id === teile[0]) ? teile[0] : startseite();
}
/** Seite zu einer vollen Adresse, etwa aus einem hashchange-Ereignis. */
const seiteAus = (url) => aktuelleSeite(new URL(url).hash.replace(/^#\/?/, "").split("/").filter(Boolean));
// Frühere Adressen, etwa aus Lesezeichen oder vom Symbol im Infobereich älterer Versionen.
const ALTE_WEGE = {
  "einstellungen/rechner": "geraete/rechner",
  "einstellungen/schutz": "geraete/rechner",
  "einstellungen/heimnetz": "geraete/heimnetz",
  "einstellungen/unterwegs": "geraete/zugang",
  "einstellungen/unterwegs/neu": "geraete/neu",
  "einstellungen/verlauf": "verlauf/einstellungen",
  "geraete/unterwegs": "geraete",
};

function routeTeile() {
  return location.hash.replace(/^#\/?/, "").split("/").filter(Boolean);
}

/**
 * Nach dem Schließen der geschützten Ansicht: Nur was sie gezeigt hat, entsteht neu. Andere
 * Seiten bleiben stehen, damit dort nichts Eingetipptes verloren geht.
 */
function privatesNeuZeichnen() {
  const [seite = "webfilter", unter] = routeTeile();
  if (PRIVATE_SEITEN.includes(seite) && !unter) zeigeSeite();
  else document.getElementById("verlauf-loeschen")?.replaceWith(verlaufLoeschenTafel());
}

function geheZu(pfad) {
  if (location.hash === "#/" + pfad) zeigeSeite();
  else location.hash = "#/" + pfad;
}

function shellAnsicht() {
  zustand.shell = true;
  kopfAktionArt = ""; // die Kopfleiste entsteht neu, also auch ihr Knopf
  const link = (klasse) => (s) => h("a", { class: klasse, href: "#/" + s.id, dataset: { seite: s.id } }, ikon(s.ikon), h("span", { text: s.titel }));
  $("app").replaceChildren(
    h("header", { class: "kopfleiste" },
      h("div", { class: "rahmen kopf-innen" },
        marke({ href: "#/" + startseite() }),
        h("nav", { class: "reiter", "aria-label": "Hauptnavigation" }, SEITEN.map(link("reiter-link"))),
        h("div", { class: "kopf-rechts" },
          h("a", { class: "status-pille", id: "schutzlicht", href: "#/geraete/rechner", hidden: true },
            h("span", { class: "licht", "aria-hidden": "true" }), h("span", { class: "licht-text" })),
          h("div", { id: "kopfaktion", hidden: true }),
          appSperrknopf()))),
    h("main", { class: "main" },
      h("div", { class: "rahmen hinweise", id: "hinweise" }, h("div", { id: "warnhinweis", hidden: true })),
      h("div", { id: "seite" })),
    h("nav", { class: "tableiste", "aria-label": "Bereiche" }, SEITEN.map(link("tab-link"))));

  zeigeSeite();
  ladeStatus();
}

window.addEventListener("hashchange", (event) => {
  if (!zustand.shell) return;
  // „Zurück“ im Browser schließt ein offenes Fenster, statt es über der nächsten Seite stehen zu lassen.
  for (const d of document.querySelectorAll("dialog[open]")) d.close();
  // Wer die Sperrliste oder den Verlauf verlässt, schließt die geschützte Ansicht.
  const alt = seiteAus(event.oldURL);
  if (alt !== seiteAus(event.newURL) && PRIVATE_SEITEN.includes(alt)) filterPrivatSperren(false);
  seitenwechsel = true;
  zeigeSeite();
});

// Nach einem Seitenwechsel steht der Fokus auf dem Seitentitel. Baut sich eine Seite neu auf,
// kehrt er zum selben Bedienelement zurück (über dessen Kennung), sonst zum Titel – statt an den
// Anfang des Dokuments zu fallen.
/** Ersetzt den Inhalt und lässt den Fokus auf demselben Element: gleiche id oder gleiches Ziel. */
function ersetze(platz, ...inhalt) {
  const alt = platz.contains(document.activeElement) ? document.activeElement : null;
  const merk = !alt ? "" : alt.id ? "#" + CSS.escape(alt.id)
    : alt.getAttribute("href") ? 'a[href="' + CSS.escape(alt.getAttribute("href")) + '"]' : "";
  platz.replaceChildren(...inhalt);
  if (merk) platz.querySelector(merk)?.focus({ preventScroll: true });
}

let seitenwechsel = false;
function fokusZurueck(id) {
  if (document.querySelector("dialog[open]")) return;
  const titel = $("seitentitel");
  if (titel) titel.tabIndex = -1;
  const ziel = $("seite").querySelector("#" + CSS.escape(id));
  ziel?.focus({ preventScroll: true });
  if (document.activeElement !== ziel) titel?.focus({ preventScroll: true });
}

function zeigeSeite() {
  if (routeTeile().join("/") !== "einstellungen/passwort") appNachPasswortSperren = false;
  for (const f of zustand.aufraeumen) { try { f(); } catch { /* egal */ } }
  zustand.aufraeumen = [];
  const nr = ++zustand.seitenNr;
  if (ALTE_WEGE[routeTeile().join("/")]) history.replaceState(null, "", "#/" + ALTE_WEGE[routeTeile().join("/")]);
  const teile = routeTeile();
  const id = aktuelleSeite(teile);
  if (id === startseite() && teile.join("/") !== id) history.replaceState(null, "", "#/" + id);
  document.title = ortsspur().reverse().concat(["Riegel"]).join(" · ");
  for (const a of document.querySelectorAll("a[data-seite]")) {
    if (a.dataset.seite === id) a.setAttribute("aria-current", "page");
    else a.removeAttribute("aria-current");
  }
  const seite = $("seite");
  // Beim Blättern im Verlauf bleibt der alte Inhalt stehen, bis der neue da ist.
  const gleicheSeite = seite.dataset.seite === id && seite.dataset.weg === teile.join("/");
  seite.dataset.seite = id;
  seite.dataset.weg = teile.join("/");
  const fokusInnen = () => seite.contains(document.activeElement) ? document.activeElement.id || "seitentitel" : "";
  let fokusId = fokusInnen(), zumTitel = seitenwechsel;
  seitenwechsel = false;
  const fertig = (...inhalt) => {
    if (nr !== zustand.seitenNr) return false;
    const id = zumTitel ? "seitentitel" : fokusInnen() || fokusId;
    seite.replaceChildren(h("div", { class: "page" }, inhalt));
    if (id) fokusZurueck(id);
    fokusId = ""; zumTitel = false;
    return true;
  };
  const laedt = () => seite.replaceChildren(h("div", { class: "page" }, h("p", { class: "muted", text: "Lädt …" })));
  const fehler = (err) => {
    if (err instanceof AbgemeldetFehler || err instanceof PrivatGesperrtFehler) return;
    fertig(h("div", { class: "notice notice-error", text: err.message }));
  };
  const ctx = { nr, teile, fertig, aktuell: () => nr === zustand.seitenNr };
  if (id === "einstellungen") {
    seiteEinstellungen(ctx);
  } else if (id === "geraete") {
    if (!gleicheSeite) laedt();
    seiteGeraete(ctx).catch(fehler);
  } else if (id === "verlauf") {
    // Geschlossene Ansicht: Besuche sofort entfernen, nicht erst nach der Antwort.
    if (!gleicheSeite || !filterAnsichtOffen()) laedt();
    (teile[1] === "einstellungen" ? seiteVerlaufEinstellungen(ctx) : seiteVerlauf(ctx)).catch(fehler);
  } else {
    laedt();
    seiteStart(ctx).catch((err) => {
      if (err instanceof PrivatGesperrtFehler) { fertig(seitenkopfWebfilter(), filterSperrKarte()); return; }
      fehler(err);
    });
  }
  if (!gleicheSeite) window.scrollTo(0, 0);
}

// Der Ort für den Fenstertitel – auch während eine Seite lädt oder gesperrt ist.
function ortsspur() {
  const teile = routeTeile(), id = aktuelleSeite(teile), unter = teile[1];
  const spur = [SEITEN.find((x) => x.id === id).titel];
  if (id === "einstellungen" && unter && einstellungsBereich(unter)) spur.push(einstellungsBereich(unter).titel);
  if (id === "geraete" && unter) spur.push(GERAETE_UNTERSEITEN[unter] || "Gerät");
  if (id === "verlauf" && unter === "einstellungen") spur.push("Verlauf einstellen");
  return spur;
}

// ---------- Status: Schutz aktiv oder pausiert ----------

// Was Aufmerksamkeit braucht, bevor Geräte keine Seiten mehr laden (dieselben Hinweise wie am
// Symbol im Infobereich).
function zeigeWarnhinweise(liste) {
  const platz = $("warnhinweis");
  // Nur neu aufbauen, wenn sich etwas geändert hat: sonst verlöre „Ansehen“ alle 15 Sekunden den Fokus.
  const stand = JSON.stringify(liste.map((x) => [x.art, x.text, x.ziel]));
  if (platz.dataset.stand === stand && platz.childElementCount === liste.length) return;
  platz.dataset.stand = stand;
  platz.replaceChildren(...liste.map((x) => h("div", { class: "notice notice-warn hinweis-zeile", role: "status", dataset: { art: x.art } },
    h("span", { text: x.text }),
    x.ziel ? knopfMit("Ansehen", "chevron-right", { class: "btn btn-small", href: "#/" + (ALTE_WEGE[x.ziel] || x.ziel) }) : null)));
  platz.hidden = liste.length === 0;
}

/** Licht und Handlung zum Zustand: grün wirkt, gelb pausiert oder wartet, rot aus. */
function lichtZustand(s) {
  if (!s) return zustand.statusFehler
    ? { art: "aus", text: "Keine Antwort", satz: "Riegel antwortet gerade nicht." }
    : { art: "wartet", text: "Wird geprüft …", satz: "" };
  const z = filterZustand(s);
  if (z.art === "pausiert") return { art: z.art, text: "Pausiert bis " + uhrzeit(s.pause.bis),
    satz: s.pause.erweitert ? "Alle Sperren pausieren." : "Erweiterte Sperren wirken weiter." };
  if (z.art === "aus") return { art: z.art, text: "Filter aus", satz: "Keine Sperre wirkt. Riegel startet den Filter neu." };
  return { art: "aktiv", text: "Schutz aktiv", satz: "Die Sperren wirken." };
}

/** Knopf in der Kopfleiste; am Handy steht nur das Symbol, der Text bleibt für Vorleseprogramme. */
function kopfKnopf(text, symbol, klasse = "btn") {
  return h("button", { type: "button", class: klasse, title: text }, ikon(symbol), h("span", { class: "knopf-text", text }));
}

// Rechts in der Kopfleiste, auf jeder Seite: der Zustand als Pille und Pausieren oder Pause beenden.
let kopfAktionArt = "";
function zeigeSchutzlicht() {
  const l = lichtZustand(zustand.status);
  const licht = $("schutzlicht"), aktion = $("kopfaktion");
  if (!licht) return;
  licht.dataset.art = l.art;
  licht.title = [l.satz, "Zu diesem Rechner"].filter(Boolean).join(" · ");
  licht.querySelector(".licht-text").textContent = l.text;
  licht.hidden = false;
  // Der Knopf wird nur neu gebaut, wenn sich die Art ändert: sonst verlöre er den Fokus.
  if (l.art !== kopfAktionArt) {
    kopfAktionArt = l.art;
    if (l.art === "aktiv") {
      const knopf = kopfKnopf("Pausieren", "pause");
      knopf.addEventListener("click", oeffnePause);
      aktion.replaceChildren(knopf);
    } else if (l.art === "pausiert") {
      const knopf = kopfKnopf("Pause beenden", "play", "btn btn-primary");
      knopf.addEventListener("click", () => beendePause(knopf));
      aktion.replaceChildren(knopf);
    } else {
      aktion.replaceChildren();
    }
  }
  aktion.hidden = !aktion.childElementCount;
}

let statusFolge = 0;
async function ladeStatus() {
  const folge = ++statusFolge;
  clearTimeout(zustand.statusTimer);
  if (!zustand.shell) return;
  let s;
  try { s = await api("status"); } catch (err) {
    if (zustand.shell && folge === statusFolge && !(err instanceof AbgemeldetFehler)) {
      zustand.status = null; zustand.statusFehler = true;
      const banner = $("warnhinweis"); banner.hidden = true; banner.replaceChildren();
      zeigeSchutzlicht();
      window.dispatchEvent(new Event("riegel-filterstatus"));
      zustand.statusTimer = setTimeout(ladeStatus, 15000);
    }
    return;
  }
  if (!zustand.shell || folge !== statusFolge) return;
  zustand.statusFehler = false;
  clearTimeout(zustand.statusTimer);
  zustand.statusTimer = setTimeout(ladeStatus, 15000);
  zustand.status = s;
  zeigeSchutzlicht();
  zeigeWarnhinweise(Array.isArray(s.hinweise) ? s.hinweise : []);
  window.dispatchEvent(new Event("riegel-filterstatus"));
}

async function beendePause(knopf) {
  await beschaeftigt(knopf, async () => {
    try {
      await api("pause/beenden", {});
      toast("Die Sperren wirken wieder.");
      await ladeStatus();
    } catch (err) {
      toast(err.message);
    }
  });
}

// ---------- Seite: Einstellungen ----------

// Eine Liste in Gruppen, jede Zeile führt zu ihrer Unterseite mit „‹ Einstellungen“ zurück.
// Zugang, Heimnetz und Verlauf haben ihren Ort bei Geräten und Verlauf; die Liste verweist dorthin.
const BEREICHE = [
  { id: "passwort", titel: "Passwort", ikon: "passwort", gruppe: "Sicherheit", text: "Öffnet Riegel und die Sperrliste." },
  { id: "schluessel", titel: "Einrichtungsschlüssel", ikon: "key", gruppe: "Sicherheit", text: "Hebt erweiterte Sperren auf." },
  { id: "sicherung", titel: "Sicherung und Umzug", ikon: "download", gruppe: "Sicherheit", text: "Alle Daten in einer Datei mitnehmen." },
  { titel: "Zugang von unterwegs", ikon: "globe", gruppe: "Geräte und Verlauf", text: "DuckDNS, Port und Zertifikat.", href: "geraete/zugang" },
  { titel: "Heimnetz", ikon: "wifi", gruppe: "Geräte und Verlauf", text: "Sperren für Geräte im WLAN.", href: "geraete/heimnetz" },
  { titel: "Verlauf", ikon: "verlauf", gruppe: "Geräte und Verlauf", text: "Aufzeichnen, löschen, Google.", href: "verlauf/einstellungen" },
  { id: "aktualisieren", titel: "Aktualisieren", ikon: "refresh", gruppe: "Info", text: "Auf die neueste Version bringen." },
  { id: "ueber", titel: "Über Riegel", ikon: "info", gruppe: "Info", text: "Version und genauer Stand." },
  { id: "hinweise", titel: "Hinweise", ikon: "alert", gruppe: "Info", text: "Was Riegel kann und was nicht." },
  { id: "datenschutz", titel: "Datenschutz", ikon: "shield", gruppe: "Rechtliches", text: "Was Riegel speichert und wohin es geht." },
  { id: "nutzungsbedingungen", titel: "Nutzungsbedingungen", ikon: "doc", gruppe: "Rechtliches", text: "Lizenz, Haftung und Dienste anderer." },
  { id: "lizenzen", titel: "Lizenzen", ikon: "code", gruppe: "Rechtliches", text: "Freie Bausteine in Riegel." },
];

/** Unterseite zu einer Adresse. Alte Links auf „konto“ führen weiter. */
function einstellungsBereich(id) {
  const ziel = { konto: "passwort" }[id] || id;
  return BEREICHE.find((b) => b.id && b.id === ziel) || null;
}

/** Abschnitt mit Symbol und Titel; rechts im Kopf optional eine Handlung. */
function karte(id, symbol, titel, text, ...inhalt) {
  const rechts = inhalt[0] && inhalt[0].rechts ? inhalt.shift().rechts : null;
  return h("section", { class: "card", id: "bereich-" + id },
    h("div", { class: "karte-kopf" },
      h("div", { class: "karte-kopf-zeile" }, h("h3", {}, ikon(symbol), h("span", { text: titel })), text ? h("p", { text }) : null),
      rechts),
    h("div", { class: "stack" }, inhalt));
}

// Abschnitt ohne eigene Überschrift: Der Seitentitel steht schon darüber.
function filterDetailKarte(id, beschreibung, ...inhalt) {
  return h("section", { class: "card", id: "bereich-" + id, "aria-labelledby": "seitentitel" },
    beschreibung ? h("p", { class: "muted", text: beschreibung }) : null,
    h("div", { class: "stack" }, inhalt));
}

/** Zeile: Titel und ein Satz links, Wert oder Knopf rechts. */
function zeile(titel, text, ...rechts) {
  return h("div", { class: "zeile" },
    h("div", { class: "zeile-text" }, h("strong", { text: titel }), text ? h("small", { text }) : null),
    rechts.length ? h("div", { class: "zeile-wert" }, rechts) : null);
}

/** Zustand als Wort mit farbigem Punkt: an (grün), warn (gelb), aus (rot), sonst grau. */
function wertPunkt([text, art]) {
  return h("span", { class: "wert-punkt", dataset: art ? { art } : {}, text });
}

/** Angaben untereinander: Bezeichnung links, Zustand mit Punkt rechts. */
function zustandsliste(...paare) {
  return h("dl", { class: "angaben" }, paare.filter(Boolean).flatMap(([titel, wert]) =>
    [h("dt", { text: titel }), h("dd", {}, Array.isArray(wert) ? wertPunkt(wert) : wert)]));
}

const BEREICH_INHALT = {
  passwort: (ctx) => seiteListenPasswort(ctx),
  schluessel: (ctx) => seiteSchluessel(ctx),
  sicherung: (ctx) => seiteSicherung(ctx),
  aktualisieren: (ctx) => seiteAktualisieren(ctx),
  ueber: (ctx) => {
    // Nach einem Neuladen ist der Status noch unterwegs: einmal nachziehen, sobald er da ist.
    if (!zustand.status) beiStatus(() => { if (ctx.aktuell()) ctx.fertig(ueberKarte()); });
    ctx.fertig(ueberKarte());
  },
  hinweise: (ctx) => ctx.fertig(hinweiseText()),
  datenschutz: (ctx) => ctx.fertig(datenschutzText()),
  nutzungsbedingungen: (ctx) => ctx.fertig(nutzungsText()),
  lizenzen: (ctx) => ctx.fertig(lizenzenText()),
};

async function seiteEinstellungen(ctx) {
  const bereich = ctx.teile[1] ? einstellungsBereich(ctx.teile[1]) : null;
  if (!bereich) {
    if (ctx.teile[1]) history.replaceState(null, "", "#/einstellungen");
    const gruppen = [];
    for (const b of BEREICHE) {
      let g = gruppen.find((x) => x.titel === b.gruppe);
      if (!g) gruppen.push(g = { titel: b.gruppe, zeilen: [] });
      g.zeilen.push(listenZeile({ href: "#/" + (b.href || "einstellungen/" + b.id), symbol: b.ikon, titel: b.titel, text: b.text }));
    }
    const fuss = h("p", { class: "fusszeile" });
    const stand = () => {
      const s = zustand.status;
      fuss.textContent = "Riegel " + (zustand.version || s?.version || "") + (s?.build?.commit ? " · " + s.build.commit.slice(0, 7) : "");
    };
    stand();
    if (!zustand.status) beiStatus(stand);
    ctx.fertig(seitenkopf({ titel: "Einstellungen" }),
      h("nav", { class: "stack", "aria-label": "Einstellungsbereiche" }, gruppen.map((g, i) => [
        gruppeTitel(g.titel, "einst-gruppe-" + i),
        h("section", { class: "tafel tafel-liste", "aria-labelledby": "einst-gruppe-" + i }, h("ul", { class: "liste" }, g.zeilen))])),
      fuss);
    return;
  }
  const kopf = seitenkopf({ titel: bereich.titel, text: bereich.text, zurueck: ["einstellungen", "Einstellungen"] });
  ctx.fertig(kopf, h("p", { class: "muted", text: "Lädt …" }));
  try {
    await BEREICH_INHALT[bereich.id]({ ...ctx, fertig: (...teile) => ctx.fertig(kopf, ...teile) });
  } catch (err) {
    if (err instanceof AbgemeldetFehler) return;
    ctx.fertig(kopf, h("div", { class: "notice notice-error", text: err.message }));
  }
}

const PASSWORT_ZU_KURZ = "Bitte mindestens 10 Zeichen.";
const PASSWORT_VERSCHIEDEN = "Die beiden Passwörter sind verschieden.";

async function seiteListenPasswort(ctx) {
  const konto = await api("konto");
  const vorhanden = !!konto.passwort_festgelegt;
  zustand.passwortFestgelegt = vorhanden;
  const alt = h("input", { type: "password", autocomplete: "current-password", maxlength: 200 });
  const neu = h("input", { type: "password", autocomplete: "new-password", maxlength: 200, required: true, placeholder: "mindestens 10 Zeichen" });
  const wieder = h("input", { type: "password", autocomplete: "new-password", maxlength: 200, required: true });
  const status = h("p", { class: "meldung", role: "status", "aria-live": "polite" });
  const save = h("button", { type: "submit", class: "btn btn-primary", text: vorhanden ? "Passwort ändern" : "Passwort festlegen" });
  const form = h("form", { class: "stack", novalidate: true },
    feldzeile(
      vorhanden ? feld("listen-alt", "Bisheriges Passwort", alt) : null,
      feld("listen-neu", "Neues Passwort", neu),
      feld("listen-wieder", "Wiederholen", wieder),
      save),
    status);
  form.addEventListener("submit", async event => {
    event.preventDefault(); meldung(status, "");
    if (Array.from(neu.value).length < 10) return meldung(status, PASSWORT_ZU_KURZ);
    if (neu.value !== wieder.value) return meldung(status, PASSWORT_VERSCHIEDEN);
    await beschaeftigt(save, async () => {
      try {
        await api("konto/passwort", { alt: vorhanden ? alt.value : "", neu: neu.value });
        alt.value = neu.value = wieder.value = "";
        filterPrivatSperren();
        zustand.passwortFestgelegt = true;
        toast("Das neue Passwort gilt.");
        if (appZugang) {
          const current = await appZugangLesen();
          if (!appIdentisch(appZugang,current)) { appTeilen(); return appNeuLaden(); }
          appZugangSetzen(current);
        }
        if (appNachPasswortSperren) { appNachPasswortSperren = false; return appSperren(); }
        await seiteListenPasswort(ctx);
      } catch (error) { meldung(status, error.message); }
    });
  });
  const vergessen = vorhanden ? h("button", { id: "listen-vergessen", type: "button", class: "link-knopf", text: "Passwort vergessen?" }) : null;
  const passwortKarte = filterDetailKarte("listenpasswort", null, form, vergessen);
  vergessen?.addEventListener("click", () => {
    passwortKarte.replaceWith(filterDetailKarte("passwort-vergessen", null,
      passwortVergessenFormular({
        zurueck: () => seiteListenPasswort(ctx),
        fertig: async () => {
          filterPrivatSperren();
          toast("Das neue Passwort gilt.");
          appTeilen();
          if (appZugang) appZugangSetzen(await appZugangLesen());
          await seiteListenPasswort(ctx);
        },
      })));
  });
  ctx.fertig(passwortKarte);
}

/** Führt fn einmal aus, sobald der nächste Status da ist – oder die Seite wechselt. */
function beiStatus(fn) {
  const einmal = () => { window.removeEventListener("riegel-filterstatus", einmal); if (zustand.status) fn(); };
  window.addEventListener("riegel-filterstatus", einmal);
  zustand.aufraeumen.push(() => window.removeEventListener("riegel-filterstatus", einmal));
}

function ueberKarte() {
  const s = zustand.status || {}, b = s.build || {};
  const zeit = new Date(b.zeitpunkt || "");
  const quelle = { sauber: "Unverändert", geaendert: "Verändert – kein geprüfter Stand" }[b.arbeitsbaum] || "Unbekannt";
  return filterDetailKarte("ueber", null,
    h("dl", { class: "angaben" },
      h("dt", { text: "Version" }), h("dd", { text: zustand.version || s.version || "–" }),
      h("dt", { text: "Commit" }), h("dd", { class: "mono", text: b.commit || "unbekannt" }),
      h("dt", { text: "Stand vom" }), h("dd", { text: isNaN(zeit) ? "Unbekannt" : zeit.toLocaleString("de-DE", { dateStyle: "medium", timeStyle: "short" }) + " Uhr" }),
      h("dt", { text: "Quelltext" }), h("dd", { text: quelle }),
      h("dt", { text: "Kennung dieses Rechners" }), h("dd", { class: "mono", text: s.kennung || "–" })),
    h("p", { class: "klein", text: "Der Commit nennt den genauen Stand, aus dem dieses Riegel gebaut ist. „Unbekannt“ ist kein geprüfter Stand." }));
}

document.addEventListener("visibilitychange", () => {
  if (document.visibilityState === "visible" && zustand.shell) ladeStatus();
});

// All deferred page modules must exist before the first asynchronous route render.
// A fast local response can otherwise outrun a later cached/deferred script.
document.addEventListener("DOMContentLoaded", start, { once: true });
