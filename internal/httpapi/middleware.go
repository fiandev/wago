package httpapi

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/httprate"
	"github.com/golang-jwt/jwt/v5"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/config"
	"github.com/fiandev/wago/internal/store"
)

type ctxKey string

const tokenScopeCtxKey ctxKey = "token_scope"

func tokenScopeFromContext(ctx context.Context) *store.TokenStatus {
	st, _ := ctx.Value(tokenScopeCtxKey).(*store.TokenStatus)
	return st
}

func authMiddleware(a *app.App) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isAuthExempt(r.URL.Path) {
				next.ServeHTTP(w, r)
				return
			}

			token := extractBearerOrCookie(r)
			if token == "" {
				writeError(w, http.StatusUnauthorized, "Missing or invalid Authorization header. Use: Bearer <token>")
				return
			}

			if a.Auth.IsSuperadminToken(token) {
				next.ServeHTTP(w, r)
				return
			}

			claims, err := a.Auth.ValidateToken(token)
			if err != nil {
				msg := "Token validation failed"
				switch {
				case errors.Is(err, jwt.ErrTokenExpired):
					msg = "Token has expired"
				case errors.Is(err, jwt.ErrTokenMalformed):
					msg = "Invalid token format"
				case errors.Is(err, jwt.ErrTokenSignatureInvalid):
					msg = "Invalid token signature"
				}
				writeError(w, http.StatusUnauthorized, msg)
				return
			}

			if claims.Role != "superadmin" {
				writeError(w, http.StatusForbidden, "Superadmin role required")
				return
			}

			if claims.ID != "" {
				status, err := a.DB.GetTokenStatus(r.Context(), claims.ID)
				if err != nil {
					writeError(w, http.StatusUnauthorized, "Token status lookup failed")
					return
				}
				if status == nil {
					writeError(w, http.StatusForbidden, "Token is no longer valid")
					return
				}
				if status.Revoked {
					writeError(w, http.StatusForbidden, "Token has been revoked")
					return
				}

				allowed := false
				if sid, ok := sessionIDFromPath(r.URL.Path); ok {
					allowed = status.Covers(sid)
				} else {
					allowed = scopedCollectionAccess(r.Method, r.URL.Path, status)
				}
				if !allowed {
					writeError(w, http.StatusForbidden, "Token is not authorized for this session")
					return
				}

				ctx := context.WithValue(r.Context(), tokenScopeCtxKey, status)
				r = r.WithContext(ctx)
			}

			next.ServeHTTP(w, r)
		})
	}
}

func sessionIDFromPath(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "/api/v1/sessions/")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(rest, "/")
	if id == "" {
		return "", false
	}
	switch id {
	case "purge", "disconnect-all", "reconnect-all", "search":
		return "", false
	}
	return id, true
}

func scopedCollectionAccess(method, path string, status *store.TokenStatus) bool {
	if path != "/api/v1/sessions" && path != "/api/v1/sessions/" {
		return false
	}
	switch method {
	case http.MethodGet:
		return true
	case http.MethodPost:
		return len(status.SessionPrefixes) > 0
	default:
		return false
	}
}

func isAuthExempt(path string) bool {
	switch path {
	case "/health", "/livez", "/readyz", "/metrics":
		return true
	case "/", "/login", "/logout", "/data", "/assets/console.css", "/assets/playground.js", "/assets/logo.png":
		return true
	case "/swagger-ui", "/openapi.json":
		return true
	}
	if strings.HasPrefix(path, "/api-docs/") || strings.HasPrefix(path, "/swagger-ui/") {
		return true
	}
	if strings.HasSuffix(path, "/cloud/webhook") || strings.HasSuffix(path, "/cloud/flow-endpoint/exchange") {
		return true
	}
	if strings.HasPrefix(path, "/drawer/") || strings.HasPrefix(path, "/qr-svg/") || strings.HasPrefix(path, "/s/") {
		return true
	}
	if strings.HasPrefix(path, "/sessions") && !strings.HasPrefix(path, "/api/") {
		return true
	}
	return false
}

func extractBearerOrCookie(r *http.Request) string {
	if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		return strings.TrimPrefix(h, "Bearer ")
	}
	if c, err := r.Cookie("wago_console"); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

func requestLogger(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			ww := chimw.NewWrapResponseWriter(w, r.ProtoMajor)
			next.ServeHTTP(ww, r)
			if logger != nil {
				logger.Debug("http request",
					"method", r.Method,
					"path", r.URL.Path,
					"status", ww.Status(),
					"duration_ms", time.Since(start).Milliseconds(),
					"request_id", chimw.GetReqID(r.Context()),
				)
			}
		})
	}
}

func rateLimitMiddleware(cfg *config.Config) func(http.Handler) http.Handler {
	limit := cfg.RateLimitBurst
	if limit <= 0 {
		limit = cfg.RateLimitPerSecond
	}
	if limit <= 0 {
		limit = 60
	}
	return httprate.LimitBy(
		limit,
		time.Second,
		httprate.KeyByIP,
		httprate.WithLimitHandler(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusTooManyRequests, "Rate limited")
		}),
	)
}
