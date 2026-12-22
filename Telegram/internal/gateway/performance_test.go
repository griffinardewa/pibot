package gateway

import (
	"context"
	"sync"
	"testing"
	"time"
)

func BenchmarkDispatchBatch(b *testing.B) {
	messages := make([]IncomingMessage, 32)
	for i := range messages {
		messages[i] = IncomingMessage{UserID: int64(i % 8), ChatID: int64(i % 8), Text: "/status"}
	}
	ctx := context.Background()
	handler := func(context.Context, IncomingMessage) { time.Sleep(time.Millisecond) }
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		dispatchBatch(ctx, messages, handler)
	}
}

func TestDispatchBatchPreservesUserOrderAndWorkerLimit(t *testing.T) {
	var messages []IncomingMessage
	for i := 0; i < 4; i++ {
		for user := int64(1); user <= 20; user++ {
			messages = append(messages, IncomingMessage{UserID: user, UpdateID: int64(i)})
		}
	}
	var mu sync.Mutex
	progress := make(map[int64]int64)
	active, peak := 0, 0
	dispatchBatch(t.Context(), messages, func(_ context.Context, msg IncomingMessage) {
		mu.Lock()
		if msg.UpdateID != progress[msg.UserID] {
			t.Errorf("user %d update order = %d, want %d", msg.UserID, msg.UpdateID, progress[msg.UserID])
		}
		active++
		peak = max(peak, active)
		mu.Unlock()
		time.Sleep(time.Millisecond)
		mu.Lock()
		progress[msg.UserID]++
		active--
		mu.Unlock()
	})
	if peak < 2 || peak > maxDispatchWorkers || len(progress) != 20 {
		t.Fatalf("peak=%d users=%d", peak, len(progress))
	}
	for user, count := range progress {
		if count != 4 {
			t.Fatalf("user %d completed %d commands", user, count)
		}
	}
}
