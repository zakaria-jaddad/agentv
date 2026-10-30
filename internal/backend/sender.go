package backend

import (
	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/vector"
)

func (c *Client) EmitAgentData(data bridge.EventData) error {
	return c.Emit(string(bridge.AgentData), string(data))
}

func (c *Client) EmitHeartbeat(connectionStatus agentv.ConnectionStatus) error {
	return c.Emit(string(bridge.AgentHeartBeat), connectionStatus)
}

func (c *Client) EmitSubAgentStatus(subaAgentStatus vector.VectorStatus) error {
	return c.Emit(string(bridge.SubAgentStatus), subaAgentStatus)
}
