package session

import (
	"bytes"
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/types"
)

type spyStore struct {
	*store.NoopStore
	mu sync.Mutex

	sessions      map[string][]byte
	identities    map[string][32]byte
	senderKeys    map[string][]byte
	privacyTokens map[string]store.PrivacyToken
	msgSecrets    map[string][]byte
	nctSalt       []byte

	readCalls  atomic.Int32
	writeCalls atomic.Int32
}

func newSpyStore() *spyStore {
	return &spyStore{
		NoopStore:     &store.NoopStore{},
		sessions:      make(map[string][]byte),
		identities:    make(map[string][32]byte),
		senderKeys:    make(map[string][]byte),
		privacyTokens: make(map[string]store.PrivacyToken),
		msgSecrets:    make(map[string][]byte),
	}
}

func (s *spyStore) GetSession(_ context.Context, addr string) ([]byte, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sessions[addr], nil
}

func (s *spyStore) HasSession(_ context.Context, addr string) (bool, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.sessions[addr]) > 0, nil
}

func (s *spyStore) GetManySessions(_ context.Context, addrs []string) (map[string][]byte, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string][]byte, len(addrs))
	for _, a := range addrs {
		out[a] = s.sessions[a]
	}
	return out, nil
}

func (s *spyStore) PutSession(_ context.Context, addr string, sess []byte) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sessions[addr] = cloneBytes(sess)
	return nil
}

func (s *spyStore) PutManySessions(_ context.Context, sessions map[string][]byte) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for a, sess := range sessions {
		s.sessions[a] = cloneBytes(sess)
	}
	return nil
}

func (s *spyStore) DeleteSession(_ context.Context, addr string) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sessions, addr)
	return nil
}

func (s *spyStore) DeleteAllSessions(_ context.Context, _ string) error {
	s.writeCalls.Add(1)
	return nil
}

func (s *spyStore) MigratePNToLID(_ context.Context, _, _ types.JID) error {
	return nil
}

func (s *spyStore) IsTrustedIdentity(_ context.Context, addr string, key [32]byte) (bool, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	k, ok := s.identities[addr]
	return !ok || k == key, nil
}

func (s *spyStore) PutIdentity(_ context.Context, addr string, key [32]byte) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.identities[addr] = key
	return nil
}

func (s *spyStore) DeleteIdentity(_ context.Context, addr string) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.identities, addr)
	return nil
}

func (s *spyStore) DeleteAllIdentities(_ context.Context, _ string) error { return nil }

func (s *spyStore) PutSenderKey(_ context.Context, group, user string, sess []byte) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.senderKeys[group+"|"+user] = cloneBytes(sess)
	return nil
}

func (s *spyStore) GetSenderKey(_ context.Context, group, user string) ([]byte, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.senderKeys[group+"|"+user], nil
}

func (s *spyStore) PutMessageSecrets(_ context.Context, inserts []store.MessageSecretInsert) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, ins := range inserts {
		s.msgSecrets[ins.Chat.String()+"|"+string(ins.ID)] = cloneBytes(ins.Secret)
	}
	return nil
}

func (s *spyStore) PutMessageSecret(ctx context.Context, chat, sender types.JID, id types.MessageID, secret []byte) error {
	return s.PutMessageSecrets(ctx, []store.MessageSecretInsert{{Chat: chat, Sender: sender, ID: id, Secret: secret}})
}

func (s *spyStore) GetMessageSecret(_ context.Context, chat, _ types.JID, id types.MessageID) ([]byte, types.JID, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.msgSecrets[chat.String()+"|"+string(id)], types.EmptyJID, nil
}

func (s *spyStore) PutPrivacyTokens(_ context.Context, tokens ...store.PrivacyToken) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, tok := range tokens {
		s.privacyTokens[tok.User.String()] = tok
	}
	return nil
}

func (s *spyStore) GetPrivacyToken(_ context.Context, user types.JID) (*store.PrivacyToken, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	if tok, ok := s.privacyTokens[user.ToNonAD().String()]; ok {
		cp := tok
		return &cp, nil
	}
	return nil, nil
}

func (s *spyStore) DeleteExpiredPrivacyTokens(_ context.Context, _ time.Time) (int64, error) {
	return 0, nil
}

func (s *spyStore) PutNCTSalt(_ context.Context, salt []byte) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nctSalt = cloneBytes(salt)
	return nil
}

func (s *spyStore) GetNCTSalt(_ context.Context) ([]byte, error) {
	s.readCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	return cloneBytes(s.nctSalt), nil
}

func (s *spyStore) DeleteNCTSalt(_ context.Context) error {
	s.writeCalls.Add(1)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.nctSalt = nil
	return nil
}

func TestCachedStoreHotPathZeroBlockingDBWritesAndFlushesOnStop(t *testing.T) {
	spy := newSpyStore()
	own := types.NewJID("6285181425194", types.DefaultUserServer)
	own.Device = 24
	dev := &store.Device{
		ID:          &own,
		Initialized: true,
		LIDs:        spy,
	}
	dev.SetAllStores(spy)

	ctx := context.Background()
	cs := AttachCachedStore(ctx, nil, dev)
	if cs == nil {
		t.Fatal("expected CachedStore to attach")
	}

	// Write session, sender key, privacy token, nct salt, msg secret.
	// Hot path writes must return immediately without hitting underlying spy synchronously.
	if err := dev.Sessions.PutSession(ctx, "123:0", []byte("sess-v1")); err != nil {
		t.Fatal(err)
	}
	if err := dev.Sessions.PutManySessions(ctx, map[string][]byte{
		"123:0": []byte("sess-v2"),
		"456:1": []byte("sess-other"),
	}); err != nil {
		t.Fatal(err)
	}
	if err := dev.SenderKeys.PutSenderKey(ctx, "grp@g.us", "123:0", []byte("sk-1")); err != nil {
		t.Fatal(err)
	}
	peer := types.NewJID("123", types.HiddenUserServer)
	if err := dev.PrivacyTokens.PutPrivacyTokens(ctx, store.PrivacyToken{
		User:      peer,
		Token:     []byte("tok"),
		Timestamp: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if err := dev.NCTSalt.PutNCTSalt(ctx, []byte("salt-bytes")); err != nil {
		t.Fatal(err)
	}
	if err := dev.MsgSecrets.PutMessageSecret(ctx, peer, own.ToNonAD(), "MSG1", []byte("sec")); err != nil {
		t.Fatal(err)
	}

	if gotWrites := spy.writeCalls.Load(); gotWrites != 0 {
		t.Fatalf("expected 0 synchronous DB writes during hot path, got %d", gotWrites)
	}

	// Reads must hit RAM with 0 DB reads.
	gotSess, err := dev.Sessions.GetSession(ctx, "123:0")
	if err != nil || !bytes.Equal(gotSess, []byte("sess-v2")) {
		t.Fatalf("GetSession = %q, err=%v", gotSess, err)
	}
	gotMany, err := dev.Sessions.GetManySessions(ctx, []string{"123:0", "456:1"})
	if err != nil || !bytes.Equal(gotMany["456:1"], []byte("sess-other")) {
		t.Fatalf("GetManySessions = %v, err=%v", gotMany, err)
	}
	gotSK, err := dev.SenderKeys.GetSenderKey(ctx, "grp@g.us", "123:0")
	if err != nil || !bytes.Equal(gotSK, []byte("sk-1")) {
		t.Fatalf("GetSenderKey = %q, err=%v", gotSK, err)
	}
	gotPT, err := dev.PrivacyTokens.GetPrivacyToken(ctx, peer)
	if err != nil || gotPT == nil || !bytes.Equal(gotPT.Token, []byte("tok")) {
		t.Fatalf("GetPrivacyToken = %v, err=%v", gotPT, err)
	}
	gotSalt, err := dev.NCTSalt.GetNCTSalt(ctx)
	if err != nil || !bytes.Equal(gotSalt, []byte("salt-bytes")) {
		t.Fatalf("GetNCTSalt = %q, err=%v", gotSalt, err)
	}
	gotSec, _, err := dev.MsgSecrets.GetMessageSecret(ctx, peer, own.ToNonAD(), "MSG1")
	if err != nil || !bytes.Equal(gotSec, []byte("sec")) {
		t.Fatalf("GetMessageSecret = %q, err=%v", gotSec, err)
	}
	if gotReads := spy.readCalls.Load(); gotReads != 0 {
		t.Fatalf("expected 0 DB reads for cached keys, got %d", gotReads)
	}

	// Stop must flush all dirty data synchronously to underlying store.
	cs.Stop(ctx, false)

	spy.mu.Lock()
	defer spy.mu.Unlock()
	if !bytes.Equal(spy.sessions["123:0"], []byte("sess-v2")) {
		t.Fatalf("flushed session 123:0 = %q, want sess-v2", spy.sessions["123:0"])
	}
	if !bytes.Equal(spy.sessions["456:1"], []byte("sess-other")) {
		t.Fatalf("flushed session 456:1 = %q, want sess-other", spy.sessions["456:1"])
	}
	if !bytes.Equal(spy.senderKeys["grp@g.us|123:0"], []byte("sk-1")) {
		t.Fatalf("flushed sender key = %q, want sk-1", spy.senderKeys["grp@g.us|123:0"])
	}
	if !bytes.Equal(spy.nctSalt, []byte("salt-bytes")) {
		t.Fatalf("flushed nctSalt = %q, want salt-bytes", spy.nctSalt)
	}
	if !bytes.Equal(spy.msgSecrets[peer.String()+"|MSG1"], []byte("sec")) {
		t.Fatalf("flushed msgSecret = %q, want sec", spy.msgSecrets[peer.String()+"|MSG1"])
	}
}
