<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import type { AuditLogEntry, AuditLogList } from '../lib/types';

  let list = $state<AuditLogList>({ total: 0, limit: 50, offset: 0, items: [] });
  let tenantId = $state('');
  let botId = $state('');
  let action = $state('');
  let loading = $state(false);
  let error = $state('');
  let selected = $state<AuditLogEntry | null>(null);

  async function load(offset = 0) {
    loading = true;
    error = '';
    try {
      list = await api.logs({
        tenant_id: tenantId.trim(),
        bot_id: botId.trim(),
        action: action.trim(),
        limit: 50,
        offset,
      });
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat audit logs';
    } finally {
      loading = false;
    }
  }

  onMount(() => {
    void load(0);
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Audit Logs</h1>
    <p class="page-sub">Total tercatat: {formatNum(list.total)} kejadian</p>
  </div>
  <form
    class="row"
    onsubmit={(e) => {
      e.preventDefault();
      void load(0);
    }}
  >
    <input class="input" bind:value={tenantId} placeholder="Filter Tenant ID" />
    <input class="input" bind:value={botId} placeholder="Filter Bot ID" />
    <input class="input" bind:value={action} placeholder="Filter Aksi" />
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
        <th>Waktu</th>
        <th>Aksi</th>
        <th>Aktor</th>
        <th>Tenant / Bot</th>
        <th>Detail</th>
      </tr>
    </thead>
    <tbody>
      {#each list.items as log (log.id)}
        <tr>
          <td class="muted">{formatDateTime(log.created_at)}</td>
          <td><span class="badge badge-accent">{log.action}</span></td>
          <td class="mono">
            <div>{log.actor_type}</div>
            <div class="muted">{log.actor_id}</div>
          </td>
          <td class="mono">
            <div>{log.tenant_id}</div>
            <div class="muted">{log.bot_id || '—'}</div>
          </td>
          <td>
            <button class="btn btn-sm" onclick={() => (selected = log)}>Lihat JSON</button>
          </td>
        </tr>
      {:else}
        <tr><td colspan="5" class="empty">{loading ? 'Memuat...' : 'Tidak ada audit log ditemukan.'}</td></tr>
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

{#if selected}
  <div class="modal-backdrop" role="dialog" aria-modal="true">
    <div class="modal" style="max-width: 620px;">
      <div class="row" style="justify-content: space-between; margin-bottom: 12px;">
        <div>
          <h2 style="margin: 0; font-size: 17px;">Audit Log #{selected.id}</h2>
          <div class="muted mono">{selected.action} · {formatDateTime(selected.created_at)}</div>
        </div>
        <button class="btn btn-sm" onclick={() => (selected = null)}>Tutup</button>
      </div>
      <div class="detail-grid">
        <div><div class="kv-label">Aktor</div><div class="kv-val mono">{selected.actor_type} ({selected.actor_id})</div></div>
        <div><div class="kv-label">Tenant / Bot</div><div class="kv-val mono">{selected.tenant_id} / {selected.bot_id || '—'}</div></div>
      </div>
      <div class="kv-label" style="margin-bottom: 6px;">Payload Detail (JSON)</div>
      <pre class="json-pre">{JSON.stringify(selected.detail, null, 2)}</pre>
    </div>
  </div>
{/if}
