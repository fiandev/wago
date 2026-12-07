package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/wa"
)

const testSuperadmin = "test-superadmin-token"

type fakeClient struct {
	mu           sync.RWMutex
	onEvent      func(wa.Event)
	connected    atomic.Bool
	loggedIn     atomic.Bool
	linked       atomic.Bool
	autoRecon    atomic.Bool
	phone        string
	pushName     string
	lid          string
	pairCode     string
	qrCode       string
	autoEmitQR   bool
	autoConnect  bool
}

func (f *fakeClient) Connect(ctx context.Context) error {
	f.connected.Store(true)
	if f.autoEmitQR && f.onEvent != nil && !f.linked.Load() {
		qr := f.qrCode
		if qr == "" {
			qr = "fake-qr-frame-1"
		}
		f.onEvent(wa.Event{Kind: wa.EventQRCode, QRCode: qr, Timeout: 60 * time.Second})
	}
	if f.autoConnect && f.onEvent != nil {
		f.loggedIn.Store(true)
		f.linked.Store(true)
		f.onEvent(wa.Event{
			Kind:     wa.EventConnected,
			Phone:    f.phone,
			PushName: f.pushName,
			LID:      f.lid,
		})
		f.onEvent(wa.Event{Kind: wa.EventOfflineSyncCompleted})
	}
	return nil
}

func (f *fakeClient) PairPhone(_ context.Context, _ string, _ bool, _ model.DeviceProps) (string, error) {
	f.connected.Store(true)
	code := f.pairCode
	if code == "" {
		code = "ABCD-1234"
	}
	if f.onEvent != nil {
		f.onEvent(wa.Event{Kind: wa.EventPairCode, QRCode: code, Timeout: 180 * time.Second})
	}
	return code, nil
}

func (f *fakeClient) Disconnect() {
	f.connected.Store(false)
}

func (f *fakeClient) Logout(_ context.Context) error {
	f.connected.Store(false)
	f.loggedIn.Store(false)
	f.linked.Store(false)
	return nil
}

func (f *fakeClient) Close() error {
	f.connected.Store(false)
	return nil
}

func (f *fakeClient) IsSocketConnected() bool { return f.connected.Load() }
func (f *fakeClient) IsLoggedIn() bool        { return f.loggedIn.Load() }
func (f *fakeClient) IsLinked() bool          { return f.linked.Load() }
func (f *fakeClient) SetAutoReconnect(v bool) { f.autoRecon.Store(v) }

func (f *fakeClient) DeviceInfo() model.DeviceInfo {
	f.mu.RLock()
	defer f.mu.RUnlock()
	devID := uint32(1)
	var pn, lid, push *string
	if f.phone != "" {
		s := f.phone + "@s.whatsapp.net"
		pn = &s
	}
	if f.lid != "" {
		s := f.lid
		lid = &s
	}
	if f.pushName != "" {
		s := f.pushName
		push = &s
	}
	return model.DeviceInfo{
		DeviceID:    &devID,
		PhoneNumber: pn,
		LID:         lid,
		PushName:    push,
	}
}

func (f *fakeClient) Stats() wa.ClientStats {
	return wa.ClientStats{LastDataReceivedMs: uint64(time.Now().UnixMilli())}
}

func (f *fakeClient) ResolveLID(_ context.Context, jid string) string { return jid }

func (f *fakeClient) simulateLogin(phone, pushName string) {
	f.mu.Lock()
	f.phone = phone
	f.pushName = pushName
	f.mu.Unlock()
	f.connected.Store(true)
	f.loggedIn.Store(true)
	f.linked.Store(true)
	if f.onEvent != nil {
		f.onEvent(wa.Event{
			Kind:     wa.EventConnected,
			Phone:    phone,
			PushName: pushName,
		})
		f.onEvent(wa.Event{Kind: wa.EventOfflineSyncCompleted})
	}
}

type fakeDriver struct {
	mu          sync.Mutex
	clients     map[string]*fakeClient
	autoEmitQR  bool
	autoConnect bool
	resetCalls  int
}

func (d *fakeDriver) Open(_ context.Context, sessionID, _ string, _ model.DeviceProps, onEvent func(wa.Event)) (wa.SessionClient, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.clients == nil {
		d.clients = make(map[string]*fakeClient)
	}
	fc := &fakeClient{
		onEvent:     onEvent,
		phone:       "628111111111",
		pushName:    "Fake User",
		autoEmitQR:  d.autoEmitQR,
		autoConnect: d.autoConnect,
	}
	d.clients[sessionID] = fc
	return fc, nil
}

func (d *fakeDriver) ResetDevice(_ context.Context, _ string) error {
	d.mu.Lock()
	d.resetCalls++
	d.mu.Unlock()
	return nil
}

func (d *fakeDriver) getClient(sessionID string) *fakeClient {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.clients[sessionID]
}

func doJSON(t *testing.T, srv *Server, method, path, token string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	srv.Router.ServeHTTP(rec, req)

	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}
