package bus

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"
)

// Lease identifies one generation of a bot session.
type Lease struct {
	BotID string
	Token string
}

// BatchLeaseManager returns only leases actually extended. On error the
// caller cannot infer loss of ownership and must respect the previous expiry.
type BatchLeaseManager interface {
	RenewBatch(ctx context.Context, leases []Lease, ttl time.Duration) (map[string]bool, error)
}

// BatchLeaseReleaser allows a worker to release drained sessions without one network round trip per bot.
type BatchLeaseReleaser interface { ReleaseBatch(context.Context, []Lease) error }

func (p *PostgresBus) ReleaseBatch(ctx context.Context, leases []Lease) error {
	if len(leases)==0 { return nil }
	ids,tokens:=make([]string,len(leases)),make([]string,len(leases))
	for i,l:=range leases { ids[i],tokens[i]=l.BotID,l.Token }
	_,err:=p.pool.Exec(ctx,`DELETE FROM bot_instance_leases l USING unnest($1::text[],$2::text[]) AS req(id,token)
	WHERE l.bot_id=req.id AND l.token=req.token`,ids,tokens)
	return err
}

var releaseBatchScript=redis.NewScript(`for i,key in ipairs(KEYS) do
  if redis.call("GET",key)==ARGV[i] then redis.call("DEL",key) end
end
return 1`)

func (r *RedisBus) ReleaseBatch(ctx context.Context,leases []Lease) error {
	if len(leases)==0 { return nil }
	keys,args:=make([]string,len(leases)),make([]any,len(leases))
	for i,l:=range leases { keys[i],args[i]=leaseKey(l.BotID),l.Token }
	return releaseBatchScript.Run(ctx,r.client,keys,args...).Err()
}

func (p *PostgresBus) RenewBatch(ctx context.Context, leases []Lease, ttl time.Duration) (map[string]bool, error) {
	if ttl.Milliseconds() <= 0 {
		return nil, fmt.Errorf("positive lease TTL required")
	}
	if len(leases) == 0 {
		return map[string]bool{}, nil
	}
	ids, tokens := make([]string, len(leases)), make([]string, len(leases))
	for i, lease := range leases {
		ids[i], tokens[i] = lease.BotID, lease.Token
	}
	const query = `
        UPDATE bot_instance_leases AS l
        SET expires_at = NOW() + ($3::bigint * INTERVAL '1 millisecond')
        FROM unnest($1::text[], $2::text[]) AS requested(bot_id, token)
        WHERE l.bot_id = requested.bot_id AND l.token = requested.token AND l.expires_at > NOW()
        RETURNING l.bot_id`
	rows, err := p.pool.Query(ctx, query, ids, tokens, ttl.Milliseconds())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	renewed := make(map[string]bool, len(leases))
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		renewed[id] = true
	}
	return renewed, rows.Err()
}

// Each batch is bounded by the session scheduler. Check the token and
// extend the matching leases atomically in one Redis command.
var renewBatchScript = redis.NewScript(`
local renewed = {}
for i, key in ipairs(KEYS) do
    if redis.call("GET", key) == ARGV[i+1] then
        redis.call("PEXPIRE", key, ARGV[1])
        renewed[#renewed+1] = i
    end
end
return renewed`)

func (r *RedisBus) RenewBatch(ctx context.Context, leases []Lease, ttl time.Duration) (map[string]bool, error) {
	if ttl.Milliseconds() <= 0 {
		return nil, fmt.Errorf("positive lease TTL required")
	}
	result := make(map[string]bool, len(leases))
	if len(leases) == 0 {
		return result, nil
	}
	keys := make([]string, len(leases))
	args := make([]any, len(leases)+1)
	args[0] = ttl.Milliseconds()
	for i, l := range leases {
		keys[i] = leaseKey(l.BotID)
		args[i+1] = l.Token
	}
	indices, err := renewBatchScript.Run(ctx, r.client, keys, args...).Int64Slice()
	if err != nil {
		return nil, err
	}
	for _, i := range indices {
		result[leases[i-1].BotID] = true
	}
	return result, nil
}

// LeaseLookup provides a read-only hint for background reconciliation.
// It never replaces Acquire, which remains the authority on ownership.
type LeaseLookup interface {
	HeldLeases(context.Context, []string) (map[string]bool, error)
}

func (r *RedisBus) HeldLeases(ctx context.Context, ids []string) (map[string]bool, error) {
	held := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return held, nil
	}
	keys := make([]string, len(ids))
	for i, id := range ids {
		keys[i] = leaseKey(id)
	}
	vals, err := r.client.MGet(ctx, keys...).Result()
	if err != nil {
		return nil, err
	}
	for i, v := range vals {
		if v != nil {
			held[ids[i]] = true
		}
	}
	return held, nil
}

func (p *PostgresBus) HeldLeases(ctx context.Context, ids []string) (map[string]bool, error) {
	held := make(map[string]bool, len(ids))
	if len(ids) == 0 {
		return held, nil
	}
	rows, err := p.pool.Query(ctx, `SELECT bot_id FROM bot_instance_leases WHERE bot_id=ANY($1::text[]) AND expires_at>NOW()`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		held[id] = true
	}
	return held, rows.Err()
}
