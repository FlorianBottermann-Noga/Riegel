export const capabilities = ["dnr_url_v1", "domain_exceptions_v1", "scheduled_pause", "spa_navigation"];
const bytes = value => Uint8Array.from(atob(value), c => c.charCodeAt(0));
const esc = value => value.replace(/[.*+?^\u0024{}()|[\]\\]/g, "\\$&");

export async function verify(envelope, pairedKey, device, previous = 0) {
  if (!envelope || envelope.zentrale !== pairedKey) throw new Error("Falsche Zentrale.");
  const data = bytes(envelope.inhalt);
  if (data.length > 750000) throw new Error("Policy zu groß.");
  const digest = Array.from(new Uint8Array(await crypto.subtle.digest("SHA-256", data)), b => b.toString(16).padStart(2, "0")).join("");
  const key = await crypto.subtle.importKey("raw", bytes(pairedKey), "Ed25519", false, ["verify"]);
  if (digest !== envelope.hash || !await crypto.subtle.verify("Ed25519", key, bytes(envelope.signatur), data)) throw new Error("Signatur ungültig.");
  const p = JSON.parse(new TextDecoder("utf-8", { fatal: true }).decode(data));
  if (p.version !== 2 || !Number.isSafeInteger(p.stand) || p.stand < previous || p.geraet_id !== device ||
      !Array.isArray(p.regeln) || p.regeln.length > 500 || !capabilities.every(x => p.faehigkeiten?.includes(x))) {
    throw new Error("Schema, Gerät, Fähigkeit oder Stand ungültig.");
  }
  if (!Number.isFinite(Date.parse(p.pause_bis)) || !Number.isFinite(Date.parse(p.key_pause_bis))) throw new Error("Ungültige Pause.");
  const ids = new Set();
  for (const r of p.regeln) {
    if (typeof r.id !== "string" || !r.id || ids.has(r.id) || r.art !== "url" || !["normal", "key"].includes(r.schutz) ||
        typeof r.aktiv !== "boolean" || typeof r.subdomains !== "boolean" || !["exakt", "unterpfade"].includes(r.pfad_modus) ||
        r.query_modus !== "exakt" || typeof r.wert !== "string" || r.wert.length > 1500 || (r.ausnahmen || []).length > 100) {
      throw new Error("Nicht unterstützte URL-Regel.");
    }
    ids.add(r.id);
    for (const x of r.ausnahmen || []) {
      if (x.ziel_typ !== "domain" || x.subdomains !== true || !/^[a-z0-9.-]+$/.test(x.wert)) throw new Error("Nicht unterstützte Ausnahme.");
    }
    regexFor(r);
  }
  return p;
}

export function regexFor(rule) {
  const u = new URL(rule.wert);
  if (!["http:", "https:"].includes(u.protocol) || u.username || u.password || u.hash) throw new Error("Ungültige URL.");
  const host = (rule.subdomains ? "([a-z0-9-]+\\.)*" : "") + esc(u.hostname) + "\\.?";
  let path = esc(u.pathname);
  if (rule.pfad_modus === "unterpfade") path += u.pathname.endsWith("/") ? "[^?]*" : "(/[^?]*)?";
  const queryIndex = rule.wert.indexOf("?");
  const query = queryIndex < 0 ? "" : esc(rule.wert.slice(queryIndex));
  return "^" + esc(u.protocol + "//") + host + (u.port ? ":" + u.port : "") + path + query + "$";
}

export function effective(p, now = Date.now()) {
  return p.regeln.filter(r => r.aktiv && !(now < Date.parse(r.schutz === "key" ? p.key_pause_bis : p.pause_bis)));
}

export function matches(rule, value) {
  try {
    const u = new URL(value);
    u.hash = "";
    if ((rule.ausnahmen || []).some(x => u.hostname === x.wert || u.hostname.endsWith("." + x.wert))) return false;
    return new RegExp(regexFor(rule)).test(u.href);
  } catch { return false; }
}

export function compile(p, now = Date.now()) {
  return effective(p, now).map((r, i) => ({
    id: i + 1, priority: 1, action: { type: "block" },
    condition: { regexFilter: regexFor(r), isUrlFilterCaseSensitive: true,
      resourceTypes: ["main_frame", "sub_frame", "stylesheet", "script", "image", "font", "object", "xmlhttprequest", "ping", "csp_report", "media", "websocket", "webtransport", "webbundle", "other"],
      ...((r.ausnahmen || []).length ? { excludedRequestDomains: r.ausnahmen.map(x => x.wert) } : {}) }
  }));
}
