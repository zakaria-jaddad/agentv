package backend

import (
	"errors"
	"fmt"
	"log"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zishang520/socket.io/clients/socket/v3"
	socketack "github.com/zishang520/socket.io/servers/socket/v3"
	"github.com/zishang520/socket.io/v3/pkg/types"
)

var ErrBackendUnavailable = errors.New("backend socket is unavailable")

type EventHandler func() error

func (c *Client) Connect(socketURL string, agentId string) error {

	opts := socket.DefaultOptions()
	opts.SetAutoConnect(false)
	opts.SetAuth(map[string]any{
		"token":   c.installationToken,
		"agentId": agentId,
	})
	s, err := socket.Connect(socketURL, opts)
	if err != nil {
		return fmt.Errorf("error connecting to backend: %w", err)
	}

	c.socket = s
	s.On("connect", func(args ...any) {
		log.Println("Connected to backend namespace")
		c.notifyConnectionChange()
	})
	s.On("disconnect", func(args ...any) {
		log.Printf("Disconnected from backend: %v", args)
		c.notifyConnectionChange()
	})
	s.On("connect_error", func(args ...any) {
		log.Printf("Backend namespace connection failed: %v", args)
		c.notifyConnectionChange()
	})

	return nil
}

// Open starts the connection after command handlers and the manager are ready.
func (c *Client) Open() error {
	if c.socket == nil {
		return ErrBackendUnavailable
	}
	c.socket.Connect()
	return nil
}

func (c *Client) ConnectionChanges() <-chan struct{} {
	return c.connectionChanges
}

func (c *Client) notifyConnectionChange() {
	select {
	case c.connectionChanges <- struct{}{}:
	default:
	}
}

func (c *Client) RegisterEvent(event bridge.Event, eventHandler EventHandler) {
	c.registerEvent(event, eventHandler, nil)
}

// RegisterShutdown acknowledges acceptance before main begins graceful shutdown.
func (c *Client) RegisterShutdown(requestShutdown func()) {
	c.registerEvent(bridge.AgentStop, func() error { return nil }, requestShutdown)
}

func (c *Client) registerEvent(event bridge.Event, eventHandler EventHandler, afterAck func()) {
	c.socket.On(types.EventName(event), func(args ...any) {
		var ack socketack.Ack
		if len(args) > 0 {
			ack, _ = args[len(args)-1].(socketack.Ack)
		}
		c.commandMu.Lock()
		if c.closing || c.commandBusy {
			c.commandMu.Unlock()
			acknowledgeCommand(ack, errors.New("agent is busy or shutting down"))
			return
		}
		c.commandBusy = true
		c.commandWG.Add(1)
		c.commandMu.Unlock()

		// Keep the socket reader free to process pings and acknowledgements.
		go func() {
			defer c.commandWG.Done()
			defer func() {
				c.commandMu.Lock()
				c.commandBusy = false
				c.commandMu.Unlock()
			}()
			var err error
			if eventHandler == nil {
				err = fmt.Errorf("no handler registered for %s", event)
			} else {
				err = eventHandler()
			}
			if err != nil {
				log.Printf("failed to handle %s: %v", event, err)
			}
			acknowledgeCommand(ack, err)
			if err == nil && afterAck != nil {
				afterAck()
			}
		}()
	})
}

func acknowledgeCommand(ack socketack.Ack, err error) {
	if ack == nil {
		return
	}
	result := map[string]any{"ok": err == nil}
	if err != nil {
		result["error"] = err.Error()
	}
	ack([]any{result}, nil)
}

func (c *Client) Emit(event string, args ...any) error {
	socket := c.socket

	if socket == nil || !socket.Connected() || !isSocketWritable(socket) {
		return ErrBackendUnavailable
	}
	log.Printf("Emitting event: %s with args: %v", event, args)
	return socket.Emit(event, args...)
}

func (c *Client) Disconnect() {
	c.commandMu.Lock()
	c.closing = true
	c.commandMu.Unlock()
	if c.socket != nil {
		c.socket.Disconnect()
	}
	c.commandWG.Wait()
}

// isSocketWritable checks if the socket is writable.
// Socket io  has several layers
// isSocketWritable checks if the socket is writable by checking if the socket is connected and if the underlying transport is writable.
// A namespace socket can report that it is connected when the undrelying transport hat become unwritable or the connection is in the process of failing
func isSocketWritable(socket *socket.Socket) bool {

	engine := socket.Io().Engine()
	if engine == nil {
		return false
	}
	transport := engine.Transport()
	if transport == nil {
		return false
	}

	// HasPingExpired() checks if the current ping timeout has expired
	// Writable() returns whether the transport can currently send data
	return !engine.HasPingExpired() && transport.Writable()

}

func (c *Client) ConnectionStatus() agentv.ConnectionStatus {
	s := c.socket
	if s == nil {
		return agentv.ConnectionDisconnected
	}
	if s.Connected() {
		return agentv.ConnectionConnected
	}
	if s.Active() {
		// The namespace remains eligible for connection/reconnection.
		return agentv.ConnectionConnecting
	}
	return agentv.ConnectionDisconnected
}
