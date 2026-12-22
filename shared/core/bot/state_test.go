package bot

import (
	"errors"
	"testing"
)

func TestTransition(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		from    Status
		to      Status
		wantErr bool
	}{
		{"pending to pairing", StatusPending, StatusPairing, false},
		{"pairing to connected", StatusPairing, StatusConnected, false},
		{"connected to reconnecting", StatusConnected, StatusReconnecting, false},
		{"reconnecting to connected", StatusReconnecting, StatusConnected, false},
		{"connected to disconnected", StatusConnected, StatusDisconnected, false},
		{"disconnected to pairing", StatusDisconnected, StatusPairing, false},
		{"same status", StatusConnected, StatusConnected, false},
		{"pending to connected directly", StatusPending, StatusConnected, true},
		{"unknown status", Status("unknown"), StatusPairing, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := Transition(tc.from, tc.to)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidTransition) {
					t.Fatalf("expected ErrInvalidTransition, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tc.to {
				t.Fatalf("got %q, want %q", got, tc.to)
			}
		})
	}
}
