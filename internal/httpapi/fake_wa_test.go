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
	mu                sync.RWMutex
	onEvent           func(wa.Event)
	connected         atomic.Bool
	loggedIn          atomic.Bool
	linked            atomic.Bool
	autoRecon         atomic.Bool
	phone             string
	pushName          string
	lid               string
	pairCode          string
	qrCode            string
	autoEmitQR        bool
	autoConnect       bool
	sendErr           error
	nextMsgSeq        atomic.Int64
	groupParticipants []string
	sentTexts         []fakeSendTextCall
	editedMsgs        []string
	reactions         []string
	revokedMsgs       []string
	readReceipts      []string
	pinnedMsgs        []string
	forwardedMsgs     []string
	locations         []string
	contacts          []string
	polls             []string
	composingTo       []string
	uploadedMedia     [][]byte
	sentImages        []model.SendMediaPayload
	sentVideos        []model.SendMediaPayload
	sentAudios        []model.SendMediaPayload
	sentDocuments     []model.SendMediaPayload
	sentStickers      []model.SendMediaPayload
	sentRich          []any
	blocked           []string
	rejectedCalls     []string
	chatStates        []string
	chatActions       []string

	// calls and ext hold state for feature fakes defined in per-feature
	// fake_*_test.go files; use record/recorded/setExt/getExt.
	calls []string
	ext   map[string]any
}

// record appends a feature call trace such as "LeaveGroup|123@g.us".
func (f *fakeClient) record(call string) {
	f.mu.Lock()
	f.calls = append(f.calls, call)
	f.mu.Unlock()
}

// recorded returns a copy of the feature call traces.
func (f *fakeClient) recorded() []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return append([]string(nil), f.calls...)
}

// setExt stores arbitrary per-feature fake state.
func (f *fakeClient) setExt(key string, v any) {
	f.mu.Lock()
	if f.ext == nil {
		f.ext = make(map[string]any)
	}
	f.ext[key] = v
	f.mu.Unlock()
}

// getExt reads per-feature fake state stored with setExt.
func (f *fakeClient) getExt(key string) any {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return f.ext[key]
}

type fakeSendTextCall struct {
	To     string
	Params model.SendTextParams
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

func (f *fakeClient) nextID(prefix string) string {
	n := f.nextMsgSeq.Add(1)
	return prefix + "-" + string(rune('0'+n%10))
}

func (f *fakeClient) SendText(_ context.Context, to string, params model.SendTextParams) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentTexts = append(f.sentTexts, fakeSendTextCall{To: to, Params: params})
	return f.nextID("msg"), nil
}

func (f *fakeClient) EditMessage(_ context.Context, to, messageID, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.editedMsgs = append(f.editedMsgs, to+"|"+messageID+"|"+text)
	return messageID, nil
}

func (f *fakeClient) SendReaction(_ context.Context, to, messageID, emoji string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.reactions = append(f.reactions, to+"|"+messageID+"|"+emoji)
	return f.nextID("react"), nil
}

func (f *fakeClient) RevokeMessage(_ context.Context, to, messageID string, _ *string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return f.sendErr
	}
	f.revokedMsgs = append(f.revokedMsgs, to+"|"+messageID)
	return nil
}

func (f *fakeClient) MarkAsRead(_ context.Context, chatJID string, _ *string, messageIDs []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return f.sendErr
	}
	f.readReceipts = append(f.readReceipts, chatJID)
	_ = messageIDs
	return nil
}

func (f *fakeClient) SendPinMessage(_ context.Context, chatJID, messageID string, _ int64) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.pinnedMsgs = append(f.pinnedMsgs, chatJID+"|"+messageID)
	return f.nextID("pin"), nil
}

func (f *fakeClient) ForwardTextMessage(_ context.Context, to, text string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.forwardedMsgs = append(f.forwardedMsgs, to+"|"+text)
	return f.nextID("fwd"), nil
}

func (f *fakeClient) SendLocation(_ context.Context, to string, params model.SendLocationParams) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.locations = append(f.locations, to)
	_ = params
	return f.nextID("loc"), nil
}

func (f *fakeClient) SendContact(_ context.Context, to string, params model.SendContactParams) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.contacts = append(f.contacts, to)
	_ = params
	return f.nextID("contact"), nil
}

func (f *fakeClient) SendPoll(_ context.Context, to string, params model.SendPollParams) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.polls = append(f.polls, to+"|"+params.Question)
	return f.nextID("poll"), nil
}

func (f *fakeClient) SendComposing(_ context.Context, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.composingTo = append(f.composingTo, to)
	return nil
}

func (f *fakeClient) GetGroupParticipants(_ context.Context, _ string) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	if len(f.groupParticipants) > 0 {
		out := make([]string, len(f.groupParticipants))
		copy(out, f.groupParticipants)
		return out, nil
	}
	return []string{"628111111111@s.whatsapp.net", "628222222222@s.whatsapp.net"}, nil
}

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

func (f *fakeClient) UploadMedia(_ context.Context, data []byte, _ model.MediaType) (model.UploadedMedia, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return model.UploadedMedia{}, f.sendErr
	}
	f.uploadedMedia = append(f.uploadedMedia, data)
	return model.UploadedMedia{
		URL:           "https://mmg.whatsapp.net/v/fake",
		DirectPath:    "/v/fake",
		MediaKey:      []byte("0123456789abcdef0123456789abcdef"),
		FileSHA256:    []byte("sha256-hash-bytes-0123456789abcd"),
		FileEncSHA256: []byte("enc-sha256-bytes-0123456789abcde"),
		FileLength:    uint64(len(data)),
	}, nil
}

func (f *fakeClient) DownloadMedia(_ context.Context, params model.DownloadMediaParams) ([]byte, error) {
	if params.DirectPath == "" {
		return nil, &model.BadRequestError{Message: "direct_path must not be empty"}
	}
	if f.sendErr != nil {
		return nil, f.sendErr
	}
	return []byte("downloaded-bytes"), nil
}

func (f *fakeClient) SendImage(_ context.Context, _ string, params model.SendMediaPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentImages = append(f.sentImages, params)
	return f.nextID("msg"), nil
}

func (f *fakeClient) SendVideo(_ context.Context, _ string, params model.SendMediaPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentVideos = append(f.sentVideos, params)
	return f.nextID("msg"), nil
}

func (f *fakeClient) SendAudio(_ context.Context, _ string, params model.SendMediaPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentAudios = append(f.sentAudios, params)
	return f.nextID("msg"), nil
}

func (f *fakeClient) SendDocument(_ context.Context, _ string, params model.SendMediaPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentDocuments = append(f.sentDocuments, params)
	return f.nextID("msg"), nil
}

func (f *fakeClient) SendSticker(_ context.Context, _ string, params model.SendMediaPayload) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentStickers = append(f.sentStickers, params)
	return f.nextID("msg"), nil
}

func (f *fakeClient) SendRichMessage(_ context.Context, _ string, payload any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return "", f.sendErr
	}
	f.sentRich = append(f.sentRich, payload)
	return f.nextID("msg"), nil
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

func (f *fakeClient) GetBlocklist(_ context.Context) ([]string, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return append([]string{}, f.blocked...), nil
}

func (f *fakeClient) UpdateBlocklist(_ context.Context, jid string, block bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.sendErr != nil {
		return f.sendErr
	}
	for i, b := range f.blocked {
		if b == jid {
			if !block {
				f.blocked = append(f.blocked[:i], f.blocked[i+1:]...)
			}
			return nil
		}
	}
	if block {
		f.blocked = append(f.blocked, jid)
	}
	return nil
}

func (f *fakeClient) RejectCall(_ context.Context, from, callID string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.rejectedCalls = append(f.rejectedCalls, from+"|"+callID)
	return nil
}

func (f *fakeClient) SendChatState(_ context.Context, to string, state model.ChatStateType) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatStates = append(f.chatStates, to+"|"+string(state))
	return nil
}

func (f *fakeClient) ArchiveChat(_ context.Context, chatJID string, archived bool, _ *model.MessageKeyRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "archive:"+chatJID)
	return nil
}

func (f *fakeClient) PinChat(_ context.Context, chatJID string, pinned bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "pin:"+chatJID)
	return nil
}

func (f *fakeClient) MuteChat(_ context.Context, chatJID string, muted bool, _ *int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "mute:"+chatJID)
	return nil
}

func (f *fakeClient) MarkChatRead(_ context.Context, chatJID string, read bool, _ *model.MessageKeyRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "read:"+chatJID)
	return nil
}

func (f *fakeClient) ClearChat(_ context.Context, chatJID string, keepStarred bool, _ *model.MessageKeyRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "clear:"+chatJID)
	return nil
}

func (f *fakeClient) DeleteChat(_ context.Context, chatJID string, _ *model.MessageKeyRef) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "delete:"+chatJID)
	return nil
}

func (f *fakeClient) SetDisappearing(_ context.Context, chatJID string, _ uint32) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "disappearing:"+chatJID)
	return nil
}

func (f *fakeClient) StarMessage(_ context.Context, chatJID, _, messageID string, _, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "star:"+chatJID+"|"+messageID)
	return nil
}

func (f *fakeClient) DeleteMessageForMe(_ context.Context, chatJID, _, messageID string, _ bool, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.chatActions = append(f.chatActions, "delete_for_me:"+chatJID+"|"+messageID)
	return nil
}
