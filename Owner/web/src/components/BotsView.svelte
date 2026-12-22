<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';
  import type { BotDetail, BotList } from '../lib/types';

  let list = $state<BotList>({ total: 0, limit: 50, offset: 0, items: [] });
  let query = $state('');
  let status = $state('');
  let pool = $state('');
  let loading = $state(false);
  let busyBotId = $state('');
  let error = $state('');
  let detail = $state<BotDetail | null>(null);
  let detailLoading = $state(false);
  let editLabel = $state('');
  let editPool = $state('free');
  let plans = $state<string[]>(['free', 'paid']);
  let editPrefix = $state('.');
  let editScope = $state<'semua' | 'grup' | 'pribadi'>('semua');
  let editPublic = $state(true);
  let editGroup = $state(true);
  let editStickerName = $state('');
  let editStickerPub = $state('');
  let editDisabled = $state('');
  let editOwnerWA = $state('');
  let editAllowedWA = $state('');
  let editOwnerTG = $state('');
  let editAllowedTG = $state('');

  function syncBotForm(d: BotDetail) {
    editLabel = d.bot.label;
    editPool = d.bot.pool;
    editPrefix = d.bot.command_prefix || '.';
    editScope = d.bot.scope === 'grup' || d.bot.scope === 'pribadi' ? d.bot.scope : 'semua';
    editPublic = d.bot.public_features;
    editGroup = d.bot.group_enabled;
    editStickerName = d.bot.sticker_pack_name ?? '';
    editStickerPub = d.bot.sticker_pack_publisher ?? '';
    editDisabled = (d.bot.disabled_features ?? []).join(', ');
    editOwnerWA = (d.owner_wa_jids ?? []).join(', ');
    editAllowedWA = (d.allowed_wa_jids ?? []).join(', ');
    editOwnerTG = (d.owner_telegram_ids ?? []).join(', ');
    editAllowedTG = (d.allowed_telegram_ids ?? []).join(', ');
  }

  function splitCSV(raw: string): string[] {
    return raw.split(',').map((s) => s.trim()).filter(Boolean);
  }

  function splitInts(raw: string): number[] {
    return splitCSV(raw).map((s) => Number.parseInt(s, 10)).filter((n) => Number.isFinite(n));
  }

  function statusBadge(s: string): string {
    if (s === 'connected') return 'badge-ok';
    if (s === 'pairing' || s === 'reconnecting') return 'badge-warn';
    if (s === 'disconnected' || s === 'logged_out') return 'badge-bad';
    return 'badge-muted';
  }

  async function load(offset = 0) {
    loading = true;
    error = '';
    try {
      list = await api.bots({ q: query.trim(), status, pool, limit: 50, offset });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat daftar bot';
    } finally {
      loading = false;
    }
  }

  async function openDetail(id: string) {
    detailLoading = true;
    error = '';
    try {
      const d = await api.botDetail(id);
      detail = d;
      syncBotForm(d);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal memuat detail bot';
      error = msg;
      toast(msg, 'error');
    } finally {
      detailLoading = false;
    }
  }

  async function setPower(botId: string, label: string, next: 'active' | 'paused' | 'safe') {
    const ok = await askConfirm({
      title: 'Ubah Mode Power Bot',
      message: `Ubah power_level bot "${label}" menjadi "${next}"? Perubahan ini akan dicatat di audit log.`,
      confirmLabel: `Set ${next}`,
      danger: next === 'paused',
    });
    if (!ok) return;

    busyBotId = botId;
    error = '';
    try {
      await api.setBotPower(botId, next);
      toast(`Power bot "${label}" diubah ke ${next}`, 'ok');
      await load(list.offset);
      if (detail?.bot.id === botId) {
        detail = await api.botDetail(botId);
      }
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal mengubah status power bot';
      error = msg;
      toast(msg, 'error');
    } finally {
      busyBotId = '';
    }
  }

  async function releaseLease(botId: string, label: string) {
    const ok = await askConfirm({
      title: 'Release Lease Instance',
      message: `Lepas lease instance yang aktif untuk bot "${label}"? Gunakan hanya jika lease macet.`,
      confirmLabel: 'Release Lease',
      danger: true,
    });
    if (!ok) return;

    busyBotId = botId;
    try {
      await api.releaseBotLease(botId);
      toast(`Lease bot "${label}" berhasil dilepas`, 'ok');
      await load(list.offset);
      if (detail?.bot.id === botId) {
        detail = await api.botDetail(botId);
      }
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal melepas lease', 'error');
    } finally {
      busyBotId = '';
    }
  }

  async function dispatchCmd(botId: string, label: string, cmd: 'restart' | 'logout') {
    const ok = await askConfirm({
      title: cmd === 'logout' ? 'Force Logout Bot WA' : 'Force Reconnect Bot WA',
      message: `Kirim perintah "${cmd}" ke bot "${label}" melalui Event Bus?`,
      confirmLabel: cmd === 'logout' ? 'Logout Bot' : 'Reconnect',
      danger: cmd === 'logout',
    });
    if (!ok) return;
    busyBotId = botId;
    try {
      await api.sendBotCommand(botId, cmd);
      toast(`Perintah "${cmd}" dikirim ke bot "${label}"`, 'ok');
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mengirim perintah bot', 'error');
    } finally {
      busyBotId = '';
    }
  }

  async function togglePower(botId: string, label: string, current: string) {
    await setPower(botId, label, current === 'paused' ? 'active' : 'paused');
  }

  async function saveBotConfig() {
    if (!detail) return;
    busyBotId = detail.bot.id;
    try {
      await api.updateBotConfig(detail.bot.id, {
        label: editLabel.trim(),
        pool: editPool,
        power_level: (detail.bot.power_level === 'paused' || detail.bot.power_level === 'safe' ? detail.bot.power_level : 'active'),
        public_features: editPublic,
        group_enabled: editGroup,
        command_prefix: editPrefix.trim() || '.',
        scope: editScope,
        sticker_pack_name: editStickerName.trim(),
        sticker_pack_publisher: editStickerPub.trim(),
        disabled_features: splitCSV(editDisabled),
        owner_wa_jids: splitCSV(editOwnerWA),
        allowed_wa_jids: splitCSV(editAllowedWA),
        owner_telegram_ids: splitInts(editOwnerTG),
        allowed_telegram_ids: splitInts(editAllowedTG),
      });
      const fresh = await api.botDetail(detail.bot.id);
      detail = fresh;
      syncBotForm(fresh);
      toast(`Konfigurasi bot "${fresh.bot.label}" disimpan`, 'ok');
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan konfigurasi bot', 'error');
    } finally {
      busyBotId = '';
    }
  }

  async function removeBot() {
    if (!detail) return;
    const label = detail.bot.label;
    const ok = await askConfirm({
      title: 'Hapus Bot Permanen',
      message: `Hapus bot "${label}" beserta seluruh kebijakan, grup, dan log terkait?`,
      confirmLabel: 'Hapus Bot',
      danger: true,
    });
    if (!ok) return;
    busyBotId = detail.bot.id;
    try {
      await api.deleteBot(detail.bot.id);
      detail = null;
      toast(`Bot "${label}" dihapus permanen`, 'ok');
      await load(0);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus bot', 'error');
    } finally {
      busyBotId = '';
    }
  }

  onMount(() => {
    void api.plans().then(res => { plans = res.items.map(item => String(item.id)); }).catch(() => {});
    void load(0);
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Profil & Fleet Bot</h1>
    <p class="page-sub">Total instance bot: {formatNum(list.total)}</p>
  </div>
  <form
    class="row"
    onsubmit={(e) => {
      e.preventDefault();
      void load(0);
    }}
  >
    <input class="input" bind:value={query} placeholder="Cari label, nomor, JID, owner..." />
    <select class="select" bind:value={status} onchange={() => void load(0)}>
      <option value="">Semua Status</option>
      <option value="connected">Connected</option>
      <option value="pairing">Pairing</option>
      <option value="reconnecting">Reconnecting</option>
      <option value="pending">Pending</option>
      <option value="disconnected">Disconnected</option>
    </select>
    <select class="select" bind:value={pool} onchange={() => void load(0)}>
      <option value="">Semua Pool</option>
      {#each plans as code}<option value={code}>{code}</option>{/each}
    </select>
    <button class="btn btn-primary" type="submit" disabled={loading}>Filter</button>
  </form>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

<div class="table-wrap">
  <table>
    <thead>
      <tr>
        <th>Bot & Label</th>
        <th>Pemilik</th>
        <th>Nomor WA / JID</th>
        <th>Status & Lease</th>
        <th>Profil Akses</th>
        <th>Diperbarui</th>
        <th>Aksi</th>
      </tr>
    </thead>
    <tbody>
      {#each list.items as b (b.id)}
        <tr>
          <td>
            <div style="font-weight: 600;">{b.label}</div>
            <div class="muted mono">{b.id}</div>
          </td>
          <td>
            <div>{b.owner_name || '—'}</div>
            <div class="muted mono">{b.owner_email || b.tenant_id}</div>
          </td>
          <td class="mono">
            <div>{b.phone_number || '—'}</div>
            <div class="muted">{b.wa_jid || '—'}</div>
          </td>
          <td>
            <div class="row" style="gap: 4px; margin-bottom: 4px;">
              <span class="badge {statusBadge(b.status)}">{b.status}</span>
              <span class="badge {b.lease_active ? 'badge-ok' : 'badge-muted'}">
                {b.lease_active ? 'lease aktif' : 'no lease'}
              </span>
            </div>
            <div class="muted mono">pool: {b.pool} · power: {b.power_level}</div>
          </td>
          <td class="mono">
            <div>prefix: <strong>{b.command_prefix}</strong> · scope: {b.scope}</div>
            <div class="muted">
              nonaktif: {b.disabled_features?.length ? b.disabled_features.join(', ') : 'tidak ada'}
            </div>
          </td>
          <td class="muted">{formatDateTime(b.updated_at)}</td>
          <td>
            <div class="row" style="gap: 6px;">
              <button class="btn btn-sm" onclick={() => void openDetail(b.id)} disabled={detailLoading}>
                Detail
              </button>
              <button
                class="btn btn-sm"
                disabled={busyBotId === b.id}
                onclick={() => void togglePower(b.id, b.label, b.power_level)}
              >
                {b.power_level === 'paused' ? 'Resume' : 'Pause'}
              </button>
            </div>
          </td>
        </tr>
      {:else}
        <tr><td colspan="7" class="empty">{loading ? 'Memuat...' : 'Tidak ada bot ditemukan.'}</td></tr>
      {/each}
    </tbody>
  </table>
</div>

{#if list.total > list.limit}
  <div class="pagination">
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
    <div class="modal" style="max-width: 820px;">
      <div class="row" style="justify-content: space-between; margin-bottom: 14px;">
        <div>
          <h2 style="margin: 0; font-size: 19px;">{detail.bot.label}</h2>
          <div class="muted mono">{detail.bot.id} · Pemilik: {detail.bot.owner_email || detail.bot.tenant_id}</div>
        </div>
        <div class="row">
          {#each ['active', 'safe', 'paused'] as mode (mode)}
            <button
              class="btn btn-sm {detail.bot.power_level === mode ? (mode === 'paused' ? 'btn-danger' : 'btn-primary') : ''}"
              disabled={busyBotId === detail.bot.id || detail.bot.power_level === mode}
              onclick={() => detail && void setPower(detail.bot.id, detail.bot.label, mode as 'active' | 'paused' | 'safe')}
            >
              {mode}
            </button>
          {/each}
          {#if detail.bot.lease_active}
            <button
              class="btn btn-sm btn-danger"
              disabled={busyBotId === detail.bot.id}
              onclick={() => detail && void releaseLease(detail.bot.id, detail.bot.label)}
            >
              Release Lease
            </button>
          {/if}
          <button
            class="btn btn-sm"
            disabled={busyBotId === detail.bot.id}
            onclick={() => detail && void dispatchCmd(detail.bot.id, detail.bot.label, 'restart')}
          >
            Reconnect
          </button>
          <button
            class="btn btn-sm btn-danger"
            disabled={busyBotId === detail.bot.id}
            onclick={() => detail && void dispatchCmd(detail.bot.id, detail.bot.label, 'logout')}
          >
            Logout WA
          </button>
          <button class="btn btn-sm" onclick={() => (detail = null)}>Tutup</button>
        </div>
      </div>

      <div class="card" style="margin-bottom: 12px;">
        <div class="card-title">Identitas & Lease Instance</div>
        <div class="detail-grid" style="margin-bottom: 0;">
          <div><div class="kv-label">Status</div><span class="badge {statusBadge(detail.bot.status)}">{detail.bot.status}</span></div>
          <div><div class="kv-label">Power / Pool</div><div class="kv-val mono">{detail.bot.power_level} / {detail.bot.pool}</div></div>
          <div><div class="kv-label">Nomor WA</div><div class="kv-val mono">{detail.bot.phone_number || '—'}</div></div>
          <div><div class="kv-label">WA JID</div><div class="kv-val mono">{detail.bot.wa_jid || '—'}</div></div>
          <div><div class="kv-label">Device JID</div><div class="kv-val mono">{detail.bot.wa_device_jid || '—'}</div></div>
          <div>
            <div class="kv-label">Lease Instance</div>
            <div class="kv-val mono">{detail.bot.lease_instance_id || '—'}</div>
            <div class="muted" style="font-size: 11px;">
              {detail.bot.lease_active ? `Aktif s/d ${formatDateTime(detail.bot.lease_expires_at)}` : 'Tidak aktif'}
            </div>
          </div>
        </div>
      </div>

      <div class="card" style="margin-bottom: 12px;">
        <div class="card-title">Edit Profil, Kebijakan Akses & Allowlist</div>
        <div class="detail-grid">
          <div class="field" style="margin: 0;"><label for="b-label">Label Bot</label><input id="b-label" class="input" bind:value={editLabel} /></div>
          <div class="field" style="margin: 0;">
            <label for="b-pool">Pool</label>
            <select id="b-pool" class="select" bind:value={editPool}>
              {#each [...new Set([...plans, editPool])] as code}<option value={code}>{code}</option>{/each}
            </select>
          </div>
          <div class="field" style="margin: 0;"><label for="b-pfx">Prefix</label><input id="b-pfx" class="input mono" bind:value={editPrefix} /></div>
          <div class="field" style="margin: 0;">
            <label for="b-scope">Scope</label>
            <select id="b-scope" class="select" bind:value={editScope}>
              <option value="semua">semua</option>
              <option value="grup">grup</option>
              <option value="pribadi">pribadi</option>
            </select>
          </div>
          <div class="field" style="margin: 0;"><label for="b-sn">Sticker Pack</label><input id="b-sn" class="input" bind:value={editStickerName} /></div>
          <div class="field" style="margin: 0;"><label for="b-sp">Sticker Publisher</label><input id="b-sp" class="input" bind:value={editStickerPub} /></div>
        </div>
        <div class="row" style="gap: 14px; margin-bottom: 10px;">
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={editPublic} /> public_features</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={editGroup} /> group_enabled</label>
        </div>
        <div class="field"><label for="b-dis">Disabled Features (pisah koma)</label><input id="b-dis" class="input mono" bind:value={editDisabled} placeholder="brat, downloader" /></div>
        <div class="detail-grid">
          <div class="field" style="margin: 0;"><label for="b-owa">Owner WA JIDs (pisah koma)</label><input id="b-owa" class="input mono" bind:value={editOwnerWA} /></div>
          <div class="field" style="margin: 0;"><label for="b-awa">Allowed WA JIDs (pisah koma)</label><input id="b-awa" class="input mono" bind:value={editAllowedWA} /></div>
          <div class="field" style="margin: 0;"><label for="b-otg">Owner Telegram IDs (pisah koma)</label><input id="b-otg" class="input mono" bind:value={editOwnerTG} /></div>
          <div class="field" style="margin: 0;"><label for="b-atg">Allowed Telegram IDs (pisah koma)</label><input id="b-atg" class="input mono" bind:value={editAllowedTG} /></div>
        </div>
        <div class="row" style="justify-content: space-between; margin-top: 10px;">
          <button class="btn btn-sm btn-primary" disabled={busyBotId === detail.bot.id} onclick={() => void saveBotConfig()}>
            Simpan Konfigurasi Bot
          </button>
          <button class="btn btn-sm btn-danger" disabled={busyBotId === detail.bot.id} onclick={() => void removeBot()}>
            Hapus Bot Permanen
          </button>
        </div>
      </div>

      <div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: 12px;">
        <div class="card">
          <div class="card-title">Top Fitur (7 Hari)</div>
          {#each detail.top_features as f (f.feature)}
            <div class="row" style="justify-content: space-between; font-size: 12px; margin-bottom: 4px;">
              <span class="mono">{f.feature}</span>
              <span class="mono muted">{formatNum(f.hits)} ({f.avg_latency_ms.toFixed(0)}ms)</span>
            </div>
          {:else}
            <div class="muted" style="font-size: 12px;">Belum ada data.</div>
          {/each}
        </div>
        <div class="card">
          <div class="card-title">Top Grup (7 Hari)</div>
          {#each detail.top_groups as g (g.group_jid)}
            <div class="row" style="justify-content: space-between; font-size: 12px; margin-bottom: 4px;">
              <span class="mono" style="overflow: hidden; text-overflow: ellipsis; max-width: 150px;">{g.group_jid}</span>
              <span class="mono muted">{formatNum(g.messages)}</span>
            </div>
          {:else}
            <div class="muted" style="font-size: 12px;">Belum ada data.</div>
          {/each}
        </div>
        <div class="card">
          <div class="card-title">Top User (7 Hari)</div>
          {#each detail.top_users as u (u.user_jid)}
            <div class="row" style="justify-content: space-between; font-size: 12px; margin-bottom: 4px;">
              <span class="mono" style="overflow: hidden; text-overflow: ellipsis; max-width: 150px;">{u.user_jid}</span>
              <span class="mono muted">{formatNum(u.commands)} cmd</span>
            </div>
          {:else}
            <div class="muted" style="font-size: 12px;">Belum ada data.</div>
          {/each}
        </div>
      </div>
    </div>
  </div>
{/if}
