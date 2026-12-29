import { chromium, request } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const data = await mkdtemp(path.join(tmpdir(), "sainfra-local-"));
const base = "http://127.0.0.1:18054";
const child = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", data, "--web", "127.0.0.1:18054"], {
  env: { ...process.env, CI: "true", SAINFRA_ROUTER: "192.0.2.1", SAINFRA_WEB: ":8053" }, stdio: ["ignore", "pipe", "pipe"]
});
let logs = "";
child.stderr.on("data", b => { logs += b; });
const client = await request.newContext({ baseURL: base, extraHTTPHeaders: { "X-SAInfra": "1" } });
let browser;
try {
  let ready = false;
  for (let n = 0; n < 100; n++) {
    try { ready = (await client.get("/api/start")).ok(); } catch {}
    if (ready) break;
    await new Promise(r => setTimeout(r, 100));
  }
  assert(ready, logs);
  assert((await client.get("/api/start")).ok());
  assert.equal((await client.get("/api/start", { headers: { Host: "evil.local:18054" } })).status(), 403);
  assert.equal((await client.post("/api/lokal/sitzung", { data: {} })).status(), 200);
  assert.equal((await client.post("/api/konto/passwort", { data: { neu: "local-test-password-2026!" } })).status(), 200);
  assert.notEqual((await client.post("/api/konto/anlegen", { data: { benutzer: "Zweiter", passwort: "local-test-password-2026!" } })).status(), 200);
  const key = (await (await client.get("/api/einrichtung")).json()).schluessel;
  assert((await client.post("/api/einrichtung", { data: { schluessel: key } })).ok());
  // Removed features stay unavailable (the Go tests check 404 with an open private view).
  for (const route of ["/api/lokal/status", "/api/netzwerk", "/api/geraete", "/api/netz", "/api/verlauf/monate", "/api/einstellungen", "/api/sperrliste"]) {
    assert.notEqual((await client.get(route)).status(), 200, route);
  }
  assert.equal((await (await client.get("/api/status")).json()).dns.aktiv, false);
  assert.notEqual((await client.post("/api/einstellungen", { data: { router: "192.0.2.1" } })).status(), 200);
  const heimnetz = await (await client.get("/api/heimnetz")).json();
  assert(Array.isArray(heimnetz.adressen));
  assert.equal(heimnetz.status.adresse, "");
  assert.equal((await client.post("/api/heimnetz", { data: { adresse: "192.0.2.1:53" } })).status(), 400);
  // WireGuard ist entfallen; der Anschluss hält nur noch den DuckDNS-Namen.
  assert.notEqual((await client.get("/api/unterwegs")).status(), 200);
  assert.equal((await (await client.get("/api/anschluss")).json()).endpunkt, "");
  assert.equal((await client.post("/api/anschluss", { data: { endpunkt: "sainfra-test.example.org" } })).status(), 400);
  assert.equal((await client.post("/api/anschluss", { data: { endpunkt: "sainfra-test.duckdns.org" } })).status(), 200);
  // Meine Geräte: ohne DuckDNS-Token kein Zugang. Zertifikat, Profil, QR-Code und Linux-Skript prüfen die Go-Tests ohne echte Dienste.
  const doh = await (await client.get("/api/doh")).json();
  assert.equal(doh.aktiv, false);
  assert.equal(doh.port, 8853);
  assert.equal(doh.port_aussen, 443);
  assert.equal(doh.endpunkt, "sainfra-test.duckdns.org");
  assert.equal((await client.post("/api/doh", { data: { aktiv: true } })).status(), 400);
  assert.equal((await client.post("/api/doh/geraete", { data: { name: "iPhone" } })).status(), 400);
  assert.equal((await client.post("/api/doh/geraete", { data: { name: "Laptop", art: "linux" } })).status(), 400);
  browser = await chromium.launch();
  const context = await browser.newContext({ storageState: await client.storageState() });
  const page = await context.newPage();
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  await mkdir("browser-ergebnisse", { recursive: true });
  const navigation=page.getByRole("navigation",{name:"Hauptnavigation"});
  const tableiste=page.getByRole("navigation",{name:"Bereiche"});
  const nav=(width)=>width>=760?navigation:tableiste;
  const licht=page.locator("#schutzlicht");
  const kopfaktion=page.locator("#kopfaktion");
  const zuBreit=()=>page.evaluate(()=>document.documentElement.scrollWidth>innerWidth+1);
  // Tafeln einer Seite: gleich breit und in der Mitte des Hauptbereichs.
  async function pruefeMitte(seite){
    const m=await page.evaluate(()=>{
      const main=document.querySelector("main").getBoundingClientRect();
      const tafeln=[...document.querySelectorAll("#seite .tafel")].map(e=>e.getBoundingClientRect());
      return {mitte:main.left+main.width/2,tafeln:tafeln.map(r=>({links:r.left,breite:r.width}))};
    });
    assert(m.tafeln.length>=2,seite+": Tafeln fehlen");
    for(const t of m.tafeln){
      assert(Math.abs(t.breite-m.tafeln[0].breite)<0.5,seite+": Tafeln sind unterschiedlich breit");
      assert(Math.abs(t.links+t.breite/2-m.mitte)<1,seite+": Tafel steht nicht in der Mitte");
    }
  }
  // Knöpfe stehen in der Zeile ihrer Eingabefelder; ist es zu eng, rechtsbündig darunter.
  async function pruefeKnopfzeilen(seite){
    const zeilen=await page.evaluate(()=>[...document.querySelectorAll(".feldzeile")].filter(z=>z.offsetParent).map(z=>{
      const r=z.getBoundingClientRect(), k=z.lastElementChild.getBoundingClientRect();
      const felder=[...z.querySelectorAll("input,select")].map(e=>e.getBoundingClientRect());
      const letztes=felder[felder.length-1];
      return {rechts:r.right,kRechts:k.right,kUnten:k.bottom,kOben:k.top,fUnten:letztes.bottom,fOben:letztes.top,breite:innerWidth};
    }));
    assert(zeilen.length>0,seite+": keine Feldzeile");
    for(const z of zeilen){
      assert(Math.abs(z.kRechts-z.rechts)<1,seite+": Knopf steht nicht rechts");
      if(z.breite>=1000)assert(Math.abs(z.kUnten-z.fUnten)<1&&Math.abs(z.kOben-z.fOben)<1,seite+": Knopf nicht in der Zeile der Felder");
      else assert(z.kOben>=z.fOben-1,seite+": Knopf über den Feldern");
    }
  }
  const sensitiveReads=[];
  function dashboardRequest(request) {
    if(request.method()==="GET" && new URL(request.url()).pathname==="/api/v2/regeln")sensitiveReads.push(request.url());
  }
  page.on("request",dashboardRequest);
  // Die Startseite: gleich breite Tafeln in der Mitte. Zustand und Pausieren stehen oben in der Kopfleiste,
  // auf breiten Bildschirmen mit vier Reitern, am Handy mit einer Leiste unten.
  for(const width of [320,390,480,768,1024,1440,1920]){
    await page.setViewportSize({width,height:850});
    await page.goto(base+"/#/uebersicht");
    await page.getByRole("heading",{name:"Webfilter",exact:true,level:1}).waitFor();
    assert.equal(await page.evaluate(()=>location.hash),"#/webfilter","Alte Adresse führt zur Startseite");
    assert.equal(await page.title(),"Webfilter · Riegel");
    // Der DNS-Filter ist im Test aus: rote Pille, kein Pausieren.
    await licht.getByText("Filter aus",{exact:true}).waitFor();
    assert.equal(await licht.getAttribute("data-art"),"aus");
    assert.equal(await licht.getAttribute("href"),"#/geraete/rechner");
    assert.match(await licht.getAttribute("title"),/Keine Sperre wirkt\./);
    assert(await kopfaktion.isHidden(),"Ohne laufenden Filter gibt es nichts zu pausieren");
    assert(await page.locator("#app-sperren").isVisible(),"„Riegel sperren“ fehlt bei "+width);
    assert.equal(await navigation.isVisible(),width>=760,"Reiter oben bei "+width);
    assert.equal(await tableiste.isVisible(),width<760,"Tableiste unten bei "+width);
    const bereiche=nav(width);
    assert.deepEqual(await bereiche.getByRole("link").allInnerTexts(),["Webfilter","Geräte","Verlauf","Einstellungen"]);
    assert.equal(await bereiche.locator('a[aria-current="page"]').getAttribute("href"),"#/webfilter");
    for(const alt of ["uebersicht","sperrliste"])assert.equal(await page.locator('a[href="#/'+alt+'"]').count(),0,alt);
    assert(await page.getByRole("textbox",{name:"Website oder Link"}).isVisible(),"Website sperren fehlt bei "+width);
    assert(await page.getByRole("button",{name:"Liste anzeigen",exact:true}).isVisible(),"Sperrliste fehlt bei "+width);
    for(const alt of [".zustand",".kacheln","#statuspille","#pausehinweis",".sidebar","#krumen","#navlicht"])assert.equal(await page.locator(alt).count(),0,alt);
    assert.equal(await page.getByText("Die Sperren wirken.",{exact:false}).count(),0,"Kein Zustandssatz auf der Seite");
    assert.equal(await page.getByLabel("Erweiterte Sperre").count(),0,"Erweiterte Sperre steckt im Knopf");
    await pruefeMitte("Startseite "+width);
    // „Website sperren“ und „Liste anzeigen“ sind gleich breit.
    const knoepfe=await page.evaluate(()=>[".wf-url-row > .split",".wf-password-row > .btn"].map(s=>document.querySelector(s).getBoundingClientRect().width));
    assert(Math.abs(knoepfe[0]-knoepfe[1])<0.5,"Knöpfe unterschiedlich breit bei "+width+": "+knoepfe);
    assert(!(await zuBreit()),"Home extends beyond "+width);
    if(width<760){
      // Die Tableiste deckt am Ende der Seite nichts zu.
      await page.evaluate(()=>scrollTo(0,document.body.scrollHeight));
      const letzte=await page.locator("#seite .tafel").last().boundingBox();
      const leiste=await tableiste.boundingBox();
      assert(letzte.y+letzte.height<=leiste.y+1,"Tableiste verdeckt die letzte Tafel bei "+width);
    }
    if([320,768,1440].includes(width))await page.screenshot({path:"browser-ergebnisse/dashboard-"+width+".png",fullPage:true});
  }
  // Der Pfeil am Knopf öffnet „Erweiterte Sperre“; Escape schließt das Menü wieder.
  await page.setViewportSize({width:1280,height:850});
  const pfeil=page.getByRole("button",{name:"Weitere Arten zu sperren"});
  assert(await pfeil.isDisabled(),"Ohne Adresse ist der Pfeil aus");
  await page.getByRole("textbox",{name:"Website oder Link"}).fill("example.org");
  await page.waitForFunction(()=>!document.querySelector(".split-pfeil").disabled);
  await pfeil.click();
  const menue=page.getByRole("menu");
  await menue.getByRole("menuitem",{name:/Erweiterte Sperre/}).waitFor();
  assert.equal(await pfeil.getAttribute("aria-expanded"),"true");
  await page.screenshot({path:"browser-ergebnisse/sperrmenue-1280.png"});
  await page.keyboard.press("Escape");
  await menue.waitFor({state:"hidden"});
  assert.equal(await page.evaluate(()=>document.activeElement?.classList.contains("split-pfeil")),true,"Fokus zurück am Pfeil");
  await pfeil.press("ArrowDown");
  await menue.waitFor();
  await page.mouse.click(900,800);
  await menue.waitFor({state:"hidden"});
  await page.getByRole("textbox",{name:"Website oder Link"}).fill("");
  page.off("request",dashboardRequest);
  assert.deepEqual(sensitiveReads,[],"Opening the start page exposed the protected rule list");
  // Hinweise erscheinen oben auf jeder Seite, mit einem Weg zur passenden Unterseite.
  assert(await page.locator("#warnhinweis").isHidden(),"Ohne Hinweise bleibt der Platz leer");
  assert.deepEqual((await (await client.get("/api/hinweise")).json()).hinweise,[]);
  const testHinweise=[{art:"zertifikat",text:"Das Zertifikat für deine Geräte läuft in 9 Tagen ab.",ziel:"geraete/zugang"},
    {art:"filter",text:"Der Webfilter auf diesem Rechner antwortet nicht.",ziel:"geraete/rechner"},
    {art:"heimnetz",text:"Der Filter für das Heimnetz läuft nicht.",ziel:"einstellungen/heimnetz"}];
  await page.route("**/api/status",async(route)=>{
    const echt=await route.fetch();
    await route.fulfill({response:echt,json:{...(await echt.json()),hinweise:testHinweise}});
  });
  for(const width of [320,1280]){
    await page.setViewportSize({width,height:850});
    await page.goto(base+"/#/webfilter");
    const zertifikat=page.locator('#warnhinweis [data-art="zertifikat"]');
    await zertifikat.getByText("läuft in 9 Tagen ab.",{exact:false}).waitFor();
    assert.equal(await zertifikat.getByRole("link",{name:"Ansehen"}).getAttribute("href"),"#/geraete/zugang");
    assert.equal(await page.locator('#warnhinweis [data-art="filter"] a').getAttribute("href"),"#/geraete/rechner");
    assert.equal(await page.locator('#warnhinweis [data-art="heimnetz"] a').getAttribute("href"),"#/geraete/heimnetz","Alte Ziele zeigen auf die neue Seite");
    assert(!(await zuBreit()),"Hinweise breiter als "+width);
    await page.screenshot({path:"browser-ergebnisse/hinweise-"+width+".png"});
  }
  await page.locator('#warnhinweis [data-art="zertifikat"]').getByRole("link",{name:"Ansehen"}).click();
  await page.getByRole("heading",{name:"Zugang von unterwegs",exact:true,level:1}).waitFor();
  await page.unroute("**/api/status");
  // Die Pille führt zu „Dieser Rechner“; die Seite „Geräte“ zeigt alles an einem Ort.
  for(const width of [1280,320]){
    await page.setViewportSize({width,height:850});
    await page.goto(base+"/#/webfilter");
    await page.waitForFunction(()=>document.getElementById("warnhinweis")?.hidden===true);
    await licht.click();
    await page.waitForURL(u=>u.hash==="#/geraete/rechner");
    await page.getByRole("heading",{name:"Dieser Rechner",exact:true,level:1}).waitFor();
    await page.locator("#bereich-rechner").getByText("Stand der Sperren",{exact:true}).waitFor();
    await page.locator("#bereich-rechner").getByText("Der Filter läuft nicht.",{exact:false}).waitFor();
    assert.equal(await page.title(),"Dieser Rechner · Geräte · Riegel");
    assert.equal(await nav(width).locator('a[aria-current="page"]').getAttribute("href"),"#/geraete");
    assert(await licht.isVisible(),"Die Pille steht auf jeder Seite");
    await page.locator("a.zurueck").click();
    await page.waitForURL(u=>u.hash==="#/geraete");
    await page.getByRole("heading",{name:"Geräte",exact:true,level:1}).waitFor();
    const meine=page.locator("#geraete-meine");
    await meine.getByText("Noch kein Gerät",{exact:true}).waitFor();
    assert.equal(await meine.getByRole("link",{name:"Zugang einrichten"}).getAttribute("href"),"#/geraete/zugang");
    const rechner=page.locator("#geraete-rechner"), netz=page.locator("#geraete-heimnetz"), zugang=page.locator("#geraete-zugang");
    await rechner.locator(".pille").getByText("Aus",{exact:true}).waitFor();
    await netz.locator(".pille").getByText("Aus",{exact:true}).waitFor();
    await zugang.locator(".pille").getByText("Aus",{exact:true}).waitFor();
    assert.equal(await rechner.getAttribute("href"),"#/geraete/rechner");
    assert.equal(await netz.getAttribute("href"),"#/geraete/heimnetz");
    assert.equal(await zugang.getAttribute("href"),"#/geraete/zugang");
    await pruefeMitte("Geräte "+width);
    assert(!(await zuBreit()),"Geräte breiter als "+width);
    assert.equal(await page.getByText("Riegel sperrt über die Namensauflösung",{exact:false}).count(),0,"Fußnote entfernt");
    // „Gerät hinzufügen“ steht oben im Seitenkopf, rechtsbündig zu den Tafeln.
    const hinzu=page.locator("#geraete-hinzufuegen");
    assert.equal(await hinzu.innerText(),"Gerät hinzufügen");
    assert.equal(await hinzu.getAttribute("href"),"#/geraete/neu");
    const kb=await hinzu.boundingBox(), tb=await page.locator("#seite .tafel").first().boundingBox();
    assert(Math.abs((kb.x+kb.width)-(tb.x+tb.width))<=1 && kb.y<tb.y,"Knopf rechtsbündig über den Tafeln bei "+width);
    await page.screenshot({path:"browser-ergebnisse/geraete-"+width+".png",fullPage:true});
    await hinzu.click();
    await page.waitForURL(u=>u.hash==="#/geraete/neu");
    const neu=page.locator("#bereich-unterwegs-neu");
    await neu.getByRole("radio",{name:"iPhone oder iPad"}).waitFor();
    await page.waitForFunction(()=>document.activeElement?.name==="doh-art"&&document.activeElement.checked);
    const nb=await neu.boundingBox();
    assert(nb.y>=0&&nb.y<850,"„Gerät hinzufügen“ ist sichtbar bei "+width+": "+nb.y);
    await page.screenshot({path:"browser-ergebnisse/geraet-hinzufuegen-"+width+".png"});
  }
  // Frühere Adressen führen auf die neuen Seiten.
  for(const [alt,neu] of [["einstellungen/schutz","geraete/rechner"],["einstellungen/rechner","geraete/rechner"],["einstellungen/heimnetz","geraete/heimnetz"],
    ["einstellungen/unterwegs","geraete/zugang"],["einstellungen/unterwegs/neu","geraete/neu"],["einstellungen/verlauf","verlauf/einstellungen"],["geraete/unterwegs","geraete"]]){
    await page.goto(base+"/#/"+alt);
    await page.waitForURL(u=>u.hash==="#/"+neu);
    await page.locator("#seitentitel").waitFor();
  }
  await page.goto(base+"/#/einstellungen");
  assert.equal(await page.getByRole("navigation",{name:"Einstellungsbereiche"}).getByRole("link",{name:"Dieser Rechner"}).count(),0);
  // Vergessener Einrichtungsschlüssel: Der neue erscheint einmal, ohne Kopieren, Datei oder Drucken,
  // gilt erst nach dem Abtippen; danach zählt ein Countdown 30 Tage herunter.
  assert.equal(await page.locator("#d-entsperren a[href='#/einstellungen/schluessel']").textContent(),"Schlüssel vergessen?");
  for(const width of [1280,320]){
    await page.setViewportSize({width,height:850});
    await page.goto(base+"/#/einstellungen/schluessel");
    if(width===320){ await page.locator("#schluessel-countdown").waitFor(); }
    else{
      await page.getByRole("button",{name:"Neuen Schlüssel anzeigen …",exact:true}).click();
      const wechsel=page.locator("#d-wechsel");
      await wechsel.getByRole("button",{name:"Schlüssel anzeigen",exact:true}).click();
      await page.waitForFunction(()=>document.getElementById("w-schluessel").textContent.trim()!=="");
      const neuerKey=(await wechsel.locator("#w-schluessel").textContent()).trim();
      assert.match(neuerKey,/^[0-9A-Z]{5}(-[0-9A-Z]{5}){4}$/);
      assert.notEqual(neuerKey,key);
      assert.equal(await wechsel.getByRole("button",{name:/Kopieren|Als Datei|Drucken/}).count(),0,"Den neuen Schlüssel gibt es nur zum Merken");
      await page.screenshot({path:"browser-ergebnisse/neuer-schluessel-"+width+".png"});
      const feld=wechsel.getByLabel("Zur Bestätigung abtippen");
      await feld.fill("AAAAA-AAAAA-AAAAA-AAAAA-AAAAA");
      await wechsel.getByRole("button",{name:"Aktivieren",exact:true}).click();
      await wechsel.getByText("Das ist nicht der neue Schlüssel. Bitte genau abtippen.",{exact:true}).waitFor();
      await feld.fill(neuerKey.replaceAll("-","").toLowerCase());
      await wechsel.getByRole("button",{name:"Aktivieren",exact:true}).click();
      await wechsel.waitFor({state:"hidden"});
    }
    const countdown=page.locator("#schluessel-countdown");
    await countdown.waitFor();
    assert.match(await countdown.textContent(),/^noch 29 Tage, 23 Stunden, 5\d Minuten$/);
    await page.getByText(/^ab \d{1,2}\.\d{1,2}\.\d{4}, \d{2}:\d{2} Uhr$/).waitFor();
    assert.equal(await page.getByRole("button",{name:"Neuen Schlüssel anzeigen …"}).count(),0);
    assert.equal(await zuBreit(),false,"Schlüsselseite zu breit bei "+width);
    await page.screenshot({path:"browser-ergebnisse/schluessel-countdown-"+width+".png"});
  }
  await page.setViewportSize({width:1280,height:850});
  // Pausieren mit einem Klick, auf jeder Seite. Der DNS-Filter ist hier aus, die Prüfung meldet ihn als laufend.
  await page.route("**/api/status",async(route)=>{
    const echt=await route.fetch();
    const j=await echt.json();
    await route.fulfill({response:echt,json:{...j,dns:{...j.dns,aktiv:true}}});
  });
  for(const width of [1280,320]){
    await page.setViewportSize({width,height:850});
    await page.goto(base+"/#/einstellungen");
    await page.waitForFunction(()=>document.getElementById("schutzlicht")?.dataset.art==="aktiv");
    assert.match(await licht.getAttribute("title"),/^Die Sperren wirken\./);
    assert.equal(await licht.locator(".licht-text").textContent(),"Schutz aktiv");
    await kopfaktion.getByRole("button",{name:"Pausieren",exact:true}).click();
    const pauseDialog=page.getByRole("dialog",{name:"Sperren pausieren"});
    await pauseDialog.getByRole("button",{name:"15 Minuten",exact:true}).waitFor();
    // Die Sperrliste ist zu: Das Fenster fragt nach dem Passwort.
    const pausePasswort=pauseDialog.getByLabel("Passwort",{exact:true});
    if(width===1280){
      await pauseDialog.getByRole("button",{name:"15 Minuten",exact:true}).click();
      await pauseDialog.getByText("Bitte dein Passwort eingeben.").waitFor();
      await pausePasswort.fill("falsches-passwort-123");
      await pauseDialog.getByRole("button",{name:"15 Minuten",exact:true}).click();
      await pauseDialog.getByText("Das aktuelle Passwort ist falsch.").waitFor();
      await page.waitForTimeout(1100);
    }
    await pausePasswort.fill("local-test-password-2026!");
    if(width===320)await page.screenshot({path:"browser-ergebnisse/pause-320.png"});
    await pauseDialog.getByRole("button",{name:"15 Minuten",exact:true}).click();
    await licht.getByText(/^Pausiert bis /).waitFor();
    assert.equal(await licht.getAttribute("data-art"),"pausiert");
    assert.match(await licht.getAttribute("title"),/Erweiterte Sperren wirken weiter\./);
    assert(!(await zuBreit()),"Pause breiter als "+width);
    await page.screenshot({path:"browser-ergebnisse/pausiert-"+width+".png"});
    await page.goto(base+"/#/geraete");
    await page.locator("#geraete-rechner .pille").getByText("Pausiert",{exact:true}).waitFor();
    await page.goto(base+"/#/geraete/rechner");
    await page.locator("#bereich-rechner").getByText(/^Normale Sperren pausieren bis /).waitFor();
    await kopfaktion.getByRole("button",{name:"Pause beenden",exact:true}).click();
    await page.waitForFunction(()=>document.getElementById("schutzlicht")?.dataset.art==="aktiv");
    await kopfaktion.getByRole("button",{name:"Pausieren",exact:true}).waitFor();
  }
  await page.unroute("**/api/status");
  for (const width of [1280, 390]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(base);
    await page.getByRole("heading", { name: "Webfilter", exact: true }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/lokal-" + width + ".png", fullPage: true });
    for (const removed of ["anwendungen", "arbeitsbereiche", "freigaben", "ereignisse", "datenverkehr"]) {
      assert.equal(await page.locator('a[href="#/' + removed + '"]').count(), 0, removed);
    }
    assert.equal(await zuBreit(), false, "horizontal overflow at " + width);
    const bereiche = nav(width);
    for (const [name, titel] of [["Einstellungen", "Einstellungen"], ["Verlauf", "Verlauf"], ["Geräte", "Geräte"], ["Webfilter", "Webfilter"]]) {
      await bereiche.getByRole("link", { name, exact: true }).click();
      await page.getByRole("heading", { name: titel, exact: true, level: 1 }).waitFor();
      assert.equal(await bereiche.locator('a[aria-current="page"]').innerText(), name);
    }
    await page.goto(base + "/#/geraete/heimnetz");
    await page.getByRole("heading", { name: "Heimnetz", exact: true, level: 1 }).waitFor();
    await page.getByText("Heimnetz-Sperren einschalten").waitFor();
    await page.locator("#bereich-heimnetz").getByText("Aus", { exact: true }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/lokal-heimnetz-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow in Heimnetz at " + width);
    await page.goto(base + "/#/geraete/zugang");
    await page.getByRole("heading", { name: "Zugang von unterwegs", exact: true, level: 1 }).waitFor();
    for (const titel of ["Dein Anschluss", "Zugang"]) await page.getByRole("heading", { name: titel, exact: true }).waitFor();
    assert.equal(await page.getByText("WireGuard", { exact: false }).count(), 0, "WireGuard wird noch erwähnt");
    const zugangKarte = page.locator("#bereich-unterwegs-zugang");
    assert.equal(await zugangKarte.getByRole("checkbox", { name: "Zugang einschalten" }).isChecked(), false);
    assert.equal(await zugangKarte.getByLabel("Port im Router").inputValue(), "443");
    await pruefeKnopfzeilen("Zugang " + width);
    await page.screenshot({ path: "browser-ergebnisse/lokal-zugang-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow in Zugang at " + width);
    await page.goto(base + "/#/geraete/neu");
    const neuKarte = page.locator("#bereich-unterwegs-neu");
    await page.getByText("Erst den Zugang von unterwegs einschalten.", { exact: true }).waitFor();
    assert(await neuKarte.getByRole("button", { name: "Hinzufügen", exact: true }).isDisabled());
    assert.equal(await neuKarte.getByRole("radio", { name: "iPhone oder iPad" }).isChecked(), true);
    assert.equal(await neuKarte.getByRole("radio").count(), 6, "sechs Gerätearten");
    for (const art of ["Android-Smartphone", "Android-Tablet"]) await neuKarte.getByRole("radio", { name: art }).waitFor({ state: "attached" });
    await pruefeKnopfzeilen("Gerät hinzufügen " + width);
    assert.equal(await zuBreit(), false, "horizontal overflow in Gerät hinzufügen at " + width);
  }
  // Einstellungen: eine gruppierte Liste, jede Unterseite mit „‹ Einstellungen“ zurück.
  for (const width of [1280, 320]) {
    await page.setViewportSize({ width, height: 900 });
    await page.goto(base + "/#/einstellungen");
    const bereiche = page.getByRole("navigation", { name: "Einstellungsbereiche" });
    await page.getByRole("heading", { name: "Einstellungen", exact: true }).waitFor();
    assert.deepEqual(await bereiche.locator(".gruppe-titel").allTextContents(), ["Sicherheit", "Geräte und Verlauf", "Info", "Rechtliches"]);
    assert.equal(await bereiche.getByRole("link", { name: /^Verlauf/ }).getAttribute("href"), "#/verlauf/einstellungen");
    assert.equal(await bereiche.getByRole("link", { name: /^Zugang von unterwegs/ }).getAttribute("href"), "#/geraete/zugang");
    await page.getByText(/^Riegel \d+\.\d+\.\d+/).waitFor();
    if (width === 320) await page.screenshot({ path: "browser-ergebnisse/lokal-einstellungen-320.png", fullPage: true });
    for (const [titel, ziel, satz] of [
      ["Sicherung und Umzug", "sicherung", "Sicherung übernehmen"],
      ["Aktualisieren", "aktualisieren", "Von selbst sucht es nie"],
      ["Datenschutz", "datenschutz", "Was auf diesem Rechner gespeichert wird"],
      ["Nutzungsbedingungen", "nutzungsbedingungen", "Gewährleistung und Haftung"],
      ["Hinweise", "hinweise", "Was Riegel nicht kann"],
      ["Lizenzen", "lizenzen", "github.com/miekg/dns"],
      ["Über Riegel", "ueber", "Commit"],
    ]) {
      await page.goto(base + "/#/einstellungen");
      await bereiche.getByRole("link", { name: new RegExp("^" + titel) }).click();
      await page.waitForURL((u) => u.hash === "#/einstellungen/" + ziel);
      await page.getByRole("heading", { name: titel, exact: true, level: 1 }).waitFor();
      await page.getByText(satz, { exact: false }).first().waitFor();
      assert.equal(await zuBreit(), false, titel + " zu breit bei " + width);
      await page.locator("a.zurueck").click();
      await bereiche.waitFor();
    }
    await page.goto(base + "/#/einstellungen/datenschutz");
    await page.screenshot({ path: "browser-ergebnisse/lokal-datenschutz-" + width + ".png", fullPage: true });
  }
  // Eingeschalteter Zugang mit iPhone, Linux-Laptop, Windows-PC, Chromebook und Android-Tablet: nachgestellte Antworten, denn Zertifikat
  // und Router gibt es im Test nicht.
  const zeit = new Date().toISOString();
  const fakeDoH = { aktiv: true, port: 8853, port_aussen: 443, endpunkt: "sainfra-test.duckdns.org",
    duckdns: { name: "sainfra-test", token_gesetzt: true },
    status: { aktiv: true, port: 8853, anfragen: 12, gueltig_bis: "2027-03-04T00:00:00Z", zertifikat_name: "sainfra-test.duckdns.org",
      zertifikat: { ergebnis: "Zertifikat erhalten." }, kontakt: zeit, kontakt_weg: "internet", android: false },
    geraete: [
      { id: "i1", name: "iPhone", art: "ios", erstellt: zeit, gesehen: zeit, anfragen: 383, weg: "internet", profil_geladen: zeit },
      { id: "l1", name: "Laptop Sohn", art: "linux", erstellt: zeit },
      { id: "w1", name: "PC Tochter", art: "windows", erstellt: zeit, profil_geladen: zeit },
      { id: "c1", name: "Chromebook Küche", art: "chromebook", erstellt: zeit, gesehen: zeit, anfragen: 7, weg: "heimnetz" },
      { id: "a1", name: "Tablet Wohnzimmer", art: "android-tablet", erstellt: zeit, gesehen: zeit, anfragen: 21, weg: "internet" },
    ], port_dot: 853 };
  const fakeBefehl = { adresse: "https://sainfra-test.duckdns.org/linux/abcdefghjk", bis: zeit,
    befehl: "curl -fsSL https://sainfra-test.duckdns.org/linux/abcdefghjk | sudo sh",
    befehl_wget: "wget -qO- https://sainfra-test.duckdns.org/linux/abcdefghjk | sudo sh", entfernen: "sudo riegel-browser-entfernen" };
  await page.route("**/api/doh", (r) => r.fulfill({ json: fakeDoH }));
  await page.route("**/api/doh/geraete/l1/linux", (r) => r.fulfill({ json: fakeBefehl }));
  const fakeWindows = { adresse: "https://sainfra-test.duckdns.org/windows/mnpqrstuvw", bis: zeit,
    befehl: "[Net.ServicePointManager]::SecurityProtocol='Tls12'; irm https://sainfra-test.duckdns.org/windows/mnpqrstuvw | iex",
    app: "Riegel für Browser", entfernen: 'powershell -NoProfile -ExecutionPolicy Bypass -File "$env:ProgramFiles\\Riegel Browser\\entfernen.ps1"' };
  await page.route("**/api/doh/geraete/w1/windows", (r) => r.fulfill({ json: fakeWindows }));
  const fakeLink = { adresse: "https://sainfra-test.duckdns.org/c/pqrstuvwxy", bis: zeit };
  await page.route("**/api/doh/geraete/c1/chromebook", (r) => r.fulfill({ json: fakeLink }));
  const fakeAndroid = { dot_name: "k7q4m2xd9p.sainfra-test.duckdns.org", adresse: "https://sainfra-test.duckdns.org/a/qrstuvwxyz", bis: zeit,
    bild: "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==",
    bereit: false, port: 8853, port_dot: 853 };
  await page.route("**/api/doh/geraete/a1/android", (r) => r.fulfill({ json: fakeAndroid }));
  for (const width of [1280, 320]) {
    await page.setViewportSize({ width, height: 900 });
    // Seite „Geräte“: die eigenen Geräte als Liste, jede Zeile führt zum Gerät.
    await page.goto(base + "/#/geraete");
    await page.reload(); // gleiche Adresse: neu laden, damit die nachgestellten Antworten gelten
    const liste = page.getByRole("list", { name: "Eingerichtete Geräte" });
    await liste.waitFor();
    assert.equal(await liste.locator("li").count(), 5);
    const iphoneZeile = liste.locator("li", { hasText: "iPhone" }).first();
    await iphoneZeile.getByText("iPhone oder iPad · unterwegs · 383 Anfragen", { exact: true }).waitFor();
    await iphoneZeile.locator(".pille").getByText(/^Zuletzt /).waitFor();
    assert.equal(await iphoneZeile.locator(".symbol-kachel").count(), 1, "Gerätesymbol fehlt");
    await liste.locator("li", { hasText: "Laptop Sohn" }).getByText("Noch keine Anfrage", { exact: true }).waitFor();
    await liste.locator("li", { hasText: "PC Tochter" }).getByText("Windows-PC", { exact: true }).waitFor();
    await liste.locator("li", { hasText: "Chromebook Küche" }).getByText("Chromebook · zu Hause · 7 Anfragen", { exact: true }).waitFor();
    await liste.locator("li", { hasText: "Tablet Wohnzimmer" }).getByText("Android-Tablet · unterwegs · 21 Anfragen", { exact: true }).waitFor();
    await page.locator("#geraete-zugang .pille").getByText("Läuft", { exact: true }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/geraete-liste-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "Geräteliste zu breit bei " + width);
    // iPhone: QR-Code oder Datei.
    await iphoneZeile.getByRole("link").click();
    await page.waitForURL((u) => u.hash === "#/geraete/i1");
    await page.getByRole("heading", { name: "iPhone", exact: true, level: 1 }).waitFor();
    assert.equal(await page.title(), "iPhone · Geräte · Riegel");
    const einrichten = page.locator("#bereich-unterwegs-doh");
    await einrichten.getByRole("button", { name: "QR-Code zeigen" }).waitFor();
    assert.equal(await einrichten.getByRole("link", { name: "Als Datei" }).getAttribute("href"), "/api/doh/geraete/i1/profil");
    await page.locator("#bereich-geraet-zustand").getByText("383 seit dem Start", { exact: true }).waitFor();
    // Linux-Laptop: Befehl statt QR-Code.
    await page.goto(base + "/#/geraete/l1");
    await page.getByRole("heading", { name: "Laptop Sohn", exact: true, level: 1 }).waitFor();
    assert.equal(await einrichten.getByRole("button", { name: "QR-Code zeigen" }).count(), 0);
    assert.equal(await einrichten.getByRole("link", { name: "Als Datei" }).count(), 0);
    await einrichten.getByRole("button", { name: "Befehl zeigen", exact: true }).click();
    assert.equal(await einrichten.locator(".befehl").innerText(), fakeBefehl.befehl);
    await einrichten.getByText(fakeBefehl.befehl_wget, { exact: false }).waitFor();
    await einrichten.getByText("das „~“ vor Enter löschen", { exact: false }).waitFor();
    await einrichten.getByText("Zurücknehmen: sudo riegel-browser-entfernen", { exact: false }).waitFor();
    await einrichten.getByRole("button", { name: "Befehl kopieren" }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/lokal-linux-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow with Linux command at " + width);
    // Windows-PC: Befehl für eine PowerShell als Administrator, Zurücknehmen über Einstellungen › Apps.
    await page.goto(base + "/#/geraete/w1");
    await page.getByRole("heading", { name: "PC Tochter", exact: true, level: 1 }).waitFor();
    await page.locator("#bereich-geraet-zustand").getByText(/^Geladen /).waitFor();
    await einrichten.getByRole("button", { name: "Befehl zeigen", exact: true }).click();
    await einrichten.getByText("„Terminal (Administrator)“", { exact: false }).waitFor();
    assert.equal(await einrichten.locator(".befehl").innerText(), fakeWindows.befehl);
    await einrichten.getByText("Einstellungen › Apps › „Riegel für Browser“ deinstallieren", { exact: false }).waitFor();
    assert.equal(await einrichten.getByText("sh~", { exact: false }).count(), 0);
    await page.screenshot({ path: "browser-ergebnisse/lokal-windows-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow with Windows command at " + width);
    // Chromebook: ein kurzer Link zum Abtippen statt Befehl oder QR-Code.
    await page.goto(base + "/#/geraete/c1");
    await page.getByRole("heading", { name: "Chromebook Küche", exact: true, level: 1 }).waitFor();
    assert.equal(await einrichten.getByRole("button", { name: "Befehl zeigen", exact: true }).count(), 0);
    await einrichten.getByRole("button", { name: "Link zeigen", exact: true }).click();
    await einrichten.getByText("Am Chromebook „Chromebook Küche“ in Chrome eingeben:", { exact: true }).waitFor();
    assert.equal(await einrichten.locator(".befehl").innerText(), fakeLink.adresse);
    await einrichten.getByRole("button", { name: "Link kopieren" }).waitFor();
    await einrichten.getByText("Zurücknehmen: „Sicheres DNS verwenden“ ausschalten.", { exact: true }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/lokal-chromebook-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow with Chromebook link at " + width);
    // Android: QR-Code zur Seite mit dem Namen für „Privates DNS“, dazu der Name zum Eintragen.
    await page.goto(base + "/#/geraete/a1");
    await page.getByRole("heading", { name: "Tablet Wohnzimmer", exact: true, level: 1 }).waitFor();
    assert.equal(await einrichten.getByRole("link", { name: "Als Datei" }).count(), 0);
    await einrichten.getByRole("button", { name: "QR-Code zeigen" }).click();
    await einrichten.getByRole("img", { name: "QR-Code für „Tablet Wohnzimmer“" }).waitFor();
    assert.equal(await einrichten.locator(".befehl").innerText(), fakeAndroid.dot_name);
    await einrichten.getByRole("button", { name: "Namen kopieren" }).waitFor();
    await einrichten.getByText("Riegel holt gerade das Zertifikat für Android.", { exact: false }).waitFor();
    await einrichten.getByText("außen TCP-Port 853, innen 8853", { exact: false }).waitFor();
    await einrichten.getByText("Zurücknehmen: „Privates DNS“ auf „Automatisch“ stellen.", { exact: true }).waitFor();
    await page.screenshot({ path: "browser-ergebnisse/lokal-android-" + width + ".png", fullPage: true });
    assert.equal(await zuBreit(), false, "horizontal overflow with Android at " + width);
    await page.goto(base + "/#/geraete/zugang");
    await page.locator("#bereich-unterwegs-zugang").getByText("Wird für Android erweitert …", { exact: true }).waitFor();
    // Gerät hinzufügen: Art als Kachel, der Name folgt der Art.
    await page.goto(base + "/#/geraete/neu");
    const neuKarte = page.locator("#bereich-unterwegs-neu");
    for (const [art, name] of [["Linux-Laptop", "Linux-Laptop"], ["Windows-PC", "Windows-PC"], ["Chromebook", "Chromebook"],
      ["Android-Smartphone", "Smartphone"], ["Android-Tablet", "Tablet"]]) {
      await neuKarte.getByRole("radio", { name: art }).check();
      assert.equal(await neuKarte.getByLabel("Gerätename").inputValue(), name);
    }
    assert.equal(await neuKarte.getByRole("button", { name: "Hinzufügen", exact: true }).isDisabled(), false);
    await pruefeKnopfzeilen("Gerät hinzufügen " + width);
    await page.screenshot({ path: "browser-ergebnisse/lokal-geraet-neu-" + width + ".png", fullPage: true });
  }
  await page.unrouteAll();
  assert.deepEqual(errors, []);
} finally {
  await browser?.close();
  await client.dispose();
  child.kill();
  await new Promise(resolve => { if (child.exitCode !== null) resolve(); else child.once("exit", resolve); });
  await rm(data, { recursive: true, force: true });
}
