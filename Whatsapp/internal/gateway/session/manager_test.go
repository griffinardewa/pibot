package session

import (
	"errors"
	"testing"

	"go.mau.fi/whatsmeow/types"
)

func TestLegacyDeviceIDNeverGuessesAmongMultipleDevices(t *testing.T) {
	if id, err := legacyDeviceID(nil); !id.IsEmpty() || err != nil {
		t.Fatal("empty lookup returned device")
	}
	first, _ := types.ParseJID("123:21@s.whatsapp.net")
	second, _ := types.ParseJID("123:24@s.whatsapp.net")
	if got, err := legacyDeviceID([]types.JID{first}); err != nil || got != first {
		t.Fatalf("unexpected result: %v %v", got, err)
	}
	if _, err := legacyDeviceID([]types.JID{first, second}); !errors.Is(err, errAmbiguousDevice) {
		t.Fatalf("ambiguous result: %v", err)
	}
}
