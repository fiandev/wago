package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// AutoReconnectRequest is the body for PUT /reconnect.
type AutoReconnectRequest struct {
	Enabled bool `json:"enabled"`
}

// HistorySyncRequest is the body for PUT /history-sync.
type HistorySyncRequest struct {
	Skip bool `json:"skip"`
}

// HistorySyncResponse is the response of GET/PUT /history-sync.
type HistorySyncResponse struct {
	SkipHistorySync bool `json:"skip_history_sync"`
}

// PauseStateResponse is the response of POST /pause and POST /resume.
type PauseStateResponse struct {
	Paused bool `json:"paused"`
}

// AppStateResyncRequest is the body for POST /appstate/resync.
type AppStateResyncRequest struct {
	Collections []string `json:"collections"`
	Mode        *string  `json:"mode,omitempty"`
}

// SpamReportRequest is the body for POST /spam/report (deferred).
type SpamReportRequest struct {
	FromJID          *string `json:"from_jid,omitempty"`
	GroupJID         *string `json:"group_jid,omitempty"`
	GroupSubject     *string `json:"group_subject,omitempty"`
	MediaType        *string `json:"media_type,omitempty"`
	MessageID        string  `json:"message_id"`
	MessageTimestamp int64   `json:"message_timestamp" minimum:"0"`
	ParticipantJID   *string `json:"participant_jid,omitempty"`
	SpamFlow         *string `json:"spam_flow,omitempty"`
}

// SpamReportResponse is the response of POST /spam/report (deferred).
type SpamReportResponse struct {
	ReportID *string `json:"report_id,omitempty"`
	Success  bool    `json:"success"`
}

// TcTokenIssueRequest is the body for POST /tctoken/issue (deferred).
type TcTokenIssueRequest struct {
	JIDs []string `json:"jids"`
}

// TcTokenItem represents one issued privacy token (deferred).
type TcTokenItem struct {
	JID       string `json:"jid"`
	Timestamp int64  `json:"timestamp"`
}

// TcTokenIssueResponse is the response of POST /tctoken/issue (deferred).
type TcTokenIssueResponse struct {
	Tokens []TcTokenItem `json:"tokens"`
}

// TcTokenGetResponse is the response of GET /tctoken/{jid} (deferred).
type TcTokenGetResponse struct {
	Found           bool   `json:"found"`
	JID             string `json:"jid"`
	SenderTimestamp *int64 `json:"sender_timestamp,omitempty"`
	TokenTimestamp  *int64 `json:"token_timestamp,omitempty"`
}

// TcTokenPruneResponse is the response of DELETE /tctoken/expired (deferred).
type TcTokenPruneResponse struct {
	PrunedCount uint32 `json:"pruned_count" minimum:"0"`
}

// TcTokenListResponse is the response of GET /tctoken/list (deferred).
type TcTokenListResponse struct {
	JIDs []string `json:"jids"`
}

// registerOperationsRoutes registers the operations routes.
func registerOperationsRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}"
	tags := []string{"operations"}

	huma.Register(api, huma.Operation{
		OperationID: "get_auto_reconnect", Method: http.MethodGet, Path: base + "/reconnect",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body model.AutoReconnectStatus }, error) {
		st, err := a.GetAutoReconnect(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.AutoReconnectStatus }{st}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_auto_reconnect", Method: http.MethodPut, Path: base + "/reconnect",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      AutoReconnectRequest
	}) (*struct{ Body model.AutoReconnectStatus }, error) {
		st, err := a.SetAutoReconnect(ctx, in.SessionID, in.Body.Enabled)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.AutoReconnectStatus }{st}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_history_sync", Method: http.MethodGet, Path: base + "/history-sync",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body HistorySyncResponse }, error) {
		skip, err := a.GetHistorySync(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body HistorySyncResponse }{HistorySyncResponse{SkipHistorySync: skip}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_history_sync", Method: http.MethodPut, Path: base + "/history-sync",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      HistorySyncRequest
	}) (*struct{ Body HistorySyncResponse }, error) {
		skip, err := a.SetHistorySync(ctx, in.SessionID, in.Body.Skip)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body HistorySyncResponse }{HistorySyncResponse{SkipHistorySync: skip}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "pause_session", Method: http.MethodPost, Path: base + "/pause",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body PauseStateResponse }, error) {
		paused, err := a.PauseSession(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body PauseStateResponse }{PauseStateResponse{Paused: paused}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "resume_session", Method: http.MethodPost, Path: base + "/resume",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body PauseStateResponse }, error) {
		paused, err := a.ResumeSession(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body PauseStateResponse }{PauseStateResponse{Paused: paused}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "appstate_resync", Method: http.MethodPost, Path: base + "/appstate/resync",
		Tags: tags, Security: sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      AppStateResyncRequest
	}) (*struct{ Body model.AppStateResyncReport }, error) {
		report, err := a.ResyncAppState(ctx, in.SessionID, in.Body.Collections, in.Body.Mode)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body model.AppStateResyncReport }{report}, nil
	})

	const spamWhy = "deferred in Go v1; whatsmeow has no public spam report API (PLAN.md section 16)"
	const tcWhy = "deferred in Go v1; whatsmeow keeps privacy token issuance unexported (PLAN.md section 16)"

	type spamIn struct {
		SessionID string `path:"session_id"`
		Body      SpamReportRequest
	}
	type tcIssueIn struct {
		SessionID string `path:"session_id"`
		Body      TcTokenIssueRequest
	}
	type tcGetIn struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}

	registerDeferred[spamIn, struct{ Body SpamReportResponse }](api, a, http.MethodPost, base+"/spam/report", "spam_report", "operations", "spam report", spamWhy, func(i *spamIn) string { return i.SessionID })
	registerDeferred[tcIssueIn, struct{ Body TcTokenIssueResponse }](api, a, http.MethodPost, base+"/tctoken/issue", "tctoken_issue", "operations", "tctoken", tcWhy, func(i *tcIssueIn) string { return i.SessionID })
	registerDeferred[sessOnly, struct{ Body TcTokenListResponse }](api, a, http.MethodGet, base+"/tctoken/list", "tctoken_list", "operations", "tctoken", tcWhy, func(i *sessOnly) string { return i.SessionID })
	registerDeferred[sessOnly, struct{ Body TcTokenPruneResponse }](api, a, http.MethodDelete, base+"/tctoken/expired", "tctoken_prune", "operations", "tctoken", tcWhy, func(i *sessOnly) string { return i.SessionID })
	registerDeferred[tcGetIn, struct{ Body TcTokenGetResponse }](api, a, http.MethodGet, base+"/tctoken/{jid}", "tctoken_get", "operations", "tctoken", tcWhy, func(i *tcGetIn) string { return i.SessionID })
}
