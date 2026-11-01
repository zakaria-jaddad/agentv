package manager

import (
	"log"

	"github.com/zakaria-jaddad/agentv/internal/bridge"
)

// RegisterEvents(): Register and Handle incoming socket events
// TODO: After a successful event, agent should Emit the same event the to backend indicating a job is done
func (m *Manager) RegisterEvents() error {

	// Event registration for "vector:restart"
	m.BackendClient.RegisterEvent(bridge.VectorRestart, func() error {

		log.Println("Restarting Vector...")
		err := m.RestartVector()
		if err != nil {
			return err
		}
		log.Println("Vector Restarted Successfully")
		return nil
	})

	// Event registration for "vector:stop"
	m.BackendClient.RegisterEvent(bridge.VectorStop, func() error {

		log.Println("Stopping Vector...")
		err := m.StopVector()
		if err != nil {
			return err
		}
		log.Println("Vector Stopped Successfully")
		return nil
	})

	// Event registration for "vector:start"
	m.BackendClient.RegisterEvent(bridge.VectorStart, func() error {

		log.Println("Starting Vector...")
		err := m.StartVector()
		if err != nil {
			return err
		}
		log.Println("Vector Started Successfully")
		return nil
	})

	// Acceptance is acknowledged before main starts the shutdown sequence.
	m.BackendClient.RegisterShutdown(m.RequestShutdown)

	return nil
}
