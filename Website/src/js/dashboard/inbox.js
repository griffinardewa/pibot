import { apiFetch, captureProfileView } from "./api.js";
import { state } from "./state.js";
import { $, $$, esc, fmtDate, showToast } from "./ui.js";
import { renderDashboardHtml } from "./render.js";

let threadsCache = [];
let activeFilter = "all";
let activeThread = null;
let bound = false;

function threadInitials(label) {
  const clean = String(label || "").replace(/[^\p{L}\p{N}\s]/gu, "").trim();
  if (!clean) return "?";
  const parts = clean.split(/\s+/).filter(Boolean);
  if (parts.length >= 2) return (parts[0][0] + parts[1][0]).toUpperCase();
  return clean.slice(0, 2).toUpperCase();
}

function renderThreads() {
  const host = $("#inbox-thread-list");
  const countEl = $("#inbox-thread-count");
  if (countEl) countEl.textContent = String(threadsCache.length);
  if (!host) return;
  $$("[data-inbox-filter]").forEach((b) => {
    const active = b.dataset.inboxFilter === activeFilter;
    b.classList.toggle("is-active", active);
    b.setAttribute("aria-selected", active ? "true" : "false");
  });
  if (!threadsCache.length) {
    renderDashboardHtml(
      host,
      `<div class="inbox-empty">
        <span class="v3-kpi-icon" aria-hidden="true">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><polyline points="22 12 16 12 14 15 10 15 8 12 2 12"/><path d="M5.45 5.11 2 12v6a2 2 0 0 0 2 2h16a2 2 0 0 0 2-2v-6l-3.45-6.89A2 2 0 0 0 16.76 4H7.24a2 2 0 0 0-1.79 1.11z"/></svg>
        </span>
        <strong>Inbox masih kosong</strong>
        <p>Pesan pelanggan dari DM WhatsApp otomatis masuk di sini.</p>
      </div>`
    );
    return;
  }
  renderDashboardHtml(
    host,
    threadsCache
      .map((t) => {
        const displayName = t.name || t.phone || t.jid;
        const isActive = activeThread?.jid === t.jid;
        return `
      <button type="button" data-inbox-open="${esc(t.jid)}" class="inbox-thread-item ${isActive ? "is-active" : ""}">
        <span class="inbox-avatar ${t.handoff_active ? "is-admin" : ""}" aria-hidden="true">${esc(threadInitials(displayName))}</span>
        <span class="inbox-thread-body">
          <span class="inbox-thread-top">
            <strong class="inbox-thread-name">${esc(displayName)}</strong>
            <span class="badge ${t.handoff_active ? "badge-muted" : "badge-green"} shrink-0">${t.handoff_active ? "Admin" : "Bot"}</span>
          </span>
          <span class="inbox-thread-preview">${esc(t.last_message || "(Belum ada pesan)")}</span>
          ${t.last_at ? `<small class="opacity-55 text-[11px]">${esc(fmtDate(t.last_at))}</small>` : ""}
        </span>
      </button>`;
      })
      .join("")
  );
}

function renderMessages(msgs = []) {
  const host = $("#inbox-messages");
  if (!host) return;
  if (!msgs.length) {
    renderDashboardHtml(
      host,
      `<div class="inbox-empty">
        <span class="v3-kpi-icon" aria-hidden="true">
          <svg width="20" height="20" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15a2 2 0 0 1-2 2H7l-4 4V5a2 2 0 0 1 2-2h14a2 2 0 0 1 2 2z"/></svg>
        </span>
        <strong>Belum ada riwayat pesan</strong>
        <p>Balasan admin dan pesan pelanggan berikutnya akan muncul di sini.</p>
      </div>`
    );
    return;
  }
  renderDashboardHtml(
    host,
    msgs
      .map((m) => {
        const isOut = m.direction === "out";
        const tag = m.sender_type === "admin" ? "Admin" : m.sender_type === "bot" ? "Bot" : "";
        return `
        <div class="inbox-bubble ${isOut ? "is-out" : "is-in"}">
          ${tag ? `<small class="inbox-bubble-tag">${tag}</small>` : ""}
          <div>${esc(m.body)}</div>
          ${m.created_at ? `<small class="opacity-55 text-[10px] block mt-0.5 text-right">${esc(fmtDate(m.created_at))}</small>` : ""}
        </div>`;
      })
      .join("")
  );
  host.scrollTop = host.scrollHeight;
}

async function openThread(jid) {
  const t = threadsCache.find((x) => x.jid === jid);
  if (!t || !state.activeSessionId) return;
  activeThread = t;
  renderThreads();
  const displayName = t.name || t.phone || t.jid;
  if ($("#inbox-chat-header")) $("#inbox-chat-header").hidden = false;
  if ($("#form-inbox-reply")) $("#form-inbox-reply").hidden = false;
  if ($("#inbox-chat-name")) $("#inbox-chat-name").textContent = displayName;
  if ($("#inbox-chat-phone")) $("#inbox-chat-phone").textContent = t.phone || t.jid;
  const chatAvatar = $("#inbox-chat-avatar");
  if (chatAvatar) {
    chatAvatar.textContent = threadInitials(displayName);
    chatAvatar.classList.toggle("is-admin", Boolean(t.handoff_active));
  }
  const handoffBtn = $("#btn-inbox-handoff");
  if (handoffBtn) {
    handoffBtn.textContent = t.handoff_active ? "Aktifkan Bot" : "Ambil Alih";
    handoffBtn.dataset.next = t.handoff_active ? "0" : "1";
  }
  const isCurrent = captureProfileView();
  const { data } = await apiFetch(
    `/api/bots/${encodeURIComponent(state.activeSessionId)}/inbox/messages?jid=${encodeURIComponent(jid)}`
  );
  if (!isCurrent() || activeThread?.jid !== jid) return;
  if (data.ok) renderMessages(data.messages || []);
}

function bindEvents() {
  if (bound) return;
  bound = true;

  document.addEventListener("click", async (e) => {
    if (e.target.closest?.("#btn-inbox-refresh")) return loadInboxSection();
    const filterBtn = e.target.closest?.("[data-inbox-filter]");
    if (filterBtn) {
      activeFilter = filterBtn.dataset.inboxFilter || "all";
      return loadInboxSection();
    }
    const openBtn = e.target.closest?.("[data-inbox-open]");
    if (openBtn) return openThread(openBtn.dataset.inboxOpen);

    const handoffBtn = e.target.closest?.("#btn-inbox-handoff");
    if (handoffBtn && activeThread && state.activeSessionId) {
      const next = handoffBtn.dataset.next === "1";
      const { data } = await apiFetch(
        `/api/bots/${encodeURIComponent(state.activeSessionId)}/customers/${activeThread.customer_id}`,
        {
          method: "PATCH",
          body: JSON.stringify({ handoff_active: next }),
        }
      );
      if (data.ok) {
        activeThread.handoff_active = next;
        handoffBtn.textContent = next ? "Aktifkan Bot" : "Ambil Alih";
        handoffBtn.dataset.next = next ? "0" : "1";
        showToast(next ? "Mode Admin aktif — bot dijeda." : "Bot diaktifkan kembali.");
        renderThreads();
      }
    }
  });

  document.addEventListener("submit", async (e) => {
    if (e.target?.id !== "form-inbox-reply" || !activeThread || !state.activeSessionId) return;
    e.preventDefault();
    const text = $("#inbox-reply-input")?.value.trim() || "";
    if (!text) return;
    const btn = $("#btn-inbox-send");
    if (btn) btn.disabled = true;
    try {
      const { data } = await apiFetch(`/api/bots/${encodeURIComponent(state.activeSessionId)}/inbox/reply`, {
        method: "POST",
        body: JSON.stringify({ jid: activeThread.jid, customer_id: activeThread.customer_id, text }),
      });
      if (!data.ok) {
        showToast(data.error?.message || data.error || "Gagal mengirim balasan.", true);
        return;
      }
      if ($("#inbox-reply-input")) $("#inbox-reply-input").value = "";
      activeThread.handoff_active = true;
      await openThread(activeThread.jid);
      showToast("Balasan admin dikirim.");
    } finally {
      if (btn) btn.disabled = false;
    }
  });
}

export async function loadInboxSection() {
  bindEvents();
  if (!state.activeSessionId) return;
  const isCurrent = captureProfileView();
  const { data } = await apiFetch(
    `/api/bots/${encodeURIComponent(state.activeSessionId)}/inbox?filter=${encodeURIComponent(activeFilter)}`
  );
  if (!isCurrent()) return;
  if (data.ok) {
    threadsCache = data.threads || [];
    renderThreads();
    let pendingTarget = "";
    try {
      pendingTarget = sessionStorage.getItem("pibot_open_inbox_jid") || "";
      if (pendingTarget) sessionStorage.removeItem("pibot_open_inbox_jid");
    } catch {}
    if (pendingTarget) {
      const digits = pendingTarget.replace(/\D/g, "");
      const match = threadsCache.find(
        (x) => x.jid === pendingTarget || (digits && String(x.phone || "").replace(/\D/g, "").endsWith(digits.slice(-8)))
      );
      if (match) {
        openThread(match.jid);
        return;
      }
    }
    if (activeThread && threadsCache.some((x) => x.jid === activeThread.jid)) {
      openThread(activeThread.jid);
    }
  }
}
