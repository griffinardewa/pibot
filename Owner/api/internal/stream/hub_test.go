package stream

import (
	"testing"
	"time"
)

func TestHubBroadcastAndUnsubscribe(t *testing.T) {
	hub := NewHub()
	ch1, unsub1 := hub.Subscribe()
	ch2, unsub2 := hub.Subscribe()
	defer unsub2()

	if hub.ClientCount() != 2 {
		t.Fatalf("expected 2 clients, got %d", hub.ClientCount())
	}

	hub.Broadcast(Event{Type: "health", Data: map[string]string{"status": "ok"}})

	select {
	case ev := <-ch1:
		if ev.Type != "health" {
			t.Fatalf("unexpected event type: %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event on ch1")
	}

	select {
	case ev := <-ch2:
		if ev.Type != "health" {
			t.Fatalf("unexpected event type: %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for event on ch2")
	}

	unsub1()
	if hub.ClientCount() != 1 {
		t.Fatalf("expected 1 client after unsub1, got %d", hub.ClientCount())
	}

	// Ensure slow client never blocks broadcast beyond buffer capacity.
	for i := 0; i < hub.bufferSize+10; i++ {
		hub.Broadcast(Event{Type: "health", Data: i})
	}
}
