package tenant

import (
	"context"
	"encoding/json"
	"time"
)

// BotMetricsDelta contains one isolated bot's accumulated activity since the last flush.
type BotMetricsDelta struct {
	BotID        string                     `json:"bot_id"`
	TenantID     string                     `json:"tenant_id"`
	DeviceJID    string                     `json:"device_jid"`
	Inbound      int64                      `json:"inbound"`
	Outbound     int64                      `json:"outbound"`
	Commands     map[string]int64           `json:"commands"`
	Users        []BotUserStatDelta         `json:"users"`
	Groups       map[string]int64           `json:"groups"`
	Features     map[string]BotFeatureDelta `json:"features"`
	GroupMembers []GroupMemberDelta         `json:"group_members"`
}

type GroupMemberDelta struct {
	GroupJID  string    `json:"group_jid"`
	MemberJID string    `json:"member_jid"`
	Day       string    `json:"day"`
	Messages  int64     `json:"messages"`
	Commands  int64     `json:"commands"`
	LastSeen  time.Time `json:"last_seen"`
}

type BatchMetricsRepository interface {
	RecordBotMetricsBatch(context.Context, []BotMetricsDelta) error
}

// RecordBotMetricsBatch atomically records a fleet-sized chunk in a single round trip.
// The device and tenant joins prevent a retired generation from restoring cleared metrics.
func (r *PostgresRepository) RecordBotMetricsBatch(ctx context.Context, deltas []BotMetricsDelta) error {
	if len(deltas) == 0 {
		return nil
	}
	payload, err := json.Marshal(deltas)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `WITH raw AS (
		SELECT * FROM jsonb_to_recordset($1::jsonb) AS r(bot_id text, tenant_id text, device_jid text,
			inbound bigint, outbound bigint, commands jsonb, users jsonb, groups jsonb, features jsonb,group_members jsonb)
	), valid AS MATERIALIZED (
		SELECT r.* FROM raw r JOIN bots b ON b.id=r.bot_id AND b.tenant_id=r.tenant_id
		WHERE r.device_jid='' OR r.device_jid=b.wa_device_jid
	), user_rows AS MATERIALIZED (
		SELECT v.bot_id,v.tenant_id,u.* FROM valid v CROSS JOIN LATERAL
		jsonb_to_recordset(NULLIF(v.users,'null'::jsonb)) AS u(user_jid text,display_name text,message_delta bigint,command_delta bigint)
		WHERE u.user_jid<>''
	), lifetime AS (
		INSERT INTO bot_metrics (bot_id,tenant_id,inbound_count,outbound_count,command_counts,updated_at)
		SELECT bot_id,tenant_id,inbound,outbound,COALESCE(NULLIF(commands,'null'::jsonb),'{}'::jsonb),NOW()
		FROM valid WHERE inbound<>0 OR outbound<>0 OR COALESCE(NULLIF(commands,'null'::jsonb),'{}'::jsonb)<>'{}'::jsonb ORDER BY bot_id
		ON CONFLICT (bot_id) DO UPDATE SET inbound_count=bot_metrics.inbound_count+EXCLUDED.inbound_count,
		outbound_count=bot_metrics.outbound_count+EXCLUDED.outbound_count,
		command_counts=COALESCE((SELECT jsonb_object_agg(k,val) FROM (
			SELECT key AS k,SUM(value::bigint) AS val FROM (
				SELECT * FROM jsonb_each_text(bot_metrics.command_counts) UNION ALL
				SELECT * FROM jsonb_each_text(EXCLUDED.command_counts)) combined GROUP BY key) agg),'{}'::jsonb), updated_at=NOW()
	), lifetime_users AS (
		INSERT INTO bot_user_stats (bot_id,tenant_id,user_jid,display_name,message_count,command_count,last_seen)
		SELECT bot_id,tenant_id,user_jid,display_name,message_delta,command_delta,NOW() FROM user_rows ORDER BY bot_id,user_jid
		ON CONFLICT (bot_id,user_jid) DO UPDATE SET
			display_name=CASE WHEN EXCLUDED.display_name<>'' THEN EXCLUDED.display_name ELSE bot_user_stats.display_name END,
			message_count=bot_user_stats.message_count+EXCLUDED.message_count,
			command_count=bot_user_stats.command_count+EXCLUDED.command_count,last_seen=NOW()
	), daily AS (
		INSERT INTO bot_daily_metrics (bot_id,tenant_id,day,inbound,outbound)
		SELECT bot_id,tenant_id,(NOW() AT TIME ZONE 'UTC')::date,inbound,outbound FROM valid WHERE inbound<>0 OR outbound<>0 ORDER BY bot_id
		ON CONFLICT (bot_id,day) DO UPDATE SET inbound=bot_daily_metrics.inbound+EXCLUDED.inbound,outbound=bot_daily_metrics.outbound+EXCLUDED.outbound
	), daily_users AS (
		INSERT INTO bot_daily_users (bot_id,tenant_id,day,user_jid,messages,commands)
		SELECT bot_id,tenant_id,(NOW() AT TIME ZONE 'UTC')::date,user_jid,message_delta,command_delta FROM user_rows ORDER BY bot_id,user_jid
		ON CONFLICT (bot_id,day,user_jid) DO UPDATE SET messages=bot_daily_users.messages+EXCLUDED.messages,commands=bot_daily_users.commands+EXCLUDED.commands
	), daily_groups AS (
		INSERT INTO bot_daily_groups (bot_id,tenant_id,day,group_jid,messages)
		SELECT bot_id,tenant_id,(NOW() AT TIME ZONE 'UTC')::date,g.key,g.value::bigint FROM valid
		CROSS JOIN LATERAL jsonb_each_text(NULLIF(groups,'null'::jsonb)) g ORDER BY bot_id,g.key
		ON CONFLICT (bot_id,day,group_jid) DO UPDATE SET messages=bot_daily_groups.messages+EXCLUDED.messages
	), daily_members AS (
		INSERT INTO bot_group_member_daily(tenant_id,bot_id,group_jid,member_jid,day,messages,commands,last_seen)
		SELECT v.tenant_id,v.bot_id,m.group_jid,m.member_jid,m.day,m.messages,m.commands,m.last_seen FROM valid v
		CROSS JOIN LATERAL jsonb_to_recordset(NULLIF(v.group_members,'null'::jsonb)) AS m(group_jid text,member_jid text,day date,messages bigint,commands bigint,last_seen timestamptz)
		JOIN bot_groups g ON g.bot_id=v.bot_id AND g.tenant_id=v.tenant_id AND g.group_jid=m.group_jid
		WHERE m.member_jid<>'' ORDER BY v.bot_id,m.group_jid,m.day,m.member_jid
		ON CONFLICT(bot_id,group_jid,day,member_jid) DO UPDATE SET messages=bot_group_member_daily.messages+EXCLUDED.messages,commands=bot_group_member_daily.commands+EXCLUDED.commands,last_seen=GREATEST(bot_group_member_daily.last_seen,EXCLUDED.last_seen)
	), daily_features AS (
		INSERT INTO bot_daily_features (bot_id,tenant_id,day,feature,hits,successes,latency_us)
		SELECT bot_id,tenant_id,(NOW() AT TIME ZONE 'UTC')::date,f.key,(f.value->>'hits')::bigint,
		(f.value->>'successes')::bigint,(f.value->>'latency_us')::bigint FROM valid
		CROSS JOIN LATERAL jsonb_each(NULLIF(features,'null'::jsonb)) f ORDER BY bot_id,f.key
		ON CONFLICT (bot_id,day,feature) DO UPDATE SET hits=bot_daily_features.hits+EXCLUDED.hits,
		successes=bot_daily_features.successes+EXCLUDED.successes,latency_us=bot_daily_features.latency_us+EXCLUDED.latency_us
	) SELECT COUNT(*) FROM valid`, payload)
	return err
}
