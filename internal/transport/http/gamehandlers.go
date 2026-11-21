package http

import (
	"log/slog"
	"net/http"
	"time"

	"gitlab.com/hmajid2301/banterbus/internal/quiz"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
	"gitlab.com/hmajid2301/banterbus/internal/views"
	"gitlab.com/hmajid2301/banterbus/internal/views/pages"

	"github.com/a-h/templ"
)

const playerIDCookieName = "player_id"

// TODO: Simplified handler struct?
func (s *Server) indexHandler(w http.ResponseWriter, r *http.Request) {
	languages, err := views.ListLanguages()
	if err != nil {
		s.Logger.ErrorContext(r.Context(), "failed to list supported languages", slog.Any("error", err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	templ.Handler(pages.Index(languages, s.Config.Environment)).ServeHTTP(w, r)
}

func (s *Server) joinHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	roomCode := r.PathValue("room_code")

	languages, err := views.ListLanguages()
	if err != nil {
		s.Logger.ErrorContext(ctx, "failed to list supported languages", slog.Any("error", err))
		http.Error(w, "internal server error", http.StatusInternalServerError)
		return
	}

	// INFO: quiz join tokens are lowercase and never collide with uppercase room
	// codes. Only the shape is checked here; validity is checked on join.
	if quiz.IsToken(roomCode) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		templ.Handler(pages.Quiz(languages, s.Config.Environment, roomCode)).ServeHTTP(w, r)
		return
	}

	templ.Handler(pages.Join(languages, s.Config.Environment, roomCode)).ServeHTTP(w, r)
}

func (s *Server) playAgainHandler(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     playerIDCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteStrictMode,
		MaxAge:   -1,
	})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *Server) subscribeHandler(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	start := time.Now()

	err := s.Websocket.Subscribe(r, w)

	duration := time.Since(start).Seconds()
	statusCode := 200
	if err != nil {
		statusCode = 500
		s.Logger.ErrorContext(ctx, "subscribe failed", slog.Any("error", err))
	}

	telemetry.RecordHTTPRequest(ctx, "/ws", "GET", statusCode, duration)

	success := err == nil
	telemetry.RecordOperationDuration(ctx, "websocket_upgrade", duration, success)
	telemetry.RecordOperationsTotal(ctx, "websocket_upgrade", success)
}
