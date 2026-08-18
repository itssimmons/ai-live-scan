// Package lifecycle manages the Go AI runtime lifecycle states.
package lifecycle

import (
	"sync"
	"sync/atomic"
)

// State represents the runtime lifecycle state.
type State int32

const (
	StateIdle    State = iota // initialised but not actively running
	StateRunning              // actively processing frames
	StateStopped              // fully shut down
)

// Manager coordinates the lifecycle state of the AI runtime.
type Manager struct {
	state  atomic.Int32
	mu     sync.Mutex
	onRun  []func()
	onIdle []func()
}

// NewManager creates a new Manager in the Idle state.
func NewManager() *Manager {
	m := &Manager{}
	m.state.Store(int32(StateIdle))
	return m
}

// State returns the current lifecycle state.
func (m *Manager) State() State {
	return State(m.state.Load())
}

// IsRunning reports whether the runtime is in the Running state.
func (m *Manager) IsRunning() bool {
	return m.State() == StateRunning
}

// Run transitions the runtime to the Running state and calls registered hooks.
func (m *Manager) Run() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.State() == StateStopped {
		return
	}
	m.state.Store(int32(StateRunning))
	for _, fn := range m.onRun {
		go fn()
	}
}

// Idle transitions the runtime to the Idle state and calls registered hooks.
func (m *Manager) Idle() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.State() == StateStopped {
		return
	}
	m.state.Store(int32(StateIdle))
	for _, fn := range m.onIdle {
		go fn()
	}
}

// Stop transitions to Stopped. After Stop, Run/Idle have no effect.
func (m *Manager) Stop() {
	m.state.Store(int32(StateStopped))
}

// OnRun registers a hook called (in a new goroutine) when the runtime runs.
func (m *Manager) OnRun(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onRun = append(m.onRun, fn)
}

// OnIdle registers a hook called (in a new goroutine) when the runtime idles.
func (m *Manager) OnIdle(fn func()) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.onIdle = append(m.onIdle, fn)
}
