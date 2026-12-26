package session

import (
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestDeviceInUseBlocksDuplicateWANumber(t *testing.T) {
	m := &Manager{sessions: make(map[string]*managedSession)}
	msA := &managedSession{botID: "bot-a"}
	msA.deviceJID.Store("628111222333:2@s.whatsapp.net")
	m.sessions["bot-a"] = msA

	if !m.deviceInUseLocked("628111222333@s.whatsapp.net", "bot-b") {
		t.Fatal("expected bot-b to be blocked from claiming same WA number as bot-a")
	}
	if m.deviceInUseLocked("628111222333@s.whatsapp.net", "bot-a") {
		t.Fatal("expected bot-a not to collide with itself")
	}
	if m.deviceInUseLocked("628999888777@s.whatsapp.net", "bot-b") {
		t.Fatal("expected different WA number not to collide")
	}
}

func TestMsgSecretOrderCompactsBackingArray(t *testing.T) {
	cs := &CachedStore{
		msgSecrets: make(map[msgSecretKey]msgSecretEntry),
	}
	sender := types.NewJID("628111", types.DefaultUserServer)
	chat := types.NewJID("12345", types.GroupServer)
	for i := 0; i < 3*maxCachedMsgSecrets+10; i++ {
		cs.recordMsgSecretLocked(chat, sender, types.MessageID("m-"+string(rune('a'+i%26))+string(rune('0'+i%10))+string(rune(i+1))), []byte{1, 2, 3})
	}
	if len(cs.msgSecretOrder) > maxCachedMsgSecrets {
		t.Fatalf("msgSecretOrder len=%d exceeds %d", len(cs.msgSecretOrder), maxCachedMsgSecrets)
	}
	if cap(cs.msgSecretOrder) > 2*maxCachedMsgSecrets {
		t.Fatalf("msgSecretOrder cap=%d leaked beyond 2*%d", cap(cs.msgSecretOrder), maxCachedMsgSecrets)
	}
}
