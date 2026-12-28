import { chromium, request } from "playwright";
import assert from "node:assert/strict";
import { spawn } from "node:child_process";
import { mkdtemp, rm, mkdir } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";

const data=await mkdtemp(path.join(tmpdir(),"sainfra-direkt-")),base="http://127.0.0.1:18056";
const child=spawn(path.resolve("sainfra-ci.exe"),["lokal","--daten",data,"--web","127.0.0.1:18056"],{stdio:["ignore","pipe","pipe"]});
const api=await request.newContext({baseURL:base,extraHTTPHeaders:{"X-SAInfra":"1"}});
let browser,logs="";child.stderr.on("data",b=>logs+=b);
try {
  for(let i=0;i<100;i++) { try {if((await api.get("/api/start")).ok())break;}catch{} await new Promise(r=>setTimeout(r,100)); }
  assert((await api.get("/api/start")).ok(),logs);
  browser=await chromium.launch();const context=await browser.newContext({viewport:{width:720,height:700}}),page=await context.newPage();
  const errors=[];page.on("pageerror",e=>errors.push(e.message));
  await page.goto(base+"/?desktop=1#/webfilter");
  // A first installation may still need to save its recovery key, but no account login.
  await page.waitForFunction(()=>document.querySelector("#e-schluessel, .sidebar")&&!document.querySelector('input[autocomplete=username]'));
  const direct=await (await context.request.get(base+"/api/start")).json();
  assert.equal(direct.angemeldet,true);assert.equal(direct.passwort_festgelegt,false);
  const setup=await (await context.request.get(base+"/api/einrichtung")).json();
  assert((await context.request.post(base+"/api/einrichtung",{headers:{"X-SAInfra":"1"},data:{schluessel:setup.schluessel}})).ok());
  await page.reload();await page.getByRole("heading",{name:"Webfilter",exact:true}).waitFor();
  const input=page.getByRole("textbox",{name:"Website oder Link"});await input.fill("direct-start.example.org");
  await page.getByRole("button",{name:"Website sperren",exact:true}).click();
  await page.waitForFunction(()=>document.querySelector('input[aria-label="Website oder Link"]').value==="");
  assert.equal(await page.locator(".regel-zeile").count(),0);
  await page.getByRole("link",{name:"Passwort festlegen",exact:true}).click();
  await page.getByRole("heading",{name:"Passwort",exact:true}).waitFor();
  const first="first-private-password-2026!",next="next-private-password-2026!";
  await page.getByLabel("Neues Passwort",{exact:true}).fill(first);await page.getByLabel("Wiederholen",{exact:true}).fill(first);
  await page.getByRole("button",{name:"Passwort festlegen",exact:true}).click();await page.getByLabel("Bisheriges Passwort",{exact:true}).waitFor();
  await page.getByLabel("Bisheriges Passwort",{exact:true}).fill(first);await page.getByLabel("Neues Passwort",{exact:true}).fill(next);
  await page.getByLabel("Wiederholen",{exact:true}).fill(next);await page.getByRole("button",{name:"Passwort ändern",exact:true}).click();
  await page.waitForFunction(()=>document.querySelector("#listen-alt")?.value===""&&document.querySelector("#listen-neu")?.value==="");
  await page.goto(base+"/?desktop=1#/webfilter");await input.waitFor();
  await page.getByLabel("Passwort",{exact:true}).fill(next);await page.getByRole("button",{name:"Liste anzeigen",exact:true}).click();
  await page.locator(".regel-zeile").filter({hasText:"direct-start.example.org"}).waitFor();
  await page.getByRole("button",{name:"Liste ausblenden",exact:true}).click();
  assert.equal(await page.locator(".regel-zeile").count(),0);
  await context.clearCookies();await page.reload();await input.waitFor();
  assert.equal(await page.locator('input[autocomplete="username"]').count(),0);
  assert.equal(await page.locator(".regel-zeile").count(),0);
  assert.equal((await(await context.request.get(base+"/api/start")).json()).angemeldet,true);
  await mkdir("browser-ergebnisse",{recursive:true});await page.screenshot({path:"browser-ergebnisse/lokaler-direkteinstieg.png",fullPage:true});
  assert.deepEqual(errors,[]);
} finally {
  if(browser)await browser.close();await api.dispose();child.kill();if(child.exitCode===null)await new Promise(r=>child.once("exit",r));await rm(data,{recursive:true,force:true});
}
