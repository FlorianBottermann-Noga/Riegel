// Sicherung und Umzug im Browser: Auf dem „alten Rechner“ eine Sperre anlegen und die Sicherung
// herunterladen, auf einem frischen „neuen Rechner“ hochladen. Wie die Dienstverwaltung startet der
// Test Riegel neu, sobald es sich beendet.
import { chromium } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const PASSWORT = "sicherung-passwort-2026!";
const kopf = { "X-SAInfra": "1" };
const ablage = await mkdtemp(path.join(tmpdir(), "sainfra-sicherung-"));
let logs = "";

function rechner(name, port) {
  const daten = path.join(ablage, name), web = "127.0.0.1:" + port;
  const r = { base: "http://" + web, starts: 0, aus: false, prozess: null };
  const starte = () => {
    r.starts++;
    r.prozess = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", daten, "--web", web], { stdio: ["ignore", "ignore", "pipe"], env: { ...process.env, CI: "1" } });
    r.prozess.stderr.on("data", (b) => { logs += name + ": " + b; });
    r.prozess.once("exit", () => { if (!r.aus) setTimeout(starte, 300); });
  };
  r.stoppe = async () => {
    r.aus = true;
    if (r.prozess.exitCode === null) { const ende = new Promise((f) => r.prozess.once("exit", f)); r.prozess.kill(); await ende; }
  };
  r.bereit = async () => {
    for (let i = 0; i < 100; i++) {
      try { if ((await fetch(r.base + "/api/start")).ok) return; } catch { /* startet noch */ }
      await new Promise((f) => setTimeout(f, 100));
    }
    throw new Error("Nicht bereit: " + logs);
  };
  starte();
  return r;
}

const alt = rechner("alt", 18061), neu = rechner("neu", 18062);
let browser;
try {
  await alt.bereit(); await neu.bereit();
  await mkdir("browser-ergebnisse", { recursive: true });
  browser = await chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1100, height: 900 }, acceptDownloads: true });
  const page = await context.newPage(), errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  const zuBreit = () => page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth);
  const post = async (pfad, data) => {
    const antwort = await context.request.post(alt.base + pfad, { headers: kopf, data });
    assert(antwort.ok(), pfad + ": " + await antwort.text());
    return antwort.json();
  };

  // Alter Rechner: eingerichtet, noch ohne Passwort. Dann führt die Seite zum Passwort.
  await page.goto(alt.base + "/");
  const schluessel = (await page.locator("#e-schluessel").textContent()).trim();
  await page.getByLabel("Zur Bestätigung eingeben").fill(schluessel);
  await page.getByRole("button", { name: "Abschließen" }).click();
  await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();
  await page.goto(alt.base + "/#/einstellungen");
  await page.getByRole("link", { name: /^Sicherung und Umzug/ }).click();
  await page.getByRole("link", { name: "Passwort festlegen", exact: true }).waitFor();
  assert.equal(await page.locator("#sicherung-passwort").count(), 0);
  await post("/api/konto/passwort", { alt: "", neu: PASSWORT });
  const ziel = await post("/api/v2/ziele/pruefen", { ziel_typ: "domain", wert: "umzug.example.org", subdomains: true });
  await post("/api/v2/regeln", { ...ziel.ziel, erwarteter_stand: ziel.stand, vorschau_hash: ziel.vorschau_hash, schutz: "key", bestaetigt: true });

  // Herunterladen, auch auf dem Handy bedienbar.
  await page.reload();
  await page.locator("#sicherung-passwort").waitFor();
  for (const width of [320, 760, 1100]) {
    await page.setViewportSize({ width, height: 900 });
    assert.equal(await zuBreit(), false, "Sicherung zu breit bei " + width);
    await page.screenshot({ path: "browser-ergebnisse/sicherung-" + width + ".png", fullPage: true });
  }
  await page.locator("#sicherung-passwort").fill("falsches-passwort");
  await page.getByRole("button", { name: "Herunterladen", exact: true }).click();
  await page.getByText("Das aktuelle Passwort ist falsch.").waitFor();
  await new Promise((f) => setTimeout(f, 1200)); // Bremse nach dem Fehlversuch
  await page.locator("#sicherung-passwort").fill(PASSWORT);
  const [download] = await Promise.all([page.waitForEvent("download"), page.getByRole("button", { name: "Herunterladen", exact: true }).click()]);
  assert.match(download.suggestedFilename(), /^Riegel-Sicherung-\d{4}-\d{2}-\d{2}\.riegel$/);
  const datei = path.join(ablage, download.suggestedFilename());
  await download.saveAs(datei);
  assert(!(await readFile(datei)).includes("umzug.example.org"), "Die Sperrliste steht lesbar in der Datei");

  // Neuer Rechner: statt der Einrichtung die Sicherung hochladen.
  await page.goto(neu.base + "/");
  await page.locator("#e-schluessel").waitFor();
  await page.getByRole("button", { name: /Sicherung übernehmen/ }).click();
  await page.locator("#uebernehmen-datei").waitFor();
  assert.equal(await page.locator("#uebernehmen-schluessel").count(), 0, "Ein frischer Rechner hat keinen Einrichtungsschlüssel");
  await page.setViewportSize({ width: 320, height: 800 });
  assert.equal(await zuBreit(), false, "Übernehmen zu breit bei 320");
  await page.screenshot({ path: "browser-ergebnisse/sicherung-uebernehmen-320.png", fullPage: true });
  await page.setViewportSize({ width: 1100, height: 900 });
  const uebernehmen = page.getByRole("button", { name: "Übernehmen", exact: true });
  const kaputt = path.join(ablage, "kaputt.riegel");
  await writeFile(kaputt, "keine Sicherung");
  await page.locator("#uebernehmen-datei").setInputFiles(kaputt);
  await page.locator("#uebernehmen-passwort").fill(PASSWORT);
  await uebernehmen.click();
  await page.getByText("Das ist keine Sicherung von Riegel").waitFor();
  await page.locator("#uebernehmen-datei").setInputFiles(datei);
  await page.locator("#uebernehmen-passwort").fill("falsches-passwort");
  await uebernehmen.click();
  await page.getByText("Das Passwort passt nicht zu dieser Sicherung").waitFor();
  assert.equal(neu.starts, 1);
  await page.locator("#uebernehmen-passwort").fill(PASSWORT);
  await uebernehmen.click();
  await page.getByText("Alles ist wieder da.").waitFor({ timeout: 60000 });
  await page.screenshot({ path: "browser-ergebnisse/sicherung-fertig.png", fullPage: true });
  assert.equal(neu.starts, 2, "Riegel startet genau einmal neu");
  await page.getByRole("button", { name: "Riegel öffnen", exact: true }).click();
  await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();
  await page.getByLabel("Passwort", { exact: true }).fill(PASSWORT);
  await page.getByRole("button", { name: "Liste anzeigen", exact: true }).click();
  await page.locator(".regel-zeile").filter({ hasText: "umzug.example.org" }).waitFor();

  // Eingerichteter Rechner: nur mit dem Einrichtungsschlüssel und nach einer Rückfrage.
  await page.goto(neu.base + "/#/einstellungen/sicherung");
  await page.locator("#uebernehmen-schluessel").waitFor();
  await page.locator("#uebernehmen-datei").setInputFiles(datei);
  await page.locator("#uebernehmen-passwort").fill(PASSWORT);
  await uebernehmen.click();
  await page.getByText("Bitte den Einrichtungsschlüssel eingeben.").waitFor();
  const bestaetige = async () => {
    await page.locator("#bereich-sicherung-uebernehmen").getByRole("button", { name: "Übernehmen", exact: true }).click();
    await page.locator("#d-frage").getByRole("button", { name: "Übernehmen", exact: true }).click();
  };
  await page.locator("#uebernehmen-schluessel").fill("00000-00000-00000-00000-00000");
  await bestaetige();
  await page.getByText("Der Schlüssel ist falsch.").waitFor();
  assert.equal(neu.starts, 2);
  await page.locator("#uebernehmen-schluessel").fill(schluessel);
  await bestaetige();
  await page.getByText("Alles ist wieder da.").waitFor({ timeout: 60000 });
  assert.equal(neu.starts, 3);
  assert.deepEqual(errors, []);
  console.log("Sicherung und Umzug im Browser geprüft.");
} catch (err) {
  console.error(logs);
  throw err;
} finally {
  if (browser) await browser.close();
  await alt.stoppe(); await neu.stoppe();
  await rm(ablage, { recursive: true, force: true });
}
