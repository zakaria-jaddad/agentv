//go:build integration

package manager

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"testing"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/backend"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/config"
)

type flushHelperConfig struct {
	Socket string
	Ready  string
}

func TestMain(m *testing.M) {
	if os.Getenv("AGENTV_MANAGER_TEST_HELPER") == "1" {
		if os.Args[1] == "validate" {
			os.Exit(0)
		}
		var cfg flushHelperConfig
		data, err := os.ReadFile(os.Args[2])
		if err != nil || json.Unmarshal(data, &cfg) != nil {
			os.Exit(2)
		}
		interrupts := make(chan os.Signal, 1)
		signal.Notify(interrupts, os.Interrupt)
		conn, err := net.Dial("unix", cfg.Socket)
		if err != nil {
			os.Exit(2)
		}
		if err := os.WriteFile(cfg.Ready, []byte("ready"), 0600); err != nil {
			os.Exit(2)
		}
		<-interrupts
		if _, err := conn.Write([]byte("last-event\n")); err != nil {
			os.Exit(2)
		}
		conn.Close()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestManagerShutdownDrainsVectorFinalEvent(t *testing.T) {
	// Keep the path short enough for Darwin's Unix-socket pathname limit.
	dir, err := os.MkdirTemp("", "agentv-")
	if err != nil {
		t.Fatal(err)
	}
	cfg := flushHelperConfig{Socket: filepath.Join(dir, "a.sock"), Ready: filepath.Join(dir, "ready")}
	configPath := filepath.Join(dir, "config.json")
	t.Cleanup(func() {
		os.Remove(cfg.Socket)
		os.Remove(cfg.Ready)
		os.Remove(configPath)
		os.Remove(dir)
	})
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(configPath, data, 0600); err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("AGENTV_MANAGER_TEST_HELPER", "1")
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := bridge.NewServer(cfg.Socket)
	if err := server.Start(ctx); err != nil {
		t.Fatal(err)
	}
	conf := &config.Config{Vector: config.VectorConfig{Binary: binary, Config: configPath}}
	m := New(agentv.New("test"), conf, backend.NewClient("http://127.0.0.1:1", "token"), server)
	t.Cleanup(func() {
		if err := m.Stop(); err != nil {
			t.Error(err)
		}
	})
	received := make(chan string, 1)
	m.Pipeline = newPipeLine(server.Event(), func(data bridge.EventData) error {
		received <- string(data)
		return nil
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(cfg.Ready); err == nil {
			break
		}
		select {
		case <-deadline.C:
			t.Fatal("Vector helper did not connect to the bridge")
		case <-ticker.C:
		}
	}
	if err := m.Stop(); err != nil {
		t.Fatal(err)
	}
	select {
	case event := <-received:
		if event != "last-event\n" {
			t.Fatalf("unexpected final event %q", event)
		}
	default:
		t.Fatal("shutdown returned before draining Vector's final event")
	}
}
