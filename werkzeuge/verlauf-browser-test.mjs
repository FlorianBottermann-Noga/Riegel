// Seite „Verlauf“ und Einstellungen › Verlauf: nur mit Passwort, Tag und Gerät wählen,
// jeder Eintrag zeigt, ob die Website jetzt gesperrt ist, sonst direkt „Erweitert sperren“, Hintergrunddienste zuschalten, Suchen aus Google, Frist ändern, Google Drive, Suchen und
// Chrome-Verlauf verbinden, alles löschen; breit und schmal.
import { chromium, request } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir, readFile, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const data = await mkdtemp(path.join(tmpdir(), "sainfra-verlauf-")), base = "http://127.0.0.1:18058";
const passwort = "verlauf-test-passwort-2026!";
const tag = (d) => [d.getFullYear(), String(d.getMonth() + 1).padStart(2, "0"), String(d.getDate()).padStart(2, "0")].join("-");
const um = (d, std, min) => { const x = new Date(d); x.setHours(std, min, 0, 0); return x.toISOString(); };
const heute = new Date(), gestern = new Date(Date.now() - 86400000);

await mkdir(path.join(data, "verlauf"), { recursive: true });
const zeilen = (besuche) => besuche.map((b) => JSON.stringify(b)).join("\n") + "\n";
await writeFile(path.join(data, "verlauf", tag(heute) + ".jsonl"), zeilen([
  { g: "laptop1", w: "wikipedia.org", von: um(heute, 9, 0), bis: um(heute, 9, 12), n: 14, u: true, h: ["de.wikipedia.org", "upload.wikimedia.org"] },
  { g: "iphone1", w: "www.googleapis.com", von: um(heute, 9, 5), bis: um(heute, 9, 5), n: 3, h: ["www.googleapis.com"] },
  { g: "iphone1", w: "youtube.com", von: um(heute, 20, 0), bis: um(heute, 20, 24), n: 40, h: ["www.youtube.com", "i.ytimg.com"] },
  { g: "iphone1", w: "instagram.com", von: um(heute, 20, 30), bis: um(heute, 20, 30), n: 2, s: true, h: ["www.instagram.com"] },
]));
await writeFile(path.join(data, "verlauf", tag(gestern) + ".jsonl"), zeilen([
  { g: "iphone1", w: "tagesschau.de", von: um(gestern, 18, 0), bis: um(gestern, 18, 7), n: 9, h: ["www.tagesschau.de"] },
]));
// Aus dem Google-Konto geholt (google_aktivitaet.go): eine Suche, ein Video, eine Seite aus Chrome.
await writeFile(path.join(data, "verlauf", tag(gestern) + ".google.jsonl"), zeilen([
  { t: um(gestern, 17, 50), a: "suche", q: "google", x: "nachrichten heute" },
  { t: um(gestern, 17, 55), a: "video", q: "youtube", x: "Lernvideo · Kanal", u: "https://www.youtube.com/watch?v=abc123" },
  { t: um(gestern, 18, 1), a: "seite", q: "chrome", x: "Nachrichten – tagesschau.de", u: "https://www.tagesschau.de/inland/" },
]));

const api = await request.newContext({ baseURL: base, extraHTTPHeaders: { "X-SAInfra": "1" } });
let browser, child, logs = "";
async function starte() {
  child = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", data, "--web", "127.0.0.1:18058"], { stdio: ["ignore", "pipe", "pipe"] });
  child.stderr.on("data", (b) => logs += b);
  for (let i = 0; i < 100; i++) { try { if ((await api.get("/api/start")).ok()) break; } catch { /* startet noch */ } await new Promise((r) => setTimeout(r, 100)); }
  assert(await api.get("/api/start").then((a) => a.ok(), () => false), logs);
}
async function beende() { child.kill(); if (child.exitCode === null) await new Promise((r) => child.once("exit", r)); }
try {
  // Erster Start legt den Zustand an; danach zwei Geräte eintragen, wie „Meine Geräte“ sie speichert.
  await starte(); await beende();
  const zustand = JSON.parse(await readFile(path.join(data, "sainfra.json"), "utf8"));
  zustand.doh = { ...(zustand.doh || {}), geraete: [
    { id: "iphone1", name: "iPhone Test", token: "token-iphone-test-0000000000000000", erstellt: "2026-12-01T10:00:00Z" },
    { id: "laptop1", name: "Linux-Laptop", art: "linux", token: "token-laptop-test-0000000000000000", erstellt: "2026-12-01T10:00:00Z" },
  ] };
  await writeFile(path.join(data, "sainfra.json"), JSON.stringify(zustand));
  await starte();
  assert.equal((await api.post("/api/lokal/sitzung", { data: {} })).status(), 200);
  assert.equal((await api.post("/api/konto/passwort", { data: { neu: passwort } })).status(), 200);
  const schluessel = (await (await api.get("/api/einrichtung")).json()).schluessel;
  assert((await api.post("/api/einrichtung", { data: { schluessel } })).ok());
  // instagram.com ist normal gesperrt, mit allen Subdomains.
  const sperre = async (wert, schutz) => {
    const p = await (await api.post("/api/v2/ziele/pruefen", { data: { ziel_typ: "domain", wert, subdomains: true } })).json();
    const a = await api.post("/api/v2/regeln", { data: { ...p.ziel, erwarteter_stand: p.stand, vorschau_hash: p.vorschau_hash,
      schutz, aktiv: true, bestaetigt: schutz === "key", idempotenz: "verlauf-test-" + wert } });
    assert(a.ok(), await a.text());
  };
  await sperre("instagram.com", "normal");
  // Ohne geschützte Ansicht keine Besuche, aber Ein, Aus und Frist.
  assert.equal((await api.get("/api/verlauf")).status(), 403);
  assert.equal((await (await api.get("/api/verlauf/einstellungen")).json()).an, false);

  browser = await chromium.launch();
  const context = await browser.newContext({ viewport: { width: 1280, height: 900 } }), page = await context.newPage();
  const errors = []; page.on("pageerror", (e) => errors.push(e.message));
  await page.goto(base + "/?desktop=1#/webfilter");
  const navigation = page.getByRole("navigation", { name: "Hauptnavigation" });
  await navigation.getByRole("link", { name: "Verlauf", exact: true }).click();
  await page.getByText("Der Verlauf ist aus. Riegel zeichnet nichts auf.").waitFor();
  assert.equal(await page.getByText("youtube.com").count(), 0, "Besuche ohne Passwort sichtbar");
  await page.getByLabel("Passwort", { exact: true }).fill(passwort);
  await page.getByRole("button", { name: "Verlauf anzeigen", exact: true }).click();

  // Heute: Besuche neueste zuerst, Hintergrunddienste ausgeblendet. Rechts steht, ob die Website
  // jetzt gesperrt ist, sonst „Erweitert sperren“, ohne den Eintrag aufzuklappen.
  await page.getByRole("heading", { name: "Heute", exact: true }).waitFor();
  const besuche = page.locator(".verlauf-liste > li");
  assert.deepEqual(await besuche.locator("strong").allTextContents(), ["instagram.com", "youtube.com", "wikipedia.org"]);
  const sperrKnopf = (zeile) => zeile.getByRole("button", { name: "Erweitert sperren", exact: true });
  assert.equal(await besuche.first().locator(".verlauf-kopf .pille").textContent(), "Gesperrt");
  assert.equal(await sperrKnopf(besuche.first()).count(), 0);
  for (const i of [1, 2]) assert(await sperrKnopf(besuche.nth(i)).isVisible(), "Erweitert sperren fehlt in Zeile " + i);
  assert.equal(await page.locator(".verlauf-mehr:visible").count(), 0);
  assert.equal(await page.locator(".verlauf-meiste-name").first().textContent(), "youtube.com");
  assert.match(await page.locator(".verlauf-meiste-wert").first().textContent(), /ca\. 24 Min\./);
  assert.match(await besuche.nth(2).textContent(), /Linux-Laptop · ca\. 12 Min\. · unterwegs/);
  await besuche.nth(1).locator(".verlauf-auf").click();
  await besuche.nth(1).getByText("www.youtube.com, i.ytimg.com").waitFor();
  assert.equal(await besuche.nth(1).locator(".verlauf-auf").getAttribute("aria-expanded"), "true");
  await mkdir("browser-ergebnisse", { recursive: true });
  await page.screenshot({ path: "browser-ergebnisse/verlauf.png", fullPage: true });

  // Schmal: Namen bleiben lesbar, die Pille rutscht darunter, „Erweitert sperren“ bleibt als Symbol in der Zeile.
  await page.setViewportSize({ width: 360, height: 780 });
  for (const i of [0, 1]) {
    const nameBreite = await besuche.nth(i).locator("strong").evaluate((e) => e.getBoundingClientRect().width);
    assert(nameBreite > 100, "Name im Verlauf bei 360 zusammengedrückt: " + nameBreite);
  }
  const [zeileBox, knopfBox] = [await besuche.nth(1).locator(".verlauf-auf").boundingBox(), await sperrKnopf(besuche.nth(1)).boundingBox()];
  assert(knopfBox.width <= 40 && knopfBox.y >= zeileBox.y && knopfBox.y + knopfBox.height <= zeileBox.y + zeileBox.height,
    "Erweitert sperren bei 360 nicht als Symbol in der Zeile: " + JSON.stringify([zeileBox, knopfBox]));
  await page.screenshot({ path: "browser-ergebnisse/verlauf-handy-besuche.png", fullPage: true });
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "Verlauf ragt bei 360 über den Rand");
  await page.setViewportSize({ width: 1280, height: 900 });

  // Aus dem Verlauf erweitert sperren: mit allen Subdomains, auf allen Geräten, ohne „Kurz erlauben“.
  await sperrKnopf(besuche.nth(1)).click();
  const sperrFrage = page.getByRole("dialog", { name: "Erweitert sperren?" });
  await sperrFrage.getByText(/youtube\.com mit allen Subdomains auf allen Geräten sperren\. Aufheben nur mit dem Einrichtungsschlüssel/).waitFor();
  await sperrFrage.getByRole("button", { name: "Erweitert sperren", exact: true }).click();
  await page.locator("#toast", { hasText: "youtube.com ist jetzt auf allen Geräten erweitert gesperrt." }).waitFor();
  await besuche.nth(1).getByText("Erweitert gesperrt", { exact: true }).waitFor();
  await sperrFrage.waitFor({ state: "hidden" });
  // Der Fokus springt erst, wenn der Browser das Schließen des Fensters gemeldet hat.
  await page.waitForFunction(() => document.activeElement.closest(".verlauf-besuch")?.dataset.website === "youtube.com", null, { timeout: 5000 })
    .catch(() => assert.fail("Fokus nach dem Sperren verloren"));
  const regeln = async (wert) => (await page.evaluate((w) => regelAPI("regeln?suche=" + w, undefined, "GET"), wert)).regeln;
  const [neu] = await regeln("youtube.com");
  assert.deepEqual([neu.wert, neu.subdomains, neu.schutz, neu.aktiv, neu.kurz_minuten || 0], ["youtube.com", true, "key", true, 0]);
  assert.equal((await regeln("youtube.com")).length, 1);

  // Nach dem Wechsel auf eine andere Seite und zurück (mit Passwort) steht die Sperre weiter da.
  await navigation.getByRole("link", { name: "Webfilter", exact: true }).click();
  await navigation.getByRole("link", { name: "Verlauf", exact: true }).click();
  const anzeigen = page.getByRole("button", { name: "Verlauf anzeigen", exact: true });
  await anzeigen.waitFor(); // erst dann steht das Passwortfeld des Verlaufs da, nicht das der Sperrliste
  await page.getByLabel("Passwort", { exact: true }).fill(passwort);
  await anzeigen.click();
  await page.getByRole("heading", { name: "Heute", exact: true }).waitFor();
  assert.equal(await besuche.nth(1).locator(".verlauf-kopf .pille").textContent(), "Erweitert gesperrt");
  assert.equal(await sperrKnopf(besuche.nth(1)).count(), 0);

  // Eine normale Sperre lässt sich im aufgeklappten Eintrag zur erweiterten machen.
  await besuche.first().locator(".verlauf-auf").click();
  await sperrKnopf(besuche.first()).click();
  await sperrFrage.getByText(/Schon gesperrt durch: instagram\.com\./).waitFor();
  await sperrFrage.getByRole("button", { name: "Erweitert sperren", exact: true }).click();
  await page.locator("#toast", { hasText: "instagram.com ist jetzt auf allen Geräten erweitert gesperrt." }).waitFor();
  assert.equal(await besuche.first().locator(".verlauf-kopf .pille").textContent(), "Erweitert gesperrt");
  assert.equal(await sperrKnopf(besuche.first()).count(), 0);
  assert.deepEqual((await regeln("instagram.com")).map((r) => r.schutz).sort(), ["key", "normal"]);

  // Inzwischen anderswo gesperrt: keine zweite Sperre, der Eintrag zeigt die Sperre.
  await sperre("wikipedia.org", "key");
  await sperrKnopf(besuche.nth(2)).click();
  await page.locator("#toast", { hasText: "wikipedia.org ist schon erweitert gesperrt." }).waitFor();
  assert.equal(await besuche.nth(2).locator(".verlauf-kopf .pille").textContent(), "Erweitert gesperrt");
  assert.equal((await regeln("wikipedia.org")).length, 1);

  await page.getByLabel("Auch Dienste im Hintergrund zeigen (Apple, Google, Werbung)").check();
  await page.locator(".verlauf-liste strong", { hasText: "googleapis.com" }).waitFor();
  await page.getByLabel("Gerät", { exact: true }).selectOption({ label: "iPhone Test" });
  await page.waitForFunction(() => [...document.querySelectorAll(".verlauf-liste strong")].map((e) => e.textContent).join() === "instagram.com,youtube.com,www.googleapis.com");
  // Auch nach dem Gerätewechsel: gesperrt, kein Knopf; Hintergrunddienste lassen sich sperren.
  const youtube = page.locator(".verlauf-liste > li", { has: page.locator("strong", { hasText: "youtube.com" }) });
  assert.equal(await youtube.locator(".verlauf-kopf .pille").textContent(), "Erweitert gesperrt");
  assert.equal(await sperrKnopf(youtube).count(), 0);
  assert.equal(await sperrKnopf(page.locator(".verlauf-liste > li", { hasText: "googleapis.com" })).count(), 1);
  await page.getByRole("button", { name: "Früherer Tag", exact: true }).click();
  await page.getByRole("heading", { name: "Gestern", exact: true }).waitFor();
  await page.locator(".verlauf-liste strong", { hasText: "tagesschau.de" }).waitFor();
  // Aus dem Google-Konto: neueste zuerst, Seiten und Videos als Link.
  const ausGoogle = page.locator("section", { has: page.getByRole("heading", { name: "Aus deinem Google-Konto" }) });
  assert.match(await ausGoogle.textContent(), /1 Suche · 1 Seite · 1 Video\./);
  assert.deepEqual(await ausGoogle.locator("li strong").allTextContents(), ["Nachrichten – tagesschau.de", "Lernvideo · Kanal", "nachrichten heute"]);
  assert.equal(await ausGoogle.locator("li a").first().getAttribute("href"), "https://www.tagesschau.de/inland/");
  assert.equal(await ausGoogle.locator("li a").first().getAttribute("rel"), "noopener noreferrer");
  assert.match(await ausGoogle.locator("li").first().textContent(), /Seite in Chrome · tagesschau\.de/);
  await page.screenshot({ path: "browser-ergebnisse/verlauf-google.png", fullPage: true });
  assert(await page.getByRole("button", { name: "Früherer Tag", exact: true }).isDisabled());
  await page.getByRole("button", { name: "Späterer Tag", exact: true }).click();
  await page.getByRole("heading", { name: "Heute", exact: true }).waitFor();

  // Der Hinweis führt zu den Einstellungen. Einschalten geht erst mit der Zusicherung, auch am Dienst vorbei an der Oberfläche.
  await page.getByRole("link", { name: "Einschalten", exact: true }).click();
  const einschalten = page.getByRole("button", { name: "Verlauf einschalten", exact: true });
  const zusicherung = page.getByRole("checkbox", { name: /keine heimliche Überwachung/ });
  await page.getByText(/ausdrückliche Einwilligung aller Betroffenen/).waitFor();
  assert.equal(await zusicherung.isChecked(), false);
  assert(await einschalten.isDisabled(), "Ohne Zusicherung einschaltbar");
  assert.equal((await api.post("/api/verlauf/einstellungen", { data: { an: true } })).status(), 422);
  await zusicherung.check();
  await zusicherung.uncheck();
  assert(await einschalten.isDisabled(), "Nach dem Abwählen einschaltbar");
  await page.setViewportSize({ width: 320, height: 800 });
  assert.equal(await page.evaluate(() => document.documentElement.scrollWidth > document.documentElement.clientWidth), false, "Hinweis zu breit bei 320");
  await page.screenshot({ path: "browser-ergebnisse/verlauf-einschalten-320.png", fullPage: true });
  await page.setViewportSize({ width: 1280, height: 900 });
  await page.screenshot({ path: "browser-ergebnisse/verlauf-einschalten.png", fullPage: true });
  await zusicherung.check();
  await einschalten.click();
  const ausschalten = page.getByRole("button", { name: "Verlauf ausschalten", exact: true });
  await ausschalten.waitFor();
  assert.equal(await zusicherung.count(), 0);
  await ausschalten.click();
  await einschalten.waitFor();
  assert(await einschalten.isDisabled(), "Nach dem Ausschalten ohne neue Zusicherung einschaltbar");
  await zusicherung.check();
  await einschalten.click();
  await ausschalten.waitFor();
  assert.equal((await (await api.get("/api/verlauf/einstellungen")).json()).an, true);
  await page.goBack();
  await page.waitForFunction(() => !document.body.textContent.includes("Der Verlauf ist aus."));
  await page.locator(".verlauf-liste strong", { hasText: "youtube.com" }).waitFor();

  // Einstellungen › Verlauf: Wer die Seite verlässt, schließt die geschützte Ansicht.
  await page.getByRole("link", { name: "Verlauf einstellen" }).click();
  await page.getByRole("heading", { name: "Aufzeichnen" }).waitFor();
  await page.getByRole("button", { name: "Verlauf ausschalten", exact: true }).waitFor();
  assert.match(await page.locator(".angaben").textContent(), /2 Tage/);
  await page.getByLabel("Automatisch löschen nach").selectOption("12");
  await page.waitForFunction(async () => (await (await fetch("/api/verlauf/einstellungen")).json()).monate === 12);
  await page.getByLabel("Automatisch löschen nach").selectOption("6");
  await page.getByRole("heading", { name: "Frist verkürzen?" }).waitFor();
  await page.getByRole("button", { name: "Verkürzen", exact: true }).click();
  await page.waitForFunction(async () => (await (await fetch("/api/verlauf/einstellungen")).json()).monate === 6);
  assert.equal(await page.getByLabel("Automatisch löschen nach").inputValue(), "6");

  // Google Drive: Zugang eintragen, verbinden führt zu Google (hier abgefangen), die Rückkehr
  // landet wieder in den Einstellungen und verschwindet aus der Adresszeile.
  const google = page.locator("#bereich-google");
  await google.getByRole("heading", { name: "Google Drive" }).waitFor();
  await google.getByText("So bekommst du den Zugang").click();
  await google.getByText("App veröffentlichen").waitFor();
  await google.getByLabel("Client-ID").fill("falsch");
  await google.getByLabel("Clientschlüssel").fill("GOCSPX-test_schluessel_1");
  await google.getByRole("button", { name: "Speichern" }).click();
  await google.getByText("Die Client-ID endet auf").waitFor();
  const clientID = "123456789012-abcdefghijklmnop0123456789.apps.googleusercontent.com";
  await google.getByLabel("Client-ID").fill(clientID);
  await google.getByLabel("Clientschlüssel").fill("GOCSPX-test_schluessel_1");
  await google.getByRole("button", { name: "Speichern" }).click();
  await google.getByRole("button", { name: "Mit Google verbinden" }).waitFor();
  assert.equal(await google.getByLabel("Ordner in Google Drive").inputValue(), "Verlauf");
  const g1 = await (await api.get("/api/google")).text();
  assert(!g1.includes("GOCSPX-test_schluessel_1"), "Clientschlüssel in der Antwort");

  await google.getByLabel("Passwort").fill("falsch");
  await google.getByRole("button", { name: "Mit Google verbinden" }).click();
  await google.getByText("Das aktuelle Passwort ist falsch.").waitFor();
  await new Promise((r) => setTimeout(r, 1200)); // Bremse nach dem Fehlversuch
  await page.screenshot({ path: "browser-ergebnisse/verlauf-einstellungen.png", fullPage: true });
  let anmeldung;
  await page.route("https://accounts.google.com/**", (route) => { anmeldung = new URL(route.request().url()); route.fulfill({ contentType: "text/html", body: "<p>Google</p>" }); });
  await google.getByLabel("Ordner in Google Drive").fill("Surfen");
  await google.getByLabel("Passwort").fill(passwort);
  await google.getByRole("button", { name: "Mit Google verbinden" }).click();
  await page.waitForURL(/accounts\.google\.com/);
  assert.equal(anmeldung.searchParams.get("client_id"), clientID);
  assert.equal(anmeldung.searchParams.get("redirect_uri"), base + "/");
  assert.equal(anmeldung.searchParams.get("scope"), "https://www.googleapis.com/auth/drive.file");
  assert.equal(anmeldung.searchParams.get("code_challenge_method"), "S256");
  assert.equal((await (await api.get("/api/google")).json()).ordner, "Surfen");
  // Eine Rückkehr mit fremdem state: Riegel lehnt ab, ohne Google zu fragen.
  await page.goto(base + "/?state=fremd&code=4%2Fabc&scope=x");
  await page.locator("#bereich-google").getByText("Die Anmeldung bei Google ist abgelaufen.").waitFor();
  assert.equal(new URL(page.url()).search, "", "Code bleibt in der Adresszeile");
  assert.equal(new URL(page.url()).hash, "#/verlauf/einstellungen");
  assert.equal((await (await api.get("/api/google")).json()).verbunden, false);
  await page.locator("#bereich-google").getByRole("button", { name: "Zugang ändern" }).click();
  await page.locator("#bereich-google").getByRole("button", { name: "Abbrechen" }).click();
  await page.locator("#bereich-google").getByRole("button", { name: "Mit Google verbinden" }).waitFor();

  // Suchen und Chrome-Verlauf: eigene Anmeldung nur mit den drei Bereichen der Data Portability API.
  const aktiv = page.locator("#bereich-google-aktivitaeten");
  await aktiv.getByText("Einmal bei Google einrichten").click();
  await aktiv.getByText("dataportability.chrome.history").waitFor();
  await page.screenshot({ path: "browser-ergebnisse/verlauf-google-aktivitaeten.png", fullPage: true });
  await aktiv.getByLabel("Passwort").fill(passwort);
  await aktiv.getByRole("button", { name: "Mit Google verbinden" }).click();
  await page.waitForURL(/accounts\.google\.com/);
  assert.deepEqual(anmeldung.searchParams.get("scope").split(" ").sort(),
    ["chrome.history", "myactivity.search", "myactivity.youtube"].map((r) => "https://www.googleapis.com/auth/dataportability." + r));
  assert.equal(anmeldung.searchParams.get("include_granted_scopes"), null);
  await page.goto(base + "/?state=fremd&code=4%2Fabc&scope=x");
  await page.locator("#bereich-google-aktivitaeten").getByText("Die Anmeldung bei Google ist abgelaufen.").waitFor();
  assert.equal((await (await api.get("/api/google")).json()).aktivitaeten.verbunden, false);

  // Alles löschen, mit Rückfrage; der Knopf steht in der Gefahrenzone der Einstellungen. Ist die
  // geschützte Ansicht zu, steht daneben ein Passwortfeld.
  const loeschen = page.locator("#verlauf-loeschen");
  await loeschen.getByRole("button", { name: "Ganzen Verlauf löschen", exact: true }).click();
  await loeschen.getByText("Bitte dein Passwort eingeben.").waitFor();
  await loeschen.getByLabel("Passwort").fill(passwort);
  await loeschen.getByRole("button", { name: "Ganzen Verlauf löschen", exact: true }).click();
  await page.getByRole("dialog", { name: "Ganzen Verlauf löschen?" }).getByRole("button", { name: "Löschen", exact: true }).click();
  await page.locator("#bereich-verlauf-aufzeichnen").getByText("Noch nichts").waitFor();
  assert.equal((await (await api.get("/api/verlauf/einstellungen")).json()).stand.tage, 0);

  // Schmal: alles lesbar, nichts ragt über den Rand. Zurück zum Verlauf über „‹ Verlauf“.
  // Das Passwort hat die geschützte Ansicht geöffnet: Der Verlauf zeigt die Tage gleich.
  await page.locator("a.zurueck").click();
  await page.setViewportSize({ width: 390, height: 844 });
  await page.getByRole("heading", { name: "Heute", exact: true }).waitFor();
  await page.getByText("An diesem Tag gibt es keine Einträge.").waitFor();
  assert(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth), "Seite ragt über den Rand");
  await page.getByRole("navigation", { name: "Bereiche" }).getByRole("link", { name: "Verlauf" }).waitFor();
  await page.screenshot({ path: "browser-ergebnisse/verlauf-schmal.png", fullPage: true });
  assert.deepEqual(errors, []);
} finally {
  if (browser) await browser.close();
  await api.dispose(); if (child) await beende();
  await rm(data, { recursive: true, force: true });
}
