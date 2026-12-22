<script lang="ts">
  import { onMount } from 'svelte';
  import { api, downloadCSV, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';
  import type { UserDetail, UserList } from '../lib/types';

  let list = $state<UserList>({ total: 0, limit: 50, offset: 0, items: [] });
  let query = $state('');
  let plan = $state('');
  let loading = $state(false);
  let error = $state('');
  let detail = $state<UserDetail | null>(null);
  let detailLoading = $state(false);
  let editPlan = $state('free');
  let plans = $state<string[]>(['free','paid']);
  let editExpiryDate = $state('');
  let editName = $state('');
  let editEmail = $state('');
  let editRole = $state<'user' | 'owner'>('user');
  let editWAPhone = $state('');
  let editActiveBotID = $state('');
  let newPassword = $state('');
  let savingPlan = $state(false);
  let savingProfile = $state(false);
  let revoking = $state(false);

  async function load(offset = 0) {
    loading = true;
    error = '';
    try {
      list = await api.users({ q: query.trim(), plan, limit: 50, offset });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat daftar user';
    } finally {
      loading = false;
    }
  }

  async function openDetail(id: string) {
    detailLoading = true;
    error = '';
    try {
      const d = await api.userDetail(id);
      detail = d;
      editPlan = d.user.plan;
      editExpiryDate = d.user.expires_at ? d.user.expires_at.slice(0, 10) : '';
      editName = d.user.name;
      editEmail = d.user.email;
      editRole = d.user.role === 'owner' ? 'owner' : 'user';
      editWAPhone = d.user.personal_wa_phone ?? '';
      editActiveBotID = d.user.active_bot_id ?? '';
      newPassword = '';
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat detail user';
    } finally {
      detailLoading = false;
    }
  }

  function addDaysToExpiry(days: number) {
    const base = editExpiryDate ? new Date(`${editExpiryDate}T23:59:59Z`) : new Date();
    const start = Number.isNaN(base.getTime()) || base.getTime() < Date.now() ? new Date() : base;
    start.setUTCDate(start.getUTCDate() + days);
    editExpiryDate = start.toISOString().slice(0, 10);
  }

  async function savePlan() {
    if (!detail) return;
    const expiresAt = editExpiryDate.trim() ? new Date(`${editExpiryDate.trim()}T23:59:59Z`).toISOString() : null;
    const ok = await askConfirm({
      title: 'Ubah Plan & Masa Aktif',
      message: `Simpan plan "${editPlan}" (${editExpiryDate ? `expired ${editExpiryDate}` : 'tanpa batas'}) untuk "${detail.user.name}"?`,
      confirmLabel: 'Simpan Plan',
    });
    if (!ok) return;
    savingPlan = true;
    error = '';
    try {
      await api.updateUserPlan(detail.user.id, { plan: editPlan, expires_at: expiresAt });
      detail = await api.userDetail(detail.user.id);
      editExpiryDate = detail.user.expires_at ? detail.user.expires_at.slice(0, 10) : '';
      toast(`Plan "${detail.user.name}" diperbarui ke ${editPlan}`, 'ok');
      await load(list.offset);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal mengubah plan user';
      error = msg;
      toast(msg, 'error');
    } finally {
      savingPlan = false;
    }
  }

  async function revokeSessions() {
    if (!detail) return;
    const ok = await askConfirm({
      title: 'Force Logout Semua Sesi',
      message: `Cabut semua sesi web aktif (${detail.user.active_sessions}) milik "${detail.user.name}"?`,
      confirmLabel: 'Revoke Sesi',
      danger: true,
    });
    if (!ok) return;
    revoking = true;
    try {
      const res = await api.revokeUserSessions(detail.user.id);
      toast(`${res.removed} sesi web berhasil dicabut`, 'ok');
      detail = await api.userDetail(detail.user.id);
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mencabut sesi', 'error');
    } finally {
      revoking = false;
    }
  }

  async function saveProfile() {
    if (!detail) return;
    savingProfile = true;
    try {
      await api.updateUserProfile(detail.user.id, {
        name: editName.trim(),
        email: editEmail.trim(),
        role: editRole,
        personal_wa_phone: editWAPhone.trim(),
        active_bot_id: editActiveBotID.trim(),
      });
      detail = await api.userDetail(detail.user.id);
      toast('Profil user berhasil diperbarui', 'ok');
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memperbarui profil user', 'error');
    } finally {
      savingProfile = false;
    }
  }

  async function resetPassword() {
    if (!detail) return;
    if (newPassword.length < 6) {
      toast('Password baru minimal 6 karakter', 'error');
      return;
    }
    const ok = await askConfirm({
      title: 'Reset Password User',
      message: `Ganti password akun "${detail.user.email}" sekarang? Dicatat di audit log.`,
      confirmLabel: 'Reset Password',
      danger: true,
    });
    if (!ok) return;
    savingProfile = true;
    try {
      await api.setUserPassword(detail.user.id, newPassword);
      newPassword = '';
      toast('Password user berhasil direset', 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mereset password', 'error');
    } finally {
      savingProfile = false;
    }
  }

  async function removeUser() {
    if (!detail) return;
    const name = detail.user.name;
    const ok = await askConfirm({
      title: 'Hapus User Permanen',
      message: `Hapus akun "${name}" beserta SELURUH bot dan sesinya secara permanen? Tindakan ini tidak bisa dibatalkan.`,
      confirmLabel: 'Hapus Permanen',
      danger: true,
    });
    if (!ok) return;
    savingProfile = true;
    try {
      await api.deleteUser(detail.user.id);
      detail = null;
      toast(`User "${name}" dihapus permanen`, 'ok');
      await load(0);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus user', 'error');
    } finally {
      savingProfile = false;
    }
  }

  function exportCSV() {
    if (list.items.length === 0) {
      toast('Tidak ada data user untuk diekspor', 'info');
      return;
    }
    downloadCSV(
      'pibot-users.csv',
      ['id', 'name', 'email', 'role', 'plan', 'personal_wa_phone', 'telegram_id', 'telegram_username', 'bot_count', 'active_sessions', 'expires_at', 'created_at'],
      list.items.map((u) => [
        u.id, u.name, u.email, u.role, u.plan,
        u.personal_wa_phone ?? '', u.telegram_id ?? '', u.telegram_username ?? '',
        u.bot_count, u.active_sessions, u.expires_at ?? '', u.created_at,
      ])
    );
    toast('CSV daftar user berhasil diunduh', 'ok');
  }

  onMount(() => {
    void api.plans().then(res => { plans = res.items.map(item => String(item.id)); }).catch(() => {});
    void load(0);
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Data User & Tenant</h1>
    <p class="page-sub">Total terdaftar: {formatNum(list.total)} akun</p>
  </div>
  <form
    class="row"
    onsubmit={(e) => {
      e.preventDefault();
      void load(0);
    }}
  >
    <input class="input" bind:value={query} placeholder="Cari nama, email, WA, Tele..." />
    <select class="select" bind:value={plan} onchange={() => void load(0)}>
      <option value="">Semua Plan</option>
      {#each plans as code}<option value={code}>{code}</option>{/each}
    </select>
    <button class="btn btn-primary" type="submit" disabled={loading}>Cari</button>
    <button class="btn" type="button" onclick={exportCSV} disabled={!list.items.length}>Export CSV</button>
  </form>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th>Nama / Email</th>
        <th>Plan / Role</th>
        <th>WA Pribadi</th>
        <th>Telegram</th>
        <th>Bot</th>
        <th>Sesi Aktif</th>
        <th>Terdaftar</th>
        <th>Aksi</th>
      </tr>
    </thead>
    <tbody>
      {#each list.items as u (u.id)}
        <tr>
          <td>
            <div style="font-weight: 600;">{u.name}</div>
            <div class="muted mono">{u.email}</div>
          </td>
          <td>
            <div class="row" style="gap: 4px;">
              <span class="badge {u.plan === 'free' ? 'badge-muted' : 'badge-accent'}">{u.plan}</span>
              {#if u.role === 'owner'}
                <span class="badge badge-warn">owner</span>
              {/if}
            </div>
          </td>
          <td class="mono">{u.personal_wa_phone || '—'}</td>
          <td class="mono">
            {#if u.telegram_id}
              {u.telegram_username ? `@${u.telegram_username}` : ''} ({u.telegram_id})
            {:else}
              —
            {/if}
          </td>
          <td class="mono">{u.bot_count}</td>
          <td class="mono">{u.active_sessions}</td>
          <td class="muted">{formatDateTime(u.created_at)}</td>
          <td>
            <button class="btn btn-sm" onclick={() => void openDetail(u.id)} disabled={detailLoading}>
              Detail
            </button>
          </td>
        </tr>
      {:else}
        <tr><td colspan="8" class="empty">{loading ? 'Memuat...' : 'Tidak ada user ditemukan.'}</td></tr>
      {/each}
    </tbody>
  </table>
</div>

{#if list.total > list.limit}
  <div class="row" style="justify-content: flex-end; margin-top: 12px;">
    <button class="btn btn-sm" disabled={list.offset === 0} onclick={() => void load(Math.max(0, list.offset - list.limit))}>
      ← Sebelumnya
    </button>
    <span class="muted mono">
      {list.offset + 1}–{Math.min(list.offset + list.items.length, list.total)} / {list.total}
    </span>
    <button
      class="btn btn-sm"
      disabled={list.offset + list.limit >= list.total}
      onclick={() => void load(list.offset + list.limit)}
    >
      Berikutnya →
    </button>
  </div>
{/if}

{#if detail}
  <div class="modal-backdrop" role="dialog" aria-modal="true">
    <div class="modal">
      <div class="row" style="justify-content: space-between; margin-bottom: 14px;">
        <div>
          <h2 style="margin: 0; font-size: 18px;">{detail.user.name}</h2>
          <div class="muted mono">{detail.user.email} · {detail.user.id}</div>
        </div>
        <div class="row">
          <a class="btn btn-sm" href={`/api/owner/users/${encodeURIComponent(detail.user.id)}/export`} target="_blank" rel="noopener">
            Export JSON
          </a>
          <button class="btn btn-sm" onclick={() => (detail = null)}>Tutup</button>
        </div>
      </div>

      <div class="card" style="margin-bottom: 14px;">
        <div class="card-title">Kontrol Plan, Masa Aktif & Sesi Web</div>
        <div class="row" style="margin-bottom: 8px;">
          <select class="select" bind:value={editPlan}>
            {#each [...new Set([...plans, editPlan])] as code}<option value={code}>{code}</option>{/each}
          </select>
          <input class="input" type="date" bind:value={editExpiryDate} aria-label="Tanggal kedaluwarsa" />
          <button class="btn btn-sm btn-primary" onclick={() => void savePlan()} disabled={savingPlan}>
            {savingPlan ? 'Menyimpan...' : 'Simpan'}
          </button>
          <button class="btn btn-sm btn-danger" style="margin-left: auto;" onclick={() => void revokeSessions()} disabled={revoking}>
            Revoke Sesi ({detail.user.active_sessions})
          </button>
        </div>
        <div class="row" style="gap: 6px;">
          <button class="btn btn-sm" type="button" onclick={() => addDaysToExpiry(7)}>+7h</button>
          <button class="btn btn-sm" type="button" onclick={() => addDaysToExpiry(30)}>+30h</button>
          <button class="btn btn-sm" type="button" onclick={() => addDaysToExpiry(90)}>+90h</button>
          <button class="btn btn-sm" type="button" onclick={() => addDaysToExpiry(365)}>+1th</button>
          <button class="btn btn-sm" type="button" onclick={() => (editExpiryDate = '')}>Hapus Expiry</button>
        </div>
      </div>

      <div class="card" style="margin-bottom: 14px;">
        <div class="card-title">Edit Profil, Role & Password</div>
        <div class="detail-grid">
          <div class="field" style="margin: 0;"><label for="u-name">Nama</label><input id="u-name" class="input" bind:value={editName} /></div>
          <div class="field" style="margin: 0;"><label for="u-email">Email</label><input id="u-email" class="input" bind:value={editEmail} /></div>
          <div class="field" style="margin: 0;">
            <label for="u-role">Role</label>
            <select id="u-role" class="select" bind:value={editRole}>
              <option value="user">user</option>
              <option value="owner">owner</option>
            </select>
          </div>
          <div class="field" style="margin: 0;"><label for="u-wa">WA Pribadi</label><input id="u-wa" class="input mono" bind:value={editWAPhone} /></div>
          <div class="field" style="margin: 0;"><label for="u-bot">Active Bot ID</label><input id="u-bot" class="input mono" bind:value={editActiveBotID} /></div>
        </div>
        <div class="row" style="justify-content: space-between; margin-bottom: 10px;">
          <button class="btn btn-sm btn-primary" onclick={() => void saveProfile()} disabled={savingProfile}>
            Simpan Profil
          </button>
          <button class="btn btn-sm btn-danger" onclick={() => void removeUser()} disabled={savingProfile}>
            Hapus User Permanen
          </button>
        </div>
        <div class="row" style="border-top: 1px solid var(--border); padding-top: 10px;">
          <input class="input" type="password" style="flex: 1;" bind:value={newPassword} placeholder="Password baru (min 6 karakter)" />
          <button class="btn btn-sm" onclick={() => void resetPassword()} disabled={savingProfile}>
            Reset Password
          </button>
        </div>
      </div>

      <div class="detail-grid">
        <div class="card">
          <div class="kpi-label">WA Pribadi</div>
          <div class="mono">{detail.user.personal_wa_phone || '—'}</div>
        </div>
        <div class="card">
          <div class="kpi-label">Telegram</div>
          <div class="mono">
            {detail.user.telegram_username ? `@${detail.user.telegram_username}` : '—'}
            {detail.user.telegram_id ? ` (${detail.user.telegram_id})` : ''}
          </div>
        </div>
      </div>

      <div class="card-title">Bot Milik User ({detail.bots.length})</div>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Label</th>
              <th>Nomor WA</th>
              <th>Status</th>
              <th>Prefix / Scope</th>
              <th>Pool</th>
            </tr>
          </thead>
          <tbody>
            {#each detail.bots as b (b.id)}
              <tr>
                <td>
                  <strong>{b.label}</strong>
                  <div class="muted mono">{b.id}</div>
                </td>
                <td class="mono">{b.phone_number || '—'}</td>
                <td><span class="badge {b.status === 'connected' ? 'badge-ok' : 'badge-muted'}">{b.status}</span></td>
                <td class="mono">{b.command_prefix} · {b.scope}</td>
                <td class="mono">{b.pool}</td>
              </tr>
            {:else}
              <tr><td colspan="5" class="empty">Belum memiliki bot.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  </div>
{/if}
