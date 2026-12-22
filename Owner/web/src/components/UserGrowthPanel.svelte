<script lang="ts">
  import { formatNum } from '../lib/api';
  import type { UserGrowthReport } from '../lib/types';

  let {
    growth,
    funnel,
    loading,
  }: {
    growth: UserGrowthReport | null;
    funnel: Array<{ stage: string; count: number; pct: number }>;
    loading: boolean;
  } = $props();

  let chartMode = $state<'area' | 'bar'>('area');
  let hoveredIdx = $state<number | null>(null);
  let tooltipX = $state(0);
  let tooltipWidth = $state(0);

  const daily = $derived(growth?.daily ?? []);
  const hoveredDay = $derived(hoveredIdx !== null ? daily[hoveredIdx] ?? null : null);

  const CHART_W = 800;
  const CHART_H = 256;
  const PAD_L = 48;
  const PAD_R = 20;
  const PAD_T = 20;
  const PAD_B = 36;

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
      d += ` C${(c[i][0] + h).toFixed(1)},${(c[i][1] + tangents[i] * h).toFixed(1)} ${(c[i + 1][0] - h).toFixed(1)},${(c[i + 1][1] - tangents[i + 1] * h).toFixed(1)} ${c[i + 1][0].toFixed(1)},${c[i + 1][1].toFixed(1)}`;
    }
    return d;
  }

  const chart = $derived.by(() => {
    const pts = daily;
    const rawMax = Math.max(4, ...pts.flatMap((d) => [Number(d.new_users || 0), Number(d.returning_users || 0), Number(d.active_users || 0)]));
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

    const coordsNew = pts.map((d, i) => [xAt(i), yAt(d.new_users)] as const);
    const coordsRet = pts.map((d, i) => [xAt(i), yAt(d.returning_users)] as const);
    const pathNew = smoothPath(coordsNew);
    const pathRet = smoothPath(coordsRet);
    const areaNew = coordsNew.length > 1 ? `${pathNew} L${coordsNew[coordsNew.length - 1][0].toFixed(1)},${bottom} L${coordsNew[0][0].toFixed(1)},${bottom} Z` : '';
    const areaRet = coordsRet.length > 1 ? `${pathRet} L${coordsRet[coordsRet.length - 1][0].toFixed(1)},${bottom} L${coordsRet[0][0].toFixed(1)},${bottom} Z` : '';

    const barW = Math.max(4, Math.min(24, slotW * 0.62));
    const bars = pts.map((d, i) => {
      const cx = xAt(i);
      const newH = Math.max(d.new_users > 0 ? 3 : 0, bottom - yAt(d.new_users));
      const retH = Math.max(d.returning_users > 0 ? 3 : 0, bottom - yAt(d.returning_users));
      const newY = bottom - newH;
      const retY = newY - retH;
      return { day: d.day, cx, slotW, x: cx - barW / 2, barW, newY, newH, retY, retH };
    });

    const ticks = [0, 1, 2, 3, 4].map((i) => ({ val: step * i, y: yAt(step * i) }));
    const stride = Math.max(1, Math.ceil(pts.length / 8));
    const labels = pts
      .map((d, i) => ({ d, i, x: xAt(i) }))
      .filter(({ i }) => pts.length <= 10 || i % stride === 0 || i === pts.length - 1);

    return { bottom, innerH, slotW, ticks, labels, coordsNew, coordsRet, pathNew, pathRet, areaNew, areaRet, bars };
  });

  function onChartMove(e: PointerEvent) {
    const target = e.currentTarget as SVGRectElement;
    const svg = target.ownerSVGElement;
    if (!svg || !daily.length) return;
    const rect = svg.getBoundingClientRect();
    const vbX = ((e.clientX - rect.left) / Math.max(1, rect.width)) * CHART_W;
    const ratio = Math.max(0, Math.min(1, (vbX - PAD_L) / Math.max(1, CHART_W - PAD_L - PAD_R)));
    const idx =
      chartMode === 'bar'
        ? Math.max(0, Math.min(daily.length - 1, Math.floor(ratio * daily.length)))
        : daily.length <= 1
          ? 0
          : Math.round(ratio * (daily.length - 1));
    hoveredIdx = idx;
    tooltipWidth = rect.width;
    tooltipX = (chart.coordsNew[idx][0] / CHART_W) * rect.width;
  }

  function formatShortDate(iso: string): string {
    const d = new Date(`${iso}T00:00:00Z`);
    if (Number.isNaN(d.getTime())) return iso.slice(5);
    return daily.length <= 7
      ? d.toLocaleDateString('id-ID', { weekday: 'short', day: 'numeric', timeZone: 'UTC' })
      : d.toLocaleDateString('id-ID', { day: 'numeric', month: 'short', timeZone: 'UTC' });
  }
</script>

<div class="grid-kpi" style="margin-bottom: 16px;">
  <div class="card">
    <div class="kpi-label">Total User WA</div>
    <div class="kpi-value">{formatNum(growth?.total_wa_users ?? 0)}</div>
    <div class="kpi-hint">{formatNum(growth?.total_groups ?? 0)} grup tercatat</div>
  </div>
  <div class="card">
    <div class="kpi-label">DAU / WAU / MAU</div>
    <div class="kpi-value">{formatNum(growth?.dau ?? 0)} <span class="muted" style="font-size: 14px; font-weight: 500;">/ {formatNum(growth?.wau ?? 0)} / {formatNum(growth?.mau ?? 0)}</span></div>
    <div class="kpi-hint">Stickiness {(growth?.stickiness_pct ?? 0).toFixed(1)}% (DAU/MAU)</div>
  </div>
  <div class="card">
    <div class="kpi-label">Baru vs Kembali</div>
    <div class="kpi-value">{formatNum(growth?.new_users_period ?? 0)} <span class="muted" style="font-size: 14px; font-weight: 500;">vs {formatNum(growth?.returning_users_period ?? 0)}</span></div>
    <div class="kpi-hint">Pada periode {growth?.days ?? 30} hari terakhir</div>
  </div>
  <div class="card">
    <div class="kpi-label">Interaksi / User</div>
    <div class="kpi-value">{(growth?.avg_msgs_per_user ?? 0).toLocaleString('id-ID', { maximumFractionDigits: 1 })}</div>
    <div class="kpi-hint">{formatNum(growth?.active_groups_period ?? 0)} grup aktif di periode ini</div>
  </div>
  <div class="card">
    <div class="kpi-label">Bot Connected</div>
    <div class="kpi-value">{formatNum(growth?.connected_bots ?? 0)} <span class="muted" style="font-size: 14px; font-weight: 500;">/ {formatNum(growth?.total_bots ?? 0)}</span></div>
    <div class="kpi-hint">{formatNum(growth?.dormant_bots_count ?? 0)} bot tidak aktif / dormant</div>
  </div>
</div>

<div class="card traffic-card">
  <div class="traffic-head">
    <div>
      <div class="card-title" style="margin: 0;">Pertumbuhan User Bot WA</div>
      <div class="traffic-sub">User baru vs user kembali per hari · {growth?.days ?? 30} hari terakhir</div>
    </div>
    <div class="traffic-controls">
      <div class="traffic-seg" role="group" aria-label="Mode grafik pertumbuhan user">
        <button type="button" class={chartMode === 'area' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => { chartMode = 'area'; hoveredIdx = null; }}>Kurva</button>
        <button type="button" class={chartMode === 'bar' ? 'traffic-seg-btn is-active' : 'traffic-seg-btn'} onclick={() => { chartMode = 'bar'; hoveredIdx = null; }}>Batang</button>
      </div>
    </div>
  </div>

  <div class="traffic-stats">
    <span class="traffic-stat">
      <i class="dot-in"></i>
      <span class="traffic-stat-label">User Baru</span>
      <strong class="traffic-stat-val">{formatNum(growth?.new_users_period ?? 0)}</strong>
    </span>
    <span class="traffic-stat">
      <i class="dot-out"></i>
      <span class="traffic-stat-label">Kembali</span>
      <strong class="traffic-stat-val">{formatNum(growth?.returning_users_period ?? 0)}</strong>
    </span>
    <span class="traffic-stat">
      <span class="traffic-stat-label">Kumulatif</span>
      <strong class="traffic-stat-val">{formatNum(growth?.total_wa_users ?? 0)}</strong>
    </span>
    <span class="traffic-stat">
      <span class="traffic-stat-label">Tenant</span>
      <strong class="traffic-stat-val">{formatNum(growth?.total_tenants ?? 0)}</strong>
    </span>
  </div>

  {#if daily.length}
    <div class="traffic-chart-box">
      <svg class="traffic-svg" viewBox={`0 0 ${CHART_W} ${CHART_H}`} role="img" aria-label="Grafik perkembangan user bot WA">
        <defs>
          <linearGradient id="ownerUserNewGrad" x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stop-color="#0a8f4c" stop-opacity="0.22" />
            <stop offset="100%" stop-color="#0a8f4c" stop-opacity="0" />
          </linearGradient>
          <linearGradient id="ownerUserRetGrad" x1="0" y1="0" x2="0" y2="1">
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
            {#if b.newH > 0}
              <rect x={b.x} y={b.newY} width={b.barW} height={b.newH} rx="3" class="traffic-bar-in" />
            {/if}
            {#if b.retH > 0}
              <rect x={b.x} y={b.retY} width={b.barW} height={b.retH} rx="3" class="traffic-bar-out" />
            {/if}
          {/each}
        {:else}
          {#if chart.areaRet}
            <path d={chart.areaRet} fill="url(#ownerUserRetGrad)" />
          {/if}
          {#if chart.areaNew}
            <path d={chart.areaNew} fill="url(#ownerUserNewGrad)" />
          {/if}
          {#if daily.length > 1}
            <path d={chart.pathRet} fill="none" class="traffic-line-out" />
            <path d={chart.pathNew} fill="none" class="traffic-line-in" />
          {/if}
          {#if daily.length <= 21}
            {#each chart.coordsRet as pt, i (`r-${i}`)}
              <circle cx={pt[0]} cy={pt[1]} r={daily.length === 1 ? 5 : 3} class="traffic-dot-out" />
            {/each}
            {#each chart.coordsNew as pt, i (`n-${i}`)}
              <circle cx={pt[0]} cy={pt[1]} r={daily.length === 1 ? 5.5 : 3.5} class="traffic-dot-in" />
            {/each}
          {/if}
          {#if hoveredIdx !== null && chart.coordsNew[hoveredIdx]}
            <line x1={chart.coordsNew[hoveredIdx][0]} y1={PAD_T} x2={chart.coordsNew[hoveredIdx][0]} y2={chart.bottom} class="traffic-guide" />
            <circle cx={chart.coordsNew[hoveredIdx][0]} cy={chart.coordsRet[hoveredIdx][1]} r="5.5" class="traffic-dot-out is-active" />
            <circle cx={chart.coordsNew[hoveredIdx][0]} cy={chart.coordsNew[hoveredIdx][1]} r="6" class="traffic-dot-in is-active" />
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
          <div class="traffic-tip-row"><i class="dot-in"></i><span>User Baru</span><strong>{formatNum(hoveredDay.new_users)}</strong></div>
          <div class="traffic-tip-row"><i class="dot-out"></i><span>Kembali</span><strong>{formatNum(hoveredDay.returning_users)}</strong></div>
          <div class="traffic-tip-row is-sep"><span>Aktif</span><strong>{formatNum(hoveredDay.active_users)}</strong></div>
          <div class="traffic-tip-meta">Kumulatif {formatNum(hoveredDay.cumulative_users)} · {formatNum(hoveredDay.active_groups)} grup</div>
        </div>
      {/if}
    </div>
  {:else}
    <div class="empty">{loading ? 'Memuat data perkembangan user...' : 'Belum ada aktivitas user WA tercatat.'}</div>
  {/if}
</div>

<div style="display: grid; grid-template-columns: repeat(auto-fit, minmax(320px, 1fr)); gap: 16px; margin-bottom: 16px;">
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
    <div class="card-title">Distribusi Paket & Bot</div>
    <div class="table-wrap">
      <table>
        <thead>
          <tr><th>Paket</th><th>Tenant</th><th>Bot</th><th>Connected</th></tr>
        </thead>
        <tbody>
          {#each growth?.plan_breakdown ?? [] as p (p.plan)}
            <tr>
              <td><span class="badge {p.plan === 'free' ? 'badge-muted' : 'badge-ok'}">{p.plan}</span></td>
              <td class="mono">{formatNum(p.tenants)}</td>
              <td class="mono">{formatNum(p.bots)}</td>
              <td class="mono">{formatNum(p.connected_bots)}</td>
            </tr>
          {:else}
            <tr><td colspan="4" class="empty">Belum ada data paket tenant.</td></tr>
          {/each}
        </tbody>
      </table>
    </div>
  </div>
</div>

<div class="card">
  <div class="row" style="justify-content: space-between; margin-bottom: 10px;">
    <div class="card-title" style="margin: 0;">Bot Tidak Aktif / Dormant</div>
    <span class="badge {growth?.dormant_bots_count ? 'badge-warn' : 'badge-ok'}">{formatNum(growth?.dormant_bots_count ?? 0)} bot</span>
  </div>
  <div class="table-wrap">
    <table>
      <thead>
        <tr><th>Bot</th><th>Status</th><th>Terakhir Aktif</th><th>Idle</th></tr>
      </thead>
      <tbody>
        {#each growth?.dormant_bots ?? [] as b (b.bot_id)}
          <tr>
            <td><strong>{b.label}</strong><div class="muted mono" style="font-size: 11px;">{b.bot_id}</div></td>
            <td><span class="badge {b.status === 'connected' ? 'badge-ok' : 'badge-warn'}">{b.status}</span></td>
            <td class="mono">{b.last_active_day || 'Belum ada'}</td>
            <td class="mono">{b.days_idle < 0 ? '-' : `${formatNum(b.days_idle)} hari`}</td>
          </tr>
        {:else}
          <tr><td colspan="4" class="empty">Semua bot aktif dalam 7 hari terakhir.</td></tr>
        {/each}
      </tbody>
    </table>
  </div>
</div>
