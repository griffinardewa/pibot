<script lang="ts">
  import { onMount } from 'svelte';
  import { api } from '../lib/api';
  import { toast, askConfirm } from '../lib/ui.svelte';
 import { formatDateTime } from '../lib/api';
 import type { SystemSnapshot } from '../lib/types';
 let { snapshot }: { snapshot: SystemSnapshot | null } = $props();

  let loading = $state(false);
  let saving = $state('');
  let error = $state('');

  // Maintenance state
  let mWebsite = $state(false);
 let savedMaintenance = $state<boolean[]>([]);
 let savedAccess = $state<boolean[]>([]);
 let noRegister = $state(false);
 let noNewBot = $state(false);
 let noPair = $state(false);
 let loaded = $state(false);
 let serviceNames = ['website','api','whatsapp','telegram'];
  let mAPI = $state(false);
  let mWA = $state(false);
  let mTG = $state(false);
  let mMsg = $state('Sistem sedang dalam pemeliharaan. Silakan coba beberapa saat lagi.');

  // Feature flags state
  let fDisabled = $state('');
  let fMaxMB = $state(25);
  let fCooldown = $state(2);
  let fRateLimit = $state(30);

  // Templates state
  let tWelcomeTG = $state('');
  let tBannerWeb = $state('');
  let tExpired = $state('');
  let tBanned = $state('');

  // Alerts state
  let aEnabled = $state(false);
  let aChatID = $state('');
  let aDown = $state(true);
  let aRecover = $state(true);
  let aRegister = $state(false);
  let aInvoice = $state(true);

  // Fase 6: CMS & Global Auto-Replies
  let articles = $state<Array<Record<string, unknown>>>([]);
  let cType = $state<'changelog' | 'faq'>('changelog');
  let cTitle = $state('');
  let cBody = $state('');
  let gReplies = $state<Array<Record<string, unknown>>>([]);
  let grKey = $state('');
  let grMatch = $state<'exact' | 'contains'>('exact');
  let grText = $state('');

  async function load() {
    loading = true;
    error = '';
    try {
      const all = await api.platformSettings();
      const m = all.maintenance ?? {};
      mWebsite = Boolean(m.website);
      mAPI = Boolean(m.api);
      mWA = Boolean(m.whatsapp);
      mTG = Boolean(m.telegram);
      mMsg = String(m.message ?? '');
 savedMaintenance = [mWebsite, mAPI, mWA, mTG];
 const access = all.access ?? {};
 noRegister = Boolean(access.disable_registration);
 noNewBot = Boolean(access.disable_bot_creation);
 noPair = Boolean(access.disable_pairing);
 savedAccess = [noRegister, noNewBot, noPair];
 loaded = true;

      const f = all.feature_flags ?? {};
      fDisabled = Array.isArray(f.disabled_features) ? f.disabled_features.join(', ') : '';
      fMaxMB = Number(f.max_media_mb ?? 25);
      fCooldown = Number(f.command_cooldown_sec ?? 2);
      fRateLimit = Number(f.rate_limit_per_min ?? 30);

      const t = all.templates ?? {};
      tWelcomeTG = String(t.welcome_telegram ?? '');
      tBannerWeb = String(t.banner_website ?? '');
      tExpired = String(t.expired_message ?? '');
      tBanned = String(t.banned_message ?? '');

      const a = all.alerts ?? {};
      aEnabled = Boolean(a.enabled);
      aChatID = String(a.telegram_chat_id ?? '');
      aDown = Boolean(a.notify_on_down ?? true);
      aRecover = Boolean(a.notify_on_recover ?? true);
      aRegister = Boolean(a.notify_on_register);
      aInvoice = Boolean(a.notify_on_invoice ?? true);

      const [arRes, grRes] = await Promise.all([api.cmsArticles(), api.globalReplies()]);
      articles = arRes.items;
      gReplies = grRes.items;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat pengaturan platform';
    } finally {
      loading = false;
    }
  }

  async function save(key: string, value: Record<string, unknown>, label: string) {
    if (!loaded || saving) return;
    if (key === 'maintenance' || key === 'access') {
      const accepted = await askConfirm({ title: 'Terapkan kebijakan global?', message: 'Perubahan berlaku ke layanan terkait setelah sinkronisasi.', confirmLabel: 'Terapkan', danger: Object.values(value).some(v => v === true) });
      if (!accepted) return;
    }
    saving = key;
    try {
      await api.savePlatformSetting(key, value);
      if (key === 'maintenance') savedMaintenance = [mWebsite, mAPI, mWA, mTG];
      if (key === 'access') savedAccess = [noRegister, noNewBot, noPair];
      toast(`${label} berhasil disimpan`, 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : `Gagal menyimpan ${label}`, 'error');
    } finally {
      saving = '';
    }
  }

  function downloadBackup() {
    window.open('/api/owner/backup/export', '_blank', 'noopener');
    toast('Menyiapkan file backup JSON...', 'info');
  }

  async function addArticle(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.createCMSArticle({ type: cType, title: cTitle.trim(), body_md: cBody.trim(), published: true });
      cTitle = '';
      cBody = '';
      articles = (await api.cmsArticles()).items;
      toast('Artikel CMS diterbitkan', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menerbitkan artikel', 'error');
    }
  }

  async function delArticle(id: number) {
    try {
      await api.deleteCMSArticle(id);
      articles = (await api.cmsArticles()).items;
      toast('Artikel dihapus', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus artikel', 'error');
    }
  }

  async function addGlobalReply(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.saveGlobalReply({ keyword: grKey.trim(), reply_text: grText.trim(), match_type: grMatch, is_active: true });
      grKey = '';
      grText = '';
      gReplies = (await api.globalReplies()).items;
      toast('Global auto-reply disimpan', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan global auto-reply', 'error');
    }
  }

  async function delGlobalReply(id: number) {
    try {
      await api.deleteGlobalReply(id);
      gReplies = (await api.globalReplies()).items;
      toast('Global auto-reply dihapus', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus global auto-reply', 'error');
    }
  }

  onMount(() => {
    void load();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Kontrol Platform</h1>
    <p class="page-sub">Atur kebijakan, akses, konten dan batas penggunaan seluruh ekosistem.</p>
  </div>
  <div class="row">
    <button class="btn" onclick={downloadBackup}>Backup Database (JSON)</button>
    <button class="btn" onclick={() => void load()} disabled={loading}>Refresh</button>
  </div>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

<div class="platform-summary">
  {#each serviceNames as service, i}
    {const live = $derived(snapshot?.services.find(s => s.name === service))}
    <div class="card service-summary">
      <span class="service-symbol">{['WEB','API','WA','TG'][i]}</span>
      <div><strong>{['Website','API Go','WhatsApp','Telegram'][i]}</strong>
        <div class="muted">{live ? live.status === 'ok' ? 'Terjangkau' : live.status : 'Belum ada probe'}</div>
      </div>
      <span class="badge {savedMaintenance[i] ? 'badge-warn' : 'badge-ok'}">{loaded ? savedMaintenance[i] ? 'Maintenance' : 'Aktif' : '—'}</span>
      {#if live?.meta?.settings_loaded_at}<span class="sync-note">Sinkron {formatDateTime(String(live.meta.settings_loaded_at))}</span>{/if}
    </div>
  {/each}
</div>
<div class="card platform-card">
  <div class="row" style="justify-content: space-between; margin-bottom: 10px;">
    <div class="card-title" style="margin: 0;">Global Maintenance Mode</div>
    {#if mWebsite || mAPI || mWA || mTG}
      <span class="badge badge-warn">Maintenance Aktif</span>
    {:else}
      <span class="badge badge-ok">Normal</span>
    {/if}
  </div>
  <p class="page-sub">Aktifkan pemeliharaan secara terpisah. Panel Owner dapat tetap membuka kembali layanan.</p>
  <div class="switch-grid">
    <label class="switch-row"><span><strong>Website</strong><small>Halaman publik & dashboard</small></span><input class="switch" type="checkbox" bind:checked={mWebsite} /></label>
    <label class="switch-row"><span><strong>API Go</strong><small>Endpoint pengguna</small></span><input class="switch" type="checkbox" bind:checked={mAPI} /></label>
    <label class="switch-row"><span><strong>WhatsApp</strong><small>Pesan & perintah bot</small></span><input class="switch" type="checkbox" bind:checked={mWA} /></label>
    <label class="switch-row"><span><strong>Telegram</strong><small>Perintah bot Telegram</small></span><input class="switch" type="checkbox" bind:checked={mTG} /></label>
  </div>
  <div class="field">
    <label for="m-msg">Pesan Maintenance</label>
    <input id="m-msg" class="input" bind:value={mMsg} />
  </div>
  <button
    class="btn btn-primary"
    disabled={!loaded || loading || !!saving}
    onclick={() =>
      void save(
        'maintenance',
        { website: mWebsite, api: mAPI, whatsapp: mWA, telegram: mTG, message: mMsg },
        'Maintenance Mode'
      )}
  >
    Simpan Maintenance Mode
  </button>
</div>

<div class="card platform-card">
  <div class="row" style="justify-content:space-between"><h2 class="card-title">Akses & onboarding</h2><span class="badge {savedAccess.some(Boolean) ? 'badge-warn' : 'badge-ok'}">{savedAccess.some(Boolean) ? 'Terbatas' : 'Terbuka'}</span></div>
  <p class="page-sub">Tutup sementara pendaftaran dan penambahan bot baru tanpa menghapus akun atau sesi yang ada.</p>
  <div class="switch-grid">
    <label class="switch-row"><span><strong>Tutup pendaftaran</strong><small>Website</small></span><input class="switch" type="checkbox" bind:checked={noRegister} /></label>
    <label class="switch-row"><span><strong>Tutup pembuatan bot</strong><small>Website / Telegram / WA</small></span><input class="switch" type="checkbox" bind:checked={noNewBot} /></label>
    <label class="switch-row"><span><strong>Tutup pairing baru</strong><small>Semua jalur pairing WhatsApp</small></span><input class="switch" type="checkbox" bind:checked={noPair} /></label>
  </div>
  <button class="btn btn-primary" disabled={!loaded || loading || !!saving} onclick={() => void save('access',{disable_registration:noRegister,disable_bot_creation:noNewBot,disable_pairing:noPair},'Akses platform')}>Terapkan akses</button>
</div>

<div class="platform-columns">
  <div class="card">
    <div class="card-title">Fitur & batas penggunaan</div>
    <div class="field">
      <label for="f-dis">Fitur Dimatikan Global (pisah koma)</label>
      <input id="f-dis" class="input mono" bind:value={fDisabled} placeholder="downloader, bratvid, sticker, pair" />
    </div>
    <div class="detail-grid">
      <div class="field" style="margin: 0;"><label for="f-mb">Max Media (MB)</label><input id="f-mb" class="input" type="number" min="1" max="50" bind:value={fMaxMB} /></div>
      <div class="field" style="margin: 0;"><label for="f-cd">Cooldown (detik)</label><input id="f-cd" class="input" type="number" min="0" max="600" bind:value={fCooldown} /></div>
      <div class="field" style="margin: 0;"><label for="f-rl">Rate Limit / menit</label><input id="f-rl" class="input" type="number" min="1" max="10000" bind:value={fRateLimit} /></div>
    </div>
    <button
      class="btn btn-primary"
      disabled={!loaded || loading || !!saving}
      onclick={() =>
        void save(
          'feature_flags',
          {
            disabled_features: fDisabled.split(',').map((s) => s.trim()).filter(Boolean),
            max_media_mb: Number(fMaxMB) || 25,
            command_cooldown_sec: Number(fCooldown) || 0,
            rate_limit_per_min: Number(fRateLimit) || 30,
          },
          'Feature Flags'
        )}
    >
      Simpan Feature Flags
    </button>
  </div>

  <div class="card">
    <div class="card-title">Alert Telegram Owner</div>
    <p class="page-sub">Notifikasi kesehatan, registrasi, dan invoice. Memerlukan OWNER_ALERT_TELEGRAM_TOKEN atau TELEGRAM_BOT_TOKEN pada server Owner.</p>
    <div class="row" style="gap: 14px; margin-bottom: 10px;">
      <label class="row"><input type="checkbox" bind:checked={aEnabled} /> Aktifkan Alert</label>
    </div>
    <div class="field">
      <label for="a-chat">Telegram Chat ID Owner</label>
      <input id="a-chat" class="input mono" bind:value={aChatID} placeholder="123456789" />
    </div>
    <div class="row" style="gap: 14px; margin-bottom: 12px; font-size: 12px;">
      <label class="row"><input type="checkbox" bind:checked={aDown} /> Layanan Down</label>
      <label class="row"><input type="checkbox" bind:checked={aRecover} /> Pulih</label>
      <label class="row"><input type="checkbox" bind:checked={aRegister} /> User Baru</label>
      <label class="row"><input type="checkbox" bind:checked={aInvoice} /> Invoice</label>
    </div>
    <button
      class="btn btn-primary"
      disabled={!loaded || loading || !!saving}
      onclick={() =>
        void save(
          'alerts',
          {
            enabled: aEnabled,
            telegram_chat_id: aChatID.trim(),
            notify_on_down: aDown,
            notify_on_recover: aRecover,
            notify_on_register: aRegister,
            notify_on_invoice: aInvoice,
          },
          'Alert Settings'
        )}
    >
      Simpan Konfigurasi Alert
    </button>
  </div>
</div>

<div class="card">
  <div class="card-title">Template Pesan Global & Banner Website</div>
  <div class="detail-grid">
    <div class="field" style="margin: 0;"><label for="t-ban">Banner Website</label><input id="t-ban" class="input" bind:value={tBannerWeb} placeholder="(kosong = tidak tampil)" /></div>
    <div class="field" style="margin: 0;"><label for="t-wt">Welcome Telegram</label><input id="t-wt" class="input" bind:value={tWelcomeTG} /></div>
    <div class="field" style="margin: 0;"><label for="t-exp">Pesan Expired</label><input id="t-exp" class="input" bind:value={tExpired} /></div>
    <div class="field" style="margin: 0;"><label for="t-bnd">Pesan Banned</label><input id="t-bnd" class="input" bind:value={tBanned} /></div>
  </div>
  <button
    class="btn btn-primary"
    disabled={!loaded || loading || !!saving}
    onclick={() =>
      void save(
        'templates',
        {
          welcome_telegram: tWelcomeTG,
          banner_website: tBannerWeb,
          expired_message: tExpired,
          banned_message: tBanned,
        },
        'Template Pesan'
      )}
  >
    Simpan Template
  </button>
</div>

<div class="platform-columns" style="margin-top:16px">
  <div class="card">
    <div class="card-title">FAQ & Changelog Website ({articles.length})</div>
    <form style="display: flex; flex-direction: column; gap: 8px; margin-bottom: 10px;" onsubmit={addArticle}>
      <div class="row">
        <select class="select" bind:value={cType}>
          <option value="changelog">changelog</option>
          <option value="faq">faq</option>
        </select>
        <input class="input" style="flex: 1;" bind:value={cTitle} placeholder="Judul update / pertanyaan..." required />
      </div>
      <textarea class="input" style="min-height: 58px;" bind:value={cBody} placeholder="Isi artikel..." required></textarea>
      <button class="btn btn-sm btn-primary" type="submit">Terbitkan</button>
    </form>
    {#each articles as a (String(a.id))}
      <div style="border-top: 1px solid var(--border); padding: 8px 0;">
        <div class="row" style="justify-content: space-between;">
          <span><span class="badge badge-accent">{a.type}</span> <strong style="margin-left: 6px;">{a.title}</strong></span>
          <button class="btn btn-sm btn-danger" onclick={() => void delArticle(Number(a.id))}>Hapus</button>
        </div>
        <div class="muted" style="font-size: 12px; margin-top: 4px; white-space: pre-wrap;">{a.body_md}</div>
      </div>
    {:else}
      <div class="muted" style="font-size: 12px;">Belum ada artikel FAQ/Changelog.</div>
    {/each}
  </div>

  <div class="card">
    <div class="card-title">Auto-reply WhatsApp & Telegram ({gReplies.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={addGlobalReply}>
      <input class="input mono" style="width: 120px;" bind:value={grKey} placeholder="keyword" required />
      <select class="select" bind:value={grMatch}>
        <option value="exact">exact</option>
        <option value="contains">contains</option>
      </select>
      <input class="input" style="flex: 1; min-width: 120px;" bind:value={grText} placeholder="Balasan global..." required />
      <button class="btn btn-sm btn-primary" type="submit">Simpan</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Keyword</th><th>Match</th><th>Balasan</th><th></th></tr></thead>
        <tbody>
          {#each gReplies as gr (String(gr.id))}
            <tr>
              <td class="mono">{gr.keyword}</td>
              <td><span class="badge badge-muted">{gr.match_type}</span></td>
              <td style="max-width: 240px; word-break: break-word;">{gr.reply_text}</td>
              <td><button class="btn btn-sm btn-danger" onclick={() => void delGlobalReply(Number(gr.id))}>Hapus</button></td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada global auto-reply.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>
