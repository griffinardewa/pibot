<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { toast, askConfirm } from '../lib/ui.svelte';

  // Live logs
  let logFiles = $state<Array<{ name: string; source: string; size_bytes: number; mod_time: string }>>([]);
  let selectedLog = $state('');
  let logSearch = $state('');
  let logLines = $state<string[]>([]);
  let logsLoading = $state(false);

  // Broadcasts
  let broadcasts = $state<Array<Record<string, unknown>>>([]);
  let bChannel = $state('all');
  let bSegment = $state('all');
  let bTitle = $state('');
  let bMsg = $state('');
 let bBusy = $state(false);
 let tTenant = $state('');

  // Support Tickets
  let tickets = $state<Array<Record<string, unknown>>>([]);
  let jobs = $state<Array<Record<string, unknown>>>([]);
  let jobBusy = $state('');
  let crmNotes = $state<Array<Record<string, unknown>>>([]);
  let nTenant = $state('');
  let nTags = $state('');
  let nNote = $state('');
  let tSubject = $state('');
  let tMsg = $state('');
  let activeTicket = $state<{ ticket: Record<string, unknown>; messages: Array<Record<string, unknown>> } | null>(null);
  let replyText = $state('');

  async function loadAll() {
    try {
      const [lf, bc, tk, jb, cn] = await Promise.all([api.logFiles(), api.broadcasts(), api.tickets(), api.jobs(), api.crmNotes()]);
      logFiles = lf.files;
      if (!selectedLog && logFiles.length > 0) {
        selectedLog = logFiles[0].name;
      }
      broadcasts = bc.items;
      tickets = tk.items;
      jobs = jb.items;
      crmNotes = cn.items;
      if (selectedLog) await loadTail();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat data Ops', 'error');
    }
  }

  async function loadTail() {
    if (!selectedLog) return;
    logsLoading = true;
    try {
      const res = await api.logTail(selectedLog, logSearch.trim(), 200);
      logLines = res.lines;
    } catch {
      logLines = [];
    } finally {
      logsLoading = false;
    }
  }

  async function sendBroadcast(e: SubmitEvent) {
    e.preventDefault();
    const confirmed = await askConfirm({title:'Terbitkan pengumuman?', message:'Pengumuman akan tersedia di inbox pengguna yang sesuai channel dan segmen.', confirmLabel:'Terbitkan'});
    if (!confirmed) return;
    bBusy = true;
    try {
      await api.createBroadcast({ channel: bChannel, target_segment: bSegment, title: bTitle.trim(), message: bMsg.trim(), status: 'published' });
      bTitle = '';
      bMsg = '';
      toast('Pengumuman tersedia di inbox target', 'ok');
      const bc = await api.broadcasts();
      broadcasts = bc.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal membuat broadcast', 'error');
    } finally { bBusy = false; }
  }

  async function newTicket(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.createTicket({ tenant_id: tTenant.trim(), subject: tSubject.trim(), message: tMsg.trim(), category: 'general', priority: 'normal' });
      tSubject = '';
      tMsg = '';
      toast('Tiket baru dibuat', 'ok');
      const tk = await api.tickets();
      tickets = tk.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal membuat tiket', 'error');
    }
  }

  async function openTicket(id: number) {
    try {
      activeTicket = await api.ticketDetail(id);
      replyText = '';
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat tiket', 'error');
    }
  }

  async function sendReply(close = false) {
    if (!activeTicket || !replyText.trim()) return;
    const id = Number(activeTicket.ticket.id);
    try {
      await api.replyTicket(id, replyText.trim(), close ? 'closed' : 'replied');
      replyText = '';
      activeTicket = await api.ticketDetail(id);
      const tk = await api.tickets();
      tickets = tk.items;
      toast('Balasan tiket tersimpan', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal membalas tiket', 'error');
    }
  }

  async function cleanTempMedia() {
    try {
      const res = await api.cleanupTemp();
      toast(`${res.removed} folder temp media dibersihkan`, 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal membersihkan temp media', 'error');
    }
  }

  async function toggleJob(id: string, enabled: boolean) {
    jobBusy = id;
    try {
      await api.toggleJob(id, enabled);
      const jb = await api.jobs();
      jobs = jb.items;
      toast(`Job "${id}" ${enabled ? 'diaktifkan' : 'dimatikan'}`, 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mengubah status job', 'error');
    } finally {
      jobBusy = '';
    }
  }

  async function addCRM(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.addCRMNote({ tenant_id: nTenant.trim(), tags: nTags.trim(), note: nNote.trim() });
      nTenant = '';
      nTags = '';
      nNote = '';
      crmNotes = (await api.crmNotes()).items;
      toast('Catatan CRM disimpan', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan catatan CRM', 'error');
    }
  }

  async function runJob(id: string) {
    jobBusy = id;
    try {
      const res = await api.runJobNow(id);
      const jb = await api.jobs();
      jobs = jb.items;
      toast(res.message || `Job "${id}" selesai`, 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menjalankan job', 'error');
    } finally {
      jobBusy = '';
    }
  }

  onMount(() => {
    void loadAll();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Ops, Live Logs, Broadcast & Support</h1>
    <p class="page-sub">Baca log runtime, kirim pengumuman massal, dan kelola tiket bantuan</p>
  </div>
  <div class="row">
    <button class="btn" onclick={() => void cleanTempMedia()}>Bersihkan Temp Media</button>
    <button class="btn" onclick={() => void loadAll()}>Refresh Semua</button>
  </div>
</div>

<div class="card" style="margin-bottom: 16px;">
  <div class="card-title">Task Scheduler & Otomasi Sistem</div>
  <div class="table-wrap">
    <table>
      <thead><tr><th>Job</th><th>Interval</th><th>Status</th><th>Terakhir Jalan</th><th>Hasil</th><th>Aksi</th></tr></thead>
      <tbody>
        {#each jobs as j (String(j.id))}
          <tr>
            <td><strong>{j.name}</strong><div class="muted mono" style="font-size: 11px;">{j.id}</div></td>
            <td class="mono">{Math.round(Number(j.interval_sec) / 60)} mnt</td>
            <td><span class="badge {j.enabled ? 'badge-ok' : 'badge-muted'}">{j.enabled ? 'aktif' : 'off'}</span></td>
            <td class="muted">{j.last_run_at ? formatDateTime(String(j.last_run_at)) : '—'}</td>
            <td class="mono muted" style="font-size: 11px;">{j.last_error || j.last_status}</td>
            <td>
              <div class="row" style="gap: 4px;">
                <button class="btn btn-sm" disabled={jobBusy === String(j.id)} onclick={() => void toggleJob(String(j.id), !Boolean(j.enabled))}>
                  {j.enabled ? 'Matikan' : 'Aktifkan'}
                </button>
                <button class="btn btn-sm btn-primary" disabled={jobBusy === String(j.id)} onclick={() => void runJob(String(j.id))}>
                  Run Now
                </button>
              </div>
            </td>
          </tr>
        {:else}
          <tr><td colspan="6" class="empty">Belum ada job terjadwal.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

<div class="card" style="margin-bottom: 16px;">
  <div class="row" style="justify-content: space-between; margin-bottom: 8px;">
    <div class="card-title" style="margin: 0;">Live Runtime Log Viewer</div>
    <div class="row">
      <select class="select mono" bind:value={selectedLog} onchange={() => void loadTail()}>
        {#each logFiles as f (f.name)}
          <option value={f.name}>{f.source}/{f.name} ({Math.round(f.size_bytes / 1024)} KB)</option>
        {:else}
          <option value="">Belum ada file .log</option>
        {/each}
      </select>
      <input class="input" bind:value={logSearch} placeholder="Filter teks / ERROR..." />
      <button class="btn btn-sm btn-primary" onclick={() => void loadTail()} disabled={logsLoading}>Tail</button>
    </div>
  </div>
  <pre class="json-pre" style="max-height: 260px; overflow: auto;">{logLines.length ? logLines.join('\n') : 'Tidak ada baris log.'}</pre>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px;">
  <div class="card">
    <div class="card-title">Broadcast & Pengumuman Massal</div>
    <form style="display: flex; flex-direction: column; gap: 8px; margin-bottom: 12px;" onsubmit={sendBroadcast}>
      <div class="row">
        <select class="select" bind:value={bChannel}>
          <option value="all">Semua Channel</option>
          <option value="website">Website</option>
          <option value="telegram">Telegram</option>
          <option value="whatsapp">WhatsApp</option>
        </select>
        <select class="select" bind:value={bSegment}>
          <option value="all">Semua User</option>
          <option value="paid">Hanya Paid</option>
          <option value="free">Hanya Free</option>
          <option value="expiring_soon">Expired ≤3 Hari</option>
          <option value="offline_bots">Bot Offline</option>
        </select>
      </div>
      <input class="input" bind:value={bTitle} placeholder="Judul pengumuman" required />
      <textarea class="input" style="min-height: 60px;" bind:value={bMsg} placeholder="Isi pengumuman..." required></textarea>
      <button class="btn btn-primary" disabled={bBusy} type="submit">{bBusy ? 'Menerbitkan...' : 'Terbitkan ke inbox'}</button>
    </form>

    {#each broadcasts as b (String(b.id))}
      <div style="border-top: 1px solid var(--border); padding: 8px 0;">
        <div class="row" style="justify-content: space-between;">
          <strong>{b.title}</strong>
          <span class="badge badge-accent">{b.target_segment} ({formatNum(Number(b.recipient_count))})</span>
        </div>
        <div class="muted" style="font-size: 12px;">{b.message}</div>
        <div class="muted mono" style="font-size: 11px;">{b.channel} · {b.status} · {formatDateTime(String(b.created_at))}</div>
      </div>
    {:else}
      <div class="muted" style="font-size: 12px;">Belum ada riwayat broadcast.</div>
    {/each}
  </div>

  <div class="card">
    <div class="card-title">Support Tickets Inbox ({tickets.length})</div>
    <p class="page-sub">Tiket Website, /lapor Telegram dan .bot lapor WhatsApp.</p>
    <form class="row" style="margin-bottom: 10px;" onsubmit={newTicket}>
      <input class="input" style="flex: 1;" bind:value={tTenant} placeholder="Tenant ID (opsional)" />
      <input class="input" style="flex: 1;" bind:value={tSubject} placeholder="Subjek tiket..." required />
      <input class="input" style="flex: 1;" bind:value={tMsg} placeholder="Pesan awal..." required />
      <button class="btn btn-sm btn-primary" type="submit">Buat</button>
    </form>

    <div class="table-wrap">
      <table>
        <thead><tr><th>Subjek</th><th>Status</th><th>Aksi</th></tr></thead>
        <tbody>
          {#each tickets as t (String(t.id))}
            <tr>
              <td>
                <strong>{t.subject}</strong>
                <div class="muted mono" style="font-size: 11px;">#{t.id} · {t.tenant_id || 'internal'}</div>
              </td>
              <td><span class="badge {t.status === 'open' ? 'badge-warn' : t.status === 'closed' ? 'badge-muted' : 'badge-ok'}">{t.status}</span></td>
              <td><button class="btn btn-sm" onclick={() => void openTicket(Number(t.id))}>Buka</button></td>
            </tr>
          {:else}
            <tr><td colspan="3" class="empty">Inbox tiket kosong.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card" style="margin-top: 16px;">
  <div class="card-title">CRM User Notes & Tagging ({crmNotes.length})</div>
  <form class="row" style="margin-bottom: 10px;" onsubmit={addCRM}>
    <input class="input mono" style="width: 140px;" bind:value={nTenant} placeholder="Tenant ID" required />
    <input class="input" style="width: 150px;" bind:value={nTags} placeholder="Tags (VIP, beta)" />
    <input class="input" style="flex: 1; min-width: 160px;" bind:value={nNote} placeholder="Catatan internal..." required />
    <button class="btn btn-sm btn-primary" type="submit">Simpan Catatan</button>
  </form>
  <div class="table-wrap">
    <table>
      <thead><tr><th>Tenant</th><th>Tags</th><th>Catatan</th><th>Waktu</th></tr></thead>
      <tbody>
        {#each crmNotes as cn (String(cn.id))}
          <tr>
            <td class="mono">{cn.tenant_id}</td>
            <td><span class="badge badge-accent">{cn.tags || '—'}</span></td>
            <td>{cn.note}</td>
            <td class="muted">{formatDateTime(String(cn.created_at))}</td>
          </tr>
        {:else}
          <tr><td colspan="4" class="empty">Belum ada catatan CRM.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

{#if activeTicket}
  <div class="modal-backdrop" role="dialog" aria-modal="true">
    <div class="modal" style="max-width: 620px;">
      <div class="row" style="justify-content: space-between; margin-bottom: 12px;">
        <div>
          <h2 style="margin: 0; font-size: 17px;">#{activeTicket.ticket.id} — {activeTicket.ticket.subject}</h2>
          <div class="muted mono">Status: {activeTicket.ticket.status}</div>
        </div>
        <button class="btn btn-sm" onclick={() => (activeTicket = null)}>Tutup</button>
      </div>
      <div style="display: flex; flex-direction: column; gap: 8px; max-height: 280px; overflow-y: auto; margin-bottom: 12px;">
        {#each activeTicket.messages as m (String(m.id))}
          <div class="card" style="padding: 10px 12px;">
            <div class="row" style="justify-content: space-between; font-size: 11px; margin-bottom: 4px;">
              <span class="badge {m.sender_type === 'owner' ? 'badge-accent' : 'badge-muted'}">{m.sender_type}</span>
              <span class="muted">{formatDateTime(String(m.created_at))}</span>
            </div>
            <div style="font-size: 13px; white-space: pre-wrap;">{m.message}</div>
          </div>
        {/each}
      </div>
      <textarea class="input" style="width: 100%; min-height: 68px; margin-bottom: 8px;" bind:value={replyText} placeholder="Tulis balasan owner..."></textarea>
      <div class="row" style="justify-content: flex-end;">
        <button class="btn btn-sm" onclick={() => void sendReply(true)}>Balas & Tutup</button>
        <button class="btn btn-sm btn-primary" onclick={() => void sendReply(false)}>Kirim Balasan</button>
      </div>
    </div>
  </div>
{/if}
