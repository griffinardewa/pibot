package tenant

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

const runtimeRulesDDL = `
CREATE TABLE IF NOT EXISTS bot_runtime_policy_revisions (
    bot_id TEXT PRIMARY KEY REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    revision BIGINT NOT NULL DEFAULT 0
);
ALTER TABLE bot_runtime_policy_revisions ADD COLUMN IF NOT EXISTS applied_revision BIGINT NOT NULL DEFAULT 0;
CREATE TABLE IF NOT EXISTS bot_command_policies (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    command TEXT NOT NULL,
    enabled BOOLEAN,
    min_role TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (bot_id,command)
);
CREATE TABLE IF NOT EXISTS bot_feature_overrides (
    bot_id TEXT NOT NULL REFERENCES bots(id) ON DELETE CASCADE,
    tenant_id TEXT NOT NULL REFERENCES tenants(id) ON DELETE CASCADE,
    target_scope TEXT NOT NULL CHECK (target_scope IN ('group','user')),
    target_jid TEXT NOT NULL,
    feature TEXT NOT NULL,
    enabled BOOLEAN NOT NULL,
    PRIMARY KEY (bot_id,target_scope,target_jid,feature)
);`

// CommandRule overrides one canonical command. A nil Enabled retains its default.
type CommandRule struct {
	Enabled *bool  `json:"enabled,omitempty"`
	MinRole string `json:"minRole,omitempty"`
}

type FeatureOverride struct {
	Scope   string `json:"scope"`
	Target  string `json:"target"`
	Feature string `json:"feature"`
	Enabled bool   `json:"enabled"`
}

type RuntimeRules struct {
	Revision        int64                  `json:"revision"`
	AppliedRevision int64                  `json:"appliedRevision"`
	Commands        map[string]CommandRule `json:"commands"`
	Overrides       []FeatureOverride      `json:"overrides"`
	MutedMembers    map[string]time.Time   `json:"mutedMembers,omitempty"`
}

func (r RuntimeRules) MemberMuted(groupJID, memberJID string, now time.Time) bool {
	return r.MutedMembers[groupJID+"|"+NormalizeWAJID(memberJID)].After(now)
}

func (r RuntimeRules) AllowsFeature(groupJID, userJID, feature string) bool {
	for _, item := range r.Overrides {
		if item.Feature != feature || item.Enabled {
			continue
		}
		if (item.Scope == "group" && item.Target == groupJID) || (item.Scope == "user" && item.Target == userJID) {
			return false
		}
	}
	return true
}

type RuntimeRulesStore interface {
	GetRuntimeRules(ctx context.Context, tenantID, botID string) (RuntimeRules, error)
	SetCommandRule(ctx context.Context, tenantID, botID, command string, enabled *bool, minRole string) (RuntimeRules, error)
	SetFeatureOverride(ctx context.Context, tenantID, botID string, rule FeatureOverride) (RuntimeRules, error)
}

// ListAccessPolicyRevisions gives the session reconciler a batched fallback for missed reload events.
func (r *PostgresRepository) ListAccessPolicyRevisions(ctx context.Context, botIDs []string) (map[string]time.Time, error) {
	rows, err := r.pool.Query(ctx, `SELECT bot_id,updated_at FROM bot_access_policies WHERE bot_id=ANY($1::text[])`, botIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]time.Time, len(botIDs))
	for rows.Next() {
		var id string
		var revision time.Time
		if err = rows.Scan(&id, &revision); err != nil {
			return nil, err
		}
		result[id] = revision
	}
	return result, rows.Err()
}

func (r *PostgresRepository) GetRuntimeRules(ctx context.Context, tenantID, botID string) (RuntimeRules, error) {
	result := RuntimeRules{
		Commands:     map[string]CommandRule{},
		Overrides:    []FeatureOverride{},
		MutedMembers: map[string]time.Time{},
	}
	// A single SELECT runs under one PostgreSQL MVCC snapshot (1 round-trip instead of 6).
	const query = `
SELECT
	COALESCE(r.revision, 0),
	COALESCE(r.applied_revision, 0),
	COALESCE((
		SELECT json_agg(json_build_object('command', c.command, 'enabled', c.enabled, 'min_role', c.min_role))
		FROM bot_command_policies c
		WHERE c.tenant_id = $1 AND c.bot_id = $2
	), '[]'::json),
	COALESCE((
		SELECT json_agg(json_build_object('scope', o.target_scope, 'target', o.target_jid, 'feature', o.feature, 'enabled', o.enabled)
			ORDER BY o.target_scope, o.target_jid, o.feature)
		FROM bot_feature_overrides o
		WHERE o.tenant_id = $1 AND o.bot_id = $2
	), '[]'::json),
	COALESCE((
		SELECT json_agg(json_build_object('group', m.group_jid, 'member', m.member_jid, 'expires_at', m.expires_at))
		FROM bot_group_member_mutes m
		WHERE m.tenant_id = $1 AND m.bot_id = $2 AND m.expires_at > NOW()
	), '[]'::json)
FROM bots b
LEFT JOIN bot_runtime_policy_revisions r ON r.bot_id = b.id AND r.tenant_id = b.tenant_id
WHERE b.tenant_id = $1 AND b.id = $2`

	var commandsRaw, overridesRaw, mutesRaw []byte
	err := r.pool.QueryRow(ctx, query, tenantID, botID).Scan(
		&result.Revision,
		&result.AppliedRevision,
		&commandsRaw,
		&overridesRaw,
		&mutesRaw,
	)
	if err != nil {
		if err == pgx.ErrNoRows {
			return result, ErrNotFound
		}
		return result, err
	}

	var commands []struct {
		Command string `json:"command"`
		Enabled *bool  `json:"enabled"`
		MinRole string `json:"min_role"`
	}
	if err = json.Unmarshal(commandsRaw, &commands); err != nil {
		return result, err
	}
	for _, c := range commands {
		result.Commands[c.Command] = CommandRule{Enabled: c.Enabled, MinRole: c.MinRole}
	}

	var overrides []struct {
		Scope   string `json:"scope"`
		Target  string `json:"target"`
		Feature string `json:"feature"`
		Enabled bool   `json:"enabled"`
	}
	if err = json.Unmarshal(overridesRaw, &overrides); err != nil {
		return result, err
	}
	for _, o := range overrides {
		result.Overrides = append(result.Overrides, FeatureOverride{
			Scope:   o.Scope,
			Target:  o.Target,
			Feature: o.Feature,
			Enabled: o.Enabled,
		})
	}

	var mutes []struct {
		Group     string    `json:"group"`
		Member    string    `json:"member"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err = json.Unmarshal(mutesRaw, &mutes); err != nil {
		return result, err
	}
	for _, m := range mutes {
		result.MutedMembers[m.Group+"|"+m.Member] = m.ExpiresAt
	}
	return result, nil
}

func (r *PostgresRepository) AcknowledgeRuntimeRules(ctx context.Context, tenantID, botID string, revision int64) error {
	_, err := r.pool.Exec(ctx, `UPDATE bot_runtime_policy_revisions SET applied_revision=GREATEST(applied_revision,$3) WHERE tenant_id=$1 AND bot_id=$2 AND revision>=$3`, tenantID, botID, revision)
	return err
}

func (r *PostgresRepository) SetCommandRule(ctx context.Context, tenantID, botID, command string, enabled *bool, minRole string) (RuntimeRules, error) {
	if err := r.updateRuntimeRule(ctx, tenantID, botID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO bot_command_policies (tenant_id,bot_id,command,enabled,min_role) VALUES ($1,$2,$3,$4,$5)
		ON CONFLICT (bot_id,command) DO UPDATE SET enabled=COALESCE(EXCLUDED.enabled,bot_command_policies.enabled), min_role=CASE WHEN EXCLUDED.min_role='' THEN bot_command_policies.min_role ELSE EXCLUDED.min_role END`, tenantID, botID, command, enabled, minRole)
		return err
	}); err != nil {
		return RuntimeRules{}, err
	}
	return r.GetRuntimeRules(ctx, tenantID, botID)
}

func (r *PostgresRepository) SetFeatureOverride(ctx context.Context, tenantID, botID string, rule FeatureOverride) (RuntimeRules, error) {
	if err := r.updateRuntimeRule(ctx, tenantID, botID, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO bot_feature_overrides (tenant_id,bot_id,target_scope,target_jid,feature,enabled) VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (bot_id,target_scope,target_jid,feature) DO UPDATE SET enabled=EXCLUDED.enabled`, tenantID, botID, rule.Scope, rule.Target, rule.Feature, rule.Enabled)
		return err
	}); err != nil {
		return RuntimeRules{}, err
	}
	return r.GetRuntimeRules(ctx, tenantID, botID)
}

func (r *PostgresRepository) updateRuntimeRule(ctx context.Context, tenantID, botID string, update func(pgx.Tx) error) error {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if strings.TrimSpace(tenantID) == "" || strings.TrimSpace(botID) == "" {
		return ErrTenantMismatch
	}
	var id string
	if err = tx.QueryRow(ctx, `SELECT id FROM bots WHERE tenant_id=$1 AND id=$2 FOR UPDATE`, tenantID, botID).Scan(&id); err != nil {
		if err == pgx.ErrNoRows {
			return ErrNotFound
		}
		return err
	}
	if err = update(tx); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO bot_runtime_policy_revisions (tenant_id,bot_id,revision) VALUES ($1,$2,1) ON CONFLICT (bot_id) DO UPDATE SET revision=bot_runtime_policy_revisions.revision+1`, tenantID, botID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
