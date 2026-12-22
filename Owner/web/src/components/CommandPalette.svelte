<script lang="ts">
  import { api } from '../lib/api';
  import type { BotInfo, UserSummary } from '../lib/types';

  type Tab = 'overview' | 'users' | 'bots' | 'groups' | 'analytics' | 'moderation' | 'platform' | 'billing' | 'ops' | 'infra' | 'security' | 'logs' | 'console' | 'settings';

  let {
    open,
    onClose,
    onNavigate,
  }: {
    open: boolean;
    onClose: () => void;
    onNavigate: (tab: Tab) => void;
  } = $props();

  const pages: { id: Tab; label: string; hint: string }[] = [
    { id: 'overview', label: 'Overview & System Health', hint: 'Status layanan SSE & KPI' },
    { id: 'infra', label: 'Infrastruktur & DB Health', hint: 'Host OS, Disk, pg_stat, migrasi, error' },
    { id: 'security', label: 'Keamanan, WAF & Login', hint: 'IP blocklist, domain phishing, riwayat login' },
    { id: 'platform', label: 'Global Maintenance & Flags', hint: 'Kill-switch, template, alert, backup' },
    { id: 'users', label: 'Data User & Tenant', hint: 'Plan, expiry, WA, Telegram, sesi' },
    { id: 'bots', label: 'Profil & Fleet Bot', hint: 'Status WA, lease, power level' },
    { id: 'groups', label: 'Monitoring Grup WA', hint: 'Proteksi, warn, auto-reply' },
    { id: 'billing', label: 'Billing, Paket & Promo', hint: 'Plans, voucher, invoices, revenue' },
    { id: 'ops', label: 'Ops, Live Logs & Support', hint: 'Log viewer, broadcast, tiket' },
    { id: 'analytics', label: 'Analitik & Aktivitas', hint: 'Top fitur, user, grup, error rate' },
    { id: 'moderation', label: 'Moderasi, Ban & Kuota', hint: 'Ban global, kuota harian, log' },
    { id: 'logs', label: 'Audit Logs', hint: 'Riwayat semua aksi & JSON' },
    { id: 'console', label: 'SQL & Sesi', hint: 'SQL Console & revoke sesi global' },
    { id: 'settings', label: 'Pengaturan', hint: 'Konfigurasi aktif server Owner' },
  ];

  let query = $state('');
  let users = $state<UserSummary[]>([]);
  let bots = $state<BotInfo[]>([]);
  let searching = $state(false);
  let timer: number | null = null;

  const filteredPages = $derived(
    pages.filter((p) => {
      const q = query.trim().toLowerCase();
      if (!q) return true;
      return p.label.toLowerCase().includes(q) || p.hint.toLowerCase().includes(q) || p.id.includes(q);
    })
  );

  function scheduleSearch() {
    if (timer !== null) window.clearTimeout(timer);
    const q = query.trim();
    if (q.length < 2) {
      users = [];
      bots = [];
      return;
    }
    timer = window.setTimeout(async () => {
      searching = true;
      try {
        const [uRes, bRes] = await Promise.all([
          api.users({ q, limit: 5, offset: 0 }),
          api.bots({ q, limit: 5, offset: 0 }),
        ]);
        users = uRes.items;
        bots = bRes.items;
      } catch {
        users = [];
        bots = [];
      } finally {
        searching = false;
      }
    }, 220);
  }

  function jump(tab: Tab) {
    onNavigate(tab);
    query = '';
    users = [];
    bots = [];
    onClose();
  }
</script>

{#if open}
  <div
    class="modal-backdrop"
    role="dialog"
    aria-modal="true"
    aria-label="Quick Search"
    onclick={(e) => {
      if (e.target === e.currentTarget) onClose();
    }}
    onkeydown={(e) => {
      if (e.key === 'Escape') onClose();
    }}
    tabindex="-1"
  >
    <div class="modal" style="max-width: 560px; padding: 14px;">
      <input
        class="input"
        style="width: 100%; font-size: 15px; margin-bottom: 10px;"
        placeholder="Cari halaman, user, email, nomor WA, atau bot... (Esc tutup)"
        bind:value={query}
        oninput={scheduleSearch}
      />

      <div style="max-height: 55vh; overflow-y: auto; display: flex; flex-direction: column; gap: 6px;">
        <div class="kv-label" style="padding: 0 4px;">Halaman</div>
        {#each filteredPages as p (p.id)}
          <button class="palette-item" type="button" onclick={() => jump(p.id)}>
            <span><strong>{p.label}</strong></span>
            <span class="muted" style="font-size: 11px;">{p.hint}</span>
          </button>
        {/each}

        {#if searching}
          <div class="muted" style="padding: 8px 4px; font-size: 12px;">Mencari user & bot...</div>
        {/if}

        {#if users.length > 0}
          <div class="kv-label" style="padding: 6px 4px 0;">User Ditemukan</div>
          {#each users as u (u.id)}
            <button class="palette-item" type="button" onclick={() => jump('users')}>
              <span><strong>{u.name}</strong> <span class="muted mono">({u.email})</span></span>
              <span class="badge badge-accent">{u.plan}</span>
            </button>
          {/each}
        {/if}

        {#if bots.length > 0}
          <div class="kv-label" style="padding: 6px 4px 0;">Bot Ditemukan</div>
          {#each bots as b (b.id)}
            <button class="palette-item" type="button" onclick={() => jump('bots')}>
              <span><strong>{b.label}</strong> <span class="muted mono">({b.phone_number || b.id})</span></span>
              <span class="badge {b.status === 'connected' ? 'badge-ok' : 'badge-muted'}">{b.status}</span>
            </button>
          {/each}
        {/if}
      </div>
    </div>
  </div>
{/if}
