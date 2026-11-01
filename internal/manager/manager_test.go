package manager

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/backend"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/config"
)

func testManager(t *testing.T) *Manager {
	t.Helper()
	return New(agentv.New("test"), &config.Config{}, backend.NewClient("http://127.0.0.1:1", "token"), bridge.NewServer(filepath.Join(t.TempDir(), "unused.sock")))
}

func TestManagerPublisherFlushesWhileBackendUnavailable(t *testing.T) {
	t.Parallel()
	m := testManager(t)
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.wg.Add(1)
	go m.publishState()
	defer func() { m.cancel(); m.wg.Wait() }()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := m.flushSnapshot(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestManagerRejectsCommandsBeforeStartAndAfterStop(t *testing.T) {
	t.Parallel()
	m := testManager(t)
	if err := m.StartVector(); err == nil {
		t.Fatal("accepted a command before startup")
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := m.RestartVector(); err == nil {
		t.Fatal("accepted a command after shutdown")
	}
}

func TestManagerShutdownRequestIsIdempotent(t *testing.T) {
	t.Parallel()
	m := testManager(t)
	m.RequestShutdown()
	m.RequestShutdown()
	select {
	case <-m.ShutdownRequested():
	default:
		t.Fatal("missing shutdown request")
	}
}
