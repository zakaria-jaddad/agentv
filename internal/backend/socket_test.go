package backend

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	socketack "github.com/zishang520/socket.io/servers/socket/v3"
)

func preparedClient(t *testing.T) *Client {
	t.Helper()
	c := NewClient("http://127.0.0.1:1", "test-token")
	if err := c.Connect("http://127.0.0.1:1/agents", "00000000-0000-4000-8000-000000000007"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Disconnect)
	return c
}

func commandResult(t *testing.T, replies <-chan map[string]any) map[string]any {
	t.Helper()
	select {
	case reply := <-replies:
		return reply
	case <-time.After(time.Second):
		t.Fatal("command was not acknowledged")
		return nil
	}
}

func TestClientConnectDoesNotOpenNamespace(t *testing.T) {
	t.Parallel()
	c := preparedClient(t)
	if c.socket.Active() || c.socket.Connected() {
		t.Fatal("preparing a socket must not connect before handlers are registered")
	}
	if got := c.ConnectionStatus(); got != agentv.ConnectionDisconnected {
		t.Fatalf("connection status = %q, want disconnected", got)
	}
	if err := c.EmitAgentData(bridge.EventData(`{"message":"test"}`)); !errors.Is(err, ErrBackendUnavailable) {
		t.Fatalf("emit error = %v, want backend unavailable", err)
	}
}

func TestClientRegisterEventAcknowledgesResult(t *testing.T) {
	for _, tc := range []struct {
		name    string
		handler EventHandler
		ok      bool
	}{
		{name: "success", handler: func() error { return nil }, ok: true},
		{name: "failure", handler: func() error { return errors.New("start failed") }},
		{name: "missing handler"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := preparedClient(t)
			replies := make(chan map[string]any, 1)
			c.RegisterEvent(bridge.VectorStart, tc.handler)
			ack := socketack.Ack(func(args []any, err error) {
				replies <- args[0].(map[string]any)
			})
			c.socket.EventEmitter.Emit("vector:start", "", ack)
			reply := commandResult(t, replies)
			if reply["ok"] != tc.ok {
				t.Fatalf("reply = %v, want ok=%v", reply, tc.ok)
			}
			if !tc.ok && reply["error"] == "" {
				t.Fatalf("missing error in reply: %v", reply)
			}
		})
	}
}

func TestClientRejectsConcurrentCommandsWithoutBlockingReader(t *testing.T) {
	t.Parallel()
	c := preparedClient(t)
	started := make(chan struct{})
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	c.RegisterEvent(bridge.VectorStop, func() error {
		close(started)
		<-release
		return nil
	})
	c.socket.EventEmitter.Emit("vector:stop")
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("handler did not start")
	}
	replies := make(chan map[string]any, 1)
	ack := socketack.Ack(func(args []any, err error) {
		replies <- args[0].(map[string]any)
	})
	c.socket.EventEmitter.Emit("vector:stop", ack)
	if reply := commandResult(t, replies); reply["ok"] != false || !strings.Contains(reply["error"].(string), "busy") {
		t.Fatalf("expected a busy acknowledgement, got %v", reply)
	}
}

func TestClientShutdownIsAcknowledgedBeforeRequest(t *testing.T) {
	t.Parallel()
	c := preparedClient(t)
	order := make(chan string, 2)
	c.RegisterShutdown(func() { order <- "shutdown" })
	ack := socketack.Ack(func(args []any, err error) { order <- "ack" })
	c.socket.EventEmitter.Emit("agent:stop", ack)
	for _, want := range []string{"ack", "shutdown"} {
		select {
		case got := <-order:
			if got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		case <-time.After(time.Second):
			t.Fatal("shutdown request stalled")
		}
	}
}

func TestClientConnectionChangesCoalesce(t *testing.T) {
	t.Parallel()
	c := preparedClient(t)
	c.socket.EventEmitter.Emit("connect")
	c.socket.EventEmitter.Emit("disconnect", "test")
	select {
	case <-c.ConnectionChanges():
	default:
		t.Fatal("missing connection notification")
	}
	select {
	case <-c.ConnectionChanges():
		t.Fatal("connection notifications did not coalesce")
	default:
	}
}
