package http

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"gitlab.com/hmajid2301/banterbus/internal/identity"
	"gitlab.com/hmajid2301/banterbus/internal/quiz"
	"gitlab.com/hmajid2301/banterbus/internal/transport/http/middleware"
)

const (
	maxQuizBody   = 64 << 10
	maxActionBody = 2 << 10
)

// QuizBroadcaster pushes fresh phone views after a host action.
type QuizBroadcaster interface {
	BroadcastQuiz(ctx context.Context, sess *quiz.Session) error
}

// QuizHost serves the presenter JSON API. Sessions belong to the token
// subject that created them.
type QuizHost struct {
	Store     *quiz.Store
	Broadcast QuizBroadcaster
	PublicURL string
	Audience  string
	Logger    *slog.Logger
}

type createSessionRequest struct {
	Quiz quiz.Quiz `json:"quiz"`
	Skin string    `json:"skin"`
}

type createSessionResponse struct {
	ID      string `json:"id"`
	JoinURL string `json:"joinUrl"`
	Digest  string `json:"digest"`
}

type quizErrorBody struct {
	Error quizErrorDetail `json:"error"`
}

type quizErrorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (h *QuizHost) register(group *middleware.Group) {
	group.Handle("POST /api/quiz/sessions", http.HandlerFunc(h.create))
	group.Handle("PUT /api/quiz/sessions/{id}/quiz", http.HandlerFunc(h.replace))
	group.Handle("GET /api/quiz/sessions/{id}", http.HandlerFunc(h.view))
	group.Handle("POST /api/quiz/sessions/{id}/actions", http.HandlerFunc(h.action))
	group.Handle("GET /api/quiz/sessions/{id}/recording", http.HandlerFunc(h.recording))
}

// bearerOnly drops cookies so session-cookie auth and refresh cannot
// authorise host calls; only an Authorization header counts.
func bearerOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.Clone(r.Context())
		r.Header.Del("Cookie")
		w.Header().Set("Cache-Control", "no-store")
		if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
			writeQuizError(w, http.StatusUnauthorized, "unauthorized", "bearer token required")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func writeQuizError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, quizErrorBody{Error: quizErrorDetail{Code: code, Message: message}})
}

func (h *QuizHost) fail(w http.ResponseWriter, r *http.Request, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeQuizError(w, http.StatusRequestEntityTooLarge, "too_large", "request body too large")
	case errors.Is(err, quiz.ErrInvalid):
		writeQuizError(w, http.StatusBadRequest, "invalid", err.Error())
	case errors.Is(err, quiz.ErrNotFound):
		writeQuizError(w, http.StatusNotFound, "not_found", "session not found")
	case errors.Is(err, quiz.ErrConflict), errors.Is(err, quiz.ErrClosed):
		writeQuizError(w, http.StatusConflict, "conflict", err.Error())
	case errors.Is(err, quiz.ErrRateLimited):
		w.Header().Set("Retry-After", "60")
		writeQuizError(w, http.StatusTooManyRequests, "rate_limited", "too many requests")
	case errors.Is(err, quiz.ErrFull):
		writeQuizError(w, http.StatusServiceUnavailable, "full", err.Error())
	default:
		h.Logger.ErrorContext(r.Context(), "quiz host request failed", slog.Any("error", err))
		writeQuizError(w, http.StatusInternalServerError, "internal", "internal error")
	}
}

func owner(r *http.Request) string {
	claims, _ := identity.GetFromContext(r.Context())
	return claims.Subject
}

// decode reads a bounded JSON body with no unknown fields.
func decode(w http.ResponseWriter, r *http.Request, limit int64, v any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.Join(quiz.ErrInvalid, errors.New("content type must be application/json"))
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			return err
		}
		return errors.Join(quiz.ErrInvalid, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return errors.Join(quiz.ErrInvalid, errors.New("trailing data"))
	}
	return nil
}

// session loads the path session and checks the caller owns it.
func (h *QuizHost) session(w http.ResponseWriter, r *http.Request) (*quiz.Session, bool) {
	sess, ok := h.Store.Get(r.PathValue("id"))
	if !ok {
		h.fail(w, r, quiz.ErrNotFound)
		return nil, false
	}
	if sess.Owner == "" || sess.Owner != owner(r) {
		writeQuizError(w, http.StatusForbidden, "forbidden", "not your session")
		return nil, false
	}
	return sess, true
}

func (h *QuizHost) joinURL(sess *quiz.Session) string {
	return strings.TrimRight(h.PublicURL, "/") + "/join/" + sess.Token
}

func (h *QuizHost) create(w http.ResponseWriter, r *http.Request) {
	sub := owner(r)
	if sub == "" {
		writeQuizError(w, http.StatusForbidden, "forbidden", "token has no subject")
		return
	}
	if !h.Store.CreateLimit.Allow(sub, time.Now()) {
		h.fail(w, r, quiz.ErrRateLimited)
		return
	}
	var req createSessionRequest
	if err := decode(w, r, maxQuizBody, &req); err != nil {
		h.fail(w, r, err)
		return
	}
	sess, err := h.Store.Create(sub, req.Quiz, req.Skin, time.Now())
	if err != nil {
		h.fail(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, createSessionResponse{
		ID: sess.ID, JoinURL: h.joinURL(sess), Digest: sess.Game.Digest(),
	})
}

func (h *QuizHost) replace(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	var q quiz.Quiz
	if err := decode(w, r, maxQuizBody, &q); err != nil {
		h.fail(w, r, err)
		return
	}
	if err := quiz.Validate(q); err != nil {
		h.fail(w, r, err)
		return
	}
	sess.Mu.Lock()
	digest := quiz.Digest(q)
	switch {
	case digest == sess.Game.Digest():
	case len(sess.Game.Players()) > 0 || sess.Game.HostView(time.Now()).Phase != quiz.PhaseWaiting:
		sess.Mu.Unlock()
		h.fail(w, r, errors.Join(quiz.ErrConflict, errors.New("quiz changed after players joined; restart required")))
		return
	default:
		sess.Game = quiz.NewGame(q, sess.Game.Skin())
	}
	sess.Mu.Unlock()
	writeJSON(w, http.StatusOK, createSessionResponse{ID: sess.ID, JoinURL: h.joinURL(sess), Digest: digest})
}

func (h *QuizHost) hostView(sess *quiz.Session) quiz.HostView {
	sess.Mu.Lock()
	v := sess.Game.HostView(time.Now())
	sess.Mu.Unlock()
	v.SessionID = sess.ID
	v.JoinURL = h.joinURL(sess)
	return v
}

func (h *QuizHost) view(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, h.hostView(sess))
}

func (h *QuizHost) action(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	if !h.Store.ActionLimit.Allow(sess.ID, time.Now()) {
		h.fail(w, r, quiz.ErrRateLimited)
		return
	}
	var a quiz.HostAction
	if err := decode(w, r, maxActionBody, &a); err != nil {
		h.fail(w, r, err)
		return
	}
	sess.Mu.Lock()
	err := sess.Game.Apply(a, time.Now())
	sess.Mu.Unlock()
	if err != nil {
		h.fail(w, r, err)
		return
	}
	if err := h.Broadcast.BroadcastQuiz(context.WithoutCancel(r.Context()), sess); err != nil {
		h.Logger.WarnContext(r.Context(), "failed to broadcast quiz state", slog.Any("error", err))
	}
	writeJSON(w, http.StatusOK, h.hostView(sess))
}

func (h *QuizHost) recording(w http.ResponseWriter, r *http.Request) {
	sess, ok := h.session(w, r)
	if !ok {
		return
	}
	sess.Mu.Lock()
	finished := sess.Game.Finished()
	rec, ok := sess.Game.Recording()
	sess.Mu.Unlock()
	switch {
	case !finished:
		h.fail(w, r, errors.Join(quiz.ErrConflict, errors.New("winner not shown yet")))
	case !ok:
		writeQuizError(w, http.StatusNotFound, "no_players", "no players to record")
	default:
		writeJSON(w, http.StatusOK, rec)
	}
}
