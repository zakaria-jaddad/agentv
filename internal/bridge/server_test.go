package bridge

import (
	"context"
	"errors"
	"net"
	"path/filepath"
	"testing"
	"time"
)

func pipeServer(t *testing.T) (*Server, net.Conn) {
	t.Helper()
	s := NewServer(filepath.Join(t.TempDir(), "unused.sock"))
	s.event = make(chan EventData, 1)
	s.ctx, s.cancel = context.WithCancel(context.Background())
	reader, writer := net.Pipe()
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.handleConnection(s.ctx, reader)
	}()
	t.Cleanup(func() {
		writer.Close()
		s.Stop()
	})
	return s, writer
}

func TestServerShutdownDrainsExistingReader(t *testing.T) {
	t.Parallel()
	s, writer := pipeServer(t)
	wrote := make(chan error, 1)
	go func() {
		_, err := writer.Write([]byte("first\nsecond\n"))
		writer.Close()
		wrote <- err
	}()
	if err := <-wrote; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- s.Shutdown(ctx) }()
	var events []string
	for event := range s.Event() {
		events = append(events, string(event))
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0] != "first\n" || events[1] != "second\n" {
		t.Fatalf("drained events = %v, want both events in order", events)
	}
}

func TestServerShutdownCancellationUnblocksReader(t *testing.T) {
	t.Parallel()
	s, _ := pipeServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := s.Shutdown(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("shutdown error = %v, want context canceled", err)
	}
	if _, ok := <-s.Event(); ok {
		t.Fatal("event channel is still open after shutdown")
	}
}
