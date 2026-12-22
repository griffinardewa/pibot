<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { toast } from '../lib/ui.svelte';

  let host = $state<Record<string, unknown> | null>(null);
  let db = $state<{
    total_connections: number;
    active_queries: number;
    cache_hit_ratio_pct: number;
    database_size: string;
    tables: Array<{ table_name: string; approx_rows: number; total_size: string }>;
    activities: Array<{ pid: number; state: string; duration_ms: number; query: string }>;
  } | null>(null);
  let migrations = $state<Array<{ name: string; size_bytes: number }>>([]);
  let errors = $state<Array<Record<string, unknown>>>([]);
  let loading = $state(false);

  async function loadAll() {
    loading = true;
    try {
      const [h, d, m, e] = await Promise.all([
        api.infraHost(),
        api.infraDB(),
        api.infraMigrations(),
        api.infraErrors(),
      ]);
      host = h;
      db = d;
      migrations = m.files;
      errors = e.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat data infrastruktur', 'error');
    } finally {
      loading = false;
    }
  }

  async function markError(id: number, status: 'open' | 'resolved' | 'muted') {
    try {
      await api.setErrorStatus(id, status);
      toast(`Error #${id} → ${status}`, 'ok');
      const e = await api.infraErrors();
      errors = e.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mengubah status error', 'error');
    }
  }

  onMount(() => {
    void loadAll();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Infrastruktur, DB Health & Errors</h1>
    <p class="page-sub">Resource Host OS, performa PostgreSQL, migrasi SQL, dan pelacak error terpusat</p>
  </div>
  <button class="btn" onclick={() => void loadAll()} disabled={loading}>
    {loading ? 'Memuat...' : 'Refresh'}
  </button>
</div>

{#if host}
  <div class="card-title" style="margin-bottom: 8px;">Host Server & Disk</div>
  <div class="grid-kpi" style="margin-bottom: 16px;">
    <div class="card">
      <div class="kpi-label">OS / Arch</div>
      <div class="kpi-value" style="font-size: 18px;">{host.os}/{host.arch}</div>
      <div class="kpi-hint mono">{host.hostname} · {host.num_cpu} CPU</div>
    </div>
    <div class="card">
      <div class="kpi-label">Owner Memory</div>
      <div class="kpi-value" style="font-size: 20px;">{Number(host.alloc_mb).toFixed(1)} MB</div>
      <div class="kpi-hint mono">Sys: {Number(host.sys_mb).toFixed(1)} MB · {host.goroutines} goroutines</div>
    </div>
    <div class="card">
      <div class="kpi-label">Disk Tersedia</div>
      <div class="kpi-value" style="font-size: 20px;">{Number(host.disk_free_gb).toFixed(1)} GB</div>
      <div class="kpi-hint mono">
        Total {Number(host.disk_total_gb).toFixed(1)} GB ({Number(host.disk_used_pct).toFixed(1)}% terpakai)
      </div>
    </div>
    <div class="card">
      <div class="kpi-label">Go Runtime</div>
      <div class="kpi-value" style="font-size: 18px;">{host.go_version}</div>
      <div class="kpi-hint mono">Migrasi SQL: {migrations.length} file</div>
    </div>
  </div>
{/if}

{#if db}
  <div class="card-title" style="margin-bottom: 8px;">PostgreSQL Health</div>
  <div class="grid-kpi" style="margin-bottom: 16px;">
    <div class="card"><div class="kpi-label">Ukuran Database</div><div class="kpi-value">{db.database_size || '—'}</div></div>
    <div class="card"><div class="kpi-label">Cache Hit Ratio</div><div class="kpi-value">{db.cache_hit_ratio_pct.toFixed(2)}%</div></div>
    <div class="card"><div class="kpi-label">Total Koneksi</div><div class="kpi-value">{db.total_connections}</div></div>
    <div class="card"><div class="kpi-label">Query Aktif</div><div class="kpi-value">{db.active_queries}</div></div>
  </div>

  <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px; margin-bottom: 16px;">
    <div>
      <div class="card-title" style="margin-bottom: 8px;">15 Tabel Terbesar</div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>Tabel</th><th>Baris (est.)</th><th>Ukuran</th></tr></thead>
          <tbody>
            {#each db.tables as t (t.table_name)}
              <tr>
                <td class="mono">{t.table_name}</td>
                <td class="mono">{formatNum(t.approx_rows)}</td>
                <td class="mono">{t.total_size}</td>
              </tr>
            {:else}
              <tr><td colspan="3" class="empty">Tidak ada statistik tabel.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>

    <div>
      <div class="card-title" style="margin-bottom: 8px;">Aktivitas Query (`pg_stat_activity`)</div>
      <div class="table-wrap">
        <table>
          <thead><tr><th>PID</th><th>State</th><th>Durasi</th><th>Query</th></tr></thead>
          <tbody>
            {#each db.activities as a (a.pid)}
              <tr>
                <td class="mono">{a.pid}</td>
                <td><span class="badge {a.state === 'active' ? 'badge-warn' : 'badge-muted'}">{a.state}</span></td>
                <td class="mono">{a.duration_ms.toFixed(1)} ms</td>
                <td class="mono muted" style="max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;" title={a.query}>
                  {a.query}
                </td>
              </tr>
            {:else}
              <tr><td colspan="4" class="empty">Tidak ada query lain yang berjalan.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  </div>
{/if}

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px;">
  <div>
    <div class="card-title" style="margin-bottom: 8px;">File Migrasi SQL (`migrations/`)</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Nama File</th><th>Ukuran</th></tr></thead>
        <tbody>
          {#each migrations as m (m.name)}
            <tr>
              <td class="mono">{m.name}</td>
              <td class="mono muted">{m.size_bytes} B</td>
            </tr>
          {:else}
            <tr><td colspan="2" class="empty">Folder migrations tidak ditemukan.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div>
    <div class="card-title" style="margin-bottom: 8px;">Error & Panic Tracker ({errors.length})</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Layanan</th><th>Pesan</th><th>Count</th><th>Status</th><th>Aksi</th></tr></thead>
        <tbody>
          {#each errors as e (String(e.id))}
            <tr>
              <td class="mono">{e.service}</td>
              <td class="mono" style="max-width: 220px; word-break: break-word;">{e.message}<div class="muted" style="font-size: 10px;">{formatDateTime(String(e.last_seen))}</div></td>
              <td class="mono">{e.count}</td>
              <td><span class="badge {e.status === 'open' ? 'badge-bad' : 'badge-muted'}">{e.status}</span></td>
              <td>
                <div class="row" style="gap: 4px;">
                  {#if e.status !== 'resolved'}
                    <button class="btn btn-sm" onclick={() => void markError(Number(e.id), 'resolved')}>Resolve</button>
                  {/if}
                  {#if e.status !== 'muted'}
                    <button class="btn btn-sm" onclick={() => void markError(Number(e.id), 'muted')}>Mute</button>
                  {/if}
                </div>
              </td>
            </tr>
          {:else}
            <tr><td colspan="5" class="empty">Belum ada error tercatat di `error_events`.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>
