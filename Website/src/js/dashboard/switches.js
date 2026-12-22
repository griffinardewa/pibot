import { botAction } from "./api.js";
import { $, showToast } from "./ui.js";
import { state } from "./state.js";

const queues = new Map();
const scopeOf = (kind, sessionId, jid) => JSON.stringify([kind, sessionId, jid]);

export function pendingSwitches(kind, jid) {
  return new Map(queues.get(scopeOf(kind, state.activeSessionId, jid)));
}

function paintSwitch(button, enabled) {
  if (!button) return;
  button.setAttribute("aria-checked", String(enabled));
  button.classList.toggle("is-on", enabled);
}

// For controls whose API only takes one value, refresh once after the latest choice.
const choices = new Map();
const settledChoices = new Map();
const SETTLE_MS = 2500;

export function getPendingChoice(key, jid) {
  const scope = scopeOf(key, state.activeSessionId, jid);
  const active = choices.get(scope);
  if (active) return { action: active.action, params: active.params };
  const settled = settledChoices.get(scope);
  if (settled && Date.now() < settled.until) return { action: settled.action, params: settled.params };
  if (settled) settledChoices.delete(scope);
  return null;
}

export function chooseOption(key, action, params, done) {
  const sessionId = state.activeSessionId;
  const scope = scopeOf(key, sessionId, params.groupJid);
  const choice = { action, params, done };
  const previous = choices.get(scope);
  choices.set(scope, choice);
  settledChoices.delete(scope);
  if (previous) return;
  void (async () => {
    for (;;) {
      const current = choices.get(scope);
      const result = await botAction(current.action, current.params, { sessionId, silent: true })
        .catch(() => ({ ok: false, error: "Koneksi terputus." }));
      if (current !== choices.get(scope)) continue;
      choices.delete(scope);
      if (result.ok) {
        settledChoices.set(scope, { action: current.action, params: current.params, until: Date.now() + SETTLE_MS });
      }
      if (sessionId !== state.activeSessionId ||
          (params.groupJid && params.groupJid !== state.selectedGroupJid)) return;
      if (!result.ok) showToast(result.error?.message || result.error || "Pengaturan gagal disimpan.", true);
      current.done(result);
      return;
    }
  })();
}

export function toggleOption(button, action, params, done) {
  const enabled = button.getAttribute("aria-checked") !== "true";
  paintSwitch(button, enabled);
  chooseOption(action + ":" + (params.name || ""), action, { ...params, enabled }, res => {
    if (res.ok) done(enabled);
    else paintSwitch(button, !enabled);
  });
}

export function toggleSwitch(button, kind, key, groupJid, onSaved) {
  const sessionId = state.activeSessionId;
  if (!sessionId || (kind === "groupguard" && !groupJid)) return;
  // Ignore any refresh that started before this click.
  if (groupJid) state.groupDetailRequest++;
  const scope = scopeOf(kind, sessionId, groupJid);
  const previous = button.getAttribute("aria-checked") === "true";
  const queue = queues.get(scope) || new Map();
  const change = queue.get(key) || { saved: previous };
  change.wanted = !previous;
  queue.set(key, change);
  paintSwitch(button, change.wanted);
  if (queues.has(scope)) return;
  queues.set(scope, queue);
  void saveSwitches(queue, scope, sessionId, groupJid, kind, onSaved);
}

async function saveSwitches(queue, scope, sessionId, groupJid, kind, onSaved) {
  // Older servers update the entire row per request. Never overlap writes for one group.
  while (queue.size) {
    const changes = [...queue].map(([key, item]) => [key, item.wanted]);
    const [[setting, enabled], ...rest] = changes;
    const params = kind === "groupguard" ? { groupJid, setting, enabled } : { feature: setting, enabled };
    if (rest.length) params.additional = Object.fromEntries(rest);
    let result;
    try {
      result = await botAction(kind, params, { sessionId, silent: true });
    } catch {
      result = { ok: false, error: "Koneksi terputus." };
    }
    const visible = sessionId === state.activeSessionId && (!groupJid || groupJid === state.selectedGroupJid);
    // A legacy API ignores additional settings. Send the remaining changes in order.
    const applied = result.ok && !result.batch ? changes.slice(0, 1) : changes;
    for (const [key, sent] of applied) {
      const item = queue.get(key);
      if (result.ok) item.saved = sent;
      if (item.wanted !== sent) continue;
      item.wanted = item.saved;
      queue.delete(key);
      if (visible) {
        const attr = groupJid ? "data-guard-key" : "data-feat-global";
        paintSwitch($("[" + attr + "=" + CSS.escape(key) + "]"), item.saved);
      }
    }
    if (result.ok && visible && typeof onSaved === "function") {
      onSaved(result);
    }
    if (!result.ok) {
      showToast(typeof result.error === "string" ? result.error : "Pengaturan gagal disimpan.", true);
    } else if (visible && !queue.size) {
      showToast(groupJid ? "Pengaturan otomatis tersimpan." : "Pengaturan fitur tersimpan.");
    }
  }
  queues.delete(scope);
}
