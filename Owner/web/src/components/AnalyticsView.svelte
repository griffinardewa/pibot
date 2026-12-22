<script lang="ts">
  import { onMount } from 'svelte';
  import { api, downloadCSV, formatNum } from '../lib/api';
  import { toast } from '../lib/ui.svelte';
  import UserGrowthPanel from './UserGrowthPanel.svelte';
  import type { AnalyticsReport, DailyMetric, UserGrowthReport } from '../lib/types';

  let activeTab = $state<'traffic' | 'users'>('traffic');
  let days = $state(7);
  let report = $state<AnalyticsReport | null>(null);
  let growth = $state<UserGrowthReport | null>(null);
  let loading = $state(false);
  let error = $state('');
  let hoveredIdx = $state<number | null>(null);
  let tooltipX = $state(0);
  let tooltipWidth = $state(0);
  let chartMode = $state<'area' | 'bar'>('area');
  let funnel = $state<Array<{ stage: string; count: number; pct: number }>>([]);
  let reliability = $state<Array<{ bot_id: string; label: string; status: string; lease_active: boolean; hits_7d: number; success_pct: number; score: number }>>([]);

  const orderedDaily = $derived([...(report?.daily ?? [])].reverse());

  const totalInbound = $derived(orderedDaily.reduce((sum, d) => sum + Number(d.inbound || 0), 0));
  const totalOutbound = $derived(orderedDaily.reduce((sum, d) => sum + Number(d.outbound || 0), 0));
  const avgDaily = $derived(orderedDaily.length ? (totalInbound + totalOutbound) / orderedDaily.length : 0);
  const peakDay = $derived.by(() => {
    let best: DailyMetric | null = null;
    let bestVal = -1;
    for (const d of orderedDaily) {
      const sum = Number(d.inbound || 0) + Number(d.outbound || 0);
      if (sum > bestVal) { bestVal = sum; best = d; }
    }
    return best && bestVal > 0 ? { day: best.day, total: bestVal } : null;
  });
  const hoveredDay = $derived(hoveredIdx !== null ? orderedDaily[hoveredIdx] ?? null : null);

  const CHART_W = 800;
  const CHART_H = 264;
  const PAD_L = 48;
  const PAD_R = 20;
  const PAD_T = 22;
  const PAD_B = 38;

  // Monotone cubic spline (Fritsch-Carlson) so curves are smooth and never overshoot below 0.
  function smoothPath(c: ReadonlyArray<readonly [number, number]>): string {
    if (c.length === 0) return '';
    if (c.length === 1) return `M${c[0][0].toFixed(1)},${c[0][1].toFixed(1)}`;
    const n = c.length;
    const dx: number[] = [];
    const dy: number[] = [];
    const m: number[] = [];
    for (let i = 0; i < n - 1; i++) {
      dx.push(c[i + 1][0] - c[i][0]);
      dy.push(c[i + 1][1] - c[i][1]);
      m.push(dx[i] === 0 ? 0 : dy[i] / dx[i]);
    }
    const tangents: number[] = [m[0]];
    for (let i = 1; i < n - 1; i++) {
      tangents.push(m[i - 1] * m[i] <= 0 ? 0 : (m[i - 1] + m[i]) / 2);
    }
    tangents.push(m[n - 2]);
    for (let i = 0; i < n - 1; i++) {
      if (m[i] === 0) {
        tangents[i] = 0;
        tangents[i + 1] = 0;
      } else {
        const a = tangents[i] / m[i];
        const b = tangents[i + 1] / m[i];
        const s = a * a + b * b;
        if (s > 9) {
          const t = 3 / Math.sqrt(s);
          tangents[i] = t * a * m[i];
          tangents[i + 1] = t * b * m[i];
        }
      }
    }
    let d = `M${c[0][0].toFixed(1)},${c[0][1].toFixed(1)}`;
    for (let i = 0; i < n - 1; i++) {
      const h = dx[i] / 3;
      const c1x = c[i][0] + h;
      const c1y = c[i][1] + tangents[i] * h;
      const c2x = c[i + 1][0] - h;
      const c2y = c[i + 1][1] - tangents[i + 1] * h;
      d += ` C${c1x.toFixed(1)},${c1y.toFixed(1)} ${c2x.toFixed(1)},${c2y.toFixed(1)} ${c[i + 1][0].toFixed(1)},${c[i + 1][1].toFixed(1)}`;
    }
    return d;
  }

  const chart = $derived.by(() => {
    const pts = orderedDaily;
    const rawMax = Math.max(4, ...pts.flatMap((d) => [Number(d.inbound || 0), Number(d.outbound || 0)]));
    const rawStep = rawMax / 4;
    const mag = Math.pow(10, Math.floor(Math.log10(rawStep)));
    const step = Math.max(1, Math.ceil(([1, 2, 2.5, 5, 10].find((n) => n * mag >= rawStep) || 10) * mag));
    const ceil = step * 4;
    const innerW = CHART_W - PAD_L - PAD_R;
    const innerH = CHART_H - PAD_T - PAD_B;
    const bottom = CHART_H - PAD_B;
    const slotW = pts.length ? innerW / pts.length : innerW;
    const xAt = (i: number) =>
      chartMode === 'bar'
        ? PAD_L + slotW * i + slotW / 2
        : pts.length <= 1
          ? PAD_L + innerW / 2
          : PAD_L + (i * innerW) / (pts.length - 1);
    const yAt = (v: number) => bottom - (Math.max(0, Math.min(ceil, Number(v || 0))) / ceil) * innerH;

    const coordsIn = pts.map((d, i) => [xAt(i), yAt(d.inbound)] as const);
    const coordsOut = pts.map((d, i) => [xAt(i), yAt(d.outbound)] as const);
    const pathIn = smoothPath(coordsIn);
    const pathOut = smoothPath(coordsOut);
    const areaIn = coordsIn.length > 1 ? `${pathIn} L${coordsIn[coordsIn.length - 1][0].toFixed(1)},${bottom} L${coordsIn[0][0].toFixed(1)},${bottom} Z` : '';
    const areaOut = coordsOut.length > 1 ? `${pathOut} L${coordsOut[coordsOut.length - 1][0].toFixed(1)},${bottom} L${coordsOut[0][0].toFixed(1)},${bottom} Z` : '';

    const barW = Math.max(3, Math.min(20, slotW * 0.34));
    const barGap = Math.max(1, Math.min(4, slotW * 0.06));
    const bars = pts.map((d, i) => {
      const cx = xAt(i);
      const inH = Math.max(d.inbound > 0 ? 3 : 0, bottom - yAt(d.inbound));
      const outH = Math.max(d.outbound > 0 ? 3 : 0, bottom - yAt(d.outbound));
      return { day: d.day, cx, slotW, inX: cx - barW - barGap / 2, outX: cx + barGap / 2, barW, inY: bottom - inH, inH, outY: bottom - outH, outH };
    });

    const ticks = [0, 1, 2, 3, 4].map((i) => ({ val: step * i, y: yAt(step * i) }));
    const stride = Math.max(1, Math.ceil(pts.length / 8));
    const labels = pts
      .map((d, i) => ({ d, i, x: xAt(i) }))
      .filter(({ i }) => pts.length <= 10 || i % stride === 0 || i === pts.length - 1);

    return { bottom, innerH, slotW, ticks, labels, coordsIn, coordsOut, pathIn, pathOut, areaIn, areaOut, bars };
  });

  function onChartMove(e: PointerEvent) {
    const target = e.currentTarget as SVGRectElement;
    const svg = target.ownerSVGElement;
    if (!svg || !orderedDaily.length) return;
    const rect = svg.getBoundingClientRect();
    const vbX = ((e.clientX - rect.left) / Math.max(1, rect.width)) * CHART_W;
    const ratio = Math.max(0, Math.min(1, (vbX - PAD_L) / Math.max(1, CHART_W - PAD_L - PAD_R)));
    const idx =
      chartMode === 'bar'
        ? Math.max(0, Math.min(orderedDaily.length - 1, Math.floor(ratio * orderedDaily.length)))
        : orderedDaily.length <= 1
          ? 0
          : Math.round(ratio * (orderedDaily.length - 1));
    hoveredIdx = idx;
    tooltipWidth = rect.width;
    tooltipX = (chart.coordsIn[idx][0] / CHART_W) * rect.width;
  }

  function formatShortDate(iso: string): string {
    const d = new Date(`${iso}T00:00:00Z`);
    if (Number.isNaN(d.getTime())) return iso.slice(5);
    return orderedDaily.length <= 7
      ? d.toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', timeZone: 'UTC' })
      : d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short', timeZone: 'UTC' });
  }

  async function load() {
    loading = true;
    error = '';
    try {
      const [rep, usrRep, fnRes, relRes] = await Promise.all([
        api.analytics(days),
        api.analyticsUsers(days),
        api.analyticsFunnel(),
        api.botReliability(),
      ]);
      report = rep;
      growth = usrRep;
      funnel = fnRes.steps;
      reliability = relRes.items;
      hoveredIdx = null;
    } catch (err) {
      error = err instanceof Error ? err.message : 'Gagal memuat analitik';
    } finally {
      loading = false;
    }
  }

  function exportDailyCSV() {
    if (activeTab === 'users') {
      if (!growth || growth.daily.length === 0) {
        toast('Tidak ada data perkembangan user untuk diekspor', 'info');
        return;
      }
      downloadCSV(
        `pibot-user-growth-${days}d.csv`,
        ['day', 'active_users', 'new_users', 'returning_users', 'cumulative_users', 'active_groups'],
        growth.daily.map((d) => [d.day, d.active_users, d.new_users, d.returning_users, d.cumulative_users, d.active_groups])
      );
      toast('CSV perkembangan user berhasil diunduh', 'ok');
      return;
    }
    if (!report || report.daily.length === 0) {
      toast('Tidak ada data harian untuk diekspor', 'info');
      return;
    }
    downloadCSV(
      `pibot-analytics-daily-${days}d.csv`,
      ['day', 'inbound', 'outbound', 'unique_users', 'unique_groups'],
      orderedDaily.map((d) => [d.day, d.inbound, d.outbound, d.unique_users, d.unique_groups])
    );
    toast('CSV analitik harian berhasil diunduh', 'ok');
  }

  onMount(() => {
    void load();
  });
</script>

<div class="topbar">
  <div>
    <h1 class="page-title">Analitik & Aktivitas</h1>
    <p class="page-sub">
      {activeTab === 'users'
        ? 'Perkembangan user bot WA, retensi baru vs kembali, funnel, dan bot dormant'
        : 'Statistik fitur lintas platform, top user/grup, error rate, dan latensi'}
    </p>
  </div>
  <div class="row">
    <div class="traffic-seg" role="tablist" aria-label="Kategori analitik">
      <button type="button" role="tab" aria-selected={activeTab === 'traffic'} class={activeTab === 'traffic' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => (activeTab = 'traffic')}>Trafik Pesan</button>
      <button type="button" role="tab" aria-selected={activeTab === 'users'} class={activeTab === 'users' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => (activeTab = 'users')}>Perkembangan User</button>
    </div>
    <select class="select" bind:value={days} onchange={() => void load()}>
      <option value={7}>7 Hari Terakhir</option>
      <option value={14}>14 Hari Terakhir</option>
      <option value={30}>30 Hari Terakhir</option>
      <option value={90}>90 Hari Terakhir</option>
    </select>
    <button class="btn" onclick={exportDailyCSV} disabled={activeTab === 'users' ? !growth?.daily.length : !report?.daily.length}>Export CSV</button>
    <button class="btn" onclick={() => void load()} disabled={loading}>Refresh</button>
  </div>
</div>

{#if error}
  <div class="error-box">{error}</div>
{/if}

{#if activeTab === 'users'}
  <UserGrowthPanel {growth} {funnel} {loading} />
{:else}
{#if report?.platform_summary?.length}
  <div class="grid-kpi" style="margin-bottom: 16px;">
    {#each report.platform_summary as ps (ps.platform)}
      <div class="card">
        <div class="kpi-label" style="text-transform: uppercase;">{ps.platform}</div>
        <div class="kpi-value">{formatNum(ps.total_hits)}</div>
        <div class="kpi-hint mono">
          Err: {ps.error_rate_pct.toFixed(1)}% ({formatNum(ps.error_hits)}) · Avg {ps.avg_latency_ms.toFixed(1)} ms
        </div>
      </div>
    {/each}
  </div>
{/if}

<div class="card traffic-card">
  <div class="traffic-head">
    <div>
      <div class="card-title" style="margin: 0;">Trafik Pesan Harian</div>
      <div class="traffic-sub">Periode {days} hari terakhir · {orderedDaily.length} hari tercatat</div>
    </div>
    <div class="traffic-controls">
      <div class="traffic-seg" role="group" aria-label="Mode tampilan grafik">
        <button type="button" class={chartMode === 'area' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => { chartMode = 'area'; hoveredIdx = null; }}>Kurva</button>
        <button type="button" class={chartMode === 'bar' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => { chartMode = 'bar'; hoveredIdx = null; }}>Batang</button>
      </div>
    </div>
  </div>

  <div class="traffic-stats">
    <span class="traffic-stat">
      <i class="dot-in"></i>
      <span class="traffic-stat-label">Masuk</span>
      <strong class="traffic-stat-val">{formatNum(totalInbound)}</strong>
    </span>
    <span class="traffic-stat">
      <i class="dot-out"></i>
      <span class="traffic-stat-label">Keluar</span>
      <strong class="traffic-stat-val">{formatNum(totalOutbound)}</strong>
    </span>
    <span class="traffic-stat">
      <span class="traffic-stat-label">Rata-rata/hari</span>
      <strong class="traffic-stat-val">{avgDaily.toLocaleString('id-ID', { maximumFractionDigits: 1 })}</strong>
    </span>
    <span class="traffic-stat">
      <span class="traffic-stat-label">Puncak</span>
      <strong class="traffic-stat-val">{peakDay ? formatNum(peakDay.total) : '0'}</strong>
      {#if peakDay}
        <span class="traffic-stat-sub">({formatShortDate(peakDay.day)})</span>
      {/if}
    </span>
  </div>

  {#if orderedDaily.length}
    <div class="traffic-chart-box">
      <svg class="traffic-svg" viewBox={`0 0 ${CHART_W} ${CHART_H}`} role="img" aria-label={`Grafik trafik pesan harian ${days} hari terakhir`}>
        <defs>
          <linearGradient id="ownerTrafficInGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#0a8f4c" stop-opacity="0.22" />
            <stop offset="100%" stop-color="#0a8f4c" stop-opacity="0" />
          </linearGradient>
          <linearGradient id="ownerTrafficOutGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#64748b" stop-opacity="0.14" />
            <stop offset="100%" stop-color="#64748b" stop-opacity="0" />
          </linearGradient>
        </defs>

        {#each chart.ticks as t (t.val)}
          <line x1={PAD_L} y1={t.y} x2={CHART_W - PAD_R} y2={t.y} class={t.val === 0 ? 'traffic-grid-line is-base' : 'traffic-grid-line'} />
          <text x={PAD_L - 10} y={t.y + 4} text-anchor="end" class="traffic-axis">{formatNum(t.val)}</text>
        {/each}

        {#if chartMode === 'bar'}
          {#each chart.bars as b, i (b.day)}
            {#if hoveredIdx === i}
              <rect x={b.cx - b.slotW / 2} y={PAD_T} width={b.slotW} height={chart.innerH} rx="6" class="traffic-bar-hover" />
            {/if}
            {#if b.inH > 0}
              <rect x={b.inX} y={b.inY} width={b.barW} height={b.inH} rx="3" class="traffic-bar-in" />
            {/if}
            {#if b.outH > 0}
              <rect x={b.outX} y={b.outY} width={b.barW} height={b.outH} rx="3" class="traffic-bar-out" />
            {/if}
          {/each}
        {:else}
          {#if chart.areaOut}
            <path d={chart.areaOut} fill="url(#ownerTrafficOutGrad)" />
          {/if}
          {#if chart.areaIn}
            <path d={chart.areaIn} fill="url(#ownerTrafficInGrad)" />
          {/if}

          {#if orderedDaily.length > 1}
            <path d={chart.pathOut} fill="none" class="traffic-line-out" />
            <path d={chart.pathIn} fill="none" class="traffic-line-in" />
          {/if}

          {#if orderedDaily.length <= 21}
            {#each chart.coordsOut as pt, i (`o-${i}`)}
              <circle cx={pt[0]} cy={pt[1]} r={orderedDaily.length === 1 ? 5 : 3} class="traffic-dot-out" />
            {/each}
            {#each chart.coordsIn as pt, i (`i-${i}`)}
              <circle cx={pt[0]} cy={pt[1]} r={orderedDaily.length === 1 ? 5.5 : 3.5} class="traffic-dot-in" />
            {/each}
          {/if}

          {#if hoveredIdx !== null && chart.coordsIn[hoveredIdx]}
            <line x1={chart.coordsIn[hoveredIdx][0]} y1={PAD_T} x2={chart.coordsIn[hoveredIdx][0]} y2={chart.bottom} class="traffic-guide" />
            <circle cx={chart.coordsIn[hoveredIdx][0]} cy={chart.coordsOut[hoveredIdx][1]} r="5.5" class="traffic-dot-out is-active" />
            <circle cx={chart.coordsIn[hoveredIdx][0]} cy={chart.coordsIn[hoveredIdx][1]} r="6" class="traffic-dot-in is-active" />
          {/if}
        {/if}

        {#each chart.labels as item (item.d.day)}
          <text x={item.x.toFixed(1)} y={CHART_H - 12} text-anchor="middle" class="traffic-axis">{formatShortDate(item.d.day)}</text>
        {/each}

        <rect
          x={PAD_L}
          y={PAD_T}
          width={CHART_W - PAD_L - PAD_R}
          height={chart.bottom - PAD_T}
          fill="transparent"
          role="presentation"
          style="cursor: crosshair;"
          onpointermove={onChartMove}
          onpointerdown={onChartMove}
          onpointerleave={() => (hoveredIdx = null)}
        />
      </svg>

      {#if hoveredDay}
        <div
          class="traffic-tooltip"
          style={`left: ${Math.max(4, Math.min(Math.max(4, tooltipWidth - 184), tooltipX > tooltipWidth - 202 ? tooltipX - 192 : tooltipX + 14))}px;`}
        >
          <div class="traffic-tip-date">{hoveredDay.day}</div>
          <div class="traffic-tip-row"><i class="dot-in"></i><span>Masuk</span><strong>{formatNum(hoveredDay.inbound)}</strong></div>
          <div class="traffic-tip-row"><i class="dot-out"></i><span>Keluar</span><strong>{formatNum(hoveredDay.outbound)}</strong></div>
          <div class="traffic-tip-row is-sep"><span>Total</span><strong>{formatNum(Number(hoveredDay.inbound || 0) + Number(hoveredDay.outbound || 0))}</strong></div>
          <div class="traffic-tip-meta">{formatNum(hoveredDay.unique_users)} user · {formatNum(hoveredDay.unique_groups)} grup</div>
        </div>
      {/if}
    </div>
  {:else}
    <div class="empty">{loading ? 'Memuat grafik trafik...' : 'Belum ada data trafik harian.'}</div>
  {/if}
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; margin-bottom: 16px;">
  <div>
    <div class="card-title" style="margin-bottom: 8px;">Top Fitur ({days} Hari)</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>Fitur</th><th>Hits</th><th>Sukses</th><th>Avg Latency</th></tr>
        </thead>
        <tbody>
          {#each report?.top_features ?? [] as f (f.feature)}
            <tr>
              <td class="mono">{f.feature}</td>
              <td class="mono">{formatNum(f.hits)}</td>
              <td class="mono">{formatNum(f.successes)}</td>
              <td class="mono">{f.avg_latency_ms.toFixed(1)} ms</td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada data fitur harian.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div>
    <div class="card-title" style="margin-bottom: 8px;">Fitur Error Tertinggi</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>Platform</th><th>Fitur</th><th>Error</th><th>Total</th></tr>
        </thead>
        <tbody>
          {#each report?.error_features ?? [] as p (`err-${p.platform}:${p.feature}`)}
            <tr>
              <td><span class="badge badge-bad">{p.platform}</span></td>
              <td class="mono">{p.feature}</td>
              <td class="mono">{formatNum(p.error_hits)}</td>
              <td class="mono">{formatNum(p.total_hits)}</td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Tidak ada fitur dengan error.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; margin-bottom: 16px;">
  <div>
    <div class="card-title" style="margin-bottom: 8px;">Fitur Paling Lambat</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>Platform</th><th>Fitur</th><th>Avg Latency</th><th>Hits</th></tr>
        </thead>
        <tbody>
          {#each report?.slowest_features ?? [] as p (`slow-${p.platform}:${p.feature}`)}
            <tr>
              <td><span class="badge badge-warn">{p.platform}</span></td>
              <td class="mono">{p.feature}</td>
              <td class="mono">{p.avg_latency_ms.toFixed(1)} ms</td>
              <td class="mono">{formatNum(p.total_hits)}</td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada data latensi.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>

  <div>
    <div class="card-title" style="margin-bottom: 8px;">Top 20 User Paling Aktif ({days} Hari)</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>User JID</th><th>Commands</th><th>Messages</th></tr>
        </thead>
        <tbody>
          {#each report?.top_users ?? [] as u (u.user_jid)}
            <tr>
              <td class="mono">{u.user_jid}</td>
              <td class="mono">{formatNum(u.commands)}</td>
              <td class="mono">{formatNum(u.messages)}</td>
            </tr>
          {:else}
            <tr><td colspan="3" class="empty">Belum ada data user aktif.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card-title" style="margin-bottom: 8px;">Top 20 Grup Paling Ramai ({days} Hari)</div>
<div class="table-wrap">
  <table>
    <thead>
      <tr><th>Group JID</th><th>Total Pesan</th></tr>
    </thead>
    <tbody>
      {#each report?.top_groups ?? [] as g (g.group_jid)}
        <tr>
          <td class="mono">{g.group_jid}</td>
          <td class="mono">{formatNum(g.messages)}</td>
        </tr>
      {:else}
        <tr><td colspan="2" class="empty">Belum ada data grup aktif.</td></tr>
      {/each}
    </tbody>
  </table>
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(340px, 1fr)); gap: 16px; margin-top: 16px;">
  <div class="card">
    <div class="card-title">Onboarding Funnel</div>
    {#each funnel as st (st.stage)}
      <div style="margin-bottom: 10px;">
        <div class="row" style="justify-content: space-between; font-size: 12px; margin-bottom: 3px;">
          <span>{st.stage}</span>
          <span class="mono">{formatNum(st.count)} ({st.pct.toFixed(1)}%)</span>
        </div>
        <div style="height: 8px; background: var(--bg-elev); border-radius: 999px; overflow: hidden;">
          <div style={`height: 100%; width: ${Math.max(2, st.pct)}%; background: var(--accent);`}></div>
        </div>
      </div>
    {:else}
      <div class="muted" style="font-size: 12px;">Belum ada data funnel.</div>
    {/each}
  </div>

  <div class="card">
    <div class="card-title">Bot Reliability Score (0–100)</div>
    <div class="table-wrap">
      <table>
        <thead><tr><th>Bot</th><th>Status</th><th>Hits 7h</th><th>Sukses</th><th>Skor</th></tr></thead>
        <tbody>
          {#each reliability as b (b.bot_id)}
            <tr>
              <td><strong>{b.label}</strong><div class="muted mono" style="font-size: 10px;">{b.bot_id}</div></td>
              <td><span class="badge {b.status === 'connected' ? 'badge-ok' : 'badge-muted'}">{b.status}</span></td>
              <td class="mono">{formatNum(b.hits_7d)}</td>
              <td class="mono">{b.success_pct.toFixed(1)}%</td>
              <td><span class="badge {b.score >= 80 ? 'badge-ok' : b.score >= 50 ? 'badge-warn' : 'badge-bad'}">{b.score}</span></td>
            </tr>
          {:else}
            <tr><td colspan="5" class="empty">Belum ada data reliability bot.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>
{/if}
