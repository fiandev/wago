package httpapi

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// DevicePropsRequest matches the OpenAPI DevicePropsRequest schema.
type DevicePropsRequest struct {
	OS       *string `json:"os,omitempty"`
	Platform *string `json:"platform,omitempty"`
	Version  *string `json:"version,omitempty"`
}

// WebhookRequest matches the OpenAPI WebhookRequest schema.
type WebhookRequest struct {
	URL    string               `json:"url"`
	Events []model.WebhookEvent `json:"events,omitempty"`
	Secret *string              `json:"secret,omitempty"`
}

// CreateSessionRequest matches the OpenAPI CreateSessionRequest schema.
type CreateSessionRequest struct {
	ID      *string             `json:"id,omitempty"`
	Name    *string             `json:"name,omitempty"`
	Reuse   *bool               `json:"reuse,omitempty"`
	Webhook *WebhookRequest     `json:"webhook,omitempty"`
	Device  *DevicePropsRequest `json:"device,omitempty"`
}

// CreateSessionResponse matches the OpenAPI CreateSessionResponse schema.
type CreateSessionResponse struct {
	Session model.SessionInfo `json:"session"`
}

// SessionListResponse matches the OpenAPI SessionListResponse schema.
type SessionListResponse struct {
	Sessions []model.SessionInfo `json:"sessions"`
	Total    int                 `json:"total"`
}

// ConnectRequest matches the OpenAPI ConnectRequest schema.
type ConnectRequest struct {
	Device *DevicePropsRequest `json:"device,omitempty"`
}

// PairCodeRequest matches the OpenAPI PairCodeRequest schema.
type PairCodeRequest struct {
	PhoneNumber          string              `json:"phone_number"`
	ShowPushNotification bool                `json:"show_push_notification,omitempty"`
	Device               *DevicePropsRequest `json:"device,omitempty"`
}

// PairCodeResponse matches the OpenAPI PairCodeResponse schema.
type PairCodeResponse struct {
	Code           string `json:"code"`
	TimeoutSeconds uint64 `json:"timeout_seconds"`
}

// QrCodeResponse matches the OpenAPI QrCodeResponse schema.
type QrCodeResponse struct {
	QRCodes        []string            `json:"qr_codes"`
	TimeoutSeconds uint64              `json:"timeout_seconds"`
	Status         model.SessionStatus `json:"status"`
}

// WebhookHealth matches the OpenAPI WebhookHealth schema.
type WebhookHealth struct {
	ID                    string  `json:"id"`
	URL                   string  `json:"url"`
	Enabled               bool    `json:"enabled"`
	ReceivesMessages      bool    `json:"receives_messages"`
	CircuitOpen           bool    `json:"circuit_open"`
	ConsecutiveFailures   uint32  `json:"consecutive_failures"`
	RetryInSeconds        *uint64 `json:"retry_in_seconds"`
	LastError             *string `json:"last_error"`
	SkippedWhileSuspended uint64  `json:"skipped_while_suspended"`
}

// SessionDiagnostics matches the OpenAPI SessionDiagnostics schema.
type SessionDiagnostics struct {
	LastDataReceivedAt              *int64                `json:"last_data_received_at"`
	ClientFramesReceived            *uint64               `json:"client_frames_received"`
	ClientMessagesReceived          *uint64               `json:"client_messages_received"`
	ClientMessagesSuppressedDup     *uint64               `json:"client_messages_suppressed_duplicate"`
	ClientEventsDropped             *uint64               `json:"client_events_dropped"`
	ClientReconnects                *uint64               `json:"client_reconnects"`
	ClientReconnectErrors           *uint32               `json:"client_reconnect_errors"`
	MessagesForwarded               uint64                `json:"messages_forwarded"`
	LastMessageForwardedAt          *int64                `json:"last_message_forwarded_at"`
	Webhooks                        []WebhookHealth       `json:"webhooks"`
	NewChats                        app.NewChatCountsData `json:"new_chats"`
}

// SessionStatusResponse matches the OpenAPI SessionStatusResponse schema.
type SessionStatusResponse struct {
	Status       model.SessionStatus `json:"status"`
	IsLoggedIn   bool                `json:"is_logged_in"`
	SocketAlive  bool                `json:"socket_alive"`
	Paused       bool                `json:"paused"`
	PhoneNumber  *string             `json:"phone_number"`
	PushName     *string             `json:"push_name"`
	Pair         model.PairStatus    `json:"pair"`
	Reachability *string             `json:"reachability"`
	Diagnostics  SessionDiagnostics  `json:"diagnostics"`
}

// NewChatLimitInput matches the OpenAPI NewChatLimit schema.
type NewChatLimitInput struct {
	MaxNewChats int64  `json:"max_new_chats"`
	WindowHours *int64 `json:"window_hours,omitempty"`
}

// NewChatLimit matches the OpenAPI NewChatLimit response schema.
type NewChatLimit struct {
	MaxNewChats int64 `json:"max_new_chats"`
	WindowHours int64 `json:"window_hours"`
}

// NewChatIncident matches the OpenAPI NewChatIncident schema.
type NewChatIncident struct {
	OccurredAt int64                 `json:"occurred_at"`
	Reason     string                `json:"reason"`
	NewChats   app.NewChatCountsData `json:"new_chats"`
}

// NewChatLimitResponse matches the OpenAPI NewChatLimitResponse schema.
type NewChatLimitResponse struct {
	Limit             *NewChatLimit         `json:"limit"`
	NewChats          app.NewChatCountsData `json:"new_chats"`
	Remaining         *int64                `json:"remaining"`
	RetryAfterSeconds *int64                `json:"retry_after_seconds"`
	Incidents         []NewChatIncident     `json:"incidents"`
}

// ChatExistsResponse matches the OpenAPI ChatExistsResponse schema.
type ChatExistsResponse struct {
	JID              string `json:"jid"`
	Exists           bool   `json:"exists"`
	CountsAsNewChat  bool   `json:"counts_as_new_chat"`
}

// PasskeyStateResponse matches the OpenAPI PasskeyStateResponse schema.
type PasskeyStateResponse struct {
	Status             string  `json:"status"`
	Code               *string `json:"code"`
	Continuation       *bool   `json:"continuation"`
	Error              *string `json:"error"`
	RequestOptionsJSON *string `json:"request_options_json"`
	RPID               *string `json:"rp_id"`
	SkipHandoffUX      *bool   `json:"skip_handoff_ux"`
}

// PasskeyAssertionResponse matches the OpenAPI PasskeyAssertionResponse schema.
type PasskeyAssertionResponse struct {
	AuthenticatorData string  `json:"authenticatorData"`
	ClientDataJSON    string  `json:"clientDataJSON"`
	Signature         string  `json:"signature"`
	UserHandle        *string `json:"userHandle,omitempty"`
}

// PasskeyAssertionRequest matches the OpenAPI PasskeyAssertionRequest schema.
type PasskeyAssertionRequest struct {
	ID       string                   `json:"id"`
	RawID    string                   `json:"rawId"`
	Type     string                   `json:"type"`
	Response PasskeyAssertionResponse `json:"response"`
}

type importSessionForm struct {
	File huma.FormFile `form:"file" required:"true"`
}

func toModelDeviceProps(d *DevicePropsRequest) *model.DeviceProps {
	if d == nil {
		return nil
	}
	var out model.DeviceProps
	if d.OS != nil {
		out.OS = *d.OS
	}
	if d.Platform != nil {
		out.Platform = *d.Platform
	}
	if d.Version != nil {
		out.Version = *d.Version
	}
	return &out
}

func registerSessionRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	// 1. POST /api/v1/sessions
	huma.Register(api, huma.Operation{
		OperationID: "create_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		Body CreateSessionRequest
	}) (*struct {
		Body CreateSessionResponse
	}, error) {
		if scope := tokenScopeFromContext(ctx); scope != nil {
			if input.Body.ID == nil || !scope.Covers(*input.Body.ID) {
				return nil, MapError(a.Logger, &APIError{
					Success: false,
					Detail: ErrorDetail{
						Code:    http.StatusForbidden,
						Message: "a scoped token can only create a session whose id starts with one of its prefixes; pass that id explicitly",
					},
				})
			}
		}

		var wh *model.WebhookConfig
		if input.Body.Webhook != nil {
			evs := input.Body.Webhook.Events
			if len(evs) == 0 {
				evs = []model.WebhookEvent{model.EventAll}
			}
			wh = &model.WebhookConfig{
				URL:     input.Body.Webhook.URL,
				Events:  evs,
				Secret:  input.Body.Webhook.Secret,
				Enabled: true,
			}
		}
		reuse := input.Body.Reuse != nil && *input.Body.Reuse

		sess, err := a.CreateSession(ctx, app.CreateSessionInput{
			ID:      input.Body.ID,
			Name:    input.Body.Name,
			Reuse:   reuse,
			Webhook: wh,
			Device:  toModelDeviceProps(input.Body.Device),
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body CreateSessionResponse
		}{Body: CreateSessionResponse{Session: sess}}, nil
	})

	// 2. GET /api/v1/sessions
	huma.Register(api, huma.Operation{
		OperationID: "list_sessions",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		Tag string `query:"tag"`
	}) (*struct {
		Body SessionListResponse
	}, error) {
		rows, err := a.DB.ListSessions(ctx)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		scope := tokenScopeFromContext(ctx)
		out := make([]model.SessionInfo, 0, len(rows))
		for _, s := range rows {
			if scope != nil && !scope.Covers(s.ID) {
				continue
			}
			if rt := a.Sessions.Get(s.ID); rt != nil {
				s.Status = rt.EffectiveStatus()
				s.IsLoggedIn = s.Status == model.StatusLoggedIn
			}
			out = append(out, s)
		}
		return &struct {
			Body SessionListResponse
		}{Body: SessionListResponse{Sessions: out, Total: len(out)}}, nil
	})

	// 3. GET /api/v1/sessions/{session_id}
	huma.Register(api, huma.Operation{
		OperationID: "get_session",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body model.SessionInfo
	}, error) {
		sess, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sess == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}
		if rt := a.Sessions.Get(input.SessionID); rt != nil {
			sess.Status = rt.EffectiveStatus()
			sess.IsLoggedIn = sess.Status == model.StatusLoggedIn
		}
		return &struct {
			Body model.SessionInfo
		}{Body: *sess}, nil
	})

	// 4. DELETE /api/v1/sessions/{session_id}
	huma.Register(api, huma.Operation{
		OperationID: "delete_session",
		Method:      http.MethodDelete,
		Path:        "/api/v1/sessions/{session_id}",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.DeleteSession(ctx, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Session deleted")}, nil
	})

	// 5. GET /api/v1/sessions/{session_id}/status
	huma.Register(api, huma.Operation{
		OperationID: "get_session_status",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/status",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body SessionStatusResponse
	}, error) {
		sess, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sess == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}

		var (
			status       model.SessionStatus
			isLoggedIn   bool
			socketAlive  bool
			paused       bool
			pair         model.PairStatus
			reachability *string
		)
		diag := SessionDiagnostics{
			Webhooks: []WebhookHealth{},
			NewChats: a.NewChatCounts(ctx, input.SessionID),
		}

		if sess.IsCloud() {
			status = model.StatusLoggedIn
			isLoggedIn = true
		} else if rt := a.Sessions.Get(input.SessionID); rt != nil {
			pair = rt.GetPairState()
			socketAlive = rt.SocketAlive()
			paused = rt.Paused.Load()
			diag.MessagesForwarded = rt.MessagesForwarded.Load()
			if last := rt.LastMessageForwardedAt.Load(); last > 0 {
				diag.LastMessageForwardedAt = &last
			}

			if c := rt.GetClient(); c != nil {
				stats := c.Stats()
				if stats.LastDataReceivedMs > 0 {
					sec := int64(stats.LastDataReceivedMs / 1000)
					diag.LastDataReceivedAt = &sec
				}
				diag.ClientFramesReceived = &stats.FramesReceived
				diag.ClientMessagesReceived = &stats.MessagesReceived
				diag.ClientReconnects = &stats.Reconnects
				diag.ClientReconnectErrors = &stats.ReconnectErrors
				rStr := "reconnecting"
				if paused {
					rStr = "paused"
				} else if c.IsSocketConnected() {
					rStr = "reachable"
				}
				reachability = &rStr
			}

			for _, wh := range rt.GetWebhooks() {
				recMsg := false
				for _, ev := range wh.Events {
					if ev.Matches("message") {
						recMsg = true
						break
					}
				}
				whHealth := WebhookHealth{
					ID:               wh.ID,
					URL:              wh.URL,
					Enabled:          wh.Enabled,
					ReceivesMessages: recMsg,
				}
				if a.Webhooks != nil {
					snap := a.Webhooks.CircuitSnapshot(wh.URL)
					whHealth.CircuitOpen = snap.Open
					whHealth.ConsecutiveFailures = snap.Failures
					whHealth.RetryInSeconds = snap.RetryInSecs
					whHealth.LastError = snap.LastError
					whHealth.SkippedWhileSuspended = snap.Skipped
				}
				diag.Webhooks = append(diag.Webhooks, whHealth)
			}

			if rt.IsAlive() {
				status = model.StatusLoggedIn
				isLoggedIn = true
			} else if rt.GetStatus() == model.StatusLoggedIn {
				status = model.StatusConnecting
				isLoggedIn = true
			} else {
				status = rt.GetStatus()
				isLoggedIn = false
			}
		} else {
			status = sess.Status
			isLoggedIn = sess.IsLoggedIn
		}

		return &struct {
			Body SessionStatusResponse
		}{
			Body: SessionStatusResponse{
				Status:       status,
				IsLoggedIn:   isLoggedIn,
				SocketAlive:  socketAlive,
				Paused:       paused,
				PhoneNumber:  sess.PhoneNumber,
				PushName:     sess.PushName,
				Pair:         pair,
				Reachability: reachability,
				Diagnostics:  diag,
			},
		}, nil
	})

	// 6. GET /api/v1/sessions/{session_id}/device
	huma.Register(api, huma.Operation{
		OperationID: "get_device_info",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/device",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body model.DeviceInfo
	}, error) {
		sess, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sess == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}
		rt := a.Sessions.Get(input.SessionID)
		if rt == nil || rt.GetClient() == nil {
			return nil, MapError(a.Logger, model.ErrNotConnected)
		}
		return &struct {
			Body model.DeviceInfo
		}{Body: rt.GetClient().DeviceInfo()}, nil
	})

	// 7. GET /api/v1/sessions/{session_id}/qr
	huma.Register(api, huma.Operation{
		OperationID: "get_qr_code",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/qr",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body QrCodeResponse
	}, error) {
		sess, err := a.DB.GetSession(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if sess == nil {
			return nil, MapError(a.Logger, &model.NotFoundError{Kind: "Session", ID: input.SessionID})
		}
		rt := a.Sessions.Get(input.SessionID)
		if rt == nil {
			return nil, MapError(a.Logger, model.ErrNotConnected)
		}
		return &struct {
			Body QrCodeResponse
		}{
			Body: QrCodeResponse{
				QRCodes:        rt.GetQRCodes(),
				TimeoutSeconds: 60,
				Status:         rt.GetStatus(),
			},
		}, nil
	})

	// 8. POST /api/v1/sessions/{session_id}/connect
	huma.Register(api, huma.Operation{
		OperationID: "connect_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/connect",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      *ConnectRequest
	}) (*struct {
		Body SuccessResponse
	}, error) {
		var dev *model.DeviceProps
		if input.Body != nil {
			dev = toModelDeviceProps(input.Body.Device)
		}
		if err := a.ConnectSession(ctx, input.SessionID, dev); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Connection initiated")}, nil
	})

	// 9. GET /api/v1/sessions/{session_id}/connect/wait
	huma.Register(api, huma.Operation{
		OperationID: "connect_and_wait",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/connect/wait",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID      string `path:"session_id"`
		Name           string `query:"name"`
		OS             string `query:"os"`
		Platform       string `query:"platform"`
		Version        string `query:"version"`
		TimeoutSeconds uint64 `query:"timeout_seconds"`
	}) (*huma.StreamResponse, error) {
		timeoutSec := input.TimeoutSeconds
		if timeoutSec == 0 {
			timeoutSec = 180
		}
		if timeoutSec < 5 {
			timeoutSec = 5
		}
		if timeoutSec > 600 {
			timeoutSec = 600
		}
		timeout := time.Duration(timeoutSec) * time.Second

		var namePtr *string
		if input.Name != "" {
			namePtr = &input.Name
		}
		var dev *model.DeviceProps
		if input.OS != "" || input.Platform != "" || input.Version != "" {
			dev = &model.DeviceProps{
				OS:       input.OS,
				Platform: input.Platform,
				Version:  input.Version,
			}
		}

		rt, err := a.EnsureConnectingForWait(ctx, input.SessionID, namePtr, dev)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}

		return &huma.StreamResponse{
			Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", "text/event-stream")
				hctx.SetHeader("Cache-Control", "no-cache")
				hctx.SetHeader("Connection", "keep-alive")
				w := hctx.BodyWriter()
				flusher, _ := w.(http.Flusher)

				sendSSE := func(ev, data string) bool {
					if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev, data); err != nil {
						return false
					}
					if flusher != nil {
						flusher.Flush()
					}
					return true
				}

				if rt.IsAlive() && rt.GetStatus() == model.StatusLoggedIn {
					sendSSE("ready", `{"already_connected":true}`)
					return
				}

				evCh, unsub := rt.SubscribeEvents()
				defer unsub()

				deadline := time.NewTimer(timeout)
				defer deadline.Stop()
				keepalive := time.NewTicker(15 * time.Second)
				defer keepalive.Stop()
				skipSync := rt.SkipHistorySyncPref.Load()

				for {
					select {
					case <-ctx.Done():
						return
					case <-deadline.C:
						sendSSE("timeout", "{}")
						return
					case <-keepalive.C:
						if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
							return
						}
						if flusher != nil {
							flusher.Flush()
						}
					case payload, ok := <-evCh:
						if !ok {
							return
						}
						switch extractEventName(payload) {
						case "qr_code":
							if !sendSSE("qr_code", payload) {
								return
							}
						case "pair_code":
							if !sendSSE("pair_code", payload) {
								return
							}
						case "connected":
							if !sendSSE("connected", payload) {
								return
							}
							if skipSync {
								sendSSE("ready", payload)
								return
							}
						case "offline_sync_completed":
							sendSSE("ready", payload)
							return
						case "logged_out":
							sendSSE("error", payload)
							return
						}
					}
				}
			},
		}, nil
	})

	// 10. POST /api/v1/sessions/{session_id}/pair
	huma.Register(api, huma.Operation{
		OperationID: "pair_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/pair",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      PairCodeRequest
	}) (*struct {
		Body PairCodeResponse
	}, error) {
		code, err := a.PairSession(ctx, input.SessionID, input.Body.PhoneNumber, input.Body.ShowPushNotification, toModelDeviceProps(input.Body.Device))
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body PairCodeResponse
		}{
			Body: PairCodeResponse{
				Code:           code,
				TimeoutSeconds: 180,
			},
		}, nil
	})

	// 11. POST /api/v1/sessions/{session_id}/disconnect
	huma.Register(api, huma.Operation{
		OperationID: "disconnect_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/disconnect",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.DisconnectSession(ctx, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Disconnected")}, nil
	})

	// 12. POST /api/v1/sessions/{session_id}/logout
	huma.Register(api, huma.Operation{
		OperationID: "logout_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/logout",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := a.LogoutSession(ctx, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Logged out. The session is kept; connect and scan again to link it.")}, nil
	})

	// 13. POST /api/v1/sessions/{session_id}/export
	huma.Register(api, huma.Operation{
		OperationID: "export_session",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/export",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*huma.StreamResponse, error) {
		zipBytes, err := a.ExportSessionZip(ctx, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		filename := fmt.Sprintf("%s.waxum-session.zip", input.SessionID)
		return &huma.StreamResponse{
			Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", "application/zip")
				hctx.SetHeader("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
				_, _ = hctx.BodyWriter().Write(zipBytes)
			},
		}, nil
	})

	// 14. POST /api/v1/sessions/{session_id}/import
	huma.Register(api, huma.Operation{
		OperationID:  "import_session",
		Method:       http.MethodPost,
		Path:         "/api/v1/sessions/{session_id}/import",
		Tags:         []string{"sessions"},
		Security:     sec,
		MaxBodyBytes: app.MaxImportEntryUncompressed,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		RawBody   huma.MultipartFormFiles[importSessionForm]
	}) (*struct {
		Body SuccessResponse
	}, error) {
		data := input.RawBody.Data()
		if data == nil || !data.File.IsSet {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: "No file provided"})
		}
		defer func() { _ = data.File.Close() }()
		zipBytes, err := io.ReadAll(io.LimitReader(data.File, app.MaxImportEntryUncompressed+1))
		if err != nil {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: err.Error()})
		}
		if int64(len(zipBytes)) > app.MaxImportEntryUncompressed {
			return nil, MapError(a.Logger, &model.BadRequestError{Message: "import archive exceeds 512 MiB limit"})
		}
		if err := a.ImportSessionZip(ctx, input.SessionID, zipBytes); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body SuccessResponse
		}{Body: newSuccessMessage("Session storage imported — call /connect to bring it online")}, nil
	})

	// 15. GET /api/v1/sessions/{session_id}/settings/new-chat-limit
	huma.Register(api, huma.Operation{
		OperationID: "get_new_chat_limit",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/settings/new-chat-limit",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body NewChatLimitResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		resp, err := describeNewChatLimit(ctx, a, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body NewChatLimitResponse
		}{Body: resp}, nil
	})

	// 16. PUT /api/v1/sessions/{session_id}/settings/new-chat-limit
	huma.Register(api, huma.Operation{
		OperationID: "set_new_chat_limit",
		Method:      http.MethodPut,
		Path:        "/api/v1/sessions/{session_id}/settings/new-chat-limit",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      NewChatLimitInput
	}) (*struct {
		Body NewChatLimitResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if input.Body.MaxNewChats < 1 {
			return nil, MapError(a.Logger, &model.BadRequestError{
				Message: "max_new_chats must be at least 1; DELETE this resource to remove the limit",
			})
		}
		winHours := int64(24)
		if input.Body.WindowHours != nil {
			winHours = *input.Body.WindowHours
		}
		const maxWindowHours = 24 * 30
		if winHours < 1 || winHours > maxWindowHours {
			return nil, MapError(a.Logger, &model.BadRequestError{
				Message: fmt.Sprintf("window_hours must be between 1 and %d", maxWindowHours),
			})
		}
		lim := [2]int64{input.Body.MaxNewChats, winHours}
		if err := a.DB.SetNewChatLimit(ctx, input.SessionID, &lim); err != nil {
			return nil, MapError(a.Logger, err)
		}
		resp, err := describeNewChatLimit(ctx, a, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body NewChatLimitResponse
		}{Body: resp}, nil
	})

	// 17. DELETE /api/v1/sessions/{session_id}/settings/new-chat-limit
	huma.Register(api, huma.Operation{
		OperationID: "clear_new_chat_limit",
		Method:      http.MethodDelete,
		Path:        "/api/v1/sessions/{session_id}/settings/new-chat-limit",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body NewChatLimitResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		if err := a.DB.SetNewChatLimit(ctx, input.SessionID, nil); err != nil {
			return nil, MapError(a.Logger, err)
		}
		resp, err := describeNewChatLimit(ctx, a, input.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body NewChatLimitResponse
		}{Body: resp}, nil
	})

	// 18. GET /api/v1/sessions/{session_id}/chats/{jid}/exists
	huma.Register(api, huma.Operation{
		OperationID: "chat_exists",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/chats/{jid}/exists",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct {
		Body ChatExistsResponse
	}, error) {
		jid, exists, countsAsNew, err := a.CheckChatExists(ctx, input.SessionID, input.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct {
			Body ChatExistsResponse
		}{
			Body: ChatExistsResponse{
				JID:             jid,
				Exists:          exists,
				CountsAsNewChat: countsAsNew,
			},
		}, nil
	})

	// 19. GET /api/v1/sessions/{session_id}/passkey (deferred per PLAN.md ADR-007 & §16)
	huma.Register(api, huma.Operation{
		OperationID: "get_passkey",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/passkey",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body PasskeyStateResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return nil, MapError(a.Logger, &model.DeferredError{
			Feature: "passkey pairing",
			Reason:  "deferred in Go v1; pair with QR or phone code",
		})
	})

	// 20. POST /api/v1/sessions/{session_id}/passkey (deferred per PLAN.md ADR-007 & §16)
	huma.Register(api, huma.Operation{
		OperationID: "submit_passkey",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/passkey",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      PasskeyAssertionRequest
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return nil, MapError(a.Logger, &model.DeferredError{
			Feature: "passkey pairing",
			Reason:  "deferred in Go v1; pair with QR or phone code",
		})
	})

	// 21. POST /api/v1/sessions/{session_id}/passkey/confirm (deferred per PLAN.md ADR-007 & §16)
	huma.Register(api, huma.Operation{
		OperationID: "confirm_passkey",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/passkey/confirm",
		Tags:        []string{"sessions"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
	}) (*struct {
		Body SuccessResponse
	}, error) {
		if err := requireSessionExists(ctx, a, input.SessionID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return nil, MapError(a.Logger, &model.DeferredError{
			Feature: "passkey pairing",
			Reason:  "deferred in Go v1; pair with QR or phone code",
		})
	})
}

func requireSessionExists(ctx context.Context, a *app.App, sessionID string) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	return nil
}

func describeNewChatLimit(ctx context.Context, a *app.App, sessionID string) (NewChatLimitResponse, error) {
	now := time.Now().UTC().Unix()
	maxNew, winHours, hasLimit, err := a.DB.GetNewChatLimit(ctx, sessionID)
	if err != nil {
		return NewChatLimitResponse{}, err
	}
	lookback := int64(24)
	if hasLimit && winHours > lookback {
		lookback = winHours
	}
	started, err := a.DB.NewChatsStartedSince(ctx, sessionID, now-lookback*3600)
	if err != nil {
		return NewChatLimitResponse{}, err
	}
	incRows, err := a.DB.ListNewChatIncidents(ctx, sessionID)
	if err != nil {
		return NewChatLimitResponse{}, err
	}

	incidents := make([]NewChatIncident, 0, len(incRows))
	for _, r := range incRows {
		incidents = append(incidents, NewChatIncident{
			OccurredAt: r.OccurredAt,
			Reason:     r.Reason,
			NewChats: app.NewChatCountsData{
				Last3h:  r.Last3h,
				Last6h:  r.Last6h,
				Last12h: r.Last12h,
				Last24h: r.Last24h,
			},
		})
	}

	var limPtr *NewChatLimit
	var remainingPtr, retryPtr *int64
	if hasLimit {
		limPtr = &NewChatLimit{MaxNewChats: maxNew, WindowHours: winHours}
		rem := app.RemainingNewChats(started, now, maxNew, winHours)
		remainingPtr = &rem
		if retry, exceeded := app.RetryAfterNewChat(started, now, maxNew, winHours); exceeded {
			retryPtr = &retry
		}
	}

	var counts app.NewChatCountsData
	cutoff24 := now - 24*3600
	cutoff12 := now - 12*3600
	cutoff6 := now - 6*3600
	cutoff3 := now - 3*3600
	for _, ts := range started {
		if ts > cutoff24 {
			counts.Last24h++
		}
		if ts > cutoff12 {
			counts.Last12h++
		}
		if ts > cutoff6 {
			counts.Last6h++
		}
		if ts > cutoff3 {
			counts.Last3h++
		}
	}

	return NewChatLimitResponse{
		Limit:             limPtr,
		NewChats:          counts,
		Remaining:         remainingPtr,
		RetryAfterSeconds: retryPtr,
		Incidents:         incidents,
	}, nil
}

func extractEventName(payload string) string {
	// Quick lightweight extraction without full unmarshal for hot SSE path.
	const key = `"event":"`
	idx := indexOf(payload, key)
	if idx < 0 {
		return ""
	}
	rest := payload[idx+len(key):]
	end := indexOf(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
