package websockets

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/quiz"
	"gitlab.com/hmajid2301/banterbus/internal/views/sections"
)

// quizBroadcastDelay coalesces lobby updates while many phones join at once.
const quizBroadcastDelay = time.Second

type quizRuntime struct {
	store   *quiz.Store
	mu      sync.Mutex
	pending map[string]bool
}

// EnableQuiz turns on quiz mode. Without it quiz messages are rejected and
// fibber behaviour is unchanged.
func (s *Subscriber) EnableQuiz(store *quiz.Store) {
	s.quiz = &quizRuntime{store: store, pending: map[string]bool{}}
}

func (s *Subscriber) persistQuiz(ctx context.Context, sess *quiz.Session) {
	if err := s.quiz.store.Persist(ctx, sess); err != nil {
		s.logger.WarnContext(ctx, "failed to persist quiz session", slog.Any("error", err))
	}
}

func (s *Subscriber) quizSession(playerID uuid.UUID) (*quiz.Session, bool) {
	if s.quiz == nil || playerID == uuid.Nil {
		return nil, false
	}
	return s.quiz.store.ByPlayer(playerID)
}

type QuizJoin struct {
	JoinToken      string `json:"join_token"`
	PlayerNickname string `json:"player_nickname"`
}

func (j *QuizJoin) Validate() error {
	if !quiz.IsToken(j.JoinToken) {
		return errors.New("join link is invalid")
	}
	if j.PlayerNickname == "" || len(j.PlayerNickname) > 200 {
		return errors.New("player_nickname is required and must be <= 24 characters")
	}
	return nil
}

func (j *QuizJoin) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	if sub.quiz == nil {
		return sub.quizError(ctx, client.playerID, quiz.ErrNotFound)
	}
	store := sub.quiz.store
	now := time.Now()
	sess, err := store.Lookup(j.JoinToken, client.remoteIP, now)
	if err != nil {
		return sub.quizError(ctx, client.playerID, err)
	}
	if !store.JoinLimit.Allow(sess.ID, now) {
		return sub.quizError(ctx, client.playerID, quiz.ErrRateLimited)
	}

	err = store.Join(sess, client.playerID, j.PlayerNickname)
	if errors.Is(err, quiz.ErrClosed) {
		// INFO: a finished quiz looks the same as an unknown link.
		err = quiz.ErrNotFound
	}
	if err != nil {
		return sub.quizError(ctx, client.playerID, err)
	}
	sub.persistQuiz(ctx, sess)

	if err := sub.sendQuizView(ctx, sess, client.playerID); err != nil {
		return err
	}
	sub.scheduleQuizBroadcast(ctx, sess)
	return nil
}

type QuizAnswer struct {
	QuestionID string `json:"question_id"`
	Choice     string `json:"choice"`
}

func (a *QuizAnswer) Validate() error {
	if a.QuestionID == "" || len(a.QuestionID) > 64 {
		return errors.New("question_id is required")
	}
	switch quiz.Choice(a.Choice) {
	case quiz.ChoiceA, quiz.ChoiceB, quiz.ChoiceC, quiz.ChoiceD:
		return nil
	default:
		return errors.New("answer is required")
	}
}

func (a *QuizAnswer) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	sess, ok := sub.quizSession(client.playerID)
	if !ok {
		return sub.quizError(ctx, client.playerID, quiz.ErrNotFound)
	}
	now := time.Now()
	if !sub.quiz.store.AnswerLimit.Allow(client.playerID.String(), now) {
		return sub.quizError(ctx, client.playerID, quiz.ErrRateLimited)
	}

	sess.Mu.Lock()
	_, err := sess.Game.Answer(client.playerID, a.QuestionID, quiz.Choice(a.Choice), now)
	sess.Mu.Unlock()
	if err != nil {
		// Re-send the authoritative view so a stale screen corrects itself.
		return errors.Join(sub.quizError(ctx, client.playerID, err), sub.sendQuizView(ctx, sess, client.playerID))
	}
	sub.persistQuiz(ctx, sess)
	return sub.sendQuizView(ctx, sess, client.playerID)
}

func quizErrorMessage(err error) string {
	switch {
	case errors.Is(err, quiz.ErrRateLimited):
		return "Too many attempts. Wait a minute and try again."
	case errors.Is(err, quiz.ErrFull):
		return "This quiz is full."
	case errors.Is(err, quiz.ErrConflict):
		return "Your answer is already locked."
	case errors.Is(err, quiz.ErrInvalid):
		return "Nicknames need 1 to 24 characters."
	case errors.Is(err, quiz.ErrClosed):
		return "This question is closed."
	default:
		return "This quiz is not available."
	}
}

// quizError shows a toast. Player mistakes are not server errors, so only a
// failed publish is returned.
func (s *Subscriber) quizError(ctx context.Context, playerID uuid.UUID, err error) error {
	return s.updateClientAboutErr(ctx, playerID, quizErrorMessage(err))
}

func renderQuiz(ctx context.Context, view quiz.AudienceView, skin string) ([]byte, error) {
	var buf bytes.Buffer
	if err := sections.Quiz(view, skin).Render(ctx, &buf); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (s *Subscriber) sendQuizView(ctx context.Context, sess *quiz.Session, playerID uuid.UUID) error {
	err := s.quiz.store.WithPlayerSession(playerID, func(current *quiz.Session) error {
		if current != sess {
			return nil
		}
		sess.Mu.Lock()
		view := sess.Game.AudienceView(playerID, time.Now())
		skin := sess.Game.Skin()
		sess.Mu.Unlock()

		ctx, cancel := context.WithTimeout(ctx, disconnectCleanupTimeout)
		defer cancel()
		msg, err := renderQuiz(ctx, view, skin)
		if err != nil {
			return err
		}
		return s.websocket.Publish(ctx, playerID, msg)
	})
	if errors.Is(err, quiz.ErrNotFound) {
		return nil
	}
	return err
}

// BroadcastQuiz sends every player in the session their own view.
func (s *Subscriber) BroadcastQuiz(ctx context.Context, sess *quiz.Session) error {
	ctx, cancel := context.WithTimeout(ctx, disconnectCleanupTimeout)
	defer cancel()
	sess.Mu.Lock()
	ids := sess.Game.Players()
	sess.Mu.Unlock()

	var errs error
	for _, id := range ids {
		if err := s.sendQuizView(ctx, sess, id); err != nil {
			errs = errors.Join(errs, fmt.Errorf("player %s: %w", id, err))
		}
	}
	return errs
}

func (s *Subscriber) scheduleQuizBroadcast(ctx context.Context, sess *quiz.Session) {
	q := s.quiz
	q.mu.Lock()
	if q.pending[sess.ID] {
		q.mu.Unlock()
		return
	}
	q.pending[sess.ID] = true
	q.mu.Unlock()

	ctx = context.WithoutCancel(ctx)
	time.AfterFunc(quizBroadcastDelay, func() {
		q.mu.Lock()
		delete(q.pending, sess.ID)
		q.mu.Unlock()

		ctx, cancel := context.WithTimeout(ctx, disconnectCleanupTimeout)
		defer cancel()
		if err := s.BroadcastQuiz(ctx, sess); err != nil {
			s.logger.WarnContext(ctx, "failed to broadcast quiz lobby", slog.Any("error", err))
		}
	})
}

// quizConnect marks a returning quiz player connected and resends their view.
func (s *Subscriber) quizConnect(ctx context.Context, playerID uuid.UUID) {
	sess, ok := s.quizSession(playerID)
	if !ok {
		return
	}
	sess.Mu.Lock()
	sess.Game.SetConnected(playerID, true)
	sess.Mu.Unlock()
	if err := s.sendQuizView(ctx, sess, playerID); err != nil {
		s.logger.WarnContext(ctx, "failed to resend quiz view", slog.Any("error", err))
	}
}

// quizDisconnect marks a quiz player disconnected without removing them. It
// reports whether the player belonged to a quiz (so fibber cleanup is skipped).
func (s *Subscriber) quizDisconnect(playerID uuid.UUID) bool {
	sess, ok := s.quizSession(playerID)
	if !ok {
		return false
	}
	sess.Mu.Lock()
	sess.Game.SetConnected(playerID, false)
	sess.Mu.Unlock()
	return true
}
