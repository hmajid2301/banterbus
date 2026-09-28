package websockets

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/invopop/ctxi18n"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/config"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/statemachine"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

// INFO: unimplemented calls fail through the nil embedded interface; each
// test sets only the fields and stubs it needs.
type stubRoundServicer struct {
	RoundServicer

	gameState     db.FibbingItGameState
	gameStateByID db.FibbingItGameState
	questionState service.QuestionState
	votingState   service.VotingState

	allAnswersReady bool
	allVotesReady   bool

	submitAnswer func(ctx context.Context, playerID uuid.UUID, answer string, submittedAt time.Time) error
	submitVote   func(
		ctx context.Context,
		playerID uuid.UUID,
		votedNickname string,
		submittedAt time.Time,
	) (service.VotingState, error)
}

func (s *stubRoundServicer) ToggleAnswerIsReady(
	context.Context, uuid.UUID, time.Time,
) (bool, error) {
	return s.allAnswersReady, nil
}

func (s *stubRoundServicer) ToggleVotingIsReady(
	context.Context, uuid.UUID, time.Time,
) (bool, error) {
	return s.allVotesReady, nil
}

func (s *stubRoundServicer) GetGameState(context.Context, uuid.UUID) (db.FibbingItGameState, error) {
	return s.gameState, nil
}

func (s *stubRoundServicer) GetQuestionState(context.Context, uuid.UUID) (service.QuestionState, error) {
	return s.questionState, nil
}

func (s *stubRoundServicer) GetVotingState(context.Context, uuid.UUID) (service.VotingState, error) {
	return s.votingState, nil
}

// A started state machine calls these before parking on its timer.
func (s *stubRoundServicer) UpdateStateToVoting(
	context.Context, uuid.UUID, time.Time,
) (service.VotingState, error) {
	return service.VotingState{}, nil
}

func (s *stubRoundServicer) UpdateStateToReveal(
	context.Context, uuid.UUID, time.Time,
) (service.RevealRoleState, error) {
	return service.RevealRoleState{}, nil
}

func (s *stubRoundServicer) GetGameStateByID(context.Context, uuid.UUID) (db.FibbingItGameState, error) {
	return s.gameStateByID, nil
}

func (s *stubRoundServicer) SubmitAnswer(
	ctx context.Context,
	playerID uuid.UUID,
	answer string,
	submittedAt time.Time,
) error {
	return s.submitAnswer(ctx, playerID, answer, submittedAt)
}

func (s *stubRoundServicer) SubmitVote(
	ctx context.Context,
	playerID uuid.UUID,
	votedNickname string,
	submittedAt time.Time,
) (service.VotingState, error) {
	return s.submitVote(ctx, playerID, votedNickname, submittedAt)
}

type captureWebsocketer struct {
	Websocketer
	published [][]byte
}

func (c *captureWebsocketer) Publish(_ context.Context, _ uuid.UUID, msg []byte) error {
	c.published = append(c.published, append([]byte(nil), msg...))
	return nil
}

func newTestSubscriber(roundService RoundServicer, websocket Websocketer) *Subscriber {
	return &Subscriber{
		roundService: roundService,
		logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		websocket:    websocket,
	}
}

type startedStateMachine struct {
	gameStateID uuid.UUID
	state       statemachine.State
	ctxErr      error
}

type fakeStateMachineController struct {
	mu     sync.Mutex
	starts []startedStateMachine
}

func (f *fakeStateMachineController) Start(
	ctx context.Context, gameStateID uuid.UUID, state statemachine.State,
) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starts = append(f.starts, startedStateMachine{gameStateID: gameStateID, state: state, ctxErr: ctx.Err()})
}

func (f *fakeStateMachineController) Stop(context.Context, uuid.UUID) {}

func (f *fakeStateMachineController) CancelAll(context.Context) {}

func (f *fakeStateMachineController) Wait(context.Context, time.Duration) bool { return true }

func (f *fakeStateMachineController) snapshotStarts() []startedStateMachine {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]startedStateMachine, len(f.starts))
	copy(out, f.starts)
	return out
}

func newRoundHandlerTestSubscriber(
	t *testing.T, roundService RoundServicer,
) (*Subscriber, *fakeStateMachineController) {
	t.Helper()

	cfg := config.Config{
		Timings: config.Timings{
			// Long enough that started state machines park instead of racing assertions.
			ShowVotingScreenFor: time.Hour,
			ShowRevealScreenFor: time.Hour,
		},
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	sub := NewSubscriber(nil, nil, roundService, logger, nil, cfg, nil, context.Background())

	fake := &fakeStateMachineController{}
	sub.stateMachines = fake
	return sub, fake
}

func TestToggleAnswerIsReadyAllReadyRoutesThroughManager(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allAnswersReady: true,
		gameState:       db.FibbingItVoting,
		gameStateByID:   db.FibbingITQuestion,
		questionState:   service.QuestionState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	err := (&ToggleAnswerIsReady{}).Handle(context.Background(), &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	starts := fake.snapshotStarts()
	require.Len(t, starts, 1, "fast path must start exactly one state machine")
	assert.Equal(t, gameStateID, starts[0].gameStateID)
	assert.IsType(t, &statemachine.VotingState{}, starts[0].state,
		"fast path must start VotingState through sub.StartStateMachine")
}

func TestToggleVotingIsReadyAllReadyRoutesThroughManager(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allVotesReady: true,
		gameStateByID: db.FibbingItVoting,
		votingState:   service.VotingState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	err := (&ToggleVotingIsReady{}).Handle(context.Background(), &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	starts := fake.snapshotStarts()
	require.Len(t, starts, 1, "fast path must start exactly one state machine")
	assert.Equal(t, gameStateID, starts[0].gameStateID)
	assert.IsType(t, &statemachine.RevealState{}, starts[0].state,
		"fast path must start RevealState through sub.StartStateMachine")
}

func TestToggleAnswerIsReadyFastPathSkipsWhenPhaseAdvanced(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allAnswersReady: true,
		gameState:       db.FibbingItVoting,
		gameStateByID:   db.FibbingItVoting,
		questionState:   service.QuestionState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	err := (&ToggleAnswerIsReady{}).Handle(context.Background(), &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	assert.Empty(t, fake.snapshotStarts(),
		"fast path must not start a state machine once the phase moved on")
}

func TestToggleAnswerIsReadyStartsOnDetachedContextWhenSocketCloses(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allAnswersReady: true,
		gameState:       db.FibbingItVoting,
		gameStateByID:   db.FibbingITQuestion,
		questionState:   service.QuestionState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	ctx, cancel := context.WithCancel(context.Background())
	// The socket dies after ToggleAnswerIsReady committed the all-ready write.
	cancel()

	err := (&ToggleAnswerIsReady{}).Handle(ctx, &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	starts := fake.snapshotStarts()
	require.Len(t, starts, 1, "committed readiness write must still start the voting state machine")
	assert.NoError(t, starts[0].ctxErr,
		"state machine must not be started on the dead connection context")
}

func TestToggleVotingIsReadyStartsOnDetachedContextWhenSocketCloses(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allVotesReady: true,
		gameStateByID: db.FibbingItVoting,
		votingState:   service.VotingState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	ctx, cancel := context.WithCancel(context.Background())
	// The socket dies after ToggleVotingIsReady committed the all-ready write.
	cancel()

	err := (&ToggleVotingIsReady{}).Handle(ctx, &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	starts := fake.snapshotStarts()
	require.Len(t, starts, 1, "committed readiness write must still start the reveal state machine")
	assert.NoError(t, starts[0].ctxErr,
		"state machine must not be started on the dead connection context")
}

func TestRestartStateMachineAfterResumeStartsOnDetachedContextWhenSocketCloses(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())

	sub, fake := newRoundHandlerTestSubscriber(t, &stubRoundServicer{})

	ctx, cancel := context.WithCancel(context.Background())
	// The socket dies after ResumeGame committed the resume write.
	cancel()

	err := sub.restartStateMachineAfterResume(
		ctx, gameStateID, "FibbingITQuestion", time.Now().Add(time.Hour),
	)
	require.NoError(t, err)

	starts := fake.snapshotStarts()
	require.Len(t, starts, 1, "committed resume write must still restart the state machine")
	assert.NoError(t, starts[0].ctxErr,
		"state machine must not be restarted on the dead connection context")
}

func TestToggleVotingIsReadyFastPathSkipsWhenPhaseAdvanced(t *testing.T) {
	gameStateID := uuid.Must(uuid.NewV4())
	playerID := uuid.Must(uuid.NewV4())

	roundService := &stubRoundServicer{
		allVotesReady: true,
		gameStateByID: db.FibbingItReveal,
		votingState:   service.VotingState{GameStateID: gameStateID},
	}
	sub, fake := newRoundHandlerTestSubscriber(t, roundService)

	err := (&ToggleVotingIsReady{}).Handle(context.Background(), &Client{playerID: playerID}, sub)
	require.NoError(t, err)

	assert.Empty(t, fake.snapshotStarts(),
		"fast path must not start a state machine once the phase moved on")
}

func TestSubmitAnswerHandlerOffPhaseEmitsDeterministicFeedback(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	roundService := &stubRoundServicer{
		submitAnswer: func(context.Context, uuid.UUID, string, time.Time) error {
			return service.ErrNotInQuestionState
		},
	}
	websocket := &captureWebsocketer{}

	sub := newTestSubscriber(roundService, websocket)
	client := &Client{playerID: playerID}
	handler := &SubmitAnswer{Answer: "Too late"}

	err = handler.Handle(ctx, client, sub)

	require.ErrorIs(t, err, service.ErrNotInQuestionState)

	require.Len(t, websocket.published, 1, "off-phase answer must emit exactly one failure toast")
	var toast Toast
	require.NoError(t, json.Unmarshal(websocket.published[0], &toast))
	assert.Equal(t, "failure", toast.Type)
	assert.Equal(t, "Answers can only be submitted during the question phase.", toast.Message)
}

func TestSubmitAnswerHandlerAcceptedAnswerEmitsSuccessToast(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	roundService := &stubRoundServicer{
		submitAnswer: func(context.Context, uuid.UUID, string, time.Time) error {
			return nil
		},
	}
	websocket := &captureWebsocketer{}

	sub := newTestSubscriber(roundService, websocket)
	client := &Client{playerID: playerID}
	handler := &SubmitAnswer{Answer: "My answer"}

	err = handler.Handle(ctx, client, sub)

	require.NoError(t, err)

	require.Len(t, websocket.published, 1, "accepted answer must emit exactly one success toast")
	var toast Toast
	require.NoError(t, json.Unmarshal(websocket.published[0], &toast))
	assert.Equal(t, "success", toast.Type)
	assert.Equal(t, "Answer Submitted", toast.Message)
}

func TestSubmitAnswerHandlerFeedbackHonoursPlayerLocale(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "de-DE")
	require.NoError(t, err)
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	for _, tc := range []struct {
		name     string
		svcErr   error
		wantType string
		wantMsg  string
	}{
		{
			name:     "off phase",
			svcErr:   service.ErrNotInQuestionState,
			wantType: "failure",
			wantMsg:  "Antworten können nur während der Fragenphase eingereicht werden.",
		},
		{
			name:     "accepted",
			svcErr:   nil,
			wantType: "success",
			wantMsg:  "Antwort eingereicht",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, err := ctxi18n.WithLocale(ctx, "de-DE")
			require.NoError(t, err)
			roundService := &stubRoundServicer{
				submitAnswer: func(context.Context, uuid.UUID, string, time.Time) error {
					return tc.svcErr
				},
			}
			websocket := &captureWebsocketer{}

			sub := newTestSubscriber(roundService, websocket)
			client := &Client{playerID: playerID}
			handler := &SubmitAnswer{Answer: "Meine Antwort"}

			if tc.svcErr != nil {
				err = handler.Handle(ctx, client, sub)
				require.ErrorIs(t, err, tc.svcErr)
			} else {
				require.NoError(t, handler.Handle(ctx, client, sub))
			}

			require.Len(t, websocket.published, 1)
			var toast Toast
			require.NoError(t, json.Unmarshal(websocket.published[0], &toast))
			assert.Equal(t, tc.wantType, toast.Type)
			assert.Equal(t, tc.wantMsg, toast.Message)
		})
	}
}

func TestSubmitVoteHandlerOffPhaseEmitsDeterministicFeedback(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "en-GB")
	require.NoError(t, err)
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	roundService := &stubRoundServicer{
		submitVote: func(context.Context, uuid.UUID, string, time.Time) (service.VotingState, error) {
			return service.VotingState{}, service.ErrNotInVotingState
		},
	}
	websocket := &captureWebsocketer{}

	sub := newTestSubscriber(roundService, websocket)
	client := &Client{playerID: playerID}
	handler := &SubmitVote{VotedPlayerNickname: "Player 2"}

	err = handler.Handle(ctx, client, sub)

	require.ErrorIs(t, err, service.ErrNotInVotingState)

	require.Len(t, websocket.published, 1, "off-phase vote must emit exactly one failure toast")
	var toast Toast
	require.NoError(t, json.Unmarshal(websocket.published[0], &toast))
	assert.Equal(t, "failure", toast.Type)
	assert.Equal(t, "Votes can only be submitted during the voting phase.", toast.Message)
}

func TestSubmitVoteHandlerFeedbackHonoursPlayerLocale(t *testing.T) {
	t.Parallel()

	internal.InitializeLocales()
	ctx, err := ctxi18n.WithLocale(t.Context(), "de-DE")
	require.NoError(t, err)
	playerID := uuid.Must(uuid.FromString("0193a62a-4dff-774c-850a-b1fe78e2a8d1"))

	for _, tc := range []struct {
		name     string
		svcErr   error
		wantType string
		wantMsg  string
	}{
		{
			name:     "off phase",
			svcErr:   service.ErrNotInVotingState,
			wantType: "failure",
			wantMsg:  "Stimmen können nur während der Abstimmungsphase abgegeben werden.",
		},
		{
			name:     "accepted",
			svcErr:   nil,
			wantType: "success",
			wantMsg:  "Stimme abgegeben",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			ctx, err := ctxi18n.WithLocale(ctx, "de-DE")
			require.NoError(t, err)
			roundService := &stubRoundServicer{
				submitVote: func(
					context.Context, uuid.UUID, string, time.Time,
				) (service.VotingState, error) {
					return service.VotingState{}, tc.svcErr
				},
			}
			websocket := &captureWebsocketer{}

			sub := newTestSubscriber(roundService, websocket)
			client := &Client{playerID: playerID}
			handler := &SubmitVote{VotedPlayerNickname: "Spieler 2"}

			if tc.svcErr != nil {
				err = handler.Handle(ctx, client, sub)
				require.ErrorIs(t, err, tc.svcErr)
			} else {
				require.NoError(t, handler.Handle(ctx, client, sub))
			}

			require.Len(t, websocket.published, 1)
			var toast Toast
			require.NoError(t, json.Unmarshal(websocket.published[0], &toast))
			assert.Equal(t, tc.wantType, toast.Type)
			assert.Equal(t, tc.wantMsg, toast.Message)
		})
	}
}
