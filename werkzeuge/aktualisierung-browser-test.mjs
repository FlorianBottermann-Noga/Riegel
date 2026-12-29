// Einstellungen › Aktualisieren im Browser. GitHub und den Neustart stellt der Test nach; den
// ganzen Weg mit Installer prüfen werkzeuge/befehl-test.sh und befehl-test.ps1.
import { chromium } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const data = await mkdtemp(path.join(tmpdir(), "sainfra-aktuell-")), base = "http://127.0.0.1:18063";
const child = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", data, "--web", "127.0.0.1:18063"], { stdio: ["ignore", "ignore", "pipe"], env: { ...process.env, CI: "1" } });
let logs = "", browser;
child.stderr.on("data", (b) => { logs += b; });
try {
  for (let i = 0; i < 100; i++) { try { if ((await fetch(base + "/api/start")).ok) break; } catch { /* startet noch */ } await new Promise((r) => setTimeout(r, 100)); }
  await mkdir("browser-ergebnisse", { recursive: true });
  browser = await chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1100, height: 900 } }), page = await context.newPage(), errors = [];
  page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/");
  const schluessel = (await page.locator("#e-schluessel").textContent()).trim();
  await page.getByLabel("Zur Bestätigung eingeben").fill(schluessel);
  await page.getByRole("button", { name: "Abschließen" }).click();
  await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();

  // Ohne den Agenten (nicht mit dem Installer eingerichtet) nennt die Seite den Befehl.
  await page.goto(base + "/#/einstellungen/aktualisieren");
  await page.getByText("Hier geht das nur mit dem Installationsbefehl.").waitFor();
  assert.equal(await page.locator("#aktualisieren").count(), 0);

  const alt = (await (await fetch(base + "/api/start")).json()).version;
  let laeuft = { version: alt, moeglich: true, laeuft: false, fehler: "" }, suche = { version: alt, neueste: alt, neuer: false };
  let gesucht = 0, gestartet = 0, startVersion = alt, weg = false;
  const json = (route, body, status = 200) => route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
  await page.route("**/api/aktualisierung", (r) => weg ? r.abort() : json(r, laeuft));
  await page.route("**/api/aktualisierung/suchen", (r) => { gesucht++; return suche.fehler ? json(r, suche, 502) : json(r, suche); });
  await page.route("**/api/aktualisierung/starten", (r) => { gestartet++; return json(r, { ok: true }); });
  await page.route("**/api/start", async (r) => {
    if (weg) return r.abort();
    const antwort = await r.fetch();
    return json(r, { ...(await antwort.json()), version: startVersion });
  });
  await page.reload();
  const knopf = page.locator("#aktualisieren");
  await knopf.waitFor();
  assert.equal(gesucht, 0, "Riegel sucht ohne Klick");
  for (const width of [320, 1100]) {
    await page.setViewportSize({ width, height: 900 });
    assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth), false, "Zu breit bei " + width);
    await page.screenshot({ path: "browser-ergebnisse/aktualisieren-" + width + ".png", fullPage: true });
  }
  await knopf.click();
  await page.getByText("Riegel ist auf dem neuesten Stand.").waitFor();
  suche = { fehler: "GitHub ist nicht erreichbar." };
  await knopf.click();
  await page.getByText("GitHub ist nicht erreichbar.").waitFor();
  assert.equal(gestartet, 0);

  // Neue Version: erst nach der Rückfrage. Ein Fehler kommt in dieselbe Ansicht und bleibt danach stehen.
  suche = { version: alt, neueste: "99.0.0", neuer: true };
  await knopf.click();
  const rueckfrage = page.getByRole("dialog", { name: "Auf Riegel 99.0.0 aktualisieren?" });
  await rueckfrage.waitFor();
  await page.screenshot({ path: "browser-ergebnisse/aktualisieren-frage.png" });
  await rueckfrage.getByRole("button", { name: "Abbrechen" }).click();
  assert.equal(gestartet, 0);
  await knopf.click();
  await rueckfrage.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByText("Riegel 99.0.0 wird geladen und installiert.").waitFor();
  laeuft = { ...laeuft, fehler: "Die Prüfsumme stimmt nicht. Es wurde nichts installiert." };
  await page.getByText("Die Prüfsumme stimmt nicht.").waitFor();
  await page.getByRole("button", { name: "Zurück zu Riegel" }).click();
  await page.getByRole("heading", { name: "Aktualisieren", exact: true }).waitFor();
  await page.getByText("Die Prüfsumme stimmt nicht.").waitFor();

  // Diesmal klappt es: Riegel ist kurz weg und kommt mit der neuen Version zurück.
  laeuft = { ...laeuft, fehler: "" };
  await knopf.click();
  await rueckfrage.getByRole("button", { name: "Aktualisieren", exact: true }).click();
  await page.getByText("Riegel 99.0.0 wird geladen und installiert.").waitFor();
  weg = true;
  await page.waitForTimeout(3500); // länger als die laufende Prüfung des Zugangs
  await page.getByText("Riegel 99.0.0 wird geladen und installiert.").waitFor();
  weg = false; startVersion = "99.0.0";
  await page.getByText("Fertig. Riegel 99.0.0 läuft.").waitFor();
  await page.getByRole("button", { name: "Riegel öffnen", exact: true }).click();
  await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();
  assert.equal(gestartet, 2);
  assert.deepEqual(errors, []);
  console.log("Aktualisieren im Browser geprüft.");
} catch (err) {
  console.error(logs);
  throw err;
} finally {
  if (browser) await browser.close();
  child.kill();
  if (child.exitCode === null) await new Promise((r) => child.once("exit", r));
  await rm(data, { recursive: true, force: true });
}
