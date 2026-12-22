<script lang="ts">
  import { onMount } from 'svelte';
  import { api, formatDateTime, formatNum } from '../lib/api';
  import { askConfirm, toast } from '../lib/ui.svelte';

  let plans = $state<Array<Record<string, unknown>>>([]);
  let promos = $state<Array<Record<string, unknown>>>([]);
  let invoices = $state<Array<Record<string, unknown>>>([]);
  let wallets = $state<Array<Record<string, unknown>>>([]);
  let referrals = $state<Array<Record<string, unknown>>>([]);
  let addons = $state<Array<Record<string, unknown>>>([]);
  let refunds = $state<Array<Record<string, unknown>>>([]);
  let revenue = $state(0);
  let pendingCount = $state(0);
  let paidCount = $state(0);
  let loading = $state(false);

  // Fase 5 forms
  let wTenant = $state('');
  let wDelta = $state(10000);
  let wReason = $state('Top-up manual');
  let rfCode = $state('');
  let rfOwner = $state('');
  let rfPct = $state(10);
  let adTenant = $state('');
  let adType = $state<'extra_bot' | 'extra_quota'>('extra_bot');
  let adQty = $state(1);
  let rfdInv = $state('');
  let rfdAmt = $state(0);
  let rfdReason = $state('');

  // Plan form
  let pID = $state('');
  let pName = $state('');
  let pPrice = $state(25000);
  let pDays = $state(30);
  let pMaxBots = $state(3);
  let pMaxGroups = $state(2);
  let pQuota = $state(500);
 let pAllowed = $state("");
 let pActive = $state(true);
 function editPlan(p: Record<string,unknown>) { pID=String(p.id); pName=String(p.name); pPrice=Number(p.price_idr); pDays=Number(p.duration_days); pMaxBots=Number(p.max_bots); pMaxGroups=Number(p.max_groups ?? 2); pQuota=Number(p.daily_quota); pAllowed=Array.isArray(p.allowed_features)?p.allowed_features.join(", "):""; pActive=Boolean(p.is_active); }

  // Promo form
  let prCode = $state('');
  let prType = $state<'percent' | 'fixed' | 'days'>('percent');
  let prVal = $state(10);
  let prMax = $state(50);

  // Invoice form
  let invTenant = $state('');
  let invPlan = $state('paid');
  let invAmount = $state(25000);
  let invStatus = $state<'pending' | 'paid'>('pending');

  async function loadAll() {
    loading = true;
    try {
      const [pl, pr, iv, wl, rf, ad, rfd] = await Promise.all([
        api.plans(), api.promos(), api.invoices(),
        api.wallets(), api.referrals(), api.addons(), api.refunds(),
      ]);
      plans = pl.items;
      promos = pr.items;
      invoices = iv.items;
      wallets = wl.items;
      referrals = rf.items;
      addons = ad.items;
      refunds = rfd.items;
      revenue = iv.total_revenue_idr;
      pendingCount = iv.pending_count;
      paidCount = iv.paid_count;
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memuat data billing', 'error');
    } finally {
      loading = false;
    }
  }

  async function savePlan(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.savePlan({
        id: pID.trim().toLowerCase(),
        name: pName.trim(),
        price_idr: Number(pPrice) || 0,
        duration_days: Number(pDays) || 0,
        max_bots: Number(pMaxBots),
        max_groups: Number(pMaxGroups),
        daily_quota: Number(pQuota),
        allowed_features: pAllowed.split(",").map(f=>f.trim()).filter(Boolean),
        is_active: pActive,
        sort_order: plans.length + 1,
      });
      pID = '';
      pName = '';
      pAllowed = ""; pActive=true;
      toast('Paket berhasil disimpan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan paket', 'error');
    }
  }

  async function removePlan(id: string) {
    const ok = await askConfirm({ title: 'Hapus Paket', message: `Hapus paket "${id}"?`, confirmLabel: 'Hapus', danger: true });
    if (!ok) return;
    try {
      await api.deletePlan(id);
      toast('Paket dihapus', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus paket', 'error');
    }
  }

  async function savePromo(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.savePromo({
        code: prCode.trim().toUpperCase(),
        discount_type: prType,
        discount_value: Number(prVal) || 0,
        max_uses: Number(prMax) || 0,
        is_active: true,
      });
      prCode = '';
      toast('Kode promo berhasil disimpan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan promo', 'error');
    }
  }

  async function removePromo(code: string) {
    try {
      await api.deletePromo(code);
      toast(`Promo ${code} dihapus`, 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menghapus promo', 'error');
    }
  }

  async function addInvoice(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.createInvoice({
        tenant_id: invTenant.trim(),
        plan_id: invPlan.trim(),
        amount_idr: Number(invAmount) || 0,
        status: invStatus,
        payment_method: 'manual',
      });
      invTenant = '';
      toast('Invoice manual dibuat', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal membuat invoice', 'error');
    }
  }

  async function setInvStatus(id: string, status: string) {
    if (status === 'paid' && !await askConfirm({title:'Aktifkan paket invoice?',message:'Status paid akan mengaktifkan paket dan masa berlaku akun sesuai invoice. Satu invoice hanya diterapkan sekali.',confirmLabel:'Mark Paid'})) return;
    try {
      await api.setInvoiceStatus(id, status);
      toast(`Invoice ${id} → ${status}`, 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mengubah status invoice', 'error');
    }
  }

  async function doAdjustWallet(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.adjustWallet({ tenant_id: wTenant.trim(), delta_idr: Number(wDelta) || 0, reason: wReason.trim() });
      wTenant = '';
      toast('Saldo wallet diperbarui', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mengubah saldo', 'error');
    }
  }

  async function doSaveReferral(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.saveReferral({ code: rfCode.trim().toUpperCase(), owner_tenant_id: rfOwner.trim(), commission_pct: Number(rfPct) || 10, is_active: true });
      rfCode = '';
      rfOwner = '';
      toast('Kode referral disimpan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal menyimpan referral', 'error');
    }
  }

  async function doGrantAddon(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.grantAddon({ tenant_id: adTenant.trim(), addon_type: adType, qty: Number(adQty) || 1 });
      adTenant = '';
      toast('Add-on berhasil diberikan', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal memberi add-on', 'error');
    }
  }

  async function doRefund(e: SubmitEvent) {
    e.preventDefault();
    try {
      await api.createRefund({ invoice_id: rfdInv.trim(), amount_idr: Number(rfdAmt) || 0, reason: rfdReason.trim() });
      rfdInv = '';
      rfdAmt = 0;
      rfdReason = '';
      toast('Refund tercatat di audit log', 'ok');
      await loadAll();
    } catch (err) {
      toast(err instanceof Error ? err.message : 'Gagal mencatat refund', 'error');
    }
  }

  onMount(() => {
    void loadAll();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Billing, Paket & Kode Promo</h1>
    <p class="page-sub">Kelola tier paket dinamis, voucher promo, dan riwayat invoice</p>
  </div>
  <button class="btn" onclick={() => void loadAll()} disabled={loading}>Refresh</button>
</div>

<div class="grid-kpi" style="margin-bottom: 16px;">
  <div class="card"><div class="kpi-label">Total Pendapatan (Paid)</div><div class="kpi-value">Rp {formatNum(revenue)}</div></div>
  <div class="card"><div class="kpi-label">Invoice Lunas</div><div class="kpi-value">{formatNum(paidCount)}</div></div>
  <div class="card"><div class="kpi-label">Invoice Pending</div><div class="kpi-value">{formatNum(pendingCount)}</div></div>
  <div class="card"><div class="kpi-label">Paket Aktif</div><div class="kpi-value">{plans.length}</div></div>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px; margin-bottom: 16px;">
  <div class="card">
    <div class="card-title">Paket Langganan (Plans)</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={savePlan}>
      <input class="input mono" style="width: 85px;" bind:value={pID} placeholder="id" required />
      <input class="input" style="flex: 1; min-width: 100px;" bind:value={pName} placeholder="Nama Paket" required />
      <input class="input" style="width: 95px;" type="number" bind:value={pPrice} placeholder="Harga" />
      <input class="input" style="width: 65px;" type="number" bind:value={pDays} placeholder="Hari" />
      <input class="input" style="width: 65px;" type="number" bind:value={pMaxBots} placeholder="Bot" />
      <input class="input" style="width: 65px;" type="number" min="0" bind:value={pMaxGroups} placeholder="Grup" aria-label="Maksimal grup" />
      <input class="input" style="width: 75px;" type="number" bind:value={pQuota} placeholder="Kuota" />
      <input class="input" style="flex:1;min-width:130px" bind:value={pAllowed} placeholder="Fitur diizinkan (koma; kosong = semua)" aria-label="Fitur diizinkan" />
      <label class="row"><input type="checkbox" bind:checked={pActive}/> Aktif</label>
      <button class="btn btn-sm btn-primary" type="submit">Simpan</button>
    </form>
    <p class="page-sub">Kuota 0 = tanpa batas. Paket free dan paid mengatur tier runtime; paket invoice lain menggunakan tier paid.</p>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Paket</th><th>Harga</th><th>Limit</th><th></th></tr></thead>
        <tbody>
          {#each plans as p (String(p.id))}
            <tr>
              <td><strong>{p.name}</strong><div class="muted mono">{p.id}</div></td>
              <td class="mono">Rp {formatNum(Number(p.price_idr))}</td>
              <td class="mono">{p.max_bots} bot · {p.max_groups} grup · {p.daily_quota}/hr · {p.duration_days}h</td>
              <td><div class="row"><button class="btn btn-sm" onclick={() => editPlan(p)}>Edit</button><button class="btn btn-sm btn-danger" onclick={() => void removePlan(String(p.id))}>Hapus</button></div></td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-title">Kode Promo / Voucher</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={savePromo}>
      <input class="input mono" style="flex: 1; min-width: 100px;" bind:value={prCode} placeholder="HEMAT20" required />
      <select class="select" bind:value={prType}>
        <option value="percent">%</option>
        <option value="fixed">Rp</option>
        <option value="days">Hari</option>
      </select>
      <input class="input" style="width: 80px;" type="number" bind:value={prVal} placeholder="Nilai" />
      <input class="input" style="width: 75px;" type="number" bind:value={prMax} placeholder="Max" />
      <button class="btn btn-sm btn-primary" type="submit">Tambah</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Kode</th><th>Diskon</th><th>Terpakai</th><th></th></tr></thead>
        <tbody>
          {#each promos as pr (String(pr.code))}
            <tr>
              <td class="mono"><strong>{pr.code}</strong></td>
              <td class="mono">{pr.discount_value} ({pr.discount_type})</td>
              <td class="mono">{pr.used_count} / {pr.max_uses || '∞'}</td>
              <td><button class="btn btn-sm btn-danger" onclick={() => void removePromo(String(pr.code))}>Hapus</button></td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada kode promo.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card">
  <div class="card-title">Invoices & Transaksi</div>
  <form class="row" style="margin-bottom: 10px;" onsubmit={addInvoice}>
    <input class="input mono" style="flex: 1; min-width: 140px;" bind:value={invTenant} placeholder="Tenant ID" required />
    <input class="input mono" style="width: 90px;" bind:value={invPlan} placeholder="Plan" required />
    <input class="input" style="width: 110px;" type="number" bind:value={invAmount} placeholder="Nominal Rp" />
    <select class="select" bind:value={invStatus}>
      <option value="pending">pending</option>
      <option value="paid">paid</option>
    </select>
    <button class="btn btn-sm btn-primary" type="submit">Buat Invoice</button>
  </form>
  <div class="table-wrap">
    <table>
      <thead><tr><th>ID</th><th>Tenant</th><th>Plan</th><th>Nominal</th><th>Status</th><th>Waktu</th><th>Aksi</th></tr></thead>
      <tbody>
        {#each invoices as inv (String(inv.id))}
          <tr>
            <td class="mono">{inv.id}</td>
            <td class="mono">{inv.tenant_id}</td>
            <td class="mono">{inv.plan_id}</td>
            <td class="mono">Rp {formatNum(Number(inv.amount_idr) - Number(inv.discount_idr ?? 0))}</td>
            <td><span class="badge {inv.status === 'paid' ? 'badge-ok' : inv.status === 'pending' ? 'badge-warn' : 'badge-muted'}">{inv.status}</span></td>
            <td class="muted">{formatDateTime(String(inv.created_at))}</td>
            <td>
              <div class="row" style="gap: 4px;">
                {#if inv.status !== 'paid'}
                  <button class="btn btn-sm btn-primary" onclick={() => void setInvStatus(String(inv.id), 'paid')}>Mark Paid</button>
                {/if}
                {#if inv.status === 'pending'}
                  <button class="btn btn-sm btn-danger" onclick={() => void setInvStatus(String(inv.id), 'canceled')}>Batal</button>
                {/if}
              </div>
            </td>
          </tr>
        {:else}
          <tr><td colspan="7" class="empty">Belum ada invoice tercatat.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px; margin-top: 16px;">
  <div class="card">
    <div class="card-title">Dompet / Saldo User ({wallets.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={doAdjustWallet}>
      <input class="input mono" style="flex: 1; min-width: 110px;" bind:value={wTenant} placeholder="Tenant ID" required />
      <input class="input" style="width: 100px;" type="number" bind:value={wDelta} placeholder="+/- Rp" />
      <input class="input" style="width: 120px;" bind:value={wReason} placeholder="Alasan" />
      <button class="btn btn-sm btn-primary" type="submit">Adjust</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Tenant</th><th>Saldo</th><th>Update</th></tr></thead>
        <tbody>
          {#each wallets as w (String(w.tenant_id))}
            <tr><td class="mono">{w.tenant_id}</td><td class="mono">Rp {formatNum(Number(w.balance_idr))}</td><td class="muted">{formatDateTime(String(w.updated_at))}</td></tr>
          {:else}
            <tr><td colspan="3" class="empty">Belum ada dompet user.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-title">Referral & Afiliasi ({referrals.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={doSaveReferral}>
      <input class="input mono" style="width: 100px;" bind:value={rfCode} placeholder="KODE" required />
      <input class="input mono" style="flex: 1; min-width: 110px;" bind:value={rfOwner} placeholder="Owner Tenant ID" required />
      <input class="input" style="width: 65px;" type="number" min="0" max="100" bind:value={rfPct} placeholder="%" />
      <button class="btn btn-sm btn-primary" type="submit">Simpan</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Kode</th><th>Owner</th><th>Komisi</th><th>Pakai</th></tr></thead>
        <tbody>
          {#each referrals as rf (String(rf.code))}
            <tr><td class="mono"><strong>{rf.code}</strong></td><td class="mono">{rf.owner_tenant_id}</td><td class="mono">{rf.commission_pct}%</td><td class="mono">{rf.uses_count}</td></tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada kode referral.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-title">Add-on Slot Bot / Kuota ({addons.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={doGrantAddon}>
      <input class="input mono" style="flex: 1; min-width: 110px;" bind:value={adTenant} placeholder="Tenant ID" required />
      <select class="select" bind:value={adType}>
        <option value="extra_bot">+Bot Slot</option>
        <option value="extra_quota">+Kuota</option>
      </select>
      <input class="input" style="width: 70px;" type="number" min="1" bind:value={adQty} />
      <button class="btn btn-sm btn-primary" type="submit">Berikan</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Tenant</th><th>Tipe</th><th>Qty</th><th>Waktu</th></tr></thead>
        <tbody>
          {#each addons as ad (String(ad.id))}
            <tr><td class="mono">{ad.tenant_id}</td><td><span class="badge badge-accent">{ad.addon_type}</span></td><td class="mono">+{ad.qty}</td><td class="muted">{formatDateTime(String(ad.created_at))}</td></tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada add-on diberikan.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div class="card">
    <div class="card-title">Refund & Dispute Log ({refunds.length})</div>
    <form class="row" style="margin-bottom: 10px;" onsubmit={doRefund}>
      <input class="input mono" style="width: 110px;" bind:value={rfdInv} placeholder="INV-XXXX" required />
      <input class="input" style="width: 95px;" type="number" min="1" bind:value={rfdAmt} placeholder="Rp" required />
      <input class="input" style="flex: 1; min-width: 100px;" bind:value={rfdReason} placeholder="Alasan" />
      <button class="btn btn-sm btn-danger" type="submit">Catat</button>
    </form>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Invoice</th><th>Nominal</th><th>Alasan</th><th>Waktu</th></tr></thead>
        <tbody>
          {#each refunds as r (String(r.id))}
            <tr><td class="mono">{r.invoice_id}</td><td class="mono">Rp {formatNum(Number(r.amount_idr))}</td><td class="muted">{r.reason || '—'}</td><td class="muted">{formatDateTime(String(r.created_at))}</td></tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada refund tercatat.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>
