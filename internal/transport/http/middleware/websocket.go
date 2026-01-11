package middleware

import (
	"log/slog"
	"net/http"
	"time"

	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

func (m *Middleware) WebSocketSecurity(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ctx := r.Context()

		origin := r.Header.Get("Origin")
		if origin != "" && !isAllowedOrigin(origin) {
			duration := time.Since(start).Seconds()
			m.Logger.WarnContext(ctx, "WebSocket connection rejected: invalid origin",
				slog.String("origin", origin),
				slog.String("remote_addr", r.RemoteAddr))

			telemetry.RecordHTTPRequest(ctx, "/ws", "GET", 403, duration)
			telemetry.RecordOperationDuration(ctx, "websocket_upgrade", duration, false)
			telemetry.RecordOperationsTotal(ctx, "websocket_upgrade", false)

			http.Error(w, "Forbidden: Invalid origin", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func isAllowedOrigin(origin string) bool {
	allowedOrigins := []string{
		"https://banterbus.games",
		"https://www.banterbus.games",
		"https://banterbus.hmajid.dev",
		"https://www.banterbus.hmajid.dev",
		"http://localhost:3000",
		"http://localhost:8080",
		"http://localhost:8081",
		"http://localhost:7331",
		"http://127.0.0.1:7331",
		"http://127.0.0.1:8080",
		"http://127.0.0.1:8081",
		"http://127.0.0.1:3000",
	}

	for _, allowed := range allowedOrigins {
		if origin == allowed {
			return true
		}
	}

	return false
}
