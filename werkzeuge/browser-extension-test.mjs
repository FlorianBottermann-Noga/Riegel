import { chromium, request } from "playwright";
import assert from "node:assert/strict";
import { spawn, execFileSync } from "node:child_process";
import { mkdtemp, rm, mkdir, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { createServer } from "node:http";
import path from "node:path";
import { matches, compile } from "../browser/policy.mjs";

const temp = await mkdtemp(path.join(tmpdir(), "sainfra-extension-"));
const home = path.join(temp, "home");
await mkdir(home);
const env = { ...process.env, HOME: home, XDG_CONFIG_HOME: path.join(home, ".config"), CI: "true" };
const base = "http://127.0.0.1:18853";
const site = "http://example.test:18854";
const child = spawn(path.resolve("sainfra-ci.exe"), ["lokal", "--daten", path.join(temp, "data"), "--web", "127.0.0.1:18853", "--dns", "aus"], { env, stdio: ["ignore", "pipe", "pipe"] });
let logs = "";
child.stderr.on("data", x => { logs += x; });
const server = createServer((req, res) => {
  if (req.url === "/redirect") { res.writeHead(302, { Location: "/blocked" }); res.end(); return; }
  res.setHeader("Content-Type", "text/html");
  res.end("<!doctype html><title>Allowed test page</title><h1>Allowed</h1>");
});
await new Promise(resolve => server.listen(18854, "127.0.0.1", resolve));
let api = await request.newContext({ baseURL: base, extraHTTPHeaders: { "X-SAInfra": "1" } });
let context;
async function post(url, data) {
  const r = await api.post(url, { data });
  assert(r.ok(), url + ": " + await r.text());
  return r.json();
}
async function until(fn, message, attempts = 120) {
  for (let i = 0; i < attempts; i++) {
    if (await fn()) return;
    await new Promise(resolve => setTimeout(resolve, 100));
  }
  throw new Error(message);
}
try {
  await until(async () => { try { return (await api.get("/api/bereit")).ok(); } catch { return false; } }, logs);
  await post("/api/lokal/sitzung", {});
  await post("/api/konto/passwort", { neu: "test-password-123456" });
  const setup = await (await api.get("/api/einrichtung")).json();
  await post("/api/einrichtung", { schluessel: setup.schluessel });
  const view = await post("/api/filteransicht/oeffnen", { passwort: "test-password-123456" });
  const unlocked = await request.newContext({ baseURL: base, storageState: await api.storageState(),
    extraHTTPHeaders: { "X-SAInfra": "1", "X-SAInfra-Ansicht": view.token } });
  await api.dispose();
  api = unlocked;
  const pairing = await post("/api/v2/browser/koppeln", { name: "Chromium CI" });
  const config = path.join(temp, "pairing.json");
  await writeFile(config, JSON.stringify(pairing), { mode: 0o600 });
  execFileSync(path.resolve("sainfra-ci.exe"), ["browser-installieren", "--konfig", config], { env, stdio: "pipe" });
  const extension = path.resolve("browser");
  context = await chromium.launchPersistentContext(path.join(home, ".config", "google-chrome-for-testing"), {
    channel: "chromium", headless: true, env,
    args: ["--no-proxy-server", "--host-resolver-rules=MAP *.example.test 127.0.0.1, MAP example.test 127.0.0.1",
      "--disable-extensions-except=" + extension, "--load-extension=" + extension]
  });
  const worker = context.serviceWorkers()[0] || await context.waitForEvent("serviceworker");
  assert(worker.url().includes("hogpdpppnnlehpjcflbihopbjdhdnghj"));
  const popup = await context.newPage();
  await popup.goto("chrome-extension://hogpdpppnnlehpjcflbihopbjdhdnghj/popup.html");
  const sync = () => popup.evaluate(() => chrome.runtime.sendMessage({ action: "sync" }));
  await until(async () => {
    const data = await (await api.get("/api/v2/browser")).json();
    return data.geraete[0]?.angewandt;
  }, "Initial native acknowledgement missing: " + await worker.evaluate(() => chrome.storage.local.get(null)));
  const target = { ziel_typ: "url", wert: site + "/blocked", subdomains: false, pfad_modus: "unterpfade", query_modus: "exakt" };
  const preview = await post("/api/v2/ziele/pruefen", target);
  const created = await post("/api/v2/regeln", { ...preview.ziel, erwarteter_stand: preview.stand, vorschau_hash: preview.vorschau_hash, schutz: "normal", aktiv: true });
  await sync();
  await until(async () => {
    const applied = (await (await api.get("/api/v2/browser")).json()).geraete[0].angewandt;
    // Startup may still be syncing the earlier revision. Request the explicit refresh again
    // once that operation has completed; the new signed policy still has to be acknowledged.
    if (!applied) await sync();
    return applied;
  }, "New policy not acknowledged");
  const rules = await worker.evaluate(() => chrome.declarativeNetRequest.getDynamicRules());
  assert.equal(rules.length, 1);
  const atomic = await worker.evaluate(async () => {
    const before = await chrome.declarativeNetRequest.getDynamicRules();
    try {
      await chrome.declarativeNetRequest.updateDynamicRules({ removeRuleIds: before.map(x => x.id),
        addRules: [{ id: 999, action: { type: "block" }, condition: { regexFilter: "[" } }] });
      return false;
    } catch {
      return JSON.stringify(before) === JSON.stringify(await chrome.declarativeNetRequest.getDynamicRules());
    }
  });
  assert(atomic, "invalid DNR batch changed the previous rules");
  const page = await context.newPage();
  await page.goto(site + "/allowed");
  assert.equal(await page.title(), "Allowed test page");
  for (const suffix of ["/blocked", "/blocked/child", "/redirect"]) {
    const blockedPage = await context.newPage();
    let denied = false;
    try { await blockedPage.goto(site + suffix); } catch (e) { denied = /BLOCKED_BY_CLIENT|ERR_ABORTED/.test(e.message); }
    assert(denied || blockedPage.url().includes("/blocked.html"), "URL not blocked: " + suffix);
    await blockedPage.close();
  }
  await page.goto(site + "/blocked?q=1"); // Query is exact, so this is a different URL.
  assert.equal(await page.title(), "Allowed test page");
  await page.goto(site + "/blocking");
  assert.equal(await page.title(), "Allowed test page");
  await page.goto(site + "/allowed");
  const fetchBlocked = await page.evaluate(async url => { try { await fetch(url); return false; } catch { return true; } }, site + "/blocked");
  assert(fetchBlocked, "subresource not blocked");
  const frameFailure = page.waitForEvent("requestfailed", r => r.url() === site + "/blocked" && r.isNavigationRequest());
  await page.evaluate(url => { const frame = document.createElement("iframe"); frame.src = url; document.body.append(frame); }, site + "/blocked");
  await frameFailure;
  assert.equal(await page.title(), "Allowed test page");
  const uncovered = await chromium.launch();
  try {
    const other = await uncovered.newPage();
    await other.goto("http://127.0.0.1:18854/blocked");
    assert.equal(await other.title(), "Allowed test page", "DNS-only or other profiles should not claim URL coverage");
  } finally { await uncovered.close(); }
  await page.evaluate(() => history.pushState({}, "", "/blocked"));
  await page.waitForURL("**/blocked.html");
  // Signed payload, key pinning, device binding and rollback all stay enforced in browser code.
  const saved = await worker.evaluate(() => chrome.storage.local.get(null));
  const tamperResult = await popup.evaluate(async saved => {
    const m = await import(chrome.runtime.getURL("policy.mjs"));
    const failures = [];
    for (const [envelope, key, device, stand] of [
      [{ ...saved.envelope, hash: "0".repeat(64) }, saved.key, saved.device, saved.stand],
      [saved.envelope, saved.key, "wrong", saved.stand],
      [saved.envelope, saved.key, saved.device, saved.stand + 1]
    ]) {
      try { await m.verify(envelope, key, device, stand); failures.push(false); } catch { failures.push(true); }
    }
    return failures;
  }, saved);
  assert.deepEqual(tamperResult, [true, true, true]);
  const r = { wert: "https://example.org/shop?a=1&b=2", pfad_modus: "unterpfade", subdomains: true, aktiv: true, schutz: "normal", ausnahmen: [] };
  assert(matches(r, "https://a.example.org/shop/child?a=1&b=2"));
  assert(!matches(r, "https://a.example.org/shopping?a=1&b=2"));
  assert(!matches(r, "https://a.example.org/shop?b=2&a=1"));
  assert(!matches(r, "https://evil-example.org/shop?a=1&b=2"));
  r.ausnahmen = [{ ziel_typ: "domain", wert: "a.example.org", subdomains: true }];
  assert(!matches(r, "https://a.example.org/shop?a=1&b=2"));
  const p = { regeln: [r, { ...r, schutz: "key" }], pause_bis: new Date(Date.now()+60000).toISOString(), key_pause_bis: "0001-01-01T00:00:00Z" };
  assert.equal(compile(p).length, 1);
  assert.equal(compile(p, Date.now()+120000).length, 2);
  // Lose the central server: last signed policy must remain in the real browser.
  child.kill();
  await new Promise(resolve => child.once("exit", resolve));
  await sync();
  const retained = await worker.evaluate(() => chrome.declarativeNetRequest.getDynamicRules());
  assert.equal(retained.length, 1, "offline synchronization erased rules");
  const offlineStatus = await worker.evaluate(() => chrome.storage.local.get("error"));
  assert(offlineStatus.error);
  await context.close();
  context = null;
  console.log("Extension: actual native pairing, Ed25519, atomic DNR, paths, exact queries, redirects, subresources, SPA and offline retention passed.");
} catch (error) {
  if (context) {
    for (const worker of context.serviceWorkers()) {
      console.error("Extension diagnostics:", await worker.evaluate(() => chrome.storage.local.get(["error", "stand", "lastSuccess"])).catch(String));
    }
  }
  console.error(logs);
  throw error;
} finally {
  if (context) await context.close();
  await api.dispose();
  if (child.exitCode === null && child.signalCode === null) {
    child.kill(); await new Promise(resolve => child.once("exit", resolve));
  }
  await new Promise(resolve => server.close(resolve));
  await rm(temp, { recursive: true, force: true });
}
