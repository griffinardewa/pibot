package session

import (
	"context"
	"math/rand"
	"time"
)

func jitterDelay(delay time.Duration) time.Duration {
	if delay <= 0 {
		return delay
	}
	spread := delay / 5
	if spread <= 0 {
		return delay
	}
	return delay - spread + time.Duration(rand.Int63n(int64(2*spread)+1))
}

// retryConnect keeps a session alive through initial connection failures.
// The WhatsApp client manages reconnection after a successful connection.
func retryConnect(ctx context.Context, connect func() error, delays []time.Duration, onRetry func(error, time.Duration)) error {
	for attempt := 0; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := connect()
		if err == nil || attempt >= len(delays) {
			return err
		}
		delay := jitterDelay(delays[attempt])
		if onRetry != nil {
			onRetry(err, delay)
		}
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
