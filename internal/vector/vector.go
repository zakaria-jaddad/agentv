package vector

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"
	"time"
)

type VectorStatus string

const (
	VectorStopped  VectorStatus = "stopped"
	VectorStarting VectorStatus = "starting"
	VectorRunning  VectorStatus = "running"
	VectorStopping VectorStatus = "stopping"
	VectorCrashed  VectorStatus = "crashed"
	VectorError    VectorStatus = "error"
)

const (
	vectorStopGrace  = 15 * time.Second
	vectorStopMargin = 5 * time.Second
)

type vectorProcess struct {
	cmd      *exec.Cmd          // vector child process
	cancel   context.CancelFunc // request graceful shutdown
	done     chan struct{}      // signals that process monitoring and cleanup have completed
	stopping bool               // Guarded by Vector.mu, records weather agentv requested a graceful shutdown of the vector process
}

type Vector struct {
	Binary string       // path to the vector binary
	Config string       // path to the vector configuration file
	status VectorStatus // guarded by mu

	mu          sync.RWMutex
	lifecycleMu sync.Mutex
	current     *vectorProcess

	statusChanges chan struct{}
	stopGrace     time.Duration
}

func (v *Vector) Status() VectorStatus {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.status
}

func (v *Vector) StatusChanges() <-chan struct{} {
	return v.statusChanges
}

// setStatusLocked coalesces notifications; the publisher always reads Status.
// The caller must hold v.mu. No backend I/O runs on the lifecycle path.
func (v *Vector) setStatusLocked(status VectorStatus) {
	v.status = status
	log.Printf("Vector status changed to: %v", status)
	select {
	case v.statusChanges <- struct{}{}:
	default:
	}
}

func New(binary string, config string) *Vector {
	return &Vector{
		Binary:        binary,
		Config:        config,
		status:        VectorStopped,
		statusChanges: make(chan struct{}, 1),
		stopGrace:     vectorStopGrace,
	}
}

// ValidateConfig checks that the vector binary exists
// and validates its configuration file.
func (v *Vector) ValidateConfig() error {
	log.Println("Starting Vector Config Validation")

	if _, err := exec.LookPath(v.Binary); err != nil {
		return fmt.Errorf("vector binary not found: %w", err)
	}

	output, err := exec.Command(v.Binary, "validate", v.Config).CombinedOutput()
	if err != nil {
		return fmt.Errorf("vector config validation failed: %w\n\tOutput: %s", err, output)
	}

	log.Println("Vector Config Validation Done")
	if len(output) > 0 {
		log.Printf("Vector validation output: %s", output)
	}

	return nil
}

func (v *Vector) startLocked(ctx context.Context) error {

	if ctx == nil {
		return fmt.Errorf("start vector: nil context")
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("start vector: %w", err)
	}
	v.mu.Lock()
	if v.current != nil {
		v.mu.Unlock()
		return fmt.Errorf("vector already running")
	}
	v.mu.Unlock()

	processCtx, cancel := context.WithCancel(ctx)
	cmd := exec.CommandContext(processCtx, v.Binary, "--config", v.Config)

	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}

		return cmd.Process.Signal(os.Interrupt)
	}
	cmd.WaitDelay = v.stopGrace

	p := &vectorProcess{
		cmd:    cmd,
		cancel: cancel,
		done:   make(chan struct{}),
	}

	v.mu.Lock()
	v.current = p
	v.setStatusLocked(VectorStarting)
	v.mu.Unlock()

	// Start the vector process
	// if error occurs, cancel the context and reset the current process
	// set v.current to nil if it is still the same process
	if err := cmd.Start(); err != nil {
		cancel()
		v.mu.Lock()
		if v.current == p {
			v.current = nil
			v.setStatusLocked(VectorError)
		}
		close(p.done)
		v.mu.Unlock()
		return fmt.Errorf("start vector: %w", err)
	}

	v.mu.Lock()
	v.setStatusLocked(VectorRunning)
	v.mu.Unlock()
	log.Printf("Vector started with PID: %d", cmd.Process.Pid)
	go v.monitorProcess(ctx, p)
	return nil

}

// Start runs Vector in the background
func (v *Vector) Start(ctx context.Context) error {
	v.lifecycleMu.Lock()
	defer v.lifecycleMu.Unlock()
	return v.startLocked(ctx)
}

func (v *Vector) monitorProcess(parentCtx context.Context, p *vectorProcess) {
	waitErr := p.cmd.Wait()
	p.cancel()

	v.mu.Lock()
	if v.current != p {
		// This should be rare with serialized lifecycle operations, but the
		// identity check prevents an old monitor from touching a replacement.
		v.mu.Unlock()
		close(p.done)
		return
	}
	expectedStop := p.stopping || parentCtx.Err() != nil

	switch {
	case waitErr != nil && !expectedStop:
		log.Printf("Vector crashed: %v", waitErr)
		v.setStatusLocked(VectorCrashed)
	case waitErr != nil:
		log.Printf("Vector stopped after shutdown request: %v", waitErr)
		v.setStatusLocked(VectorStopped)
	default:
		log.Println("Vector exited normally")
		v.setStatusLocked(VectorStopped)
	}

	// Commit terminal status and process removal atomically so a late Stop
	// cannot overwrite the final state with "stopping".
	v.current = nil
	close(p.done)
	v.mu.Unlock()
}

func (v *Vector) stopLocked() error {
	v.mu.Lock()
	p := v.current
	if p == nil {
		v.mu.Unlock()
		return nil
	}
	p.stopping = true
	v.setStatusLocked(VectorStopping)
	v.mu.Unlock()

	log.Println("Stopping Vector with SIGINT")
	p.cancel()

	timer := time.NewTimer(v.stopGrace + vectorStopMargin)
	defer timer.Stop()

	select {
	case <-p.done:
		return nil
	case <-timer.C:
		// WaitDelay normally kills an unresponsive process first. If cleanup
		// reaches the outer deadline, still reap it before returning.
		killErr := p.cmd.Process.Kill()
		if errors.Is(killErr, os.ErrProcessDone) {
			killErr = nil
		}
		<-p.done
		return errors.Join(fmt.Errorf("timed out waiting for vector to exit"), killErr)
	}
}

func (v *Vector) Stop() error {
	v.lifecycleMu.Lock()
	defer v.lifecycleMu.Unlock()
	return v.stopLocked()
}

func (v *Vector) Restart(ctx context.Context) error {
	v.lifecycleMu.Lock()
	defer v.lifecycleMu.Unlock()

	if err := v.stopLocked(); err != nil {
		return fmt.Errorf("stop Vector for restart: %w", err)
	}
	return v.startLocked(ctx)
}

func (v *Vector) IsRunning() bool {
	v.mu.RLock()
	defer v.mu.RUnlock()
	return v.current != nil
}

func (v *Vector) Snapshot() (VectorStatus, *int) {
	v.mu.RLock()
	defer v.mu.RUnlock()

	if (v.status == VectorRunning || v.status == VectorStopping) &&
		v.current != nil && v.current.cmd.Process != nil {
		pid := v.current.cmd.Process.Pid
		return v.status, &pid
	}

	return v.status, nil
}
