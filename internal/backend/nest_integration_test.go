//go:build integration

package backend

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/vector"
)

func TestClientNestJSProtocol(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required for the NestJS protocol fixture")
	}
	backendDir, err := filepath.Abs(filepath.Join("..", "..", "..", "backend"))
	if err != nil {
		t.Fatal(err)
	}
	// agentv may be checked out separately from the multi-stack repository.
	if _, err := os.Stat(filepath.Join(backendDir, "node_modules", "ts-node")); err != nil {
		t.Skip("sibling backend checkout with npm dependencies is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	cmd := exec.CommandContext(ctx, "node", "test/fixtures/agent-protocol-server.cjs")
	cmd.Dir = backendDir
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		stdin.Close()
		cancel()
		cmd.Wait()
	})
	ready := make(chan string, 1)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			if line := scanner.Text(); strings.HasPrefix(line, "READY ") {
				ready <- strings.TrimPrefix(line, "READY ")
				return
			}
		}
		ready <- ""
	}()
	var baseURL string
	select {
	case baseURL = <-ready:
		if baseURL == "" {
			t.Fatal("NestJS protocol fixture failed to start")
		}
	case <-ctx.Done():
		t.Fatal("NestJS protocol fixture timed out")
	}
	c := NewClient(baseURL, "test-token")
	auth, err := c.Authenticate(&agentv.Agentv{
		Name: "protocol-test", Hostname: "host", OS: "linux", Architecture: "amd64",
	}, ctx)
	if err != nil {
		t.Fatal(err)
	}
	if auth.Data.AgentId != "00000000-0000-4000-8000-000000000007" || auth.Data.SocketURL != baseURL+"/agents" {
		t.Fatalf("REST authentication contract mismatch: %+v", auth.Data)
	}
	if err := c.Connect(auth.Data.SocketURL, auth.Data.AgentId); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Disconnect)
	var starts atomic.Int32
	c.RegisterEvent(bridge.VectorStart, func() error { starts.Add(1); return nil })
	c.RegisterEvent(bridge.VectorStop, func() error { return errors.New("simulated stop failure") })
	shutdown := make(chan struct{}, 1)
	c.RegisterShutdown(func() { shutdown <- struct{}{} })
	if err := c.Open(); err != nil {
		t.Fatal(err)
	}
	for _, emit := range []func() error{
		func() error { return c.EmitHeartbeat() },
		func() error { return c.EmitAgentData(bridge.EventData(`{"message":"from-go"}`)) },
		func() error { return c.EmitSubAgentStatus(vector.VectorStopped, nil) },
	} {
		for {
			if err := emit(); err == nil {
				break
			} else if !errors.Is(err, ErrBackendUnavailable) {
				t.Fatal(err)
			}
			select {
			case <-ctx.Done():
				t.Fatal("agent could not emit to NestJS")
			case <-time.After(5 * time.Millisecond):
			}
		}
	}
	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/test/state", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		var state struct {
			Agent struct {
				Status         string
				SubagentStatus string
				Pid            int
			}
			Events []struct {
				Raw     string
				AgentId string
			}
		}
		err = json.NewDecoder(response.Body).Decode(&state)
		response.Body.Close()
		if err != nil {
			t.Fatal(err)
		}
		if len(state.Events) == 1 && state.Agent.Status == "ONLINE" {
			if state.Agent.Pid != os.Getpid() {
				t.Fatalf("authentication PID = %d, want %d", state.Agent.Pid, os.Getpid())
			}
			if state.Events[0].Raw != `{"message":"from-go"}` || state.Events[0].AgentId != "00000000-0000-4000-8000-000000000007" {
				t.Fatalf("telemetry payload contract mismatch: %+v", state.Events)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("backend did not observe emitted telemetry")
		case <-time.After(5 * time.Millisecond):
		}
	}
	startPID, restartPID := 51401, 51402
	for _, snapshot := range []struct {
		name   string
		status vector.VectorStatus
		pid    *int
	}{
		{"first start", vector.VectorRunning, &startPID},
		{"restart replaces PID while status stays running", vector.VectorRunning, &restartPID},
		{"stop clears PID", vector.VectorStopped, nil},
	} {
		if err := c.EmitSubAgentStatus(snapshot.status, snapshot.pid); err != nil {
			t.Fatalf("%s: emit Vector snapshot: %v", snapshot.name, err)
		}
		waitForVectorSnapshot(t, ctx, baseURL, auth.Data.AgentId, snapshot.status, snapshot.pid)
	}

	for _, tc := range []struct {
		path   string
		status int
	}{
		{"vstart", http.StatusOK},
		{"vstop", http.StatusBadGateway},
		{"astop", http.StatusAccepted},
	} {
		if tc.path == "vstop" {
			if err := c.EmitSubAgentStatus(vector.VectorRunning, &restartPID); err != nil {
				t.Fatal(err)
			}
			waitForVectorSnapshot(t, ctx, baseURL, auth.Data.AgentId, vector.VectorRunning, &restartPID)
		}
		request, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/agents/"+tc.path, strings.NewReader(`{"agentId":"00000000-0000-4000-8000-000000000007"}`))
		if err != nil {
			t.Fatal(err)
		}
		request.Header.Set("Content-Type", "application/json")
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != tc.status {
			t.Fatalf("%s returned %d, want %d", tc.path, response.StatusCode, tc.status)
		}
	}
	if starts.Load() != 1 {
		t.Fatalf("start command executed %d times", starts.Load())
	}
	select {
	case <-shutdown:
	case <-ctx.Done():
		t.Fatal("shutdown was not requested")
	}
}

func waitForVectorSnapshot(t *testing.T, ctx context.Context, baseURL, agentID string, status vector.VectorStatus, pid *int) {
	t.Helper()
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()

	for {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/api/agents/"+agentID, nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("read Vector snapshot for %s: %v", status, err)
		}
		var state struct {
			Data struct {
				SubagentStatus vector.VectorStatus
				SubagentPid    json.RawMessage
			}
		}
		err = json.NewDecoder(response.Body).Decode(&state)
		response.Body.Close()
		if response.StatusCode != http.StatusOK || err != nil {
			t.Fatalf("read Vector snapshot: HTTP %d, decode error: %v", response.StatusCode, err)
		}

		var actualPID *int
		if err := json.Unmarshal(state.Data.SubagentPid, &actualPID); err != nil {
			t.Fatalf("invalid Vector PID field %q: %v", state.Data.SubagentPid, err)
		}
		pidMatches := pid == nil && actualPID == nil ||
			pid != nil && actualPID != nil && *pid == *actualPID
		if state.Data.SubagentStatus == status && pidMatches {
			return
		}

		select {
		case <-ctx.Done():
			t.Fatalf("Vector snapshot did not reach %s: last received %s with PID %s", status, state.Data.SubagentStatus, state.Data.SubagentPid)
		case <-ticker.C:
		}
	}
}
