// Erzeugt die Symbole aus dem Riegel-Zeichen (web/icon.svg):
// - PNG-App-Symbole: weiße Linie auf Riegel-Blau, randlos, weil iPhone und Android selbst runden,
// - ICO-Dateien für Windows: das Symbol im Infobereich als Linie ohne Grund (hell und dunkel),
//   dasselbe mit einem Warnpunkt oben rechts, wenn etwas Aufmerksamkeit braucht, und das
//   Startmenü-Symbol als blaue Kachel.
// Aufruf: node werkzeuge/symbole.mjs (braucht Playwright mit Chromium).
import { chromium } from "playwright";
import { readFile, writeFile } from "node:fs/promises";

const quelle = await readFile(new URL("../web/icon.svg", import.meta.url), "utf8");
const formen = quelle.slice(quelle.indexOf("<path"), quelle.indexOf("</g>"));
// Riegel-Blau wie --accent in web/riegel.css; im Infobereich Graustufen wie die Windows-Symbole.
const BLAU = "#2f5be0", WEISS = "#ffffff", LINIE = "#1f1e1d", LINIE_HELL = "#ecebe7";
// Warnfarbe wie --warn in web/riegel.css (hell und dunkel). Der Punkt sitzt in der freien Ecke
// oben rechts und berührt das Zeichen nicht – wie der Punkt vor einem Hinweis in der Oberfläche.
const WARN = "#93580a", WARN_HELL = "#e0a043";
const warnpunkt = (farbe) => `<circle cx="19.6" cy="4.4" r="3.4" fill="${farbe}" stroke="none"/>`;

// Strichstärke nach Zeichengröße: weiß auf Blau etwas kräftiger als eine dunkle Linie.
const strich = (px) => (px >= 96 ? 1.25 : px >= 48 ? 1.4 : 1.7);

// Das Zeichen bleibt im sicheren Kreis für „maskable“ (80 %), also höchstens gut die Hälfte breit.
const ziele = [
  { datei: "web/icon-192.png", groesse: 192, anteil: 0.56 },
  { datei: "web/icon-512.png", groesse: 512, anteil: 0.56 },
  { datei: "web/apple-touch-icon.png", groesse: 180, anteil: 0.56 },
  { datei: "browser/icon.png", groesse: 128, anteil: 0.64, rund: 28 },
];

// Je Skalierung von 100 bis 400 % ein eigenes Bild, damit Windows nichts hochrechnet.
const INFOBEREICH = [16, 20, 24, 28, 32, 36, 40, 48, 56, 64];
const STARTMENUE = [16, 20, 24, 32, 40, 48, 64, 256];
// Kleine Symbole brauchen eine kräftigere Linie, um in der Taskleiste lesbar zu bleiben.
const strichKlein = (px) => (px <= 20 ? 1.9 : px <= 32 ? 1.7 : px <= 48 ? 1.5 : 1.3);

// ICO mit PNG-Bildern (ab Windows Vista).
function ico(bilder) {
  const kopf = Buffer.alloc(6 + 16 * bilder.length);
  kopf.writeUInt16LE(0, 0);
  kopf.writeUInt16LE(1, 2);
  kopf.writeUInt16LE(bilder.length, 4);
  let lage = kopf.length;
  bilder.forEach(({ px, png }, i) => {
    const e = 6 + 16 * i;
    kopf.writeUInt8(px >= 256 ? 0 : px, e);
    kopf.writeUInt8(px >= 256 ? 0 : px, e + 1);
    kopf.writeUInt16LE(1, e + 4);
    kopf.writeUInt16LE(32, e + 6);
    kopf.writeUInt32LE(png.length, e + 8);
    kopf.writeUInt32LE(lage, e + 12);
    lage += png.length;
  });
  return Buffer.concat([kopf, ...bilder.map((b) => b.png)]);
}

async function bild(browser, px, { linie, grund, rund = 0, anteil = 1, staerke, zusatz = "" }) {
  const zeichen = Math.round(px * anteil);
  const seite = await browser.newPage({ viewport: { width: px, height: px }, deviceScaleFactor: 1 });
  await seite.setContent(`<!doctype html><body style="margin:0">
    <div style="width:${px}px;height:${px}px;display:grid;place-items:center;background:${grund || "transparent"};border-radius:${rund}px">
    <svg width="${zeichen}" height="${zeichen}" viewBox="0 0 24 24"><g fill="none" stroke="${linie}" stroke-width="${staerke}" stroke-linecap="round" stroke-linejoin="round">${formen}</g>${zusatz}</svg>
    </div></body>`);
  const png = await seite.screenshot({ omitBackground: true });
  await seite.close();
  return { px, png };
}

const browser = await chromium.launch();
try {
  for (const [datei, linie, zusatz] of [
    ["infobereich/riegel-hell.ico", LINIE, ""], ["infobereich/riegel-dunkel.ico", LINIE_HELL, ""],
    ["infobereich/riegel-warnung-hell.ico", LINIE, warnpunkt(WARN)], ["infobereich/riegel-warnung-dunkel.ico", LINIE_HELL, warnpunkt(WARN_HELL)],
  ]) {
    const bilder = [];
    for (const px of INFOBEREICH) bilder.push(await bild(browser, px, { linie, staerke: strichKlein(px), zusatz }));
    await writeFile(new URL("../" + datei, import.meta.url), ico(bilder));
    console.log(datei);
  }
  const start = [];
  for (const px of STARTMENUE) {
    start.push(await bild(browser, px, { linie: WEISS, grund: BLAU, rund: Math.round(px * 0.22), anteil: 0.68,
      staerke: px >= 96 ? 1.25 : strichKlein(Math.round(px * 0.68)) + 0.2 }));
  }
  await writeFile(new URL("../infobereich/riegel.ico", import.meta.url), ico(start));
  console.log("infobereich/riegel.ico");

  for (const z of ziele) {
    const zeichen = Math.round(z.groesse * z.anteil);
    const seite = await browser.newPage({ viewport: { width: z.groesse, height: z.groesse }, deviceScaleFactor: 1 });
    await seite.setContent(`<!doctype html><body style="margin:0">
      <div style="width:${z.groesse}px;height:${z.groesse}px;display:grid;place-items:center;background:${BLAU};border-radius:${z.rund || 0}px">
      <svg width="${zeichen}" height="${zeichen}" viewBox="0 0 24 24"><g fill="none" stroke="${WEISS}" stroke-width="${strich(zeichen)}" stroke-linecap="round" stroke-linejoin="round">${formen}</g></svg>
      </div></body>`);
    await seite.screenshot({ path: z.datei, omitBackground: true });
    await seite.close();
    console.log(z.datei);
  }
} finally {
  await browser.close();
}
