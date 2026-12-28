"use strict";
async function render() { const s = await chrome.storage.local.get(["stand", "lastSuccess", "error"]); document.querySelector("#status").textContent = s.error ? "Aufmerksamkeit nötig: " + s.error + " Vorhandene Regeln bleiben erhalten." : s.lastSuccess ? "Stand " + s.stand + " bestätigt am " + new Date(s.lastSuccess).toLocaleString("de-DE") : "Noch nicht gekoppelt. Öffne in Riegel den Webfilter und dort die Browser-Erweiterung."; }
document.querySelector("#sync").addEventListener("click", async () => { document.querySelector("#sync").disabled = true; try { await chrome.runtime.sendMessage({ action: "sync" }); await render(); } finally { document.querySelector("#sync").disabled = false; } });
render();
