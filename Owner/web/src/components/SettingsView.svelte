<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import type { SettingsInfo } from '../lib/types';

  let settings = $state<SettingsInfo | null>(null);
  let loading = $state(false);
  let error = $state('');

  async function load() {
    loading = true;
    error = '';
    try {
      settings = await api.settings();
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat konfigurasi';
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void load();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Pengaturan & Konfigurasi Aktif</h1>
    <p class="page-sub">Ringkasan konfigurasi runtime server Owner (tanpa menampilkan rahasia/token)</p>
  </div>
  <button class="btn" onclick={() => void load()} disabled={loading}>Refresh</button>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

{#if settings}
  <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(300px, 1fr)); gap: 16px;">
    <div class="card">
      <div class="card-title">Server & Keamanan Sesi</div>
      <div class="detail-grid" style="margin-bottom: 0;">
        <div><div class="kv-label">Bind Address</div><div class="kv-val mono">{settings.addr}</div></div>
        <div><div class="kv-label">Session TTL</div><div class="kv-val mono">{settings.session_ttl}</div></div>
        <div>
          <div class="kv-label">Cookie Secure</div>
          <span class="badge {settings.cookie_secure ? 'badge-ok' : 'badge-warn'}">
            {settings.cookie_secure ? 'HTTPS Only' : 'HTTP Local'}
          </span>
        </div>
        <div>
          <div class="kv-label">Probe Interval / Timeout</div>
          <div class="kv-val mono">{settings.probe_interval} / {settings.probe_timeout}</div>
        </div>
      </div>
    </div>

    <div class="card">
      <div class="card-title">Target Monitoring Pibot</div>
      <div class="detail-grid" style="margin-bottom: 0;">
        <div><div class="kv-label">Website Utama</div><div class="kv-val mono">{settings.website_url}</div></div>
        <div><div class="kv-label">Website API</div><div class="kv-val mono">{settings.api_internal_url}</div></div>
        <div><div class="kv-label">WhatsApp Internal</div><div class="kv-val mono">{settings.wa_internal_url}</div></div>
        <div><div class="kv-label">Telegram Health</div><div class="kv-val mono">{settings.telegram_health_url}</div></div>
      </div>
    </div>

    <div class="card">
      <div class="card-title">Status Integrasi Eksternal</div>
      <div class="row" style="gap: 8px;">
        <span class="badge {settings.db_configured ? 'badge-ok' : 'badge-muted'}">
          PostgreSQL: {settings.db_configured ? 'Terhubung' : 'Belum Diatur'}
        </span>
        <span class="badge {settings.redis_configured ? 'badge-ok' : 'badge-muted'}">
          Redis Bus: {settings.redis_configured ? 'Aktif' : 'Fallback Postgres'}
        </span>
        <span class="badge {settings.wa_token_configured ? 'badge-ok' : 'badge-muted'}">
          WA Internal Token: {settings.wa_token_configured ? 'Diset' : 'Kosong'}
        </span>
      </div>
    </div>
  </div>
{/if}
