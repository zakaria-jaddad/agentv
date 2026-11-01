package vector

import (
	"context"
	"testing"
)

func TestVectorInitialStatus(t *testing.T) {
	t.Parallel()
	v := New("vector", "config.yaml")
	if got := v.Status(); got != VectorStopped {
		t.Fatalf("status = %q, want stopped", got)
	}
}

func TestVectorStatusNotificationsCoalesce(t *testing.T) {
	t.Parallel()
	v := New("vector", "config.yaml")
	v.mu.Lock()
	v.setStatusLocked(VectorStarting)
	v.setStatusLocked(VectorRunning)
	v.setStatusLocked(VectorStopped)
	v.mu.Unlock()
	<-v.StatusChanges()
	if got := v.Status(); got != VectorStopped {
		t.Fatalf("latest status = %q, want stopped", got)
	}
	select {
	case <-v.StatusChanges():
		t.Fatal("status notifications did not coalesce")
	default:
	}
}

func TestVectorStopAfterExitPreservesTerminalStatus(t *testing.T) {
	t.Parallel()
	v := New("vector", "config.yaml")
	if err := v.Stop(); err != nil {
		t.Fatal(err)
	}
	if got := v.Status(); got != VectorStopped {
		t.Fatalf("late stop changed terminal status to %q", got)
	}
}

func TestVectorStartWithCanceledContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	v := New("vector", "config.yaml")
	if err := v.Start(ctx); err == nil {
		t.Fatal("start succeeded with a canceled context")
	}
	if v.IsRunning() || v.Status() != VectorStopped {
		t.Fatal("canceled start changed process state")
	}
}
