package statemachine

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

type State interface {
	Start(ctx context.Context) error
}

type stateMachineEntry struct {
	cancel     context.CancelFunc
	generation int64
}

type gameStateLock struct {
	mu     sync.Mutex
	refCnt int
}

type lockRegistry struct {
	locks sync.Map // gameStateID -> *gameStateLock
	mu    sync.Mutex
}

type Manager struct {
	active       sync.Map
	mu           sync.Mutex
	wg           sync.WaitGroup
	generation   atomic.Int64
	count        atomic.Int64
	shutdownCtx  context.Context
	logger       *slog.Logger
	shutdown     atomic.Bool
	lockRegistry lockRegistry
}

func NewManager(shutdownCtx context.Context, logger *slog.Logger) *Manager {
	return &Manager{
		shutdownCtx: shutdownCtx,
		logger:      logger,
	}
}

func (m *Manager) acquireGameLock(gameStateID uuid.UUID) *gameStateLock {
	m.lockRegistry.mu.Lock()
	defer m.lockRegistry.mu.Unlock()

	lockInterface, exists := m.lockRegistry.locks.Load(gameStateID)
	if !exists {
		lock := &gameStateLock{refCnt: 1}
		m.lockRegistry.locks.Store(gameStateID, lock)
		lock.mu.Lock()
		return lock
	}

	lock := lockInterface.(*gameStateLock)
	lock.refCnt++
	lock.mu.Lock()
	return lock
}

func (m *Manager) releaseGameLock(gameStateID uuid.UUID, lock *gameStateLock) {
	lock.mu.Unlock()

	m.lockRegistry.mu.Lock()
	defer m.lockRegistry.mu.Unlock()

	lock.refCnt--
	if lock.refCnt <= 0 {
		m.lockRegistry.locks.Delete(gameStateID)
	}
}

func (m *Manager) Start(ctx context.Context, gameStateID uuid.UUID, state State) {
	if m.shutdown.Load() {
		m.logger.DebugContext(ctx, "manager is shutting down, not starting new state machine",
			slog.String("game_state_id", gameStateID.String()))
		return
	}

	gameLock := m.acquireGameLock(gameStateID)
	defer m.releaseGameLock(gameStateID, gameLock)
	if m.shutdown.Load() {
		m.logger.DebugContext(ctx, "manager is shutting down after acquiring lock, not starting new state machine",
			slog.String("game_state_id", gameStateID.String()))
		return
	}

	stateMachineCtx, cancel := context.WithCancel(m.shutdownCtx)

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.shutdown.Load() {
		cancel()
		m.logger.DebugContext(ctx, "manager is shutting down, not starting new state machine",
			slog.String("game_state_id", gameStateID.String()))
		return
	}

	if err := ctx.Err(); err != nil {
		cancel()
		m.logger.WarnContext(ctx, "refusing to start state machine from canceled context",
			slog.Any("error", err),
			slog.String("game_state_id", gameStateID.String()))
		return
	}

	gen := m.generation.Add(1)

	if existingInterface, loaded := m.active.Load(gameStateID); loaded {
		if existing, ok := existingInterface.(*stateMachineEntry); ok {
			m.logger.DebugContext(ctx, "canceling existing state machine before starting new one",
				slog.String("game_state_id", gameStateID.String()),
				slog.Int64("old_generation", existing.generation),
				slog.Int64("new_generation", gen))
			existing.cancel()

			select {
			case <-time.After(100 * time.Millisecond):
				m.logger.DebugContext(ctx, "waited for existing state machine cleanup",
					slog.String("game_state_id", gameStateID.String()))
			case <-m.shutdownCtx.Done():
				m.logger.DebugContext(ctx, "manager shutdown while waiting for existing state machine cleanup",
					slog.String("game_state_id", gameStateID.String()))
				cancel()
				return
			}
		}
	}

	entry := &stateMachineEntry{
		cancel:     cancel,
		generation: gen,
	}
	m.active.Store(gameStateID, entry)
	m.wg.Add(1)
	count := m.count.Add(1)

	telemetry.UpdateActiveStateMachineCount(count)

	go func() {
		defer func() {
			if currentInterface, loaded := m.active.Load(gameStateID); loaded {
				if current, ok := currentInterface.(*stateMachineEntry); ok && current.generation == gen {
					m.active.Delete(gameStateID)
					count := m.count.Add(-1)
					telemetry.UpdateActiveStateMachineCount(count)
				}
			}
			cancel()
			m.wg.Done()
		}()

		if err := state.Start(stateMachineCtx); err != nil {
			m.logger.ErrorContext(stateMachineCtx, "state machine failed",
				slog.Any("error", err),
				slog.String("game_state_id", gameStateID.String()))
		}
	}()
}

func (m *Manager) Stop(ctx context.Context, gameStateID uuid.UUID) {
	if entryInterface, loaded := m.active.Load(gameStateID); loaded {
		if entry, ok := entryInterface.(*stateMachineEntry); ok {
			m.logger.DebugContext(ctx, "stopping state machine",
				slog.String("game_state_id", gameStateID.String()),
				slog.Int64("generation", entry.generation))
			entry.cancel()
		}
	}
}

func (m *Manager) CancelAll(ctx context.Context) {
	m.logger.InfoContext(ctx, "canceling all active state machines for graceful shutdown")

	m.shutdown.Store(true)

	m.mu.Lock()
	defer m.mu.Unlock()

	count := 0

	m.active.Range(func(key, value any) bool {
		if gameStateID, ok := key.(uuid.UUID); ok {
			if entry, ok := value.(*stateMachineEntry); ok {
				m.logger.DebugContext(ctx, "canceling state machine",
					slog.String("game_state_id", gameStateID.String()))
				entry.cancel()
				count++
			}
		}
		return true
	})

	m.lockRegistry.locks.Range(func(key, value any) bool {
		m.lockRegistry.locks.Delete(key)
		return true
	})

	m.logger.InfoContext(ctx, "canceled all active state machines",
		slog.Int("count", count))
}

func (m *Manager) Wait(ctx context.Context, timeout time.Duration) bool {
	m.logger.InfoContext(ctx, "waiting for state machines to complete database writes",
		slog.Duration("timeout", timeout))

	done := make(chan struct{})
	go func() {
		defer close(done)
		m.wg.Wait()
	}()

	select {
	case <-done:
		m.logger.InfoContext(ctx, "all state machines completed gracefully")
		return true
	case <-time.After(timeout):
		m.logger.WarnContext(ctx, "timeout waiting for state machines, forcing shutdown")
		return false
	}
}
