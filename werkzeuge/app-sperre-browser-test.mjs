import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { once } from "node:events";
import { mkdir, mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { setTimeout as delay } from "node:timers/promises";
import { chromium, request } from "playwright";

// Die Verwaltung lässt sich mit dem Adminpasswort sperren und wieder öffnen; die Sperre
// gilt für alle offenen Fenster, und ein Neustart des Dienstes öffnet sie nicht.
const origin = "http://127.0.0.1:18096";
const data = await mkdtemp(path.join(tmpdir(), "riegel-sperrtest-"));
const password = "Synthetic-admin-2026!";
const client = await request.newContext({ baseURL: origin, extraHTTPHeaders: { "X-SAInfra": "1" } });
let server, browser;

async function start() {
  server = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", data, "--web", "127.0.0.1:18096", "--dns", "127.0.0.1:28096"], {stdio: "ignore"});
  for (let i = 0; i < 100; i++) {
    if (server.exitCode !== null) throw Error("The isolated local service exited");
    try { if ((await client.get("/api/start")).ok()) return; } catch { /* starting */ }
    await delay(120);
  }
  throw Error("The isolated local service did not start");
}
async function stop() {
  if (!server || server.exitCode !== null || server.signalCode) return;
  const exited = once(server, "exit");
  server.kill();
  await exited;
}
async function signIn(page, secret) {
  await page.locator("#app-passwort").fill(secret);
  await page.locator("#app-entsperren").click();
  await page.locator("html[data-app-rolle=admin] #app-sperren").waitFor();
}
async function lock(page) {
  await page.locator("#app-sperren").click();
  await page.locator("[data-app-locked] #app-passwort").waitFor();
  assert.equal(await page.getByRole("navigation").count(), 0);
}

try {
  await start();
  // Wie beim ersten Öffnen auf diesem Rechner: lokale Sitzung, dann das Adminpasswort festlegen.
  assert((await client.post("/api/lokal/sitzung", {data:{}})).ok());
  assert((await client.post("/api/konto/passwort", {data:{neu:password}})).ok());
  const setup = await (await client.get("/api/einrichtung")).json();
  assert((await client.post("/api/einrichtung", {data:{schluessel:setup.schluessel}})).ok());
  browser = await chromium.launch();
  const context = await browser.newContext({storageState:await client.storageState(), viewport:{width:1200,height:840}});
  const page = await context.newPage();
  const errors = [];
  context.on("page", p => p.on("pageerror", e => errors.push(e.message)));
  page.on("pageerror", e => errors.push(e.message));
  await page.goto(origin+"/#/einstellungen");
  await page.locator("html[data-app-rolle=admin] #app-sperren").waitFor();
  assert.equal(await page.locator('a[href="#/einstellungen/benutzer"],a[href="#/texte"]').count(), 0, "Benutzerkonten und Textschutz sind entfallen");
  const other = await context.newPage();
  await other.goto(origin+"/#/webfilter");
  await other.locator("html[data-app-rolle=admin] #app-sperren").waitFor();
  await lock(page);
  await other.bringToFront();
  await other.locator("[data-app-locked] #app-passwort").waitFor();
  assert.equal(await other.getByRole("navigation").count(), 0);
  await other.close();
  assert.equal((await context.request.get(origin+"/api/einstellungen", {headers:{"X-SAInfra":"1"}})).status(), 401);

  await mkdir("browser-ergebnisse", {recursive:true});
  await page.setViewportSize({width:320,height:690});
  await page.screenshot({path:"browser-ergebnisse/app-sperre-320.png"});
  assert(await page.locator("#app-entsperren").isVisible());
  assert.equal(await page.locator("[data-app-locked] input").count(), 1, "Der Sperrbildschirm fragt nur das Passwort ab");
  assert.equal(await page.locator("#app-neu").count(), 0, "Kein Startpasswort-Wechsel mehr");
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.setViewportSize({width:1200,height:840});

  await page.locator("#app-passwort").fill("falsches-Passwort-2026");
  await page.locator("#app-entsperren").click();
  await page.locator("[data-app-locked] .meldung").getByText("Das Passwort ist falsch.").waitFor();
  await delay(1100); // Anmeldebremse nach einem Fehlversuch
  await signIn(page, password);
  await page.getByRole("navigation",{name:"Hauptnavigation"}).waitFor();

  // Ein Neustart des Dienstes öffnet die Sperre nicht.
  await lock(page);
  await stop();
  await start();
  await page.reload();
  await page.locator("[data-app-locked] #app-passwort").waitFor();
  await signIn(page, password);
  await page.getByRole("navigation",{name:"Hauptnavigation"}).waitFor();
  await page.getByRole("heading",{name:"Einstellungen",exact:true}).waitFor();

  // Passwort vergessen: In den Einstellungen führt ein Knopf zum Formular und wieder zurück.
  await page.goto(origin+"/#/einstellungen/passwort");
  await page.locator("#listen-vergessen").click();
  await page.locator("#bereich-passwort-vergessen #vergessen-schluessel").waitFor();
  await page.getByRole("button",{name:"Zurück",exact:true}).click();
  await page.locator("#listen-vergessen").waitFor();

  // Auf dem Sperrbildschirm legt der Einrichtungsschlüssel ein neues Passwort fest.
  const neuesPasswort = "Neues-admin-Passwort-2026";
  await lock(page);
  await page.locator("#app-vergessen").click();
  await page.locator("[data-app-locked] #vergessen-schluessel").waitFor();
  await page.setViewportSize({width:320,height:690});
  await page.screenshot({path:"browser-ergebnisse/passwort-vergessen-320.png"});
  assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  await page.setViewportSize({width:1200,height:840});
  await page.locator("#vergessen-schluessel").fill("AAAAA-BBBBB-CCCCC-DDDDD-EEEEE");
  await page.locator("#vergessen-neu").fill(neuesPasswort);
  await page.locator("#vergessen-wieder").fill(neuesPasswort);
  await page.locator("#vergessen-speichern").click();
  await page.locator("[data-app-locked] .meldung").getByText("Der Schlüssel ist falsch.").waitFor();
  await delay(1100); // Bremse nach einem falschen Schlüssel
  await page.locator("#vergessen-schluessel").fill(setup.schluessel.toLowerCase());
  await page.locator("#vergessen-speichern").click();
  await page.locator("html[data-app-rolle=admin] #app-sperren").waitFor();
  await page.getByRole("navigation",{name:"Hauptnavigation"}).waitFor();
  await lock(page);
  await page.locator("#app-passwort").fill(password);
  await page.locator("#app-entsperren").click();
  await page.locator("[data-app-locked] .meldung").getByText("Das Passwort ist falsch.").waitFor();
  await delay(1100);
  await signIn(page, neuesPasswort);
  await page.getByRole("navigation",{name:"Hauptnavigation"}).waitFor();
  assert.deepEqual(errors, []);
} finally {
  await browser?.close();
  await client.dispose();
  await stop();
  await rm(data, {recursive:true, force:true});
}
