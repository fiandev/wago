package app

import (
	"context"
	"strings"

	"github.com/fiandev/wago/internal/model"
)

const callDeferredReason = "no call media backend configured; whatsmeow has no call media stack (PLAN.md section 16)"

// CallBackend implements active VoIP call signaling and audio streaming
// (for example, a future Go/Pion MLOW engine or an external VoIP sidecar).
// When nil, all non-reject call endpoints return model.DeferredError (501).
type CallBackend interface {
	AcceptCall(ctx context.Context, sessionID string, req model.AcceptCallParams) error
	PlayCall(ctx context.Context, sessionID string, req model.PlayCallParams) (model.CallMediaResult, error)
	TTSCall(ctx context.Context, sessionID string, req model.TTSCallParams) (model.CallMediaResult, error)
	RingCall(ctx context.Context, sessionID string, req model.RingCallParams) (model.RingCallResult, error)
	TerminateCall(ctx context.Context, sessionID string, req model.TerminateCallParams) error
	SetCallVideoOrientation(ctx context.Context, sessionID, callID string, orientation int32) error
	TranscribeCall(ctx context.Context, sessionID, callID string) (string, error)
}

// SetCallBackend installs or clears the active CallBackend.
func (a *App) SetCallBackend(b CallBackend) {
	a.callsMu.Lock()
	a.calls = b
	a.callsMu.Unlock()
}

func (a *App) callBackend(feature string) (CallBackend, error) {
	a.callsMu.RLock()
	b := a.calls
	a.callsMu.RUnlock()
	if b == nil {
		return nil, &model.DeferredError{Feature: feature, Reason: callDeferredReason}
	}
	return b, nil
}

func (a *App) requireCallSession(ctx context.Context, sessionID string) error {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	return nil
}

// AcceptCall accepts an incoming call and optionally starts audio/TTS playback.
func (a *App) AcceptCall(ctx context.Context, sessionID string, req model.AcceptCallParams) error {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return err
	}
	b, err := a.callBackend("call accept")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(req.From)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.CallID) == "" {
		return &model.BadRequestError{Message: "call_id must not be empty"}
	}
	req.From = jid.String()
	return b.AcceptCall(ctx, sessionID, req)
}

// PlayCall places an outgoing call and streams audio from an audio URL or source.
func (a *App) PlayCall(ctx context.Context, sessionID string, req model.PlayCallParams) (model.CallMediaResult, error) {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return model.CallMediaResult{}, err
	}
	b, err := a.callBackend("call audio playback")
	if err != nil {
		return model.CallMediaResult{}, err
	}
	jid, err := model.ParseJID(req.To)
	if err != nil {
		return model.CallMediaResult{}, err
	}
	if strings.TrimSpace(req.AudioURL) == "" {
		return model.CallMediaResult{}, &model.BadRequestError{Message: "audio_url must not be empty"}
	}
	req.To = jid.String()
	return b.PlayCall(ctx, sessionID, req)
}

// TTSCall places an outgoing call and streams synthesized speech.
func (a *App) TTSCall(ctx context.Context, sessionID string, req model.TTSCallParams) (model.CallMediaResult, error) {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return model.CallMediaResult{}, err
	}
	b, err := a.callBackend("call TTS")
	if err != nil {
		return model.CallMediaResult{}, err
	}
	jid, err := model.ParseJID(req.To)
	if err != nil {
		return model.CallMediaResult{}, err
	}
	if strings.TrimSpace(req.Text) == "" {
		return model.CallMediaResult{}, &model.BadRequestError{Message: "text must not be empty"}
	}
	req.To = jid.String()
	return b.TTSCall(ctx, sessionID, req)
}

// RingCall rings a peer on audio or video.
func (a *App) RingCall(ctx context.Context, sessionID string, req model.RingCallParams) (model.RingCallResult, error) {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return model.RingCallResult{}, err
	}
	b, err := a.callBackend("call ring")
	if err != nil {
		return model.RingCallResult{}, err
	}
	jid, err := model.ParseJID(req.To)
	if err != nil {
		return model.RingCallResult{}, err
	}
	req.To = jid.String()
	return b.RingCall(ctx, sessionID, req)
}

// TerminateCall hangs up an active call.
func (a *App) TerminateCall(ctx context.Context, sessionID string, req model.TerminateCallParams) error {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return err
	}
	b, err := a.callBackend("call terminate")
	if err != nil {
		return err
	}
	jid, err := model.ParseJID(req.Peer)
	if err != nil {
		return err
	}
	if strings.TrimSpace(req.CallID) == "" {
		return &model.BadRequestError{Message: "call_id must not be empty"}
	}
	req.Peer = jid.String()
	return b.TerminateCall(ctx, sessionID, req)
}

// SetCallVideoOrientation updates the video orientation metadata on an active call.
func (a *App) SetCallVideoOrientation(ctx context.Context, sessionID, callID string, orientation int32) error {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return err
	}
	b, err := a.callBackend("call video orientation")
	if err != nil {
		return err
	}
	if strings.TrimSpace(callID) == "" {
		return &model.BadRequestError{Message: "call_id must not be empty"}
	}
	return b.SetCallVideoOrientation(ctx, sessionID, callID, orientation)
}

// TranscribeCall transcribes a recorded call via the configured backend.
func (a *App) TranscribeCall(ctx context.Context, sessionID, callID string) (string, error) {
	if err := a.requireCallSession(ctx, sessionID); err != nil {
		return "", err
	}
	b, err := a.callBackend("call transcript")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(callID) == "" {
		return "", &model.BadRequestError{Message: "call_id must not be empty"}
	}
	return b.TranscribeCall(ctx, sessionID, callID)
}
