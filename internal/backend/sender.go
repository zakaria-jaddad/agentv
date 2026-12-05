package backend

import (
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/vector"
)

func (c *Client) EmitAgentData(data bridge.EventData) error {
	return c.Emit(string(bridge.AgentData), string(data))
}

func (c *Client) EmitHeartbeat() error {
	return c.Emit(string(bridge.AgentHeartBeat), "ONLINE")
}

func (c *Client) EmitSubAgentStatus(status vector.VectorStatus, pid *int) error {
	s := c.socket
	if s == nil || !s.Connected() {
		return ErrBackendUnavailable
	}

	var wirePID any
	if pid != nil {
		wirePID = *pid
	}

	return s.Emit(string(bridge.SubAgentStatus), map[string]any{
		"status": status,
		"pid":    wirePID,
	})
}
