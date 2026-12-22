<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';

  let ipRules = $state<Array<Record<string, unknown>>>([]);
  let domainRules = $state<Array<Record<string, unknown>>>([]);
  let logins = $state<Array<Record<string, unknown>>>([]);
  let loading = $state(false);

  // IP form
  let ipCIDR = $state('');
  let ipAction = $state<'block' | 'allow'>('block');
  let ipReason = $state('');
  let ipHours = $state('');

  // Domain form
  let domPattern = $state('');
  let domAction = $state<'block' | 'allow'>('block');
  let domReason = $state('');

  async function loadAll() {
    loading = true;
    try {
      const [ip, dm, lg] = await Promise.all([api.ipRules(), api.domainRules(), api.loginHistory(100)]);
      ipRules = ip.items;
      domainRules = dm.items;
      logins = lg.items;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat data keamanan', 'error');
    } finally {
      loading = false;
    }
  }

  async function addIP(e: SubmitEvent) {
    e.preventDefault();
    try {
      const hours = ipHours.trim() ? Number.parseInt(ipHours.trim(), 10) : null;
      await api.addIPRule({
        cidr: ipCIDR.trim(),
        action: ipAction,
        reason: ipReason.trim(),
        expires_hours: hours && hours > 0 ? hours : null,
      });
      ipCIDR = '';
      ipReason = '';
      ipHours = '';
      toast('Aturan IP WAF ditambahkan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'IP/CIDR tidak valid', 'error');
    }
  }

  async function removeIP(id: number, cidr: string) {
    const ok = await askConfirm({ title: 'Hapus Aturan IP', message: `Hapus aturan WAF untuk "${cidr}"?`, confirmLabel: 'Hapus', danger: true });
    if (!ok) return;
    try {
      await api.deleteIPRule(id);
      toast('Aturan IP dihapus', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus aturan IP', 'error');
    }
  }

  async function addDomain(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.saveDomainRule({ pattern: domPattern.trim(), action: domAction, reason: domReason.trim() });
      domPattern = '';
      domReason = '';
      toast('Aturan domain disimpan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan aturan domain', 'error');
    }
  }

  async function removeDomain(pattern: string) {
    try {
      await api.deleteDomainRule(pattern);
      toast(`Domain "${pattern}" dihapus`, 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus domain', 'error');
    }
  }

  onMount(() => {
    void loadAll();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Keamanan, WAF & Riwayat Login</h1>
    <p class="page-sub">Aturan IP untuk Owner dan API Website, filter domain pada bot WA/Telegram, dan audit login Owner.</p>
  </div>
  <button class="btn" onclick={() => void loadAll()} disabled={loading}>Refresh</button>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px; margin-bottom: 16px;">
  <div class="card">
    <div class="card-title">WAF — IP / CIDR Rules ({ipRules.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={addIP}>
      <input class="input mono" style="flex: 1; min-width: 120px;" bind:value={ipCIDR} placeholder="1.2.3.4 atau 10.0.0.0/24" required />
      <select class="select" bind:value={ipAction}>
        <option value="block">block</option>
        <option value="allow">allow</option>
      </select>
      <input class="input" style="width: 110px;" bind:value={ipReason} placeholder="Alasan" />
      <input class="input" style="width: 75px;" type="number" min="1" bind:value={ipHours} placeholder="Jam" />
      <button class="btn btn-sm btn-primary" type="submit">Simpan</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>CIDR / IP</th><th>Aksi</th><th>Alasan</th><th></th></tr></thead>
        <tbody>
          {#each ipRules as r (String(r.id))}
            <tr>
              <td class="mono">{r.cidr}</td>
              <td><span class="badge {r.action === 'block' ? 'badge-bad' : 'badge-ok'}">{r.action}</span></td>
              <td class="muted">{r.reason || '—'}</td>
              <td><button class="btn btn-sm btn-danger" onclick={() => void removeIP(Number(r.id), String(r.cidr))}>Hapus</button></td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada aturan IP WAF.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-title">Domain Blacklist / Whitelist ({domainRules.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={addDomain}>
      <input class="input mono" style="flex: 1; min-width: 130px;" bind:value={domPattern} placeholder="phishing.xyz" required />
      <select class="select" bind:value={domAction}>
        <option value="block">block</option>
        <option value="allow">allow</option>
      </select>
      <input class="input" style="width: 120px;" bind:value={domReason} placeholder="Alasan" />
      <button class="btn btn-sm btn-primary" type="submit">Simpan</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Pattern Domain</th><th>Aksi</th><th>Alasan</th><th></th></tr></thead>
        <tbody>
          {#each domainRules as d (String(d.pattern))}
            <tr>
              <td class="mono">{d.pattern}</td>
              <td><span class="badge {d.action === 'block' ? 'badge-bad' : 'badge-ok'}">{d.action}</span></td>
              <td class="muted">{d.reason || '—'}</td>
              <td><button class="btn btn-sm btn-danger" onclick={() => void removeDomain(String(d.pattern))}>Hapus</button></td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada aturan domain global.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card">
  <div class="card-title">Riwayat Login & Perangkat ({logins.length})</div>
  <div class="table-wrap">
    <table>
      <thead><tr><th>Waktu</th><th>Email</th><th>IP</th><th>Status</th><th>Keterangan</th><th>User-Agent</th></tr></thead>
      <tbody>
        {#each logins as l (String(l.id))}
          <tr>
            <td class="muted">{formatDateTime(String(l.created_at))}</td>
            <td class="mono">{l.email}</td>
            <td class="mono">{l.ip}</td>
            <td><span class="badge {l.success ? 'badge-ok' : 'badge-bad'}">{l.success ? 'sukses' : 'gagal'}</span></td>
            <td class="muted">{l.reason || '—'}</td>
            <td class="mono muted" style="max-width: 240px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap;" title={String(l.user_agent)}>
              {l.user_agent || '—'}
            </td>
          </tr>
        {:else}
          <tr><td colspan="6" class="empty">Belum ada riwayat login tercatat.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>
