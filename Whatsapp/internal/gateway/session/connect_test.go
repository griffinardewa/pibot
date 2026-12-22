package session

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRetryConnectRecovers(t *testing.T) {
	failure := errors.New("connection failed")
	attempts := 0
	retries := 0
	err := retryConnect(context.Background(), func() error {
		attempts++
		if attempts < 3 {
			return failure
		}
		return nil
	}, []time.Duration{0, 0, 0}, func(err error, _ time.Duration) {
		if !errors.Is(err, failure) {
			t.Fatalf("unexpected retry error: %v", err)
		}
		retries++
	})
	if err != nil || attempts != 3 || retries != 2 {
		t.Fatalf("err=%v attempts=%d retries=%d", err, attempts, retries)
	}
}

func TestRetryConnectStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	attempts := 0
	err := retryConnect(ctx, func() error {
		attempts++
		return errors.New("connection failed")
	}, []time.Duration{time.Hour}, func(error, time.Duration) { cancel() })
	if !errors.Is(err, context.Canceled) || attempts != 1 {
		t.Fatalf("err=%v attempts=%d", err, attempts)
	}
}

func TestRetryConnectReturnsLastError(t *testing.T) {
	failure := errors.New("connection failed")
	attempts := 0
	err := retryConnect(context.Background(), func() error {
		attempts++
		return failure
	}, []time.Duration{0, 0}, nil)
	if !errors.Is(err, failure) || attempts != 3 {
		t.Fatalf("err=%v attempts=%d", err, attempts)
	}
}
