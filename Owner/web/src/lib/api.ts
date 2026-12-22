import type {
  AnalyticsReport,
  UserGrowthReport,
  AuditLogList,
  BotDetail,
  BotList,
  GroupDetail,
  GroupList,
  ModerationReport,
  Overview,
  OwnerIdentity,
  SettingsInfo,
  SQLResult,
  SystemSnapshot,
  UserDetail,
  UserList,
  WebSessionInfo,
} from './types';

export class ApiError extends Error {
  status: number;
  constructor(status: number, message: string) {
    super(message);
    this.status = status;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(path, {
    credentials: 'include',
    headers: {
      'Content-Type': 'application/json',
      ...(init?.headers ?? {}),
    },
    ...init,
  });
  let data: unknown = null;
  try {
    data = await res.json();
  } catch {
    data = null;
  }
  if (!res.ok) {
    const msg =
      data && typeof data === 'object' && 'error' in data && typeof data.error === 'string'
        ? data.error
        : `HTTP ${res.status}`;
    throw new ApiError(res.status, msg);
  }
  return data as T;
}

export const api = {
  me: () => request<{ ok: boolean; owner: OwnerIdentity }>('/api/owner/auth/me'),
  login: (email: string, password: string) =>
    request<{ ok: boolean; owner: OwnerIdentity }>('/api/owner/auth/login', {
      method: 'POST',
      body: JSON.stringify({ email, password }),
    }),
  logout: () => request<{ ok: boolean }>('/api/owner/auth/logout', { method: 'POST' }),
  health: () => request<SystemSnapshot>('/api/owner/health'),
  settings: () => request<SettingsInfo>('/api/owner/settings'),
  overview: () => request<Overview>('/api/owner/overview'),
  users: (params: { q?: string; plan?: string; limit?: number; offset?: number }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.plan) sp.set('plan', params.plan);
    sp.set('limit', String(params.limit ?? 50));
    sp.set('offset', String(params.offset ?? 0));
    return request<UserList>(`/api/owner/users?${sp.toString()}`);
  },
  userDetail: (id: string) => request<UserDetail>(`/api/owner/users/${encodeURIComponent(id)}`),
  bots: (params: { q?: string; status?: string; pool?: string; limit?: number; offset?: number }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.status) sp.set('status', params.status);
    if (params.pool) sp.set('pool', params.pool);
    sp.set('limit', String(params.limit ?? 50));
    sp.set('offset', String(params.offset ?? 0));
    return request<BotList>(`/api/owner/bots?${sp.toString()}`);
  },
  botDetail: (id: string) => request<BotDetail>(`/api/owner/bots/${encodeURIComponent(id)}`),
  analytics: (days = 7) => request<AnalyticsReport>(`/api/owner/analytics?days=${days}`),
  analyticsUsers: (days = 30) => request<UserGrowthReport>(`/api/owner/analytics/users?days=${days}`),
  moderation: (limit = 50, offset = 0) =>
    request<ModerationReport>(`/api/owner/moderation?limit=${limit}&offset=${offset}`),
  logs: (params: { tenant_id?: string; bot_id?: string; action?: string; limit?: number; offset?: number }) => {
    const sp = new URLSearchParams();
    if (params.tenant_id) sp.set('tenant_id', params.tenant_id);
    if (params.bot_id) sp.set('bot_id', params.bot_id);
    if (params.action) sp.set('action', params.action);
    sp.set('limit', String(params.limit ?? 50));
    sp.set('offset', String(params.offset ?? 0));
    return request<AuditLogList>(`/api/owner/logs?${sp.toString()}`);
  },
  upsertBan: (payload: { subject: string; reason: string; expires_hours?: number | null }) =>
    request<{ ok: boolean }>('/api/owner/moderation/bans', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  removeBan: (subject: string) =>
    request<{ ok: boolean }>(`/api/owner/moderation/bans?subject=${encodeURIComponent(subject)}`, {
      method: 'DELETE',
    }),
  updateUserPlan: (id: string, payload: { plan: string; expires_at?: string | null }) =>
    request<{ ok: boolean }>(`/api/owner/users/${encodeURIComponent(id)}/plan`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  setBotPower: (id: string, power_level: 'active' | 'paused' | 'safe') =>
    request<{ ok: boolean }>(`/api/owner/bots/${encodeURIComponent(id)}/power`, {
      method: 'POST',
      body: JSON.stringify({ power_level }),
    }),
  revokeUserSessions: (id: string) =>
    request<{ ok: boolean; removed: number }>(`/api/owner/users/${encodeURIComponent(id)}/sessions/revoke`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  releaseBotLease: (id: string) =>
    request<{ ok: boolean }>(`/api/owner/bots/${encodeURIComponent(id)}/lease/release`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  resetQuota: (subject: string, day_key?: string) =>
    request<{ ok: boolean }>('/api/owner/moderation/quota/reset', {
      method: 'POST',
      body: JSON.stringify({ subject, day_key }),
    }),
  groups: (params: { q?: string; bot_id?: string; limit?: number; offset?: number }) => {
    const sp = new URLSearchParams();
    if (params.q) sp.set('q', params.q);
    if (params.bot_id) sp.set('bot_id', params.bot_id);
    sp.set('limit', String(params.limit ?? 50));
    sp.set('offset', String(params.offset ?? 0));
    return request<GroupList>(`/api/owner/groups?${sp.toString()}`);
  },
  groupDetail: (botId: string, groupJID: string) =>
    request<GroupDetail>(
      `/api/owner/groups/detail?bot_id=${encodeURIComponent(botId)}&group_jid=${encodeURIComponent(groupJID)}`
    ),
  resetGroupWarnings: (bot_id: string, group_jid: string, user_jid?: string) =>
    request<{ ok: boolean; removed: number }>('/api/owner/groups/warnings/reset', {
      method: 'POST',
      body: JSON.stringify({ bot_id, group_jid, user_jid: user_jid ?? '' }),
    }),
  updateUserProfile: (
    id: string,
    payload: { name: string; email: string; role: 'user' | 'owner'; personal_wa_phone: string; active_bot_id: string }
  ) =>
    request<{ ok: boolean }>(`/api/owner/users/${encodeURIComponent(id)}/update`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  setUserPassword: (id: string, password: string) =>
    request<{ ok: boolean }>(`/api/owner/users/${encodeURIComponent(id)}/password`, {
      method: 'POST',
      body: JSON.stringify({ password }),
    }),
  deleteUser: (id: string) =>
    request<{ ok: boolean }>(`/api/owner/users/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  sessions: (limit = 100) =>
    request<{ items: WebSessionInfo[]; total: number }>(`/api/owner/sessions?limit=${limit}`),
  revokeAllSessions: () =>
    request<{ ok: boolean; removed: number }>('/api/owner/sessions/revoke-all', {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  updateBotConfig: (
    id: string,
    payload: {
      label: string;
      pool: string;
      power_level: 'active' | 'paused' | 'safe';
      public_features: boolean;
      group_enabled: boolean;
      command_prefix: string;
      scope: 'semua' | 'grup' | 'pribadi';
      sticker_pack_name: string;
      sticker_pack_publisher: string;
      disabled_features: string[];
      owner_wa_jids: string[];
      allowed_wa_jids: string[];
      owner_telegram_ids: number[];
      allowed_telegram_ids: number[];
    }
  ) =>
    request<{ ok: boolean }>(`/api/owner/bots/${encodeURIComponent(id)}/update`, {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteBot: (id: string) =>
    request<{ ok: boolean }>(`/api/owner/bots/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    }),
  updateGroupConfig: (payload: {
    bot_id: string;
    group_jid: string;
    active: boolean;
    mode: string;
    welcome: boolean;
    goodbye: boolean;
    anti_link: boolean;
    anti_spam: boolean;
    anti_toxic: boolean;
    anti_virtex: boolean;
    anti_sticker_spam: boolean;
    auto_kick: boolean;
    max_warnings: number;
    rules_text: string;
  }) =>
    request<{ ok: boolean }>('/api/owner/groups/config', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  upsertGroupAutoReply: (payload: {
    bot_id: string;
    group_jid: string;
    keyword: string;
    reply_text: string;
    match_type: 'exact' | 'contains';
  }) =>
    request<{ ok: boolean }>('/api/owner/groups/auto-replies', {
      method: 'POST',
      body: JSON.stringify(payload),
    }),
  deleteGroupAutoReply: (id: number) =>
    request<{ ok: boolean }>(`/api/owner/groups/auto-replies/${id}`, {
      method: 'DELETE',
    }),
  executeSQL: (query: string) =>
    request<SQLResult>('/api/owner/console/sql', {
      method: 'POST',
      body: JSON.stringify({ query }),
    }),
  platformSettings: () => request<Record<string, Record<string, unknown>>>('/api/owner/platform/settings'),
  savePlatformSetting: (key: string, value: Record<string, unknown>) =>
    request<{ ok: boolean }>(`/api/owner/platform/settings/${encodeURIComponent(key)}`, {
      method: 'POST',
      body: JSON.stringify(value),
    }),
  plans: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/plans'),
  savePlan: (plan: Record<string, unknown>) =>
    request<{ ok: boolean }>('/api/owner/billing/plans', { method: 'POST', body: JSON.stringify(plan) }),
  deletePlan: (id: string) =>
    request<{ ok: boolean }>(`/api/owner/billing/plans/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  promos: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/promos'),
  savePromo: (promo: Record<string, unknown>) =>
    request<{ ok: boolean }>('/api/owner/billing/promos', { method: 'POST', body: JSON.stringify(promo) }),
  deletePromo: (code: string) =>
    request<{ ok: boolean }>(`/api/owner/billing/promos/${encodeURIComponent(code)}`, { method: 'DELETE' }),
  invoices: (status = '') =>
    request<{ total_revenue_idr: number; pending_count: number; paid_count: number; items: Array<Record<string, unknown>> }>(
      `/api/owner/billing/invoices?status=${encodeURIComponent(status)}`
    ),
  createInvoice: (inv: Record<string, unknown>) =>
    request<Record<string, unknown>>('/api/owner/billing/invoices', { method: 'POST', body: JSON.stringify(inv) }),
  setInvoiceStatus: (id: string, status: string) =>
    request<{ ok: boolean }>(`/api/owner/billing/invoices/${encodeURIComponent(id)}/status`, {
      method: 'POST',
      body: JSON.stringify({ status }),
    }),
  wallets: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/wallets'),
  adjustWallet: (payload: { tenant_id: string; delta_idr: number; reason: string }) =>
    request<Record<string, unknown>>('/api/owner/billing/wallets/adjust', { method: 'POST', body: JSON.stringify(payload) }),
  referrals: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/referrals'),
  saveReferral: (payload: { code: string; owner_tenant_id: string; commission_pct: number; is_active: boolean }) =>
    request<{ ok: boolean }>('/api/owner/billing/referrals', { method: 'POST', body: JSON.stringify(payload) }),
  addons: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/addons'),
  grantAddon: (payload: { tenant_id: string; addon_type: 'extra_bot' | 'extra_quota'; qty: number }) =>
    request<{ ok: boolean }>('/api/owner/billing/addons', { method: 'POST', body: JSON.stringify(payload) }),
  refunds: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/billing/refunds'),
  createRefund: (payload: { invoice_id: string; amount_idr: number; reason: string }) =>
    request<{ ok: boolean }>('/api/owner/billing/refunds', { method: 'POST', body: JSON.stringify(payload) }),
  broadcasts: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/ops/broadcasts'),
  createBroadcast: (b: Record<string, unknown>) =>
    request<Record<string, unknown>>('/api/owner/ops/broadcasts', { method: 'POST', body: JSON.stringify(b) }),
  tickets: (status = '') =>
    request<{ items: Array<Record<string, unknown>> }>(`/api/owner/ops/tickets?status=${encodeURIComponent(status)}`),
  ticketDetail: (id: number) =>
    request<{ ticket: Record<string, unknown>; messages: Array<Record<string, unknown>> }>(`/api/owner/ops/tickets/${id}`),
  createTicket: (payload: Record<string, unknown>) =>
    request<Record<string, unknown>>('/api/owner/ops/tickets', { method: 'POST', body: JSON.stringify(payload) }),
  replyTicket: (id: number, message: string, status = 'replied') =>
    request<{ ok: boolean }>(`/api/owner/ops/tickets/${id}/reply`, {
      method: 'POST',
      body: JSON.stringify({ message, status }),
    }),
  setTicketStatus: (id: number, status: string) =>
    request<{ ok: boolean }>(`/api/owner/ops/tickets/${id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status }),
    }),
  logFiles: () =>
    request<{ files: Array<{ name: string; source: string; size_bytes: number; mod_time: string }> }>('/api/owner/ops/logs'),
  logTail: (file: string, q = '', lines = 150) =>
    request<{ file: string; lines: string[] }>(
      `/api/owner/ops/logs/tail?file=${encodeURIComponent(file)}&q=${encodeURIComponent(q)}&lines=${lines}`
    ),
  cleanupTemp: () =>
    request<{ ok: boolean; removed: number }>('/api/owner/ops/cleanup-temp', { method: 'POST', body: JSON.stringify({}) }),
  infraHost: () => request<Record<string, unknown>>('/api/owner/infra/host'),
  infraDB: () =>
    request<{
      total_connections: number;
      active_queries: number;
      cache_hit_ratio_pct: number;
      database_size: string;
      tables: Array<{ table_name: string; approx_rows: number; total_size: string }>;
      activities: Array<{ pid: number; state: string; duration_ms: number; query: string }>;
    }>('/api/owner/infra/db'),
  infraMigrations: () =>
    request<{ files: Array<{ name: string; size_bytes: number }> }>('/api/owner/infra/migrations'),
  infraErrors: (status = '') =>
    request<{ items: Array<Record<string, unknown>> }>(`/api/owner/infra/errors?status=${encodeURIComponent(status)}`),
  setErrorStatus: (id: number, status: 'open' | 'resolved' | 'muted') =>
    request<{ ok: boolean }>(`/api/owner/infra/errors/${id}/status`, {
      method: 'POST',
      body: JSON.stringify({ status }),
    }),
  ipRules: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/security/ip-rules'),
  addIPRule: (payload: { cidr: string; action: 'block' | 'allow'; reason: string; expires_hours?: number | null }) =>
    request<{ ok: boolean }>('/api/owner/security/ip-rules', { method: 'POST', body: JSON.stringify(payload) }),
  deleteIPRule: (id: number) =>
    request<{ ok: boolean }>(`/api/owner/security/ip-rules/${id}`, { method: 'DELETE' }),
  domainRules: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/security/domain-rules'),
  saveDomainRule: (payload: { pattern: string; action: 'block' | 'allow'; reason: string }) =>
    request<{ ok: boolean }>('/api/owner/security/domain-rules', { method: 'POST', body: JSON.stringify(payload) }),
  deleteDomainRule: (pattern: string) =>
    request<{ ok: boolean }>(`/api/owner/security/domain-rules?pattern=${encodeURIComponent(pattern)}`, { method: 'DELETE' }),
  loginHistory: (limit = 100) =>
    request<{ items: Array<Record<string, unknown>> }>(`/api/owner/security/login-history?limit=${limit}`),
  sendBotCommand: (id: string, command: 'restart' | 'logout' | 'pause' | 'start') =>
    request<{ ok: boolean }>(`/api/owner/bots/${encodeURIComponent(id)}/command`, {
      method: 'POST',
      body: JSON.stringify({ command }),
    }),
  jobs: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/ops/jobs'),
  toggleJob: (id: string, enabled: boolean) =>
    request<{ ok: boolean }>(`/api/owner/ops/jobs/${encodeURIComponent(id)}/toggle`, {
      method: 'POST',
      body: JSON.stringify({ enabled }),
    }),
  runJobNow: (id: string) =>
    request<{ ok: boolean; message: string }>(`/api/owner/ops/jobs/${encodeURIComponent(id)}/run`, {
      method: 'POST',
      body: JSON.stringify({}),
    }),
  crmNotes: (tenantID = '') =>
    request<{ items: Array<Record<string, unknown>> }>(`/api/owner/crm/notes?tenant_id=${encodeURIComponent(tenantID)}`),
  addCRMNote: (payload: { tenant_id: string; tags: string; note: string }) =>
    request<{ ok: boolean }>('/api/owner/crm/notes', { method: 'POST', body: JSON.stringify(payload) }),
  cmsArticles: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/content/articles'),
  createCMSArticle: (payload: { type: 'faq' | 'changelog'; title: string; body_md: string; published: boolean }) =>
    request<{ ok: boolean }>('/api/owner/content/articles', { method: 'POST', body: JSON.stringify(payload) }),
  deleteCMSArticle: (id: number) =>
    request<{ ok: boolean }>(`/api/owner/content/articles/${id}`, { method: 'DELETE' }),
  globalReplies: () => request<{ items: Array<Record<string, unknown>> }>('/api/owner/content/global-replies'),
  saveGlobalReply: (payload: { keyword: string; reply_text: string; match_type: 'exact' | 'contains'; is_active: boolean }) =>
    request<{ ok: boolean }>('/api/owner/content/global-replies', { method: 'POST', body: JSON.stringify(payload) }),
  deleteGlobalReply: (id: number) =>
    request<{ ok: boolean }>(`/api/owner/content/global-replies/${id}`, { method: 'DELETE' }),
  analyticsFunnel: () =>
    request<{ steps: Array<{ stage: string; count: number; pct: number }> }>('/api/owner/analytics/funnel'),
  botReliability: () =>
    request<{ items: Array<{ bot_id: string; label: string; status: string; lease_active: boolean; hits_7d: number; success_pct: number; score: number }> }>('/api/owner/analytics/reliability'),
};

export function formatUptime(sec: number): string {
  if (!sec || sec < 0) return '0s';
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  const s = Math.floor(sec % 60);
  if (d > 0) return `${d}h ${h}j ${m}m`;
  if (h > 0) return `${h}j ${m}m ${s}d`;
  if (m > 0) return `${m}m ${s}d`;
  return `${s}d`;
}

export function formatDateTime(iso?: string): string {
  if (!iso) return '—';
  const dt = new Date(iso);
  if (Number.isNaN(dt.getTime())) return iso;
  return dt.toLocaleString('id-ID', {
    day: '2-digit',
    month: 'short',
    year: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

export function formatNum(n: number | undefined): string {
  return (n ?? 0).toLocaleString('id-ID');
}

export function downloadCSV(filename: string, headers: string[], rows: (string | number | null | undefined)[][]) {
  const esc = (v: string | number | null | undefined) => {
    const s = String(v ?? '');
    return /[",\n\r]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s;
  };
  const csv = [headers.map(esc).join(','), ...rows.map((r) => r.map(esc).join(','))].join('\r\n');
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = filename;
  a.click();
  URL.revokeObjectURL(url);
}
