package session

import (
	"context"
	"database/sql"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

const (
	defaultFlushDebounce   = 150 * time.Millisecond
	defaultFlushTimeout    = 10 * time.Second
	maxCachedMsgSecrets    = 512
	maxCachedSignalEntries = 512
)

type senderKeyID struct {
	group string
	user  string
}

type msgSecretKey struct {
	chat   string
	sender string
	id     string
}

type msgSecretEntry struct {
	secret []byte
	sender types.JID
}

// CachedStore wraps a whatsmeow *store.Device's hot Signal/privacy stores with an
// in-memory read cache and coalesced asynchronous write-behind flusher so remote
// Postgres latency never blocks incoming decryption or outgoing message encryption.
type CachedStore struct {
	device *store.Device
	ourJID string
	sqlDB  *sql.DB

	underlyingIdentities    store.IdentityStore
	underlyingSessions      store.SessionStore
	underlyingSenderKeys    store.SenderKeyStore
	underlyingAppStateKeys  store.AppStateSyncKeyStore
	underlyingMsgSecrets    store.MsgSecretStore
	underlyingPrivacyTokens store.PrivacyTokenStore
	underlyingNCTSalt       store.NCTSaltStore

	mu          sync.RWMutex
	flushMu     sync.Mutex
	flushCtx    context.Context
	flushCancel context.CancelFunc
	abandoned   bool

	sessionsPreloaded bool
	sessions          map[string][]byte
	dirtySessions     map[string][]byte

	identitiesPreloaded bool
	identities          map[string][32]byte
	dirtyIdentities     map[string][32]byte

	senderKeysPreloaded bool
	senderKeys          map[senderKeyID][]byte
	dirtySenderKeys     map[senderKeyID][]byte

	privacyPreloaded bool
	privacyTokens    map[string]*store.PrivacyToken
	dirtyPrivacy     map[string]store.PrivacyToken

	nctSaltLoaded bool
	nctSalt       []byte
	dirtyNCTSalt  bool
	nctSaltSet    bool

	appStateKeysPreloaded bool
	appStateKeys          map[string]*store.AppStateSyncKey
	latestAppStateKeyID   []byte

	msgSecrets      map[msgSecretKey]msgSecretEntry
	msgSecretOrder  []msgSecretKey
	dirtyMsgSecrets []store.MessageSecretInsert

	migratedPNs map[string]bool

	flushWake chan struct{}
	stopOnce  sync.Once
	stopCh    chan struct{}
	doneCh    chan struct{}
	closed    bool
}

// AttachCachedStore wraps device's hot stores in-place with an in-memory cache and background flusher.
// If device is nil or unpaired (ID == nil), it returns nil.
func AttachCachedStore(ctx context.Context, sqlDB *sql.DB, device *store.Device) *CachedStore {
	return attachCachedStore(ctx, sqlDB, device, true)
}

func attachCachedStore(ctx context.Context, sqlDB *sql.DB, device *store.Device, preload bool) *CachedStore {
	if device == nil || device.ID == nil || !device.Initialized || device.Deleted {
		return nil
	}
	cs := &CachedStore{
		device:                  device,
		ourJID:                  device.ID.String(),
		sqlDB:                   sqlDB,
		underlyingIdentities:    device.Identities,
		underlyingSessions:      device.Sessions,
		underlyingSenderKeys:    device.SenderKeys,
		underlyingAppStateKeys:  device.AppStateKeys,
		underlyingMsgSecrets:    device.MsgSecrets,
		underlyingPrivacyTokens: device.PrivacyTokens,
		underlyingNCTSalt:       device.NCTSalt,
		sessions:                make(map[string][]byte),
		dirtySessions:           make(map[string][]byte),
		identities:              make(map[string][32]byte),
		dirtyIdentities:         make(map[string][32]byte),
		senderKeys:              make(map[senderKeyID][]byte),
		dirtySenderKeys:         make(map[senderKeyID][]byte),
		privacyTokens:           make(map[string]*store.PrivacyToken),
		dirtyPrivacy:            make(map[string]store.PrivacyToken),
		appStateKeys:            make(map[string]*store.AppStateSyncKey),
		msgSecrets:              make(map[msgSecretKey]msgSecretEntry),
		migratedPNs:             make(map[string]bool),
		flushWake:               make(chan struct{}, 1),
		stopCh:                  make(chan struct{}),
		doneCh:                  make(chan struct{}),
	}
	cs.flushCtx, cs.flushCancel = context.WithCancel(context.Background())

	if preload && sqlDB != nil {
		cs.preload(ctx)
	}

	device.Identities = cs
	device.Sessions = cs
	device.SenderKeys = cs
	device.AppStateKeys = cs
	device.MsgSecrets = cs
	device.PrivacyTokens = cs
	device.NCTSalt = cs

	go cs.flushLoop()
	return cs
}

func (c *CachedStore) preload(ctx context.Context) {
	preCtx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var wg sync.WaitGroup
	wg.Add(6)

	go func() {
		defer wg.Done()
		rows, err := c.sqlDB.QueryContext(preCtx, `SELECT their_id, session FROM whatsmeow_sessions WHERE our_jid=$1`, c.ourJID)
		if err != nil {
			return
		}
		defer rows.Close()
		loaded := make(map[string][]byte)
		for rows.Next() {
			var addr string
			var sess []byte
			if rows.Scan(&addr, &sess) == nil {
				loaded[addr] = sess
			}
		}
		if rows.Err() == nil {
			c.mu.Lock()
			for k, v := range loaded {
				if _, exists := c.sessions[k]; !exists {
					c.sessions[k] = v
				}
			}
			c.sessionsPreloaded = true
			c.mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		rows, err := c.sqlDB.QueryContext(preCtx, `SELECT their_id, identity FROM whatsmeow_identity_keys WHERE our_jid=$1`, c.ourJID)
		if err != nil {
			return
		}
		defer rows.Close()
		loaded := make(map[string][32]byte)
		for rows.Next() {
			var addr string
			var id []byte
			if rows.Scan(&addr, &id) == nil && len(id) == 32 {
				loaded[addr] = *(*[32]byte)(id)
			}
		}
		if rows.Err() == nil {
			c.mu.Lock()
			for k, v := range loaded {
				if _, exists := c.identities[k]; !exists {
					c.identities[k] = v
				}
			}
			c.identitiesPreloaded = true
			c.mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		rows, err := c.sqlDB.QueryContext(preCtx, `SELECT chat_id, sender_id, sender_key FROM whatsmeow_sender_keys WHERE our_jid=$1`, c.ourJID)
		if err != nil {
			return
		}
		defer rows.Close()
		loaded := make(map[senderKeyID][]byte)
		for rows.Next() {
			var grp, usr string
			var key []byte
			if rows.Scan(&grp, &usr, &key) == nil {
				loaded[senderKeyID{group: grp, user: usr}] = key
			}
		}
		if rows.Err() == nil {
			c.mu.Lock()
			for k, v := range loaded {
				if _, exists := c.senderKeys[k]; !exists {
					c.senderKeys[k] = v
				}
			}
			c.senderKeysPreloaded = true
			c.mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		rows, err := c.sqlDB.QueryContext(preCtx, `SELECT their_jid, token, timestamp, sender_timestamp FROM whatsmeow_privacy_tokens WHERE our_jid=$1`, c.ourJID)
		if err != nil {
			return
		}
		defer rows.Close()
		loaded := make(map[string]*store.PrivacyToken)
		for rows.Next() {
			var theirRaw string
			var tokBytes []byte
			var ts int64
			var senderTS sql.NullInt64
			if rows.Scan(&theirRaw, &tokBytes, &ts, &senderTS) == nil {
				jid, parseErr := types.ParseJID(theirRaw)
				if parseErr != nil {
					continue
				}
				pt := &store.PrivacyToken{
					User:      jid.ToNonAD(),
					Token:     tokBytes,
					Timestamp: time.Unix(ts, 0),
				}
				if senderTS.Valid {
					pt.SenderTimestamp = time.Unix(senderTS.Int64, 0)
				}
				loaded[pt.User.String()] = pt
			}
		}
		if rows.Err() == nil {
			c.mu.Lock()
			for k, v := range loaded {
				if _, exists := c.privacyTokens[k]; !exists {
					c.privacyTokens[k] = v
				}
			}
			c.privacyPreloaded = true
			c.mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		var salt []byte
		err := c.sqlDB.QueryRowContext(preCtx, `SELECT salt FROM whatsmeow_nct_salt WHERE our_jid=$1`, c.ourJID).Scan(&salt)
		if err == nil || errors.Is(err, sql.ErrNoRows) {
			c.mu.Lock()
			if !c.dirtyNCTSalt {
				c.nctSalt = salt
				c.nctSaltLoaded = true
			}
			c.mu.Unlock()
		}
	}()

	go func() {
		defer wg.Done()
		rows, err := c.sqlDB.QueryContext(preCtx, `SELECT key_id, key_data, timestamp, fingerprint FROM whatsmeow_app_state_sync_keys WHERE jid=$1 ORDER BY timestamp DESC`, c.ourJID)
		if err != nil {
			return
		}
		defer rows.Close()
		loaded := make(map[string]*store.AppStateSyncKey)
		var latestID []byte
		for rows.Next() {
			var keyID []byte
			var item store.AppStateSyncKey
			if rows.Scan(&keyID, &item.Data, &item.Timestamp, &item.Fingerprint) == nil {
				if len(latestID) == 0 {
					latestID = cloneBytes(keyID)
				}
				cp := item
				loaded[string(keyID)] = &cp
			}
		}
		if rows.Err() == nil {
			c.mu.Lock()
			for k, v := range loaded {
				if _, exists := c.appStateKeys[k]; !exists {
					c.appStateKeys[k] = v
				}
			}
			if len(latestID) > 0 && len(c.latestAppStateKeyID) == 0 {
				c.latestAppStateKeyID = latestID
			}
			c.appStateKeysPreloaded = true
			c.mu.Unlock()
		}
	}()

	wg.Wait()
}

func (c *CachedStore) triggerFlush() {
	select {
	case c.flushWake <- struct{}{}:
	default:
	}
}

func (c *CachedStore) flushLoop() {
	defer close(c.doneCh)
	backoff := time.Second
	for {
		select {
		case <-c.stopCh:
			return
		case <-c.flushWake:
			// Coalesce burst writes with small jitter to avoid synchronized DB storms.
			timer := time.NewTimer(jitterDelay(defaultFlushDebounce))
			select {
			case <-c.stopCh:
				timer.Stop()
				return
			case <-timer.C:
			}
			flushCtx, cancel := context.WithTimeout(c.flushCtx, defaultFlushTimeout)
			failed := c.flushOnce(flushCtx)
			cancel()
			if failed {
				if !waitForRetry(c.stopCh, jitterDelay(backoff)) {
					return
				}
				backoff = min(backoff*2, 10*time.Second)
				c.triggerFlush()
			} else {
				backoff = time.Second
			}
		}
	}
}

func waitForRetry(stop <-chan struct{}, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-stop:
		return false
	case <-timer.C:
		return true
	}
}

// Abandon fences cached writes as soon as lease ownership is lost, before cleanup is queued.
func (c *CachedStore) Abandon() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.abandoned = true
	c.closed = true
	c.mu.Unlock()
	c.flushCancel()
	c.stopOnce.Do(func() { close(c.stopCh) })
}

// Stop flushes any pending dirty entries (unless skipFlush is true, e.g., after logout/delete)
// and terminates the background flusher.
func (c *CachedStore) Stop(ctx context.Context, skipFlush bool) bool {
	if c == nil {
		return true
	}
	if skipFlush {
		c.Abandon()
	}
	c.stopOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		c.mu.Unlock()
		close(c.stopCh)
	})
	select {
	case <-c.doneCh:
	case <-ctx.Done():
		c.Abandon()
		return false
	}
	if !skipFlush && !c.device.Deleted {
		for c.flushOnce(ctx) {
			if ctx.Err()!=nil { c.Abandon(); return false }
			timer:=time.NewTimer(500*time.Millisecond)
			select { case <-ctx.Done(): timer.Stop(); c.Abandon(); return false; case <-timer.C: }
		}
	}
	c.flushCancel()
	return true
}

// Flush immediately persists all pending dirty entries to the underlying store.
func (c *CachedStore) Flush(ctx context.Context) {
	if c == nil || c.device.Deleted {
		return
	}
	c.flushOnce(ctx)
}

func (c *CachedStore) flushOnce(ctx context.Context) bool {
	c.flushMu.Lock()
	defer c.flushMu.Unlock()
	if ctx.Err() != nil {
		return true
	}
	writeCtx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(c.flushCtx, cancel)
	defer func() { stop(); cancel() }()
	ctx = writeCtx
	c.mu.Lock()
	if c.abandoned || c.device.Deleted {
		c.dirtySessions = nil
		c.dirtyIdentities = nil
		c.dirtySenderKeys = nil
		c.dirtyPrivacy = nil
		c.dirtyNCTSalt = false
		c.dirtyMsgSecrets = nil
		c.mu.Unlock()
		return false
	}

	sessions := c.dirtySessions
	if len(sessions) > 0 {
		c.dirtySessions = make(map[string][]byte)
	}
	identities := c.dirtyIdentities
	if len(identities) > 0 {
		c.dirtyIdentities = make(map[string][32]byte)
	}
	senderKeys := c.dirtySenderKeys
	if len(senderKeys) > 0 {
		c.dirtySenderKeys = make(map[senderKeyID][]byte)
	}
	privacy := c.dirtyPrivacy
	if len(privacy) > 0 {
		c.dirtyPrivacy = make(map[string]store.PrivacyToken)
	}
	flushSalt := c.dirtyNCTSalt
	saltSet := c.nctSaltSet
	saltVal := cloneBytes(c.nctSalt)
	c.dirtyNCTSalt = false

	secrets := c.dirtyMsgSecrets
	if len(secrets) > 0 {
		c.dirtyMsgSecrets = nil
	}
	c.mu.Unlock()
	failed := false

	if len(identities) == 1 {
		for addr, key := range identities {
			if err := c.underlyingIdentities.PutIdentity(ctx, addr, key); err != nil {
				failed = true
				log.Printf("cached store %s: flush identity %s failed: %v", c.ourJID, addr, err)
				c.requeueIdentity(addr, key)
			}
		}
	} else if len(identities) > 1 {
		if err := c.flushIdentitiesBatch(ctx, identities); err != nil {
			failed = true
			log.Printf("cached store %s: flush %d identities failed: %v", c.ourJID, len(identities), err)
			for addr, key := range identities {
				c.requeueIdentity(addr, key)
			}
		}
	}

	if len(sessions) == 1 {
		for addr, sess := range sessions {
			if err := c.underlyingSessions.PutSession(ctx, addr, sess); err != nil {
				failed = true
				log.Printf("cached store %s: flush session %s failed: %v", c.ourJID, addr, err)
				c.requeueSessions(sessions)
			}
		}
	} else if len(sessions) > 1 {
		if err := c.flushSessionsBatch(ctx, sessions); err != nil {
			failed = true
			log.Printf("cached store %s: flush %d sessions failed: %v", c.ourJID, len(sessions), err)
			c.requeueSessions(sessions)
		}
	}

	if len(senderKeys) == 1 {
		for k, val := range senderKeys {
			if err := c.underlyingSenderKeys.PutSenderKey(ctx, k.group, k.user, val); err != nil {
				failed = true
				log.Printf("cached store %s: flush sender key (%s/%s) failed: %v", c.ourJID, k.group, k.user, err)
				c.requeueSenderKey(k, val)
			}
		}
	} else if len(senderKeys) > 1 {
		if err := c.flushSenderKeysBatch(ctx, senderKeys); err != nil {
			failed = true
			log.Printf("cached store %s: flush %d sender keys failed: %v", c.ourJID, len(senderKeys), err)
			for k, val := range senderKeys {
				c.requeueSenderKey(k, val)
			}
		}
	}

	if len(privacy) > 0 {
		tokens := make([]store.PrivacyToken, 0, len(privacy))
		for _, tok := range privacy {
			tokens = append(tokens, tok)
		}
		if err := c.underlyingPrivacyTokens.PutPrivacyTokens(ctx, tokens...); err != nil {
			failed = true
			log.Printf("cached store %s: flush %d privacy tokens failed: %v", c.ourJID, len(tokens), err)
			c.mu.Lock()
			for key, tok := range privacy {
				if _, newer := c.dirtyPrivacy[key]; !newer {
					c.dirtyPrivacy[key] = tok
				}
			}
			c.mu.Unlock()
		}
	}

	if flushSalt {
		var err error
		if saltSet {
			err = c.underlyingNCTSalt.PutNCTSalt(ctx, saltVal)
		} else {
			err = c.underlyingNCTSalt.DeleteNCTSalt(ctx)
		}
		if err != nil {
			failed = true
			log.Printf("cached store %s: flush nct salt failed: %v", c.ourJID, err)
			c.mu.Lock()
			if !c.dirtyNCTSalt {
				c.dirtyNCTSalt = true
			}
			c.mu.Unlock()
		}
	}

	if len(secrets) > 0 {
		if err := c.underlyingMsgSecrets.PutMessageSecrets(ctx, secrets); err != nil {
			failed = true
			log.Printf("cached store %s: flush %d msg secrets failed: %v", c.ourJID, len(secrets), err)
			c.mu.Lock()
			if !c.abandoned && !c.closed {
				combined := append(secrets, c.dirtyMsgSecrets...)
				if len(combined) > maxCachedMsgSecrets {
					combined = combined[len(combined)-maxCachedMsgSecrets:]
				}
				c.dirtyMsgSecrets = combined
			}
			c.mu.Unlock()
		}
	}
	c.mu.Lock()
	c.trimCleanCachesLocked()
	c.mu.Unlock()
	return failed
}

func trimCleanCache[K comparable,V,D any](cache map[K]V, dirty map[K]D) bool {
	if len(cache) <= 2*maxCachedSignalEntries { return false }
	trimmed:=false
	for key:=range cache {
		if _,pending:=dirty[key]; pending { continue }
		delete(cache,key); trimmed=true
		if len(cache)<=maxCachedSignalEntries { break }
	}
	return trimmed
}

func (c *CachedStore) trimCleanCachesLocked() {
	if trimCleanCache(c.sessions,c.dirtySessions) { c.sessionsPreloaded=false }
	if trimCleanCache(c.identities,c.dirtyIdentities) { c.identitiesPreloaded=false }
	if trimCleanCache(c.senderKeys,c.dirtySenderKeys) { c.senderKeysPreloaded=false }
	if trimCleanCache(c.privacyTokens,c.dirtyPrivacy) { c.privacyPreloaded=false }
	if len(c.migratedPNs) > maxCachedSignalEntries {
		c.migratedPNs = make(map[string]bool)
	}
	if cap(c.msgSecretOrder) > 2*maxCachedMsgSecrets && len(c.msgSecretOrder) <= maxCachedMsgSecrets {
		compacted := make([]msgSecretKey, len(c.msgSecretOrder))
		copy(compacted, c.msgSecretOrder)
		c.msgSecretOrder = compacted
	}
}

// TrimIdleCaches is invoked by the instance-wide reconcile loop so idle sessions
// do not spawn thousands of individual cleanup tickers.
func (c *CachedStore) TrimIdleCaches() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.trimCleanCachesLocked()
	c.mu.Unlock()
}

// Synchronize direct store mutations with write-behind flushes so a deleted
// key cannot be resurrected by an older in-flight batch.
func (c *CachedStore) directWrite(ctx context.Context) (context.Context,func(),error) {
	c.flushMu.Lock()
	c.mu.RLock()
	closed:=c.closed
	c.mu.RUnlock()
	if closed || ctx.Err()!=nil { c.flushMu.Unlock(); return nil,nil,context.Canceled }
	writeCtx,cancel:=context.WithCancel(ctx)
	stop:=context.AfterFunc(c.flushCtx,cancel)
	return writeCtx,func(){stop();cancel();c.flushMu.Unlock()},nil
}

func (c *CachedStore) flushSessionsBatch(ctx context.Context, sessions map[string][]byte) error {
	if c.sqlDB == nil {
		return c.underlyingSessions.PutManySessions(ctx, sessions)
	}
	addrs := make([]string, 0, len(sessions))
	blobs := make([][]byte, 0, len(sessions))
	for addr, sess := range sessions {
		addrs = append(addrs, addr)
		blobs = append(blobs, sess)
	}
	const batchSQL = `
		INSERT INTO whatsmeow_sessions (our_jid, their_id, session)
		SELECT $1, addr, sess
		FROM UNNEST($2::text[], $3::bytea[]) AS t(addr, sess)
		ON CONFLICT (our_jid, their_id) DO UPDATE SET session=excluded.session`
	if _, err := c.sqlDB.ExecContext(ctx, batchSQL, c.ourJID, addrs, blobs); err != nil {
		// Fallback to underlying store (e.g. if SQLite or non-pgx driver)
		return c.underlyingSessions.PutManySessions(ctx, sessions)
	}
	return nil
}

func (c *CachedStore) flushIdentitiesBatch(ctx context.Context, identities map[string][32]byte) error {
	if c.sqlDB != nil {
		addrs := make([]string, 0, len(identities))
		keys := make([][]byte, 0, len(identities))
		for addr, key := range identities {
			k := key
			addrs = append(addrs, addr)
			keys = append(keys, k[:])
		}
		const batchSQL = `
			INSERT INTO whatsmeow_identity_keys (our_jid, their_id, identity)
			SELECT $1, addr, id
			FROM UNNEST($2::text[], $3::bytea[]) AS t(addr, id)
			ON CONFLICT (our_jid, their_id) DO UPDATE SET identity=excluded.identity`
		if _, err := c.sqlDB.ExecContext(ctx, batchSQL, c.ourJID, addrs, keys); err == nil {
			return nil
		}
	}
	for addr, key := range identities {
		if err := c.underlyingIdentities.PutIdentity(ctx, addr, key); err != nil {
			return err
		}
	}
	return nil
}

func (c *CachedStore) flushSenderKeysBatch(ctx context.Context, senderKeys map[senderKeyID][]byte) error {
	if c.sqlDB != nil {
		groups := make([]string, 0, len(senderKeys))
		users := make([]string, 0, len(senderKeys))
		keys := make([][]byte, 0, len(senderKeys))
		for k, val := range senderKeys {
			groups = append(groups, k.group)
			users = append(users, k.user)
			keys = append(keys, val)
		}
		const batchSQL = `
			INSERT INTO whatsmeow_sender_keys (our_jid, chat_id, sender_id, sender_key)
			SELECT $1, grp, usr, sk
			FROM UNNEST($2::text[], $3::text[], $4::bytea[]) AS t(grp, usr, sk)
			ON CONFLICT (our_jid, chat_id, sender_id) DO UPDATE SET sender_key=excluded.sender_key`
		if _, err := c.sqlDB.ExecContext(ctx, batchSQL, c.ourJID, groups, users, keys); err == nil {
			return nil
		}
	}
	for k, val := range senderKeys {
		if err := c.underlyingSenderKeys.PutSenderKey(ctx, k.group, k.user, val); err != nil {
			return err
		}
	}
	return nil
}

func (c *CachedStore) requeueIdentity(addr string, key [32]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirtyIdentities != nil {
		if _, newer := c.dirtyIdentities[addr]; !newer {
			c.dirtyIdentities[addr] = key
		}
	}
}

func (c *CachedStore) requeueSessions(sessions map[string][]byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirtySessions != nil {
		for addr, sess := range sessions {
			if _, newer := c.dirtySessions[addr]; !newer {
				c.dirtySessions[addr] = sess
			}
		}
	}
}

func (c *CachedStore) requeueSenderKey(k senderKeyID, val []byte) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.dirtySenderKeys != nil {
		if _, newer := c.dirtySenderKeys[k]; !newer {
			c.dirtySenderKeys[k] = val
		}
	}
}

func cloneBytes(b []byte) []byte {
	if b == nil {
		return nil
	}
	cp := make([]byte, len(b))
	copy(cp, b)
	return cp
}

/* ==================== SessionStore ==================== */

func (c *CachedStore) GetSession(ctx context.Context, address string) ([]byte, error) {
	c.mu.RLock()
	sess, ok := c.sessions[address]
	preloaded := c.sessionsPreloaded
	c.mu.RUnlock()
	if ok || preloaded {
		return cloneBytes(sess), nil
	}
	loaded, err := c.underlyingSessions.GetSession(ctx, address)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if _, exists := c.sessions[address]; !exists {
		c.sessions[address] = cloneBytes(loaded)
	} else {
		loaded = c.sessions[address]
	}
	c.mu.Unlock()
	return cloneBytes(loaded), nil
}

func (c *CachedStore) HasSession(ctx context.Context, address string) (bool, error) {
	c.mu.RLock()
	sess, ok := c.sessions[address]
	preloaded := c.sessionsPreloaded
	c.mu.RUnlock()
	if ok || preloaded {
		return len(sess) > 0, nil
	}
	has, err := c.underlyingSessions.HasSession(ctx, address)
	if err != nil {
		return false, err
	}
	if !has {
		c.mu.Lock()
		if _, exists := c.sessions[address]; !exists {
			c.sessions[address] = nil
		}
		c.mu.Unlock()
	}
	return has, nil
}

func (c *CachedStore) GetManySessions(ctx context.Context, addresses []string) (map[string][]byte, error) {
	if len(addresses) == 0 {
		return nil, nil
	}
	result := make(map[string][]byte, len(addresses))
	var missing []string

	c.mu.RLock()
	preloaded := c.sessionsPreloaded
	for _, addr := range addresses {
		sess, ok := c.sessions[addr]
		if ok || preloaded {
			result[addr] = cloneBytes(sess)
		} else {
			missing = append(missing, addr)
		}
	}
	c.mu.RUnlock()

	if len(missing) == 0 {
		return result, nil
	}

	fetched, err := c.underlyingSessions.GetManySessions(ctx, missing)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	for _, addr := range missing {
		raw := fetched[addr]
		if existing, exists := c.sessions[addr]; exists {
			result[addr] = cloneBytes(existing)
		} else {
			c.sessions[addr] = cloneBytes(raw)
			result[addr] = cloneBytes(raw)
		}
	}
	c.mu.Unlock()
	return result, nil
}

func (c *CachedStore) PutSession(ctx context.Context, address string, session []byte) error {
	cp := cloneBytes(session)
	c.mu.Lock()
	c.sessions[address] = cp
	if !c.closed && c.dirtySessions != nil {
		c.dirtySessions[address] = cp
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) PutManySessions(ctx context.Context, sessions map[string][]byte) error {
	if len(sessions) == 0 {
		return nil
	}
	copies := make(map[string][]byte, len(sessions))
	for addr, sess := range sessions {
		copies[addr] = cloneBytes(sess)
	}
	c.mu.Lock()
	for addr, cp := range copies {
		c.sessions[addr] = cp
		if !c.closed && c.dirtySessions != nil {
			c.dirtySessions[addr] = cp
		}
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) DeleteAllSessions(ctx context.Context, phone string) error {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	prefix := phone + ":"
	c.mu.Lock()
	for addr := range c.sessions {
		if strings.HasPrefix(addr, prefix) {
			c.sessions[addr] = nil
		}
	}
	for addr := range c.dirtySessions {
		if strings.HasPrefix(addr, prefix) {
			delete(c.dirtySessions, addr)
		}
	}
	c.mu.Unlock()
	return c.underlyingSessions.DeleteAllSessions(ctx, phone)
}

func (c *CachedStore) DeleteSession(ctx context.Context, address string) error {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	c.mu.Lock()
	c.sessions[address] = nil
	delete(c.dirtySessions, address)
	c.mu.Unlock()
	return c.underlyingSessions.DeleteSession(ctx, address)
}

func (c *CachedStore) MigratePNToLID(ctx context.Context, pn, lid types.JID) error {
	pnSignal := pn.SignalAddressUser()
	lidSignal := lid.SignalAddressUser()

	c.mu.RLock()
	already := c.migratedPNs[pnSignal]
	c.mu.RUnlock()
	if already {
		return nil
	}

	if c.flushOnce(ctx) { return errors.New("session flush failed before identity migration") }
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	if err := c.underlyingSessions.MigratePNToLID(ctx, pn, lid); err != nil {
		return err
	}

	c.mu.Lock()
	c.migratedPNs[pnSignal] = true
	pnPrefix := pnSignal + ":"
	for addr, sess := range c.sessions {
		if strings.HasPrefix(addr, pnPrefix) {
			newAddr := lidSignal + strings.TrimPrefix(addr, pnSignal)
			if len(sess) > 0 && len(c.sessions[newAddr]) == 0 {
				c.sessions[newAddr] = sess
			}
			c.sessions[addr] = nil
		}
	}
	for addr, id := range c.identities {
		if strings.HasPrefix(addr, pnPrefix) {
			newAddr := lidSignal + strings.TrimPrefix(addr, pnSignal)
			if _, exists := c.identities[newAddr]; !exists {
				c.identities[newAddr] = id
			}
			delete(c.identities, addr)
		}
	}
	for k, sk := range c.senderKeys {
		if strings.HasPrefix(k.user, pnPrefix) {
			newK := senderKeyID{group: k.group, user: lidSignal + strings.TrimPrefix(k.user, pnSignal)}
			if len(sk) > 0 && len(c.senderKeys[newK]) == 0 {
				c.senderKeys[newK] = sk
			}
			delete(c.senderKeys, k)
		}
	}
	c.mu.Unlock()
	return nil
}

/* ==================== IdentityStore ==================== */

func (c *CachedStore) PutIdentity(ctx context.Context, address string, key [32]byte) error {
	c.mu.Lock()
	c.identities[address] = key
	if !c.closed && c.dirtyIdentities != nil {
		c.dirtyIdentities[address] = key
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) DeleteAllIdentities(ctx context.Context, phone string) error {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	prefix := phone + ":"
	c.mu.Lock()
	for addr := range c.identities {
		if strings.HasPrefix(addr, prefix) {
			delete(c.identities, addr)
		}
	}
	for addr := range c.dirtyIdentities {
		if strings.HasPrefix(addr, prefix) {
			delete(c.dirtyIdentities, addr)
		}
	}
	c.mu.Unlock()
	return c.underlyingIdentities.DeleteAllIdentities(ctx, phone)
}

func (c *CachedStore) DeleteIdentity(ctx context.Context, address string) error {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	c.mu.Lock()
	delete(c.identities, address)
	delete(c.dirtyIdentities, address)
	c.mu.Unlock()
	return c.underlyingIdentities.DeleteIdentity(ctx, address)
}

func (c *CachedStore) IsTrustedIdentity(ctx context.Context, address string, key [32]byte) (bool, error) {
	c.mu.RLock()
	existing, ok := c.identities[address]
	preloaded := c.identitiesPreloaded
	c.mu.RUnlock()
	if ok {
		return existing == key, nil
	}
	if preloaded {
		return true, nil
	}
	trusted, err := c.underlyingIdentities.IsTrustedIdentity(ctx, address, key)
	if err == nil && trusted {
		c.mu.Lock()
		c.identities[address] = key
		c.mu.Unlock()
	}
	return trusted, err
}

/* ==================== SenderKeyStore ==================== */

func (c *CachedStore) PutSenderKey(ctx context.Context, group, user string, session []byte) error {
	cp := cloneBytes(session)
	k := senderKeyID{group: group, user: user}
	c.mu.Lock()
	c.senderKeys[k] = cp
	if !c.closed && c.dirtySenderKeys != nil {
		c.dirtySenderKeys[k] = cp
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) GetSenderKey(ctx context.Context, group, user string) ([]byte, error) {
	k := senderKeyID{group: group, user: user}
	c.mu.RLock()
	val, ok := c.senderKeys[k]
	preloaded := c.senderKeysPreloaded
	c.mu.RUnlock()
	if ok || preloaded {
		return cloneBytes(val), nil
	}
	loaded, err := c.underlyingSenderKeys.GetSenderKey(ctx, group, user)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if _, exists := c.senderKeys[k]; !exists {
		c.senderKeys[k] = cloneBytes(loaded)
	} else {
		loaded = c.senderKeys[k]
	}
	c.mu.Unlock()
	return cloneBytes(loaded), nil
}

/* ==================== AppStateSyncKeyStore ==================== */

func (c *CachedStore) PutAppStateSyncKey(ctx context.Context, id []byte, key store.AppStateSyncKey) error {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return err}; defer done()
	if err:=c.underlyingAppStateKeys.PutAppStateSyncKey(ctx,id,key);err!=nil{return err}
	c.mu.Lock()
	cp := key
	cp.Data = cloneBytes(key.Data)
	cp.Fingerprint = cloneBytes(key.Fingerprint)
	c.appStateKeys[string(id)] = &cp
	c.latestAppStateKeyID = cloneBytes(id)
	c.mu.Unlock()
	return nil
}

func (c *CachedStore) GetAppStateSyncKey(ctx context.Context, id []byte) (*store.AppStateSyncKey, error) {
	c.mu.RLock()
	val, ok := c.appStateKeys[string(id)]
	preloaded := c.appStateKeysPreloaded
	c.mu.RUnlock()
	if ok || preloaded {
		return val, nil
	}
	val, err := c.underlyingAppStateKeys.GetAppStateSyncKey(ctx, id)
	if err != nil || val == nil {
		return val, err
	}
	c.mu.Lock()
	c.appStateKeys[string(id)] = val
	c.mu.Unlock()
	return val, nil
}

func (c *CachedStore) GetLatestAppStateSyncKeyID(ctx context.Context) ([]byte, error) {
	c.mu.RLock()
	id := cloneBytes(c.latestAppStateKeyID)
	preloaded := c.appStateKeysPreloaded
	c.mu.RUnlock()
	if len(id) > 0 || preloaded {
		return id, nil
	}
	id, err := c.underlyingAppStateKeys.GetLatestAppStateSyncKeyID(ctx)
	if err == nil && len(id) > 0 {
		c.mu.Lock()
		c.latestAppStateKeyID = cloneBytes(id)
		c.mu.Unlock()
	}
	return id, err
}

func (c *CachedStore) GetAllAppStateSyncKeys(ctx context.Context) ([]*store.AppStateSyncKey, error) {
	return c.underlyingAppStateKeys.GetAllAppStateSyncKeys(ctx)
}

/* ==================== MsgSecretStore ==================== */

func (c *CachedStore) PutMessageSecrets(ctx context.Context, inserts []store.MessageSecretInsert) error {
	if len(inserts) == 0 {
		return nil
	}
	c.mu.Lock()
	for _, ins := range inserts {
		if ins.Chat.IsEmpty() || ins.Sender.IsEmpty() || ins.ID == "" || len(ins.Secret) == 0 {
			continue
		}
		c.recordMsgSecretLocked(ins.Chat.ToNonAD(), ins.Sender.ToNonAD(), ins.ID, ins.Secret)
		if !c.closed {
			c.dirtyMsgSecrets = append(c.dirtyMsgSecrets, store.MessageSecretInsert{
				Chat:   ins.Chat.ToNonAD(),
				Sender: ins.Sender.ToNonAD(),
				ID:     ins.ID,
				Secret: cloneBytes(ins.Secret),
			})
		}
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) PutMessageSecret(ctx context.Context, chat, sender types.JID, id types.MessageID, secret []byte) error {
	return c.PutMessageSecrets(ctx, []store.MessageSecretInsert{{
		Chat:   chat,
		Sender: sender,
		ID:     id,
		Secret: secret,
	}})
}

func (c *CachedStore) recordMsgSecretLocked(chat, sender types.JID, id types.MessageID, secret []byte) {
	k := msgSecretKey{chat: chat.String(), sender: sender.String(), id: string(id)}
	if _, exists := c.msgSecrets[k]; !exists {
		c.msgSecretOrder = append(c.msgSecretOrder, k)
	}
	c.msgSecrets[k] = msgSecretEntry{secret: cloneBytes(secret), sender: sender}
	for len(c.msgSecretOrder) > maxCachedMsgSecrets {
		oldest := c.msgSecretOrder[0]
		c.msgSecretOrder[0] = msgSecretKey{}
		c.msgSecretOrder = c.msgSecretOrder[1:]
		delete(c.msgSecrets, oldest)
	}
	if cap(c.msgSecretOrder) > 2*maxCachedMsgSecrets && len(c.msgSecretOrder) <= maxCachedMsgSecrets {
		compacted := make([]msgSecretKey, len(c.msgSecretOrder))
		copy(compacted, c.msgSecretOrder)
		c.msgSecretOrder = compacted
	}
}

func (c *CachedStore) GetMessageSecret(ctx context.Context, chat, sender types.JID, id types.MessageID) ([]byte, types.JID, error) {
	k := msgSecretKey{chat: chat.ToNonAD().String(), sender: sender.ToNonAD().String(), id: string(id)}
	c.mu.RLock()
	entry, ok := c.msgSecrets[k]
	c.mu.RUnlock()
	if ok {
		return cloneBytes(entry.secret), entry.sender, nil
	}
	secret, resolvedSender, err := c.underlyingMsgSecrets.GetMessageSecret(ctx, chat, sender, id)
	if err == nil && len(secret) > 0 {
		c.mu.Lock()
		c.recordMsgSecretLocked(chat.ToNonAD(), resolvedSender.ToNonAD(), id, secret)
		c.mu.Unlock()
	}
	return secret, resolvedSender, err
}

/* ==================== PrivacyTokenStore ==================== */

func (c *CachedStore) PutPrivacyTokens(ctx context.Context, tokens ...store.PrivacyToken) error {
	if len(tokens) == 0 {
		return nil
	}
	c.mu.Lock()
	for _, tok := range tokens {
		cp := tok
		cp.User = tok.User.ToNonAD()
		cp.Token = cloneBytes(tok.Token)
		c.privacyTokens[cp.User.String()] = &cp
		if !c.closed && c.dirtyPrivacy != nil {
			c.dirtyPrivacy[cp.User.String()] = cp
		}
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) GetPrivacyToken(ctx context.Context, user types.JID) (*store.PrivacyToken, error) {
	norm := user.ToNonAD()
	normKey := norm.String()

	c.mu.RLock()
	if pt, ok := c.privacyTokens[normKey]; ok && pt != nil {
		cp := *pt
		cp.Token = cloneBytes(pt.Token)
		c.mu.RUnlock()
		return &cp, nil
	}
	preloaded := c.privacyPreloaded
	c.mu.RUnlock()

	keysToCheck := []string{normKey}
	if c.device != nil {
		if alt, err := c.device.GetAltJID(ctx, norm); err == nil && !alt.IsEmpty() {
			altKey := alt.ToNonAD().String()
			keysToCheck = append(keysToCheck, altKey)
			c.mu.RLock()
			if pt, ok := c.privacyTokens[altKey]; ok && pt != nil {
				cp := *pt
				cp.Token = cloneBytes(pt.Token)
				c.mu.RUnlock()
				return &cp, nil
			}
			c.mu.RUnlock()
		}
	}
	_ = keysToCheck
	if preloaded {
		return nil, nil
	}
	tok, err := c.underlyingPrivacyTokens.GetPrivacyToken(ctx, user)
	if err != nil {
		return nil, err
	}
	if tok != nil {
		c.mu.Lock()
		cp := *tok
		cp.Token = cloneBytes(tok.Token)
		c.privacyTokens[norm.String()] = &cp
		c.mu.Unlock()
	}
	return tok, nil
}

func (c *CachedStore) DeleteExpiredPrivacyTokens(ctx context.Context, cutoff time.Time) (int64, error) {
	ctx,done,err:=c.directWrite(ctx); if err!=nil{return 0,err}; defer done()
	c.mu.Lock()
	for k, pt := range c.privacyTokens {
		if pt != nil && pt.Timestamp.Before(cutoff) {
			delete(c.privacyTokens, k)
		}
	}
	for k, pt := range c.dirtyPrivacy { if pt.Timestamp.Before(cutoff) { delete(c.dirtyPrivacy,k) } }
	c.mu.Unlock()
	return c.underlyingPrivacyTokens.DeleteExpiredPrivacyTokens(ctx, cutoff)
}

/* ==================== NCTSaltStore ==================== */

func (c *CachedStore) PutNCTSalt(ctx context.Context, salt []byte) error {
	cp := cloneBytes(salt)
	c.mu.Lock()
	c.nctSalt = cp
	c.nctSaltLoaded = true
	if !c.closed {
		c.dirtyNCTSalt = true
		c.nctSaltSet = true
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}

func (c *CachedStore) GetNCTSalt(ctx context.Context) ([]byte, error) {
	c.mu.RLock()
	loaded := c.nctSaltLoaded
	salt := c.nctSalt
	c.mu.RUnlock()
	if loaded {
		return cloneBytes(salt), nil
	}
	fetched, err := c.underlyingNCTSalt.GetNCTSalt(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if !c.nctSaltLoaded {
		c.nctSalt = cloneBytes(fetched)
		c.nctSaltLoaded = true
	}
	c.mu.Unlock()
	return cloneBytes(fetched), nil
}

func (c *CachedStore) DeleteNCTSalt(ctx context.Context) error {
	c.mu.Lock()
	c.nctSalt = nil
	c.nctSaltLoaded = true
	if !c.closed {
		c.dirtyNCTSalt = true
		c.nctSaltSet = false
	}
	closed := c.closed
	c.mu.Unlock()
	if closed {
		return context.Canceled
	}
	c.triggerFlush()
	return nil
}
