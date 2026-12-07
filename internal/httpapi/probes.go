package httpapi

import (
	"net/http"

	"github.com/fiandev/wago/internal/app"
)

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte("OK"))
}

func handleReadyz(a *app.App) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		dbOK := a.DB != nil && a.DB.Ping(r.Context()) == nil
		dbStatus := "fail"
		code := http.StatusServiceUnavailable
		if dbOK {
			dbStatus = "ok"
			code = http.StatusOK
		}

		sessionsKnown := 0
		if dbOK {
			if list, err := a.DB.ListSessions(r.Context()); err == nil {
				sessionsKnown = len(list)
			}
		}

		snap := a.Sessions.Snapshot()
		sessionStates := make([]map[string]any, 0, len(snap))
		sessionsLive := 0
		for _, rt := range snap {
			alive := rt.SocketAlive()
			if alive {
				sessionsLive++
			}
			sessionStates = append(sessionStates, map[string]any{
				"id":           rt.ID,
				"status":       string(rt.GetStatus()),
				"socket_alive": alive,
			})
		}

		writeJSON(w, code, map[string]any{
			"db":             dbStatus,
			"sessions_known": sessionsKnown,
			"sessions_live":  sessionsLive,
			"sessions":       sessionStates,
		})
	}
}
