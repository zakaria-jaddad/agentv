package manager

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/zakaria-jaddad/agentv/internal/agentv"
	"github.com/zakaria-jaddad/agentv/internal/backend"
	"github.com/zakaria-jaddad/agentv/internal/bridge"
	"github.com/zakaria-jaddad/agentv/internal/config"
	"github.com/zakaria-jaddad/agentv/internal/vector"
)

const shutdownDrainTimeout = 10 * time.Second

type Manager struct {
	Agent         *agentv.Agentv  // agent runtime information
	Config        *config.Config  // agent configuration
	BackendClient *backend.Client // backend client used to authenticate and send data with socket io
	BridgeServer  *bridge.Server  // unix socket for communication between vector and agentv
	Vector        *vector.Vector  // vector process lifecycle: config validation, run, status
	Pipeline      *PipeLine       // vector data pipeline to the backend

	// Internal Manager Attributes
	mu                sync.RWMutex
	lifecycleMu       sync.Mutex
	ctx               context.Context
	cancel            context.CancelFunc
	wg                sync.WaitGroup
	started           bool
	stopping          bool
	stopOnce          sync.Once
	stopErr           error
	pipelineDone      chan struct{}
	snapshotRequests  chan chan struct{}
	shutdownRequested chan struct{}
	shutdownOnce      sync.Once
}

func New(
	a *agentv.Agentv,
	conf *config.Config,
	backendClient *backend.Client,
	bridgeServer *bridge.Server,

) *Manager {

	pipeline := newPipeLine(bridgeServer.Event(), backendClient.EmitAgentData)
	vec := vector.New(conf.Vector.Binary, conf.Vector.Config)
	return &Manager{
		Agent:             a,
		Config:            conf,
		BackendClient:     backendClient,
		BridgeServer:      bridgeServer,
		Vector:            vec,
		Pipeline:          pipeline,
		pipelineDone:      make(chan struct{}),
		snapshotRequests:  make(chan chan struct{}),
		shutdownRequested: make(chan struct{}),
	}
}

func (m *Manager) Start(ctx context.Context) error {
	if ctx == nil {
		return fmt.Errorf("start manager: nil context")
	}
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	if m.started || m.stopping {
		m.mu.Unlock()
		return fmt.Errorf("manager is already started or shutting down")
	}
	m.ctx, m.cancel = context.WithCancel(ctx)
	m.mu.Unlock()

	// Vector lifecycle: validate config then run Vector in the background
	if err := m.Vector.ValidateConfig(); err != nil {
		m.cancel()
		return err
	}

	// Start Vector in background
	if err := m.Vector.Start(m.ctx); err != nil {
		m.cancel()
		return err
	}
	m.mu.Lock()
	m.started = true
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer close(m.pipelineDone)
		m.Pipeline.Run(m.ctx)
	}()

	m.wg.Add(1)
	go m.publishState()

	return nil
}

// publishState is the only status emitter. Changes coalesce and periodic
// snapshots repair missed updates without blocking Vector's lifecycle.
func (m *Manager) publishState() {
	defer m.wg.Done()
	ticker := time.NewTicker(30 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-m.Vector.StatusChanges():
			m.publishSnapshot(false)
		case <-m.BackendClient.ConnectionChanges():
			m.publishSnapshot(true)
		case <-ticker.C:
			m.publishSnapshot(true)
		case done := <-m.snapshotRequests:
			m.publishSnapshot(false)
			close(done)
		}
	}
}

func (m *Manager) publishSnapshot(heartbeat bool) {
	status := m.BackendClient.ConnectionStatus()
	if status != agentv.ConnectionConnected {
		return
	}
	if heartbeat {
		if err := m.BackendClient.EmitHeartbeat(); err != nil && !errors.Is(err, backend.ErrBackendUnavailable) {
			log.Printf("failed to emit heartbeat: %v", err)
		}
	}
	vectorStatus, pid := m.Vector.Snapshot()
	if err := m.BackendClient.EmitSubAgentStatus(vectorStatus, pid); err != nil &&
		!errors.Is(err, backend.ErrBackendUnavailable) {
		log.Printf("failed to reconcile vector status: %v", err)
	}
}

func (m *Manager) flushSnapshot(ctx context.Context) error {
	done := make(chan struct{})
	select {
	case m.snapshotRequests <- done:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (m *Manager) ShutdownRequested() <-chan struct{} {
	return m.shutdownRequested
}

func (m *Manager) RequestShutdown() {
	m.shutdownOnce.Do(func() { close(m.shutdownRequested) })
}

// Restart restarts Vector
func (m *Manager) RestartVector() error {
	return m.runVectorCommand(m.Vector.Restart)
}

// StopVector stops Vector
func (m *Manager) StopVector() error {
	return m.runVectorCommand(func(context.Context) error { return m.Vector.Stop() })
}

// StartVector starts Vector
func (m *Manager) StartVector() error {
	return m.runVectorCommand(m.Vector.Start)
}

func (m *Manager) runVectorCommand(command func(context.Context) error) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.RLock()
	available := m.started && !m.stopping
	ctx := m.ctx
	m.mu.RUnlock()
	if !available {
		return fmt.Errorf("manager is not running or is shutting down")
	}
	return command(ctx)
}

// Stop stops all manager components
func (m *Manager) Stop() error {
	m.stopOnce.Do(func() {
		log.Println("Stopping manager...")
		m.mu.Lock()
		m.stopping = true
		m.mu.Unlock()
		m.lifecycleMu.Lock()
		m.mu.RLock()
		started, ctx, cancel := m.started, m.ctx, m.cancel
		m.mu.RUnlock()

		// Stop Vector gracefully
		if m.Vector != nil {
			if stopErr := m.Vector.Stop(); stopErr != nil {
				m.stopErr = errors.Join(m.stopErr, stopErr)
			}
		}
		m.lifecycleMu.Unlock()

		if started {
			drainCtx, drainCancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownDrainTimeout)
			defer drainCancel()
			if m.BridgeServer != nil {
				m.stopErr = errors.Join(m.stopErr, m.BridgeServer.Shutdown(drainCtx))
			}
			select {
			case <-m.pipelineDone:
			case <-drainCtx.Done():
				m.stopErr = errors.Join(m.stopErr, fmt.Errorf("drain telemetry: %w", drainCtx.Err()))
			}
			m.stopErr = errors.Join(m.stopErr, m.flushSnapshot(drainCtx))
		} else if m.BridgeServer != nil {
			m.stopErr = errors.Join(m.stopErr, m.BridgeServer.Stop())
		}

		if cancel != nil {
			cancel()
		}
		m.wg.Wait()

		// Disconnect backend client socket if connected
		if m.BackendClient != nil {
			m.BackendClient.Disconnect()
		}

		log.Println("Manager stopped")
	})
	return m.stopErr
}
