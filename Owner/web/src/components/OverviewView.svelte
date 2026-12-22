<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum, formatUptime } from '../lib/api';
  import type { Overview, ServiceStatus, SystemSnapshot } from '../lib/types';

  let { snapshot, onNavigate, ownerName }: { snapshot: SystemSnapshot | null; onNavigate: (tab: 'users'|'bots'|'platform'|'ops'|'infra') => void; ownerName: string } = $props();
 const healthy = $derived(snapshot?.services.filter(s => s.status === 'ok').length ?? 0);

  let overview = $state<Overview | null>(null);
  let loading = $state(false);
  let error = $state('');

  const serviceLabels: Record<string, string> = {
    website: 'Website Utama',
    api: 'Website API (Go)',
    whatsapp: 'WhatsApp Bot',
    telegram: 'Telegram Bot',
    database: 'PostgreSQL (Docker)',
    event_bus: 'Event Bus',
  };

  function statusClass(status: ServiceStatus): string {
    if (status === 'ok') return 'badge-ok';
    if (status === 'degraded') return 'badge-degraded';
    if (status === 'down') return 'badge-down';
    return 'badge-muted';
  }

  function strokeColor(status: ServiceStatus): string {
    if (status === 'ok') return '#0eb853';
    if (status === 'degraded') return '#d97706';
    if (status === 'down') return '#dc2626';
    return '#64748b';
  }

  function sparkPoints(samples: number[] | undefined): string {
    if (!samples || samples.length === 0) return '';
    const w = 180;
    const h = 28;
    const max = Math.max(...samples, 1);
    if (samples.length === 1) {
      const y = h - Math.max(2, (samples[0] / max) * (h - 4));
      return `0,${y.toFixed(1)} ${w},${y.toFixed(1)}`;
    }
    return samples
      .map((v, i) => {
        const x = (i / (samples.length - 1)) * w;
        const y = h - Math.max(2, (v / max) * (h - 4));
        return `${x.toFixed(1)},${y.toFixed(1)}`;
      })
      .join(' ');
  }

  async function loadOverview() {
    loading = true;
    error = '';
    try {
      overview = await api.overview();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat ringkasan';
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void loadOverview();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Ringkasan operasional</h1>
    <p class="page-sub">
      {#if snapshot?.checked_at}
        Probe terakhir: {formatDateTime(snapshot.checked_at)}
      {:else}
        Menunggu data SSE real-time...
      {/if}
    </p>
  </div>
  <div class="row">
    {#if snapshot}
      <span class="badge {statusClass(snapshot.overall_status)}">
        <span class="dot"></span>
        Sistem: {snapshot.overall_status}
      </span>
    {/if}
    <button class="btn" onclick={loadOverview} disabled={loading}>
      {loading ? 'Memuat...' : 'Refresh KPI'}
    </button>
  </div>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

<section class="overview-hero">
  <div>
    <span class="hero-label">Pusat kendali Pibot</span>
    <h2>Halo, {ownerName.split(' ')[0]}.</h2>
    <p>{snapshot ? healthy + ' dari ' + snapshot.services.length + ' layanan terjangkau' : 'Menunggu koneksi layanan'}</p>
    <div class="hero-actions">
      <button class="btn btn-primary" onclick={() => onNavigate('platform')}>Kontrol platform <span aria-hidden="true">↗</span></button>
      <button class="btn" onclick={() => onNavigate('bots')}>Kelola bot</button>
    </div>
  </div>
  <div class="hero-status">
    <div class="hero-ring" style="--progress:{snapshot?.services.length ? healthy/snapshot.services.length*100 : 0}%"><div>{healthy}<small> / {snapshot?.services.length ?? 0}</small></div></div>
    <span>Layanan sehat</span>
  </div>
</section>
<div class="quick-actions">
  <button class="card quick-action" onclick={() => onNavigate('users')}><span class="quick-icon">U</span><span><strong>Pengguna</strong><small>Kelola akun & sesi</small></span><span aria-hidden="true">→</span></button>
  <button class="card quick-action" onclick={() => onNavigate('ops')}><span class="quick-icon">O</span><span><strong>Operasional</strong><small>Log, broadcast & tiket</small></span><span aria-hidden="true">→</span></button>
  <button class="card quick-action" onclick={() => onNavigate('infra')}><span class="quick-icon">I</span><span><strong>Infrastruktur</strong><small>Database & resource</small></span><span aria-hidden="true">→</span></button>
</div>
<div class="section-heading"><div><h2>Jaringan layanan</h2><p>Probe langsung ke setiap komponen</p></div><span class="badge badge-muted">{snapshot?.services.length ?? 0} layanan</span></div>
<div class="grid-services">
  {#each snapshot?.services ?? [] as svc (svc.name)}
    <div class="card">
      <div class="row" style="justify-content: space-between; margin-bottom: 8px;">
        <strong>{serviceLabels[svc.name] ?? svc.name}</strong>
        <span class="badge {statusClass(svc.status)}">
          <span class="dot"></span>
          {svc.status}
        </span>
      </div>
      <div class="kpi-value" style="font-size: 20px;">
        {svc.status === 'unconfigured' ? '—' : `${svc.latency_ms.toFixed(1)} ms`}
      </div>
      <div class="kpi-hint mono">
        {#if svc.error}
          <span class="text-danger">{svc.error}</span>
        {:else if svc.http_status}
          HTTP {svc.http_status}
        {:else}
          {svc.url ?? 'Internal check'}
        {/if}
      </div>
      {#if (snapshot?.latency_history?.[svc.name]?.length ?? 0) > 0 && svc.status !== 'unconfigured'}
        <svg class="sparkline" viewBox="0 0 180 30" preserveAspectRatio="none" aria-hidden="true">
          <polyline
            fill="none"
            stroke={strokeColor(svc.status)}
            stroke-width="2"
            stroke-linejoin="round"
            stroke-linecap="round"
            points={sparkPoints(snapshot?.latency_history?.[svc.name])}
          />
        </svg>
      {/if}
    </div>
  {:else}
    <div class="card muted">Belum ada snapshot health dari server Owner.</div>
  {/each}
</div>

<div class="section-heading"><div><h2>Aktivitas ekosistem</h2><p>Pengguna, bot, dan lalu lintas</p></div></div>
{#if overview}
  <div class="grid-kpi">
    <div class="card">
      <div class="kpi-label">Total User</div>
      <div class="kpi-value">{formatNum(overview.total_users)}</div>
      <div class="kpi-hint">Free: {formatNum(overview.free_users)} · Paid: {formatNum(overview.paid_users)}</div>
    </div>
    <div class="card">
      <div class="kpi-label">User Kedaluwarsa</div>
      <div class="kpi-value">{formatNum(overview.expired_users)}</div>
      <div class="kpi-hint">Sesi web aktif: {formatNum(overview.active_web_sessions)}</div>
    </div>
    <div class="card">
      <div class="kpi-label">Akun Terhubung</div>
      <div class="kpi-value">{formatNum(overview.linked_telegram)}</div>
      <div class="kpi-hint">Telegram · WA pribadi: {formatNum(overview.linked_personal_wa)}</div>
    </div>
    <div class="card">
      <div class="kpi-label">Total Bot WA</div>
      <div class="kpi-value">{formatNum(overview.total_bots)}</div>
      <div class="kpi-hint">
        Online: {formatNum(overview.connected_bots)} · Pair: {formatNum(overview.pairing_bots)} · Reconn: {formatNum(overview.reconnecting_bots)}
      </div>
    </div>
    <div class="card">
      <div class="kpi-label">Lease Instance Aktif</div>
      <div class="kpi-value">{formatNum(overview.active_bot_leases)}</div>
      <div class="kpi-hint">Ban global aktif: {formatNum(overview.active_bans)}</div>
    </div>
    <div class="card">
      <div class="kpi-label">Trafik Hari Ini</div>
      <div class="kpi-value">{formatNum(overview.today_inbound + overview.today_outbound)}</div>
      <div class="kpi-hint">
        Masuk: {formatNum(overview.today_inbound)} · Keluar: {formatNum(overview.today_outbound)} · User: {formatNum(overview.today_unique_users)}
      </div>
    </div>
    <div class="card">
      <div class="kpi-label">Total Eksekusi Fitur</div>
      <div class="kpi-value">{formatNum(overview.total_feature_hits)}</div>
      <div class="kpi-hint">Error: {formatNum(overview.total_feature_errors)} · Avg {overview.avg_latency_ms.toFixed(1)} ms</div>
    </div>
  </div>
{/if}

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px;">
  <div class="card">
    <div class="card-title">Riwayat Transisi & Insiden Terbaru</div>
    {#if snapshot?.incidents && snapshot.incidents.length > 0}
      <div style="display: flex; flex-direction: column; gap: 8px; max-height: 210px; overflow-y: auto;">
        {#each snapshot.incidents.slice(0, 12) as inc (`${inc.service}-${inc.timestamp}`)}
          <div class="row" style="justify-content: space-between; border-bottom: 1px solid var(--border); padding-bottom: 6px;">
            <div>
              <strong>{serviceLabels[inc.service] ?? inc.service}</strong>
              <span class="muted mono" style="margin-left: 6px;">{inc.from} → {inc.to}</span>
              {#if inc.error}
                <div class="mono text-danger" style="font-size: 11px;">{inc.error}</div>
              {/if}
            </div>
            <span class="muted mono" style="font-size: 11px;">{formatDateTime(inc.timestamp)}</span>
          </div>
        {/each}
      </div>
    {:else}
      <div class="muted" style="font-size: 13px;">Belum ada perubahan status layanan sejak server Owner dijalankan.</div>
    {/if}
  </div>

  {#if snapshot?.owner_runtime}
    <div class="card">
      <div class="card-title">Runtime Server Owner Panel</div>
      <div class="detail-grid" style="margin-bottom: 0;">
        <div><div class="kv-label">Uptime</div><div class="kv-val mono"><strong>{formatUptime(snapshot.owner_runtime.uptime_sec)}</strong></div></div>
        <div><div class="kv-label">Goroutines</div><div class="kv-val mono"><strong>{snapshot.owner_runtime.goroutines}</strong></div></div>
        <div><div class="kv-label">RAM Alloc</div><div class="kv-val mono"><strong>{snapshot.owner_runtime.alloc_mb.toFixed(1)} MB</strong></div></div>
        <div><div class="kv-label">RAM Sys</div><div class="kv-val mono"><strong>{snapshot.owner_runtime.sys_mb.toFixed(1)} MB</strong></div></div>
        <div><div class="kv-label">Go Version</div><div class="kv-val mono">{snapshot.owner_runtime.go_version}</div></div>
        <div><div class="kv-label">GC Cycles</div><div class="kv-val mono">{snapshot.owner_runtime.num_gc}</div></div>
      </div>
    </div>
  {/if}
</div>
