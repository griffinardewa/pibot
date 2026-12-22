<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';
  import type { SQLResult, WebSessionInfo } from '../lib/types';

  let query = $state('SELECT id, name, email, role, plan, created_at FROM tenants ORDER BY created_at DESC LIMIT 20;');
  let result = $state<SQLResult | null>(null);
  let sqlError = $state('');
  let running = $state(false);

  let sessions = $state<WebSessionInfo[]>([]);
  let sessionsLoading = $state(false);

  const presets = [
    { label: 'User Terbaru', sql: 'SELECT id, name, email, role, plan, personal_wa_phone, created_at FROM tenants ORDER BY created_at DESC LIMIT 25;' },
    { label: 'Bot Aktif', sql: 'SELECT id, tenant_id, label, phone_number, status, power_level, pool FROM bots ORDER BY updated_at DESC LIMIT 25;' },
    { label: 'Daftar Tabel', sql: "SELECT table_name FROM information_schema.tables WHERE table_schema = 'public' ORDER BY table_name;" },
    { label: 'Ukuran Tabel', sql: "SELECT relname AS table_name, n_live_tup AS approx_rows FROM pg_stat_user_tables ORDER BY n_live_tup DESC;" },
  ];

  async function runSQL() {
    const q = query.trim();
    if (!q) return;
    if (/^\s*(drop|truncate|delete|alter|update)\b/i.test(q)) {
      const ok = await askConfirm({
        title: 'Konfirmasi Query Mutasi SQL',
        message: 'Query ini dapat mengubah atau menghapus data secara langsung di database Pibot. Tetap jalankan?',
        confirmLabel: 'Jalankan SQL',
        danger: true,
      });
      if (!ok) return;
    }
    running = true;
    sqlError = '';
    try {
      result = await api.executeSQL(q);
      toast(`Query selesai (${result.duration_ms.toFixed(1)} ms)`, 'ok');
    } catch (err) {
      sqlError = err instanceof Error ? err.message : 'Gagal menjalankan SQL';
      result = null;
    } finally {
      running = false;
    }
  }

  async function loadSessions() {
    sessionsLoading = true;
    try {
      const res = await api.sessions(100);
      sessions = res.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat sesi aktif', 'error');
    } finally {
      sessionsLoading = false;
    }
  }

  async function revokeOne(tenantID: string, email: string) {
    const ok = await askConfirm({
      title: 'Revoke Sesi User',
      message: `Putus semua sesi web aktif untuk "${email || tenantID}"?`,
      confirmLabel: 'Revoke',
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await api.revokeUserSessions(tenantID);
      toast(`${res.removed} sesi dicabut`, 'ok');
      await loadSessions();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mencabut sesi', 'error');
    }
  }

  async function revokeAll() {
    const ok = await askConfirm({
      title: 'Revoke SEMUA Sesi Web',
      message: 'Ini akan logout paksa seluruh pengguna Website Pibot. Lanjutkan?',
      confirmLabel: 'Revoke Semua',
      danger: true,
    });
    if (!ok) return;
    try {
      const res = await api.revokeAllSessions();
      toast(`${res.removed} total sesi dicabut`, 'ok');
      await loadSessions();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mencabut semua sesi', 'error');
    }
  }

  onMount(() => {
    void loadSessions();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">SQL Console & Sesi Global</h1>
    <p class="page-sub">Akses langsung PostgreSQL (Docker) & kontrol seluruh sesi login Website (tercatat di audit log)</p>
  </div>
</div>

<div class="card" style="margin-bottom: 16px;">
  <div class="row" style="justify-content: space-between; margin-bottom: 8px;">
    <div class="card-title" style="margin: 0;">PostgreSQL Query Console</div>
    <div class="row" style="gap: 6px;">
      {#each presets as p (p.label)}
        <button class="btn btn-sm" type="button" onclick={() => (query = p.sql)}>{p.label}</button>
      {/each}
    </div>
  </div>

  <textarea
    class="input mono"
    style="width: 100%; min-height: 110px; margin-bottom: 10px; resize: vertical;"
    bind:value={query}
    placeholder="Tulis query SQL..."
  ></textarea>

  <div class="row" style="justify-content: space-between;">
    <div class="muted" style="font-size: 12px;">
      {#if result}
        {formatNum(result.rows.length)} baris ditampilkan · {result.rows_affected} rows affected · {result.duration_ms.toFixed(1)} ms
      {:else}
        Maksimal 500 baris ditampilkan per query.
      {/if}
    </div>
    <button class="btn btn-primary" disabled={running} onclick={() => void runSQL()}>
      {running ? 'Menjalankan...' : 'Jalankan Query'}
    </button>
  </div>

  {#if sqlError}
    <div class="error-box" style="margin-top: 10px; margin-bottom: 0;">{sqlError}</div>
  {/if}

  {#if result && result.columns.length > 0}
    <div class="table-wrap" style="margin-top: 12px; max-height: 360px; overflow: auto;">
      <table>
        <thead>
          <tr>
            {#each result.columns as col}
              <th>{col}</th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each result.rows as r, ri (ri)}
            <tr>
              {#each r as cell}
                <td class="mono" style="white-space: nowrap; max-width: 280px; overflow: hidden; text-overflow: ellipsis;" title={cell}>
                  {cell}
                </td>
              {/each}
            </tr>
          {:else}
            <tr><td colspan={result.columns.length} class="empty">Query berhasil (0 baris dikembalikan).</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  {/if}
</div>

<div class="row" style="justify-content: space-between; margin-bottom: 8px;">
  <div class="card-title" style="margin: 0;">Sesi Web Aktif Global ({sessions.length})</div>
  <div class="row">
    <button class="btn btn-sm" onclick={() => void loadSessions()} disabled={sessionsLoading}>Refresh</button>
    {#if sessions.length > 0}
      <button class="btn btn-sm btn-danger" onclick={() => void revokeAll()}>Revoke Semua Sesi</button>
    {/if}
  </div>
</div>

<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th>User</th>
        <th>Role</th>
        <th>Dibuat</th>
        <th>Berakhir</th>
        <th>Aksi</th>
      </tr>
    </thead>
    <tbody>
      {#each sessions as s, idx (`${s.tenant_id}-${idx}`)}
        <tr>
          <td>
            <div style="font-weight: 600;">{s.tenant_name || s.tenant_id}</div>
            <div class="muted mono">{s.email}</div>
          </td>
          <td><span class="badge {s.role === 'owner' ? 'badge-warn' : 'badge-muted'}">{s.role}</span></td>
          <td class="muted">{formatDateTime(s.created_at)}</td>
          <td class="muted">{formatDateTime(s.expires_at)}</td>
          <td>
            <button class="btn btn-sm btn-danger" onclick={() => void revokeOne(s.tenant_id, s.email)}>
              Revoke
            </button>
          </td>
        </tr>
      {:else}
        <tr><td colspan="5" class="empty">{sessionsLoading ? 'Memuat...' : 'Tidak ada sesi web aktif.'}</td></tr>
      {/each}
    </tbody>
  </table>
</div>
