package httpapi

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// Request and response types for routes whose behaviour is deferred (501) or
// only partially backed by whatsmeow. Field names follow api/openapi.json.

type BotListResponse struct {
	Bots any `json:"bots"`
}
type CappingResponse struct {
	Capping any `json:"capping"`
}
type BusinessCatalogResponse struct {
	Products any `json:"products"`
}
type BusinessCollectionsResponse struct {
	Collections any `json:"collections"`
}
type BusinessOrderResponse struct {
	Order any `json:"order"`
}

type BusinessProfileUpdateRequest struct {
	Address       *string   `json:"address,omitempty"`
	BusinessHours any       `json:"business_hours,omitempty"`
	Category      *string   `json:"category,omitempty"`
	Description   *string   `json:"description,omitempty"`
	Email         *string   `json:"email,omitempty"`
	Websites      *[]string `json:"websites,omitempty"`
}

type RejectCallRequest struct {
	CallID string `json:"call_id" example:"2E3F4A5B6C7D"`
	From   string `json:"from" example:"559999999999@s.whatsapp.net"`
}
type AcceptCallRequest struct {
	AnswerGraceMs *int64  `json:"answer_grace_ms,omitempty" minimum:"0"`
	AudioURL      *string `json:"audio_url,omitempty"`
	CallID        string  `json:"call_id"`
	From          string  `json:"from"`
	Text          *string `json:"text,omitempty"`
	Voice         *string `json:"voice,omitempty"`
}
type PlayCallRequest struct {
	AnswerGraceMs *int64 `json:"answer_grace_ms,omitempty" minimum:"0"`
	AudioURL      string `json:"audio_url"`
	Record        *bool  `json:"record,omitempty"`
	To            string `json:"to"`
}
type PlayCallResponse struct {
	CallID       string  `json:"call_id"`
	RecordingURL *string `json:"recording_url,omitempty"`
	To           string  `json:"to"`
}
type RingCallRequest struct {
	CallID *string `json:"call_id,omitempty"`
	Kind   *string `json:"kind,omitempty"`
	To     string  `json:"to"`
}
type RingCallResponse struct {
	CallID string `json:"call_id"`
	To     string `json:"to"`
}
type TerminateCallRequest struct {
	CallID string  `json:"call_id"`
	Peer   string  `json:"peer"`
	Reason *string `json:"reason,omitempty"`
}
type TtsCallRequest struct {
	AnswerGraceMs *int64  `json:"answer_grace_ms,omitempty" minimum:"0"`
	Record        *bool   `json:"record,omitempty"`
	Text          string  `json:"text"`
	To            string  `json:"to"`
	Voice         *string `json:"voice,omitempty"`
}
type TtsCallResponse = PlayCallResponse
type SetVideoOrientationRequest struct {
	CallID      string `json:"call_id"`
	Orientation int32  `json:"orientation" minimum:"0"`
}
type TranscriptResponse struct {
	Text string `json:"text"`
}

func deferredHandler[I any, O any](a *app.App, feature, reason string, sessionID func(*I) string) func(context.Context, *I) (*O, error) {
	return func(ctx context.Context, in *I) (*O, error) {
		if err := requireSessionExists(ctx, a, sessionID(in)); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return nil, MapError(a.Logger, &model.DeferredError{Feature: feature, Reason: reason})
	}
}

type sessOnly struct {
	SessionID string `path:"session_id"`
}

func registerDeferred[I any, O any](api huma.API, a *app.App, method, path, opID, tag, feature, reason string, sid func(*I) string) {
	huma.Register(api, huma.Operation{
		OperationID: opID, Method: method, Path: path, Tags: []string{tag},
		Security: []map[string][]string{{"bearer_auth": {}}},
	}, deferredHandler[I, O](a, feature, reason, sid))
}

func registerDeferredWebRoutes(api huma.API, a *app.App) {
	const base = "/api/v1/sessions/{session_id}"
	const botsWhy = "deferred in Go v1; whatsmeow has no public API (PLAN.md section 16)"
	const bizWhy = "deferred in Go v1; whatsmeow has no public business catalog or profile-write API"
	type none = struct{}

	registerDeferred[sessOnly, struct{ Body BotListResponse }](api, a, http.MethodGet, base+"/bots", "list_bots", "bots", "bot directory", botsWhy, func(i *sessOnly) string { return i.SessionID })
	registerDeferred[sessOnly, struct{ Body CappingResponse }](api, a, http.MethodGet, base+"/capping", "get_capping", "bots", "capping", botsWhy, func(i *sessOnly) string { return i.SessionID })

	type catalogIn struct {
		SessionID string `path:"session_id"`
		JID       string `query:"jid" required:"true"`
		Limit     uint32 `query:"limit"`
		After     string `query:"after"`
	}
	type collectionsIn struct {
		SessionID string `path:"session_id"`
		JID       string `query:"jid" required:"true"`
	}
	type orderIn struct {
		SessionID string `path:"session_id"`
		JID       string `query:"jid" required:"true"`
		OrderID   string `query:"order_id" required:"true"`
		Token     string `query:"token" required:"true"`
	}
	type coverIn struct {
		SessionID string `path:"session_id"`
		PhotoID   string `path:"photo_id"`
	}
	type profileIn struct {
		SessionID string `path:"session_id"`
		Body      BusinessProfileUpdateRequest
	}
	registerDeferred[catalogIn, struct{ Body BusinessCatalogResponse }](api, a, http.MethodGet, base+"/business/catalog", "get_catalog", "business", "business catalog", bizWhy, func(i *catalogIn) string { return i.SessionID })
	registerDeferred[collectionsIn, struct{ Body BusinessCollectionsResponse }](api, a, http.MethodGet, base+"/business/collections", "get_collections", "business", "business collections", bizWhy, func(i *collectionsIn) string { return i.SessionID })
	registerDeferred[coverIn, none](api, a, http.MethodDelete, base+"/business/cover-photo/{photo_id}", "remove_cover_photo", "business", "business cover photo", bizWhy, func(i *coverIn) string { return i.SessionID })
	registerDeferred[orderIn, struct{ Body BusinessOrderResponse }](api, a, http.MethodGet, base+"/business/order", "get_order", "business", "business order", bizWhy, func(i *orderIn) string { return i.SessionID })
	registerDeferred[profileIn, none](api, a, http.MethodPatch, base+"/business/profile", "update_business_profile", "business", "business profile update", bizWhy, func(i *profileIn) string { return i.SessionID })

	type acceptIn struct {
		SessionID string `path:"session_id"`
		Body      AcceptCallRequest
	}
	type playIn struct {
		SessionID string `path:"session_id"`
		Body      PlayCallRequest
	}
	type ringIn struct {
		SessionID string `path:"session_id"`
		Body      RingCallRequest
	}
	type terminateIn struct {
		SessionID string `path:"session_id"`
		Body      TerminateCallRequest
	}
	type ttsIn struct {
		SessionID string `path:"session_id"`
		Body      TtsCallRequest
	}
	type orientIn struct {
		SessionID string `path:"session_id"`
		Body      SetVideoOrientationRequest
	}
	type transcriptIn struct {
		SessionID string `path:"session_id"`
		CallID    string `path:"call_id"`
	}
	huma.Register(api, huma.Operation{
		OperationID: "accept_call", Method: http.MethodPost, Path: base + "/calls/accept",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *acceptIn) (*successBody, error) {
		err := a.AcceptCall(ctx, in.SessionID, model.AcceptCallParams{
			From:          in.Body.From,
			CallID:        in.Body.CallID,
			AudioURL:      in.Body.AudioURL,
			Text:          in.Body.Text,
			Voice:         in.Body.Voice,
			AnswerGraceMs: in.Body.AnswerGraceMs,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Call accepted")}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "play_call", Method: http.MethodPost, Path: base + "/calls/play",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *playIn) (*struct{ Body PlayCallResponse }, error) {
		res, err := a.PlayCall(ctx, in.SessionID, model.PlayCallParams{
			To:            in.Body.To,
			AudioURL:      in.Body.AudioURL,
			AnswerGraceMs: in.Body.AnswerGraceMs,
			Record:        in.Body.Record,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body PlayCallResponse }{Body: PlayCallResponse{
			CallID: res.CallID, To: res.To, RecordingURL: res.RecordingURL,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "ring_call", Method: http.MethodPost, Path: base + "/calls/ring",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *ringIn) (*struct{ Body RingCallResponse }, error) {
		res, err := a.RingCall(ctx, in.SessionID, model.RingCallParams{
			To: in.Body.To, Kind: in.Body.Kind, CallID: in.Body.CallID,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body RingCallResponse }{Body: RingCallResponse{
			CallID: res.CallID, To: res.To,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "terminate_call", Method: http.MethodPost, Path: base + "/calls/terminate",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *terminateIn) (*successBody, error) {
		err := a.TerminateCall(ctx, in.SessionID, model.TerminateCallParams{
			Peer: in.Body.Peer, CallID: in.Body.CallID, Reason: in.Body.Reason,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Call terminated")}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "tts_call", Method: http.MethodPost, Path: base + "/calls/tts",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *ttsIn) (*struct{ Body TtsCallResponse }, error) {
		res, err := a.TTSCall(ctx, in.SessionID, model.TTSCallParams{
			To:            in.Body.To,
			Text:          in.Body.Text,
			Voice:         in.Body.Voice,
			AnswerGraceMs: in.Body.AnswerGraceMs,
			Record:        in.Body.Record,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body TtsCallResponse }{Body: TtsCallResponse{
			CallID: res.CallID, To: res.To, RecordingURL: res.RecordingURL,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "set_call_video_orientation", Method: http.MethodPost, Path: base + "/calls/video-orientation",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *orientIn) (*successBody, error) {
		if err := a.SetCallVideoOrientation(ctx, in.SessionID, in.Body.CallID, in.Body.Orientation); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Video orientation updated")}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "transcribe_call", Method: http.MethodPost, Path: base + "/calls/{call_id}/transcript",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *transcriptIn) (*struct{ Body TranscriptResponse }, error) {
		text, err := a.TranscribeCall(ctx, in.SessionID, in.CallID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body TranscriptResponse }{Body: TranscriptResponse{Text: text}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reject_call", Method: http.MethodPost, Path: base + "/calls/reject",
		Tags: []string{"calls"}, Security: []map[string][]string{{"bearer_auth": {}}},
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Body      RejectCallRequest
	}) (*successBody, error) {
		if err := a.RejectCall(ctx, in.SessionID, in.Body.From, in.Body.CallID); err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &successBody{newSuccessMessage("Call rejected")}, nil
	})
}
