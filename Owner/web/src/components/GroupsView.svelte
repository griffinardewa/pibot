<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';
  import type { GroupDetail, GroupList } from '../lib/types';

  let list = $state<GroupList>({ total: 0, limit: 50, offset: 0, items: [] });
  let query = $state('');
  let botId = $state('');
  let loading = $state(false);
  let error = $state('');
  let detail = $state<GroupDetail | null>(null);
  let detailLoading = $state(false);
  let resetting = $state(false);
  let arKeyword = $state('');
  let arReply = $state('');
  let arMatch = $state<'exact' | 'contains'>('exact');
  let gActive = $state(false);
  let gMode = $state('aktif');
  let gWelcome = $state(false);
  let gGoodbye = $state(false);
  let gAntiLink = $state(false);
  let gAntiSpam = $state(false);
  let gAntiToxic = $state(false);
  let gAntiVirtex = $state(false);
  let gAntiSticker = $state(false);
  let gAutoKick = $state(false);
  let gMaxWarn = $state(3);
  let gRules = $state('');

  function syncGroupForm(d: GroupDetail) {
    const g = d.group;
    gActive = g.active;
    gMode = g.mode || 'aktif';
    gWelcome = g.welcome;
    gGoodbye = g.goodbye;
    gAntiLink = g.anti_link;
    gAntiSpam = g.anti_spam;
    gAntiToxic = g.anti_toxic;
    gAntiVirtex = g.anti_virtex;
    gAntiSticker = g.anti_sticker_spam;
    gAutoKick = g.auto_kick;
    gMaxWarn = g.max_warnings || 3;
    gRules = g.rules_text ?? '';
  }

  async function load(offset = 0) {
    loading = true;
    error = '';
    try {
      list = await api.groups({ q: query.trim(), bot_id: botId.trim(), limit: 50, offset });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat daftar grup WA';
    } finally {
      loading = false;
    }
  }

  async function openDetail(bId: string, gJID: string) {
    detailLoading = true;
    error = '';
    try {
      const d = await api.groupDetail(bId, gJID);
      detail = d;
      syncGroupForm(d);
    } catch (err) {
      const msg = err instanceof Error ? err.message : 'Gagal memuat detail grup';
      error = msg;
      toast(msg, 'error');
    } finally {
      detailLoading = false;
    }
  }

  async function resetWarnings(userJID?: string) {
    if (!detail) return;
    const scope = userJID ? `user "${userJID}"` : 'SEMUA user di grup ini';
    const ok = await askConfirm({
      title: 'Reset Peringatan Grup',
      message: `Hapus peringatan (warn) untuk ${scope}? Dicatat di audit log.`,
      confirmLabel: 'Reset Warn',
      danger: true,
    });
    if (!ok) return;

    resetting = true;
    try {
      const res = await api.resetGroupWarnings(detail.group.bot_id, detail.group.group_jid, userJID);
      toast(`${res.removed} peringatan dihapus`, 'ok');
      detail = await api.groupDetail(detail.group.bot_id, detail.group.group_jid);
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mereset peringatan', 'error');
    } finally {
      resetting = false;
    }
  }

  async function saveGroupConfig() {
    if (!detail) return;
    resetting = true;
    try {
      await api.updateGroupConfig({
        bot_id: detail.group.bot_id,
        group_jid: detail.group.group_jid,
        active: gActive,
        mode: gMode.trim() || 'aktif',
        welcome: gWelcome,
        goodbye: gGoodbye,
        anti_link: gAntiLink,
        anti_spam: gAntiSpam,
        anti_toxic: gAntiToxic,
        anti_virtex: gAntiVirtex,
        anti_sticker_spam: gAntiSticker,
        auto_kick: gAutoKick,
        max_warnings: Number(gMaxWarn) || 3,
        rules_text: gRules,
      });
      const fresh = await api.groupDetail(detail.group.bot_id, detail.group.group_jid);
      detail = fresh;
      syncGroupForm(fresh);
      toast('Konfigurasi moderasi grup disimpan', 'ok');
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan konfigurasi grup', 'error');
    } finally {
      resetting = false;
    }
  }

  async function addAutoReply(e: SubmitEvent) {
    e.preventDefault();
    if (!detail || !arKeyword.trim() || !arReply.trim()) return;
    resetting = true;
    try {
      await api.upsertGroupAutoReply({
        bot_id: detail.group.bot_id,
        group_jid: detail.group.group_jid,
        keyword: arKeyword.trim(),
        reply_text: arReply.trim(),
        match_type: arMatch,
      });
      arKeyword = '';
      arReply = '';
      detail = await api.groupDetail(detail.group.bot_id, detail.group.group_jid);
      toast('Auto-reply berhasil disimpan', 'ok');
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan auto-reply', 'error');
    } finally {
      resetting = false;
    }
  }

  async function removeAutoReply(id: number) {
    if (!detail) return;
    resetting = true;
    try {
      await api.deleteGroupAutoReply(id);
      detail = await api.groupDetail(detail.group.bot_id, detail.group.group_jid);
      toast('Auto-reply dihapus', 'ok');
      await load(list.offset);
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus auto-reply', 'error');
    } finally {
      resetting = false;
    }
  }

  onMount(() => {
    void load(0);
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Monitoring Grup WhatsApp</h1>
    <p class="page-sub">Total grup terpantau: {formatNum(list.total)}</p>
  </div>
  <form
    class="row"
    onsubmit={(e) => {
      e.preventDefault();
      void load(0);
    }}
  >
    <input class="input" bind:value={query} placeholder="Cari nama grup, JID, bot..." />
    <input class="input" bind:value={botId} placeholder="Filter Bot ID" />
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
        <th>Grup</th>
        <th>Bot / Owner</th>
        <th>Anggota</th>
        <th>Proteksi Aktif</th>
        <th>Warn / Reply</th>
        <th>Aksi</th>
      </tr>
    </thead>
    <tbody>
      {#each list.items as g (`${g.bot_id}:${g.group_jid}`)}
        <tr>
          <td>
            <div style="font-weight: 600;">{g.subject || '(Tanpa Nama)'}</div>
            <div class="muted mono">{g.group_jid}</div>
          </td>
          <td>
            <div>{g.bot_label || g.bot_id}</div>
            <div class="muted mono">{g.owner_email || g.tenant_id}</div>
          </td>
          <td class="mono">{formatNum(g.participant_count)}</td>
          <td>
            <div class="chip-list">
              {#if g.active}<span class="badge badge-ok">{g.mode}</span>{:else}<span class="badge badge-muted">off</span>{/if}
              {#if g.anti_link}<span class="chip">anti-link</span>{/if}
              {#if g.anti_spam}<span class="chip">anti-spam</span>{/if}
              {#if g.anti_toxic}<span class="chip">anti-toxic</span>{/if}
              {#if g.anti_virtex}<span class="chip">anti-virtex</span>{/if}
              {#if g.anti_sticker_spam}<span class="chip">anti-stiker</span>{/if}
              {#if g.auto_kick}<span class="chip">auto-kick</span>{/if}
              {#if g.welcome}<span class="chip">welcome</span>{/if}
              {#if g.goodbye}<span class="chip">goodbye</span>{/if}
            </div>
          </td>
          <td class="mono">{g.warning_count} warn · {g.auto_reply_count} reply</td>
          <td>
            <button
              class="btn btn-sm"
              disabled={detailLoading}
              onclick={() => void openDetail(g.bot_id, g.group_jid)}
            >
              Detail
            </button>
          </td>
        </tr>
      {:else}
        <tr><td colspan="6" class="empty">{loading ? 'Memuat...' : 'Belum ada data grup WhatsApp.'}</td></tr>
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
          <h2 style="margin: 0; font-size: 18px;">{detail.group.subject || '(Tanpa Nama)'}</h2>
          <div class="muted mono">{detail.group.group_jid} · Bot: {detail.group.bot_label || detail.group.bot_id}</div>
        </div>
        <div class="row">
          {#if detail.warnings.length > 0}
            <button class="btn btn-sm btn-danger" disabled={resetting} onclick={() => void resetWarnings()}>
              Reset Semua Warn
            </button>
          {/if}
          <button class="btn btn-sm" onclick={() => (detail = null)}>Tutup</button>
        </div>
      </div>

      <div class="card" style="margin-bottom: 12px;">
        <div class="card-title">Kontrol Moderasi & Aturan Grup</div>
        <div class="row" style="gap: 12px; margin-bottom: 10px;">
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gActive} /> Aktif</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gWelcome} /> Welcome</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gGoodbye} /> Goodbye</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAntiLink} /> Anti-Link</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAntiSpam} /> Anti-Spam</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAntiToxic} /> Anti-Toxic</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAntiVirtex} /> Anti-Virtex</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAntiSticker} /> Anti-Stiker</label>
          <label class="row" style="font-size: 12px;"><input type="checkbox" bind:checked={gAutoKick} /> Auto-Kick</label>
        </div>
        <div class="row" style="margin-bottom: 10px;">
          <input class="input mono" style="width: 140px;" bind:value={gMode} placeholder="Mode (aktif)" />
          <input class="input" style="width: 120px;" type="number" min="1" bind:value={gMaxWarn} placeholder="Max Warn" />
          <button class="btn btn-sm btn-primary" disabled={resetting} onclick={() => void saveGroupConfig()}>
            Simpan Pengaturan Grup
          </button>
        </div>
        <textarea class="input" style="width: 100%; min-height: 60px; font-size: 12px;" bind:value={gRules} placeholder="Aturan grup (rules_text)..."></textarea>
      </div>

      <div class="card-title" style="margin-bottom: 6px;">Peringatan Aktif ({detail.warnings.length})</div>
      <div class="table-wrap" style="margin-bottom: 14px;">
        <table>
          <thead>
            <tr>
              <th>User JID</th>
              <th>Alasan</th>
              <th>Waktu</th>
              <th>Aksi</th>
            </tr>
          </thead>
          <tbody>
            {#each detail.warnings as w (w.id)}
              <tr>
                <td class="mono">{w.user_jid}</td>
                <td>{w.reason || '—'}</td>
                <td class="muted">{formatDateTime(w.created_at)}</td>
                <td>
                  <button class="btn btn-sm" disabled={resetting} onclick={() => void resetWarnings(w.user_jid)}>
                    Reset
                  </button>
                </td>
              </tr>
            {:else}
              <tr><td colspan="4" class="empty">Tidak ada peringatan aktif.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>

      <div class="card-title" style="margin-bottom: 6px;">Auto-Replies ({detail.auto_replies.length})</div>
      <form class="row" style="margin-bottom: 8px;" onsubmit={addAutoReply}>
        <input class="input mono" style="width: 140px;" bind:value={arKeyword} placeholder="Keyword" required />
        <select class="select" bind:value={arMatch}>
          <option value="exact">exact</option>
          <option value="contains">contains</option>
        </select>
        <input class="input" style="flex: 1;" bind:value={arReply} placeholder="Teks balasan..." required />
        <button class="btn btn-sm btn-primary" type="submit" disabled={resetting}>Simpan</button>
      </form>
      <div class="table-wrap" style="margin-bottom: 14px;">
        <table>
          <thead>
            <tr>
              <th>Keyword</th>
              <th>Match</th>
              <th>Balasan</th>
              <th>Aksi</th>
            </tr>
          </thead>
          <tbody>
            {#each detail.auto_replies as a (a.id)}
              <tr>
                <td class="mono">{a.keyword}</td>
                <td><span class="badge badge-muted">{a.match_type}</span></td>
                <td style="max-width: 340px; word-break: break-word;">{a.reply_text}</td>
                <td><button class="btn btn-sm btn-danger" disabled={resetting} onclick={() => void removeAutoReply(a.id)}>Hapus</button></td>
              </tr>
            {:else}
              <tr><td colspan="4" class="empty">Belum ada auto-reply.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>

      <div class="card-title" style="margin-bottom: 6px;">Log Moderasi Grup ({detail.mod_logs.length})</div>
      <div class="table-wrap">
        <table>
          <thead>
            <tr>
              <th>Waktu</th>
              <th>Aksi</th>
              <th>User JID</th>
              <th>Alasan</th>
            </tr>
          </thead>
          <tbody>
            {#each detail.mod_logs as m (m.id)}
              <tr>
                <td class="muted">{formatDateTime(m.created_at)}</td>
                <td><span class="badge badge-warn">{m.action}</span></td>
                <td class="mono">{m.user_jid || '—'}</td>
                <td>{m.reason || '—'}</td>
              </tr>
            {:else}
              <tr><td colspan="4" class="empty">Belum ada log moderasi.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    </div>
  </div>
{/if}
