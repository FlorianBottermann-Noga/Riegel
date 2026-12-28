import { chromium, request } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const data = await mkdtemp(path.join(tmpdir(), "sainfra-browser-"));
const base = "http://127.0.0.1:18053";
const prozessDienst = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", data, "--web", "127.0.0.1:18053", "--dns", "aus"], { env: { ...process.env, CI: "true" }, stdio: ["ignore", "pipe", "pipe"] });
let logs = "";
prozessDienst.stderr.on("data", x => { logs += x; });
let client = await request.newContext({ baseURL: base, extraHTTPHeaders: { "X-SAInfra": "1" } });
let browser, page;
try {
  let ready = false;
  for (let n = 0; n < 100; n++) {
    try { ready = (await client.get("/api/bereit")).ok(); } catch {}
    if (ready) break;
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  assert(ready, logs);
  async function post(url, data) {
    const r = await client.post(url, { data });
    assert(r.ok(), url + ": " + await r.text());
    return r.json();
  }
  await post("/api/lokal/sitzung", {});
  await post("/api/konto/passwort", { neu: "test-password-only-123" });
  const setup = await (await client.get("/api/einrichtung")).json();
  await post("/api/einrichtung", { schluessel: setup.schluessel });
  const grant = await post("/api/filteransicht/oeffnen", { passwort: "test-password-only-123" });
  const unlocked = await request.newContext({ baseURL: base, storageState: await client.storageState(),
    extraHTTPHeaders: { "X-SAInfra": "1", "X-SAInfra-Ansicht": grant.token } });
  await client.dispose();
  client = unlocked;
  browser = await chromium.launch();
  const context = await browser.newContext({ storageState: await client.storageState(), viewport: { width: 1280, height: 900 } });
  page = await context.newPage();
  const errors = [];
  page.on("pageerror", e => { errors.push(e.message); console.error("Browser exception: " + e.message); });
  await page.route("**/start.js", async route => { await new Promise(resolve => setTimeout(resolve, 1500)); await route.continue(); });
  await page.goto(base + "/#/webfilter");
  await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();
  await page.getByLabel("Passwort", { exact: true }).fill("test-password-only-123");
  await page.getByRole("button", { name: "Liste anzeigen", exact: true }).click();
  await page.getByRole("table", { name: "Sperrliste" }).waitFor();
  const input = page.getByRole("textbox", { name: "Website oder Link" });
  await input.fill("www.example.org");
  const add = page.getByRole("button", { name: "Website sperren", exact: true });
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Website sperren" && !b.disabled));
  // Neue Sperren gelten standardmäßig mit allen Subdomains; hier ausdrücklich nur genau diese Adresse.
  assert.equal(await page.locator(".wf-add").getByLabel("Mit allen Subdomains").isChecked(), true);
  await page.getByRole("button", { name: "Optionen" }).click();
  await page.locator(".wf-add").getByLabel("Mit allen Subdomains").uncheck();
  await page.waitForFunction(() => document.querySelector(".regel-vorschau")?.textContent === "Sperrt nur genau www.example.org (ohne Subdomains).");
  await page.getByRole("button", { name: "Optionen" }).click();
  await page.waitForFunction(() => [...document.querySelectorAll("button")].some(b => b.textContent === "Website sperren" && !b.disabled));
  await add.click();
  const row = page.locator(".regel-zeile").filter({ hasText: "www.example.org" });
  await row.waitFor();
  assert((await row.textContent()).includes("Normal"));
  await row.getByText("Nur genau diese Adresse", { exact: true }).waitFor();
  await row.getByRole("button", { name: "www.example.org verwalten" }).click();
  await page.getByRole("dialog", { name: "Sperre verwalten" }).getByRole("button", { name: "Deaktivieren" }).click();
  await page.getByRole("dialog", { name: "Sperre deaktivieren?" }).getByRole("button", { name: "Deaktivieren" }).click();
  await row.getByText("Inaktiv", { exact: true }).waitFor();
  // Erweiterte Sperre über den Pfeil am Knopf „Website sperren“, mit Rückfrage.
  await input.fill("streng.example.org");
  await page.waitForFunction(() => !document.querySelector(".split-pfeil")?.disabled);
  await page.getByRole("button", { name: "Weitere Arten zu sperren" }).click();
  await page.getByRole("menuitem", { name: /Erweiterte Sperre/ }).click();
  const erweitert = page.getByRole("dialog", { name: "Erweitert sperren?" });
  await erweitert.getByText("streng.example.org", { exact: false }).waitFor();
  await erweitert.getByRole("button", { name: "Erweitert sperren" }).click();
  const strengRow = page.locator(".regel-zeile").filter({ hasText: "streng.example.org" });
  await strengRow.waitFor();
  assert((await strengRow.textContent()).includes("Erweitert"));
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "streng.example.org" })).gesperrt, true);
  const response = await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "www.example.org" });
  assert.equal(response.gesperrt, false);
  await page.getByRole("button", { name: "Optionen" }).click();
  // Eine einzelne Adresse braucht kein „https://“: Riegel ergänzt es. Zurück geht es über dieselbe Auswahl.
  const was = page.getByRole("combobox", { name: "Was sperren?" });
  await was.selectOption("url");
  await input.fill("example.org/shop?a=1");
  await page.waitForFunction(() => document.querySelector(".regel-vorschau")?.textContent.includes("Browser"));
  await was.selectOption("domain");
  await page.waitForFunction(() => document.querySelector(".regel-vorschau")?.textContent.startsWith("Sperrt example.org"));
  await input.fill("example.org");
  // Weitere Werkzeuge: eine eigene Tafel unter „Immer erlauben“; jede Zeile klappt an Ort und Stelle auf.
  const werkzeuge = page.locator(".wf-werkzeuge");
  await werkzeuge.getByRole("heading", { name: "Weitere Werkzeuge" }).waitFor();
  await page.getByText("Dienste und Gruppen", { exact: true }).click();
  await page.getByRole("button", { name: "Eigene Gruppe erstellen" }).click();
  const dialog = page.getByRole("dialog", { name: "Eigene Gruppe", exact: true });
  await dialog.getByRole("textbox", { name: "Gruppenname" }).fill("Konsum Test");
  await dialog.getByRole("textbox", { name: "Eigene Domains" }).fill("dundle.com");
  await dialog.getByRole("button", { name: "Gruppe speichern" }).click();
  await page.getByRole("button", { name: "Konsum Test sperren …", exact: true }).waitFor();
  await page.getByText("Dienste und Gruppen", { exact: true }).click();
  await page.getByRole("button", { name: "Eigene Gruppe erstellen" }).waitFor({ state: "hidden" });
  await mkdir("browser-ergebnisse", { recursive: true });
  // Immer erlauben: eine Adresse trotz Sperre freigeben, mit Vorschau; der Dienst bleibt gesperrt.
  const sperren = page.locator(".wf-add");
  await input.fill("metatest.org");
  await sperren.getByLabel("Mit allen Subdomains").check();
  await page.waitForFunction(() => !document.querySelector(".wf-add .split-haupt")?.disabled);
  await add.click();
  const metaRow = page.locator(".regel-zeile").filter({ hasText: "metatest.org" });
  await metaRow.waitFor();
  const erlaubt = page.locator(".wf-erlaubt");
  await erlaubt.getByText("Noch nichts erlaubt.", { exact: true }).waitFor();
  const erlaubtFeld = erlaubt.getByRole("textbox", { name: "Adresse, die immer erlaubt ist" });
  const erlauben = erlaubt.getByRole("button", { name: "Erlauben", exact: true });
  assert(await erlauben.isDisabled(), "Ohne Adresse ist „Erlauben“ aus");
  await erlaubtFeld.fill("https://accountscenter.metatest.org/login");
  await erlaubt.getByText("Hebt die Sperre „metatest.org“ für diese Adresse auf.", { exact: false }).waitFor();
  await erlaubt.getByText("Erlaubt accountscenter.metatest.org immer.", { exact: true }).waitFor();
  await erlauben.click();
  const erlaubtZeile = erlaubt.getByRole("listitem").filter({ hasText: "accountscenter.metatest.org" });
  await erlaubtZeile.getByText("Nur genau diese Adresse · hebt auf: metatest.org", { exact: true }).waitFor();
  assert.equal(await erlaubtFeld.inputValue(), "");
  const allow = await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "accountscenter.metatest.org" });
  assert.equal(allow.gesperrt, false);
  assert.equal(allow.erlaubnis.wert, "accountscenter.metatest.org");
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "www.metatest.org" })).gesperrt, true);
  // Eine Erlaubnis gegen eine erweiterte Sperre braucht den Einrichtungsschlüssel.
  await erlaubtFeld.fill("*.streng.example.org");
  await erlaubt.getByText("Betrifft eine erweiterte Sperre.", { exact: false }).waitFor();
  assert.equal(await erlaubt.getByLabel("Mit allen Subdomains").isChecked(), true, "*. setzt „Mit allen Subdomains“");
  await page.screenshot({ path: "browser-ergebnisse/immer-erlauben.png", fullPage: true });
  await erlauben.click();
  const schluesselDialog = page.locator("#d-entsperren");
  await schluesselDialog.getByText("Erweiterte Sperre aufheben?", { exact: true }).waitFor();
  await schluesselDialog.locator("#d-e-eingabe").fill(setup.schluessel);
  await schluesselDialog.locator("#d-e-knopf").click();
  await erlaubt.getByRole("listitem").filter({ hasText: "streng.example.org" }).getByText("Mit allen Subdomains · hebt auf: streng.example.org", { exact: true }).waitFor();
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "streng.example.org" })).gesperrt, false);
  // Entfernen fragt nach und macht die Sperre wieder wirksam.
  await erlaubtZeile.getByRole("button", { name: "accountscenter.metatest.org entfernen" }).click();
  await page.getByRole("dialog", { name: "Erlaubnis entfernen?" }).getByRole("button", { name: "Entfernen" }).click();
  await erlaubtZeile.waitFor({ state: "detached" });
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "accountscenter.metatest.org" })).gesperrt, true);
  // Ausnahmen einer Sperre: Liste mit Vorschau statt Textfeld.
  await metaRow.getByRole("button", { name: "metatest.org verwalten" }).click();
  await page.getByRole("dialog", { name: "Sperre verwalten" }).getByRole("button", { name: "Ausnahmen" }).click();
  const ausnahmen = page.getByRole("dialog", { name: "Ausnahmen" });
  await ausnahmen.getByText("Noch keine Ausnahmen.", { exact: true }).waitFor();
  await ausnahmen.getByRole("textbox", { name: "Adresse, die diese Sperre freigibt" }).fill("andere.example.net");
  await ausnahmen.getByText("Diese Sperre erfasst die Adresse nicht.", { exact: false }).waitFor();
  await ausnahmen.getByRole("textbox", { name: "Adresse, die diese Sperre freigibt" }).fill("hilfe.metatest.org");
  await ausnahmen.getByText("Nimmt hilfe.metatest.org aus dieser Sperre aus.", { exact: true }).waitFor();
  await ausnahmen.getByRole("button", { name: "Hinzufügen", exact: true }).click();
  const ausnahmeZeile = ausnahmen.getByRole("listitem").filter({ hasText: "hilfe.metatest.org" });
  await ausnahmeZeile.getByText("Nur genau diese Adresse", { exact: true }).waitFor();
  const ausgenommen = await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "hilfe.metatest.org" });
  assert.equal(ausgenommen.gesperrt, false);
  assert.equal(ausgenommen.ausnahmen[0].name, "metatest.org");
  await page.screenshot({ path: "browser-ergebnisse/ausnahmen.png" });
  await ausnahmeZeile.getByRole("button", { name: "hilfe.metatest.org entfernen" }).click();
  await page.getByRole("dialog", { name: "Ausnahme entfernen?" }).getByRole("button", { name: "Entfernen" }).click();
  await ausnahmen.getByText("Noch keine Ausnahmen.", { exact: true }).waitFor();
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "hilfe.metatest.org" })).gesperrt, true);
  await ausnahmen.getByRole("button", { name: "Schließen" }).click();
  // Kurz erlauben: 5 Minuten am Tag, öffnen und wieder sperren.
  await input.fill("kurztest.org");
  await sperren.getByRole("combobox", { name: "Kurz erlauben" }).selectOption("5");
  await page.waitForFunction(() => document.querySelector(".wf-add .regel-vorschau")?.textContent === "Sperrt kurztest.org mit allen Subdomains. Kurz erlauben: 5 Minuten am Tag.");
  await page.waitForFunction(() => !document.querySelector(".wf-add .split-haupt")?.disabled);
  await add.click();
  const kurzRow = page.locator(".regel-zeile").filter({ hasText: "kurztest.org" });
  await kurzRow.getByText("Kurz erlauben: noch 5 Min. heute", { exact: true }).waitFor();
  assert.equal(await sperren.getByRole("combobox", { name: "Kurz erlauben" }).inputValue(), "0", "nach dem Sperren zurück auf Nein");
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "www.kurztest.org" })).gesperrt, true);
  await kurzRow.getByRole("button", { name: "kurztest.org verwalten" }).click();
  await page.getByRole("dialog", { name: "Sperre verwalten" }).getByText("Kurz erlauben: 5 Min. am Tag", { exact: false }).waitFor();
  await page.getByRole("dialog", { name: "Sperre verwalten" }).getByRole("button", { name: "Kurz öffnen" }).click();
  const kurzFrage = page.getByRole("dialog", { name: "Kurz öffnen?" });
  await kurzFrage.getByText("kurztest.org ist dann 5 Minuten lang auf allen Geräten erreichbar.", { exact: false }).waitFor();
  await kurzFrage.getByRole("button", { name: "Kurz öffnen" }).click();
  await kurzRow.getByText(/^Offen bis \d\d:\d\d Uhr$/).waitFor();
  const offen = await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "www.kurztest.org" });
  assert.equal(offen.gesperrt, false);
  assert.equal(offen.kurz_offen[0].name, "kurztest.org");
  await page.waitForFunction(() => !document.getElementById("toast")?.classList.contains("zeigen"), null, { timeout: 6000 });
  await page.waitForTimeout(500);
  await page.screenshot({ path: "browser-ergebnisse/kurz-erlauben.png", fullPage: true });
  await kurzRow.getByRole("button", { name: "kurztest.org verwalten" }).click();
  await page.getByRole("dialog", { name: "Sperre verwalten" }).getByRole("button", { name: "Wieder sperren" }).click();
  await kurzRow.getByText("Kurz erlauben: noch 5 Min. heute", { exact: true }).waitFor();
  assert.equal((await post("/api/v2/entscheidung", { ziel_typ: "domain", wert: "www.kurztest.org" })).gesperrt, true);
  await page.screenshot({ path: "browser-ergebnisse/desktop.png", fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "mobile overflow");
  await page.screenshot({ path: "browser-ergebnisse/mobil.png", fullPage: true });
  assert.deepEqual(errors, [], "uncaught browser errors");
  console.log("Browser smoke: normal rule, exact host, disable, short open, extended rule via split button, URL/domain choice, group creation, allowlist with key, rule exceptions, mobile layout passed.");
} catch (error) {
  if (page) {
    console.error((await page.locator("body").innerText()).slice(-8000));
    await mkdir("browser-ergebnisse", { recursive: true });
    await page.screenshot({ path: "browser-ergebnisse/fehler.png", fullPage: true });
  }
  throw error;
} finally {
  if (browser) await browser.close();
  await client.dispose();
  prozessDienst.kill();
  await new Promise(resolve => prozessDienst.once("exit", resolve));
  await rm(data, { recursive: true, force: true });
}
