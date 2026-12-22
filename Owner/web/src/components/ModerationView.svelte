<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';
  import type { ModerationReport } from '../lib/types';

  let report = $state<ModerationReport | null>(null);
  let loading = $state(false);
  let busy = $state(false);
  let error = $state('');
  let banSubject = $state('');
  let banReason = $state('');
  let banHours = $state('');

  async function load() {
    loading = true;
    error = '';
    try {
      report = await api.moderation(50, 0);
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat data moderasi';
    } finally {
      loading = false;
    }
  }

  async function addBan(e: SubmitEvent) {
    e.preventDefault();
    if (!banSubject.trim()) return;
    busy = true;
    error = '';
    try {
      const hours = banHours.trim() ? Number.parseInt(banHours.trim(), 10) : null;
      const subj = banSubject.trim();
      await api.upsertBan({
        subject: subj,
        reason: banReason.trim(),
        expires_hours: hours && hours > 0 ? hours : null,
      });
      banSubject = '';
      banReason = '';
      banHours = '';
      toast(`Ban global diterapkan untuk ${subj}`, 'ok');
      await load();
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal menambah ban';
      error = msg;
      toast(msg, 'error');
    } finally {
      busy = false;
    }
  }

  async function unban(subject: string) {
    const ok = await askConfirm({
      title: 'Lepas Ban Global',
      message: `Lepas ban global untuk "${subject}"? Aksi ini dicatat di audit log.`,
      confirmLabel: 'Unban',
      danger: true,
    });
    if (!ok) return;
    busy = true;
    error = '';
    try {
      await api.removeBan(subject);
      toast(`Ban global untuk ${subject} dilepas`, 'ok');
      await load();
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal melepas ban';
      error = msg;
      toast(msg, 'error');
    } finally {
      busy = false;
    }
  }

  function editBan(subject: string, reason: string) {
    banSubject = subject;
    banReason = reason;
    banHours = '';
    toast(`Mode edit ban untuk ${subject}`, 'info');
  }

  async function resetQuota(subject: string, dayKey: string) {
    const ok = await askConfirm({
      title: 'Reset Kuota Harian',
      message: `Reset pemakaian kuota hari ${dayKey} untuk "${subject}"? Dicatat di audit log.`,
      confirmLabel: 'Reset Kuota',
      danger: true,
    });
    if (!ok) return;
    busy = true;
    try {
      await api.resetQuota(subject, dayKey);
      toast(`Kuota ${subject} (${dayKey}) berhasil direset`, 'ok');
      await load();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mereset kuota', 'error');
    } finally {
      busy = false;
    }
  }

  onMount(() => {
    void load();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Moderasi, Ban & Kuota</h1>
    <p class="page-sub">Global bans, pemakaian kuota hari ini, dan log moderasi grup terbaru</p>
  </div>
  <button class="btn" onclick={() => void load()} disabled={loading}>Refresh</button>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

<form class="card" style="margin-bottom: 16px;" onsubmit={addBan}>
  <div class="card-title">Tambah Ban Global (Tercatat di Audit Log)</div>
  <div class="row">
    <input class="input" style="flex: 1; min-width: 180px;" bind:value={banSubject} placeholder="Subject (JID / nomor / user ID)" required />
    <input class="input" style="flex: 1; min-width: 180px;" bind:value={banReason} placeholder="Alasan ban" />
    <input class="input" style="width: 130px;" type="number" min="1" bind:value={banHours} placeholder="Jam (kosong=∞)" />
    <button class="btn btn-primary" type="submit" disabled={busy}>Ban Global</button>
  </div>
</form>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; margin-bottom: 16px;">
  <div>
    <div class="card-title" style="margin-bottom: 8px;">Ban Global Aktif ({report?.bans.length ?? 0})</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Subject</th>
            <th>Alasan</th>
            <th>Berakhir</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {#each report?.bans ?? [] as b (b.subject)}
            <tr>
              <td class="mono">{b.subject}</td>
              <td>{b.reason || '—'}</td>
              <td class="muted">{b.expires_at ? formatDateTime(b.expires_at) : 'Permanen'}</td>
              <td>
                <div class="row" style="gap: 4px;">
                  <button class="btn btn-sm" onclick={() => editBan(b.subject, b.reason)} disabled={busy}>
                    Edit
                  </button>
                  <button class="btn btn-sm" onclick={() => void unban(b.subject)} disabled={busy}>
                    Unban
                  </button>
                </div>
              </td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Tidak ada ban aktif.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div>
    <div class="card-title" style="margin-bottom: 8px;">Top Kuota Hari Ini</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr>
            <th>Subject</th>
            <th>Terpakai</th>
            <th>Update</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {#each report?.today_quota ?? [] as q (`${q.day_key}:${q.subject}`)}
            <tr>
              <td class="mono">{q.subject}</td>
              <td class="mono">{formatNum(q.used_count)}</td>
              <td class="muted">{formatDateTime(q.updated_at)}</td>
              <td>
                <button class="btn btn-sm" disabled={busy} onclick={() => void resetQuota(q.subject, q.day_key)}>
                  Reset
                </button>
              </td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada pemakaian kuota hari ini.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card-title" style="margin-bottom: 8px;">Log Moderasi Grup Terbaru</div>
<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th>Waktu</th>
        <th>Bot ID</th>
        <th>Aksi</th>
        <th>Grup / User</th>
        <th>Alasan</th>
      </tr>
    </thead>
    <tbody>
      {#each report?.group_logs ?? [] as g (g.id)}
        <tr>
          <td class="muted">{formatDateTime(g.created_at)}</td>
          <td class="mono">{g.bot_id}</td>
          <td><span class="badge badge-warn">{g.action}</span></td>
          <td class="mono">
            <div>{g.group_jid}</div>
            <div class="muted">{g.user_jid || '—'}</div>
          </td>
          <td>{g.reason || '—'}</td>
        </tr>
      {:else}
        <tr><td colspan="5" class="empty">Belum ada log moderasi grup.</td></tr>
      {/each}
    </tbody>
  </table>
</div>
