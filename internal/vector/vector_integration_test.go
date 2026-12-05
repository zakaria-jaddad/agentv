//go:build integration

package vector

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"testing"
	"time"
)

type helperConfig struct {
	Ready           string
	Flushed         string
	IgnoreInterrupt bool
}

func TestMain(m *testing.M) {
	if os.Getenv("AGENTV_VECTOR_TEST_HELPER") == "1" {
		var cfg helperConfig
		data, err := os.ReadFile(os.Args[2])
		if err != nil || json.Unmarshal(data, &cfg) != nil {
			os.Exit(2)
		}
		interrupts := make(chan os.Signal, 1)
		if cfg.IgnoreInterrupt {
			signal.Ignore(os.Interrupt)
		} else {
			signal.Notify(interrupts, os.Interrupt)
		}
		if err := os.WriteFile(cfg.Ready, []byte("ready"), 0600); err != nil {
			os.Exit(2)
		}
		if cfg.IgnoreInterrupt {
			for {
				time.Sleep(time.Hour)
			}
		}
		<-interrupts
		if err := os.WriteFile(cfg.Flushed, []byte("flushed"), 0600); err != nil {
			os.Exit(2)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func startHelper(t *testing.T, ctx context.Context, ignoreInterrupt bool) (*Vector, *vectorProcess, string) {
	t.Helper()
	t.Setenv("AGENTV_VECTOR_TEST_HELPER", "1")
	t.Setenv("GORACE", os.Getenv("GORACE")+" atexit_sleep_ms=0")
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	cfg := helperConfig{
		Ready:           filepath.Join(dir, "ready"),
		Flushed:         filepath.Join(dir, "flushed"),
		IgnoreInterrupt: ignoreInterrupt,
	}
	data, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(dir, "helper.json")
	if err := os.WriteFile(config, data, 0600); err != nil {
		t.Fatal(err)
	}
	v := New(binary, config)
	v.stopGrace = 200 * time.Millisecond
	if err := v.Start(ctx); err != nil {
		t.Fatal(err)
	}
	v.mu.RLock()
	p := v.current
	v.mu.RUnlock()
	t.Cleanup(func() {
		if err := v.Stop(); err != nil {
			t.Error(err)
		}
	})
	waitForHelperReady(t, cfg.Ready, p)
	return v, p, cfg.Flushed
}

func waitForHelperReady(t *testing.T, ready string, p *vectorProcess) {
	t.Helper()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(ready); err == nil {
			return
		}
		select {
		case <-p.done:
			t.Fatal("helper exited before installing its signal handler")
		case <-deadline.C:
			t.Fatal("helper did not become ready")
		case <-ticker.C:
		}
	}
}

func TestVectorSnapshotReportsChildPIDAcrossRestart(t *testing.T) {
	ctx := context.Background()
	v, initial, flushed := startHelper(t, ctx, false)
	status, pid := v.Snapshot()
	if status != VectorRunning || pid == nil || *pid != initial.cmd.Process.Pid {
		t.Fatalf("initial snapshot = %s with PID %v, want running with child PID %d", status, pid, initial.cmd.Process.Pid)
	}

	ready := filepath.Join(filepath.Dir(flushed), "ready")
	if err := os.Remove(ready); err != nil {
		t.Fatal(err)
	}
	if err := v.Restart(ctx); err != nil {
		t.Fatal(err)
	}
	v.mu.RLock()
	restarted := v.current
	v.mu.RUnlock()
	if restarted == nil || restarted == initial {
		t.Fatal("restart did not start a replacement process")
	}
	waitForHelperReady(t, ready, restarted)

	status, pid = v.Snapshot()
	if status != VectorRunning || pid == nil || *pid != restarted.cmd.Process.Pid {
		t.Fatalf("restart snapshot = %s with PID %v, want running with child PID %d", status, pid, restarted.cmd.Process.Pid)
	}
	if err := v.Stop(); err != nil {
		t.Fatal(err)
	}
	if status, pid = v.Snapshot(); status != VectorStopped || pid != nil {
		t.Fatalf("stop snapshot = %s with PID %v, want stopped with no PID", status, pid)
	}
}

func TestVectorStopFlushesAndReapsProcess(t *testing.T) {
	v, p, flushed := startHelper(t, context.Background(), false)
	if err := v.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(flushed); err != nil {
		t.Fatalf("SIGINT flush did not finish: %v", err)
	}
	if p.cmd.ProcessState == nil || v.IsRunning() || v.Status() != VectorStopped {
		t.Fatal("stop returned before process cleanup completed")
	}
	if !p.cmd.ProcessState.Success() {
		t.Fatal("graceful shutdown required forced termination")
	}
}

func TestVectorParentCancellationFlushesProcess(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v, p, flushed := startHelper(t, ctx, false)
	cancel()
	select {
	case <-p.done:
	case <-time.After(3 * time.Second):
		t.Fatal("parent cancellation did not stop the process")
	}
	if _, err := os.Stat(flushed); err != nil {
		t.Fatalf("parent cancellation skipped flushing: %v", err)
	}
	if v.Status() != VectorStopped || !p.cmd.ProcessState.Success() {
		t.Fatal("parent cancellation did not complete gracefully")
	}
}

func TestVectorStopForcesUnresponsiveProcess(t *testing.T) {
	v, p, _ := startHelper(t, context.Background(), true)
	done := make(chan error, 1)
	go func() { done <- v.Stop() }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		p.cmd.Process.Kill()
		t.Fatal("process ignored SIGINT and was not forcibly terminated")
	}
	if p.cmd.ProcessState == nil || v.IsRunning() {
		t.Fatal("forced termination did not reap the process")
	}
}

func TestVectorConcurrentExitAndStopPreservesTerminalStatus(t *testing.T) {
	for i := 0; i < 3; i++ {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			v, p, _ := startHelper(t, context.Background(), false)
			done := make(chan error, 1)
			go func() { done <- v.Stop() }()
			p.cmd.Process.Signal(os.Interrupt)
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if v.Status() != VectorStopped {
				t.Fatalf("final status = %s", v.Status())
			}
		})
	}
}
