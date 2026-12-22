export type ServiceStatus = 'ok' | 'degraded' | 'down' | 'unconfigured';

export interface OwnerIdentity {
  id: string;
  name: string;
  email: string;
  role: string;
}

export interface RuntimeSnapshot {
  service: string;
  status: string;
  uptime_sec: number;
  started_at: string;
  go_version: string;
  num_cpu: number;
  goroutines: number;
  alloc_mb: number;
  sys_mb: number;
  num_gc: number;
  extra?: Record<string, unknown>;
}

export interface ServiceCheck {
  name: string;
  url?: string;
  status: ServiceStatus;
  http_status?: number;
  latency_ms: number;
  error?: string;
  checked_at: string;
  meta?: Record<string, unknown>;
}

export interface StateChange {
  service: string;
  from: ServiceStatus;
  to: ServiceStatus;
}

export interface Incident {
  service: string;
  from: ServiceStatus;
  to: ServiceStatus;
  timestamp: string;
  error?: string;
}

export interface SystemSnapshot {
  checked_at: string;
  overall_status: ServiceStatus;
  owner_runtime: RuntimeSnapshot;
  services: ServiceCheck[];
  changes?: StateChange[];
  latency_history?: Record<string, number[]>;
  incidents?: Incident[];
}

export interface Overview {
  generated_at: string;
  total_users: number;
  free_users: number;
  paid_users: number;
  expired_users: number;
  linked_telegram: number;
  linked_personal_wa: number;
  active_web_sessions: number;
  total_bots: number;
  connected_bots: number;
  pairing_bots: number;
  reconnecting_bots: number;
  active_bot_leases: number;
  active_bans: number;
  today_inbound: number;
  today_outbound: number;
  today_unique_users: number;
  total_feature_hits: number;
  total_feature_errors: number;
  avg_latency_ms: number;
}

export interface UserSummary {
  id: string;
  name: string;
  email: string;
  role: string;
  plan: string;
  telegram_id?: number;
  telegram_username?: string;
  personal_wa_phone?: string;
  active_bot_id?: string;
  bot_count: number;
  active_sessions: number;
  expires_at?: string;
  created_at: string;
  updated_at: string;
}

export interface UserList {
  total: number;
  limit: number;
  offset: number;
  items: UserSummary[];
}

export interface BotInfo {
  id: string;
  tenant_id: string;
  owner_name?: string;
  owner_email?: string;
  owner_plan?: string;
  label: string;
  wa_jid: string;
  wa_device_jid?: string;
  phone_number: string;
  status: string;
  power_level: string;
  pool: string;
  public_features: boolean;
  group_enabled: boolean;
  command_prefix: string;
  scope: string;
  sticker_pack_name?: string;
  sticker_pack_publisher?: string;
  disabled_features: string[];
  lease_instance_id?: string;
  lease_expires_at?: string;
  lease_active: boolean;
  created_at: string;
  updated_at: string;
}

export interface BotList {
  total: number;
  limit: number;
  offset: number;
  items: BotInfo[];
}

export interface UserDetail {
  user: UserSummary;
  bots: BotInfo[];
}

export interface BotTopGroup {
  group_jid: string;
  messages: number;
}

export interface BotTopUser {
  user_jid: string;
  messages: number;
  commands: number;
}

export interface BotDetail {
  bot: BotInfo;
  owner_wa_jids: string[];
  allowed_wa_jids: string[];
  owner_telegram_ids: number[];
  allowed_telegram_ids: number[];
  week_inbound: number;
  week_outbound: number;
  top_features: TopFeature[];
  top_groups: BotTopGroup[];
  top_users: BotTopUser[];
}

export interface PlatformFeatureStat {
  platform: string;
  feature: string;
  total_hits: number;
  success_hits: number;
  error_hits: number;
  avg_latency_ms: number;
}

export interface DailyMetric {
  day: string;
  inbound: number;
  outbound: number;
  unique_users: number;
  unique_groups: number;
}

export interface TopFeature {
  feature: string;
  hits: number;
  successes: number;
  avg_latency_ms: number;
}

export interface PlatformSummary {
  platform: string;
  total_hits: number;
  success_hits: number;
  error_hits: number;
  error_rate_pct: number;
  avg_latency_ms: number;
}

export interface AnalyticsReport {
  days: number;
  by_platform: PlatformFeatureStat[];
  platform_summary: PlatformSummary[];
  daily: DailyMetric[];
  top_features: TopFeature[];
  top_users: BotTopUser[];
  top_groups: BotTopGroup[];
  error_features: PlatformFeatureStat[];
  slowest_features: PlatformFeatureStat[];
  generated_at: string;
}

export interface UserGrowthDay {
  day: string;
  active_users: number;
  new_users: number;
  returning_users: number;
  cumulative_users: number;
  active_groups: number;
}

export interface PlanBreakdown {
  plan: string;
  tenants: number;
  bots: number;
  connected_bots: number;
}

export interface DormantBot {
  bot_id: string;
  label: string;
  status: string;
  last_active_day: string;
  days_idle: number;
}

export interface UserGrowthReport {
  days: number;
  total_wa_users: number;
  total_groups: number;
  dau: number;
  wau: number;
  mau: number;
  stickiness_pct: number;
  new_users_period: number;
  returning_users_period: number;
  active_groups_period: number;
  total_tenants: number;
  total_bots: number;
  connected_bots: number;
  dormant_bots_count: number;
  avg_msgs_per_user: number;
  daily: UserGrowthDay[];
  plan_breakdown: PlanBreakdown[];
  dormant_bots: DormantBot[];
  generated_at: string;
}

export interface SettingsInfo {
  addr: string;
  probe_interval: string;
  probe_timeout: string;
  session_ttl: string;
  cookie_secure: boolean;
  website_url: string;
  api_internal_url: string;
  wa_internal_url: string;
  wa_token_configured: boolean;
  telegram_health_url: string;
  db_configured: boolean;
  redis_configured: boolean;
}

export interface BanRecord {
  subject: string;
  reason: string;
  banned_at: string;
  expires_at?: string;
}

export interface QuotaRecord {
  day_key: string;
  subject: string;
  used_count: number;
  updated_at: string;
}

export interface GroupModLog {
  id: number;
  bot_id: string;
  group_jid: string;
  user_jid: string;
  action: string;
  reason: string;
  created_at: string;
}

export interface ModerationReport {
  limit: number;
  offset: number;
  bans: BanRecord[];
  today_quota: QuotaRecord[];
  group_logs: GroupModLog[];
  generated_at: string;
}

export interface AuditLogEntry {
  id: number;
  tenant_id: string;
  bot_id: string;
  actor_type: string;
  actor_id: string;
  action: string;
  detail: Record<string, unknown>;
  created_at: string;
}

export interface AuditLogList {
  total: number;
  limit: number;
  offset: number;
  items: AuditLogEntry[];
}

export interface GroupSummary {
  bot_id: string;
  bot_label?: string;
  tenant_id: string;
  owner_email?: string;
  group_jid: string;
  subject: string;
  participant_count: number;
  registered: boolean;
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
  rules_text?: string;
  warning_count: number;
  auto_reply_count: number;
}

export interface GroupList {
  total: number;
  limit: number;
  offset: number;
  items: GroupSummary[];
}

export interface GroupWarning {
  id: number;
  bot_id: string;
  group_jid: string;
  user_jid: string;
  reason: string;
  issued_by: string;
  created_at: string;
}

export interface GroupAutoReply {
  id: number;
  bot_id: string;
  group_jid: string;
  keyword: string;
  reply_text: string;
  match_type: string;
  updated_at: string;
}

export interface GroupDetail {
  group: GroupSummary;
  warnings: GroupWarning[];
  auto_replies: GroupAutoReply[];
  mod_logs: GroupModLog[];
}

export interface WebSessionInfo {
  tenant_id: string;
  tenant_name: string;
  email: string;
  role: string;
  created_at: string;
  expires_at: string;
}

export interface SQLResult {
  query: string;
  columns: string[];
  rows: string[][];
  rows_affected: number;
  duration_ms: number;
}
