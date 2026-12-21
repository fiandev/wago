package httpapi

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

type fakeCallBackend struct {
	mu           sync.Mutex
	accepted     []model.AcceptCallParams
	played       []model.PlayCallParams
	tts          []model.TTSCallParams
	rung         []model.RingCallParams
	terminated   []model.TerminateCallParams
	orientations []string
}

func (f *fakeCallBackend) AcceptCall(_ context.Context, _ string, req model.AcceptCallParams) error {
	f.mu.Lock()
	f.accepted = append(f.accepted, req)
	f.mu.Unlock()
	return nil
}

func (f *fakeCallBackend) PlayCall(_ context.Context, _ string, req model.PlayCallParams) (model.CallMediaResult, error) {
	f.mu.Lock()
	f.played = append(f.played, req)
	f.mu.Unlock()
	rec := "/api/v1/sessions/call1/calls/PLAY1/recording.wav"
	return model.CallMediaResult{CallID: "PLAY1", To: req.To, RecordingURL: &rec}, nil
}

func (f *fakeCallBackend) TTSCall(_ context.Context, _ string, req model.TTSCallParams) (model.CallMediaResult, error) {
	f.mu.Lock()
	f.tts = append(f.tts, req)
	f.mu.Unlock()
	return model.CallMediaResult{CallID: "TTS1", To: req.To}, nil
}

func (f *fakeCallBackend) RingCall(_ context.Context, _ string, req model.RingCallParams) (model.RingCallResult, error) {
	f.mu.Lock()
	f.rung = append(f.rung, req)
	f.mu.Unlock()
	return model.RingCallResult{CallID: "RING1", To: req.To}, nil
}

func (f *fakeCallBackend) TerminateCall(_ context.Context, _ string, req model.TerminateCallParams) error {
	f.mu.Lock()
	f.terminated = append(f.terminated, req)
	f.mu.Unlock()
	return nil
}

func (f *fakeCallBackend) SetCallVideoOrientation(_ context.Context, _, callID string, _ int32) error {
	f.mu.Lock()
	f.orientations = append(f.orientations, callID)
	f.mu.Unlock()
	return nil
}

func (f *fakeCallBackend) TranscribeCall(_ context.Context, _, callID string) (string, error) {
	return "transcript:" + callID, nil
}

func TestCallsWithBackend(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	setupConnectedSession(t, drv, srv, "call1")

	fb := &fakeCallBackend{}
	a.SetCallBackend(fb)

	const base = "/api/v1/sessions/call1/calls"

	// Validation: empty text / bad JID.
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/accept", testSuperadmin, map[string]any{
		"from": "bad@", "call_id": "C1",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("accept bad jid: %d", rec.Code)
	}
	if rec, _ := doJSON(t, srv, http.MethodPost, base+"/tts", testSuperadmin, map[string]any{
		"to": "628123456789", "text": "   ",
	}); rec.Code != http.StatusBadRequest {
		t.Fatalf("tts empty text: %d", rec.Code)
	}

	// Accept incoming call with TTS text + voice.
	rec, out := doJSON(t, srv, http.MethodPost, base+"/accept", testSuperadmin, map[string]any{
		"from":            "628123456789@s.whatsapp.net",
		"call_id":         "CALL-IN-1",
		"text":            "Hello, I am your bot.",
		"voice":           "id-ID-ArdiNeural",
		"answer_grace_ms": 500,
	})
	if rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("accept: %d %v", rec.Code, out)
	}
	fb.mu.Lock()
	if len(fb.accepted) != 1 || fb.accepted[0].Text == nil || *fb.accepted[0].Text != "Hello, I am your bot." {
		t.Fatalf("accepted = %+v", fb.accepted)
	}
	fb.mu.Unlock()

	// Outgoing TTS call.
	rec, out = doJSON(t, srv, http.MethodPost, base+"/tts", testSuperadmin, map[string]any{
		"to":   "628123456789",
		"text": "Your code is 123456",
	})
	if rec.Code != http.StatusOK || out["call_id"] != "TTS1" || out["to"] != "628123456789@s.whatsapp.net" {
		t.Fatalf("tts: %d %v", rec.Code, out)
	}

	// Outgoing play call.
	rec, out = doJSON(t, srv, http.MethodPost, base+"/play", testSuperadmin, map[string]any{
		"to":        "628123456789",
		"audio_url": "https://cdn.example.com/audio.mp3",
	})
	if rec.Code != http.StatusOK || out["call_id"] != "PLAY1" || out["recording_url"] == nil {
		t.Fatalf("play: %d %v", rec.Code, out)
	}

	// Ring, terminate, orientation, transcript.
	if rec, out = doJSON(t, srv, http.MethodPost, base+"/ring", testSuperadmin, map[string]any{"to": "628123456789"}); rec.Code != http.StatusOK || out["call_id"] != "RING1" {
		t.Fatalf("ring: %d %v", rec.Code, out)
	}
	if rec, out = doJSON(t, srv, http.MethodPost, base+"/terminate", testSuperadmin, map[string]any{"peer": "628123456789@s.whatsapp.net", "call_id": "RING1"}); rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("terminate: %d %v", rec.Code, out)
	}
	if rec, out = doJSON(t, srv, http.MethodPost, base+"/video-orientation", testSuperadmin, map[string]any{"call_id": "RING1", "orientation": 1}); rec.Code != http.StatusOK || out["success"] != true {
		t.Fatalf("orientation: %d %v", rec.Code, out)
	}
	if rec, out = doJSON(t, srv, http.MethodPost, base+"/RING1/transcript", testSuperadmin, nil); rec.Code != http.StatusOK || out["text"] != "transcript:RING1" {
		t.Fatalf("transcript: %d %v", rec.Code, out)
	}
}

func TestIncomingCallEventBroadcast(t *testing.T) {
	drv := &fakeDriver{autoConnect: true}
	srv, a := newTestServerWithDriver(t, drv)
	fc := setupConnectedSession(t, drv, srv, "evcall1")

	rt := a.Sessions.Get("evcall1")
	if rt == nil {
		t.Fatal("missing session runtime")
	}
	sub, unsub := rt.SubscribeEvents()
	defer unsub()

	fc.onEvent(wa.Event{
		Kind: wa.EventIncomingCall,
		Call: &model.IncomingCallEvent{
			From:        "628123456789@s.whatsapp.net",
			CallID:      "OFFER-1",
			CallCreator: "628123456789@s.whatsapp.net",
			Timestamp:   1700000000,
			Action:      "offer",
		},
	})

	select {
	case msg := <-sub:
		if !strings.Contains(msg, `"incoming_call"`) || !strings.Contains(msg, `"OFFER-1"`) {
			t.Fatalf("unexpected event payload: %s", msg)
		}
	default:
		t.Fatal("expected incoming_call event on subscriber channel")
	}
}
