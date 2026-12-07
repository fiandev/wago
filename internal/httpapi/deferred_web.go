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
	const callWhy = "deferred to Phase 8; whatsmeow has no call media stack (PLAN.md section 16)"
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
	registerDeferred[acceptIn, struct{ Body SuccessResponse }](api, a, http.MethodPost, base+"/calls/accept", "accept_call", "calls", "call accept", callWhy, func(i *acceptIn) string { return i.SessionID })
	registerDeferred[playIn, struct{ Body PlayCallResponse }](api, a, http.MethodPost, base+"/calls/play", "play_call", "calls", "call audio playback", callWhy, func(i *playIn) string { return i.SessionID })
	registerDeferred[ringIn, struct{ Body RingCallResponse }](api, a, http.MethodPost, base+"/calls/ring", "ring_call", "calls", "call ring", callWhy, func(i *ringIn) string { return i.SessionID })
	registerDeferred[terminateIn, struct{ Body SuccessResponse }](api, a, http.MethodPost, base+"/calls/terminate", "terminate_call", "calls", "call terminate", callWhy, func(i *terminateIn) string { return i.SessionID })
	registerDeferred[ttsIn, struct{ Body TtsCallResponse }](api, a, http.MethodPost, base+"/calls/tts", "tts_call", "calls", "call TTS", callWhy, func(i *ttsIn) string { return i.SessionID })
	registerDeferred[orientIn, struct{ Body SuccessResponse }](api, a, http.MethodPost, base+"/calls/video-orientation", "set_call_video_orientation", "calls", "call video orientation", callWhy, func(i *orientIn) string { return i.SessionID })
	registerDeferred[transcriptIn, struct{ Body TranscriptResponse }](api, a, http.MethodPost, base+"/calls/{call_id}/transcript", "transcribe_call", "calls", "call transcript", callWhy, func(i *transcriptIn) string { return i.SessionID })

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
