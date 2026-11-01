package manager

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/backend"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
)

func TestPipeLineRetainsEventUntilBackendRecovers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		input := make(chan bridge.EventData, 2)
		input <- bridge.EventData("first")
		input <- bridge.EventData("second")
		close(input)
		var available atomic.Bool
		sent := make(chan string, 2)
		p := newPipeLine(input, func(data bridge.EventData) error {
			if !available.Load() {
				return backend.ErrBackendUnavailable
			}
			sent <- string(data)
			return nil
		})
		done := make(chan struct{})
		go func() { p.Run(ctx); close(done) }()
		synctest.Wait()
		if len(input) != 1 || len(sent) != 0 {
			t.Fatal("pipeline consumed subsequent events during the outage")
		}
		available.Store(true)
		time.Sleep(backendRetryDelay)
		<-done
		if len(sent) != 2 {
			t.Fatalf("sent %d events, want 2", len(sent))
		}
		if first, second := <-sent, <-sent; first != "first" || second != "second" {
			t.Fatalf("sent events = %q, %q, want first then second", first, second)
		}
	})
}

func TestPipeLineCancellationInterruptsRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		p := newPipeLine(nil, func(bridge.EventData) error { return backend.ErrBackendUnavailable })
		done := make(chan error, 1)
		go func() { done <- p.sendWithRetry(ctx, bridge.EventData("pending")) }()
		synctest.Wait()
		cancel()
		if err := <-done; !errors.Is(err, context.Canceled) {
			t.Fatalf("retry error = %v, want context canceled", err)
		}
	})
}
