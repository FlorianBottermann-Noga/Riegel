import { capabilities, verify, compile, effective, matches } from "./policy.mjs";

let running = false;
let current;
let currentEnvelope;
let lastError = "";
const native = msg => chrome.runtime.sendNativeMessage("de.slowautomatics.infrastructure", msg);
const badge = async error => {
  lastError = error;
  await chrome.action.setBadgeText({ text: error ? "!" : "" });
  await chrome.action.setBadgeBackgroundColor({ color: error ? "#b45309" : "#166534" });
};

async function install(p, envelope) {
  const rules = compile(p);
  for (const rule of rules) {
    const check = await chrome.declarativeNetRequest.isRegexSupported({ regex: rule.condition.regexFilter, isCaseSensitive: true });
    if (!check.isSupported) throw new Error("Browser kann eine URL-Regel nicht darstellen: " + check.reason);
  }
  const old = await chrome.declarativeNetRequest.getDynamicRules();
  if (JSON.stringify(old) !== JSON.stringify(rules)) {
    await chrome.declarativeNetRequest.updateDynamicRules({ removeRuleIds: old.map(x => x.id), addRules: rules });
  }
  const applied = await chrome.declarativeNetRequest.getDynamicRules();
  if (applied.length !== rules.length || rules.some(r => !applied.some(a => a.id === r.id && a.condition.regexFilter === r.condition.regexFilter))) {
    throw new Error("Browser hat den Regelstand nicht bestätigt.");
  }
  await chrome.storage.local.set({ envelope, device: p.geraet_id, key: envelope.zentrale, stand: p.stand });
  current = p;
  currentEnvelope = envelope;
  for (const tab of await chrome.tabs.query({})) {
    if (tab.id && tab.url && effective(p).some(r => matches(r, tab.url))) {
      await chrome.tabs.update(tab.id, { url: chrome.runtime.getURL("blocked.html") }).catch(() => {});
    }
  }
}

async function restore() {
  const saved = await chrome.storage.local.get(["envelope", "device", "key", "stand"]);
  if (saved.envelope) {
    const p = await verify(saved.envelope, saved.key, saved.device, saved.stand);
    await install(p, saved.envelope);
  }
  return saved;
}

export async function sync() {
  if (running) return;
  running = true;
  try {
    const saved = await restore();
    const reply = await native({ aktion: "policy" });
    if (!reply.policy) throw new Error(reply.fehler || "Noch keine gültige Kopplung.");
    const key = saved.key || reply.policy.zentrale;
    const device = saved.device || reply.geraet_id;
    const p = await verify(reply.policy, key, device, saved.stand || 0);
    await install(p, reply.policy);
    if (reply.veraltet) throw new Error(reply.fehler || "Zentrale nicht erreichbar; letzter geprüfter Stand bleibt aktiv.");
    const ack = await native({ aktion: "status", status: { stand: p.stand, hash: reply.policy.hash, faehigkeiten: capabilities, fehler: "" } });
    if (!ack.ok) throw new Error(ack.fehler || "Bestätigung konnte nicht übertragen werden.");
    await badge("");
    await chrome.storage.local.set({ lastSuccess: new Date().toISOString(), error: "" });
  } catch (e) {
    const error = String(e.message || e).slice(0, 280);
    await badge(error);
    await chrome.storage.local.set({ error });
    await native({ aktion: "status", status: { stand: current?.stand || 0, hash: currentEnvelope?.hash || "", faehigkeiten: capabilities, fehler: error } }).catch(() => {});
  } finally { running = false; }
}

function checkNavigation(details) {
  if (details.frameId !== 0 || !current) return;
  if (effective(current).some(r => matches(r, details.url))) {
    chrome.tabs.update(details.tabId, { url: chrome.runtime.getURL("blocked.html") }).catch(() => {});
  }
}
chrome.webNavigation.onHistoryStateUpdated.addListener(checkNavigation);
chrome.webNavigation.onCommitted.addListener(checkNavigation);
chrome.runtime.onStartup.addListener(sync);
chrome.runtime.onInstalled.addListener(sync);
chrome.alarms.onAlarm.addListener(alarm => { if (alarm.name === "sainfra-sync") sync(); });
chrome.runtime.onMessage.addListener((msg, _sender, reply) => {
  if (msg?.action === "sync") { sync().then(() => reply({ error: lastError, stand: current?.stand || 0 })); return true; }
});
chrome.alarms.create("sainfra-sync", { periodInMinutes: 0.5 });
sync();
