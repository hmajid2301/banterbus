package statemachine

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/stretchr/testify/assert"
)

type gateState struct {
	started    chan struct{}
	canceled   chan struct{}
	startOnce  sync.Once
	cancelOnce sync.Once
}

func newGateState() *gateState {
	return &gateState{
		started:  make(chan struct{}),
		canceled: make(chan struct{}),
	}
}

func (g *gateState) Start(ctx context.Context) error {
	g.startOnce.Do(func() { close(g.started) })

	<-ctx.Done()
	g.cancelOnce.Do(func() { close(g.canceled) })
	return nil
}

func requireSignal(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()

	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestManagerStartCancelsExistingStateMachineForSameGame(t *testing.T) {
	manager := NewManager(context.Background(), testLogger())
	gameStateID := uuid.Must(uuid.NewV4())

	first := newGateState()
	manager.Start(context.Background(), gameStateID, first)
	requireSignal(t, first.started, "first state machine to start")

	second := newGateState()
	manager.Start(context.Background(), gameStateID, second)

	requireSignal(t, first.canceled, "previous state machine to be canceled")
	requireSignal(t, second.started, "replacement state machine to start")

	manager.CancelAll(context.Background())
	assert.True(t, manager.Wait(context.Background(), 2*time.Second))
	assert.Equal(t, int64(0), manager.count.Load(), "canceled state machines must be unregistered")
}

// TestManagerStartRefusesCancelledContext locks in the stale state machine guard:
// a state machine whose context was cancelled (e.g. replaced by a newer generation
// during a timer-transition race) must not start and cancel the live one. Request
// handlers stay off this path by passing a detached context via
// Subscriber.startStateMachineFromRequest.
func TestManagerStartRefusesCancelledContext(t *testing.T) {
	manager := NewManager(context.Background(), testLogger())
	gameStateID := uuid.Must(uuid.NewV4())

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	state := newGateState()
	manager.Start(ctx, gameStateID, state)

	assert.Equal(t, int64(0), manager.count.Load(),
		"a cancelled caller context must not register a state machine")
	select {
	case <-state.started:
		t.Fatal("cancelled caller context must not start a state machine")
	default:
	}
}

func TestManagerStopCancelsStateMachine(t *testing.T) {
	manager := NewManager(context.Background(), testLogger())
	gameStateID := uuid.Must(uuid.NewV4())

	state := newGateState()
	manager.Start(context.Background(), gameStateID, state)
	requireSignal(t, state.started, "state machine to start")

	manager.Stop(context.Background(), gameStateID)
	requireSignal(t, state.canceled, "state machine to be canceled by Stop")

	manager.CancelAll(context.Background())
	assert.True(t, manager.Wait(context.Background(), 2*time.Second))
}
