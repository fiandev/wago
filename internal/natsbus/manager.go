package natsbus

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	eventQueueCapacity   = 1024
	sendConsumerName     = "wa-send-worker"
	sendConsumerWorkers  = 16
	eventsStreamMaxBytes = 1 << 30 // 1 GB
	sendStreamMaxBytes   = 1 << 29 // 512 MB
	streamMaxMsgSize     = 10 << 20
)

// SendHandler executes a raw wa.send.{session_id} payload and returns a SendResult.
// Returning a non-nil error requests NAK/retry; returning nil acknowledges the message
// and publishes the SendResult to wa.events.{session_id}.send_result.
type SendHandler func(ctx context.Context, sessionID string, payload []byte) (SendResult, error)

// Backend defines the NATS JetStream operations used by the application and HTTP API.
type Backend interface {
	Enabled() bool
	Connected() bool
	Status(ctx context.Context) StatusResponse
	ListConsumers(ctx context.Context, streamName string) (int, error)
	PurgeStream(ctx context.Context, streamName string) error
	EnqueueEvent(sessionID, eventType, payload string)
	Start(ctx context.Context, onSend SendHandler) error
	Close()
}

type queuedEvent struct {
	sessionID string
	eventType string
	payload   string
}

// Manager wraps a NATS connection, JetStream context, bounded event publisher,
// and durable wa-send-worker consumer.
type Manager struct {
	conn    *nats.Conn
	js      jetstream.JetStream
	cfg     Config
	logger  *slog.Logger
	eventCh chan queuedEvent

	mu         sync.Mutex
	cancel     context.CancelFunc
	consumeCtx jetstream.ConsumeContext
	wg         sync.WaitGroup
	closed     bool
}

var _ Backend = (*Manager)(nil)

// Connect establishes a NATS connection using NATS_URL and optional token/creds file.
func Connect(ctx context.Context, cfg Config, logger *slog.Logger) (*Manager, error) {
	if strings.TrimSpace(cfg.URL) == "" {
		return nil, fmt.Errorf("NATS_URL is empty")
	}
	if cfg.EventsStream == "" {
		cfg.EventsStream = "WA_EVENTS"
	}
	if cfg.SendStream == "" {
		cfg.SendStream = "WA_SEND"
	}
	if cfg.EventsMaxAgeDays <= 0 {
		cfg.EventsMaxAgeDays = 7
	}
	if cfg.SendMaxAgeDays <= 0 {
		cfg.SendMaxAgeDays = 1
	}

	var opts []nats.Option
	opts = append(opts, nats.Name("waxum-go"))
	if cfg.Token != "" {
		opts = append(opts, nats.Token(cfg.Token))
	}
	if cfg.CredsFile != "" {
		opts = append(opts, nats.UserCredentials(cfg.CredsFile))
	}

	if _, hasDeadline := ctx.Deadline(); !hasDeadline {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
	}
	_ = ctx

	nc, err := nats.Connect(cfg.URL, opts...)
	if err != nil {
		return nil, fmt.Errorf("connect NATS: %w", err)
	}
	js, err := jetstream.New(nc)
	if err != nil {
		nc.Close()
		return nil, fmt.Errorf("init jetstream: %w", err)
	}

	return &Manager{
		conn:    nc,
		js:      js,
		cfg:     cfg,
		logger:  logger,
		eventCh: make(chan queuedEvent, eventQueueCapacity),
	}, nil
}

// EnsureStreams creates or updates the WA_EVENTS and WA_SEND JetStream streams.
func (m *Manager) EnsureStreams(ctx context.Context) error {
	if _, err := m.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       m.cfg.EventsStream,
		Subjects:   []string{"wa.events.>"},
		Retention:  jetstream.LimitsPolicy,
		MaxAge:     time.Duration(m.cfg.EventsMaxAgeDays) * 24 * time.Hour,
		MaxBytes:   eventsStreamMaxBytes,
		MaxMsgSize: streamMaxMsgSize,
		Storage:    jetstream.FileStorage,
		Replicas:   1,
		Discard:    jetstream.DiscardOld,
		Duplicates: 120 * time.Second,
	}); err != nil {
		return fmt.Errorf("ensure stream %s: %w", m.cfg.EventsStream, err)
	}
	if m.logger != nil {
		m.logger.Info("JetStream stream ready", "stream", m.cfg.EventsStream, "subjects", "wa.events.>")
	}

	if _, err := m.js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       m.cfg.SendStream,
		Subjects:   []string{"wa.send.>"},
		Retention:  jetstream.WorkQueuePolicy,
		MaxAge:     time.Duration(m.cfg.SendMaxAgeDays) * 24 * time.Hour,
		MaxBytes:   sendStreamMaxBytes,
		MaxMsgSize: streamMaxMsgSize,
		Storage:    jetstream.FileStorage,
		Replicas:   1,
		Discard:    jetstream.DiscardOld,
	}); err != nil {
		return fmt.Errorf("ensure stream %s: %w", m.cfg.SendStream, err)
	}
	if m.logger != nil {
		m.logger.Info("JetStream stream ready", "stream", m.cfg.SendStream, "subjects", "wa.send.>")
	}

	return nil
}

// Enabled reports true when the Manager is configured.
func (m *Manager) Enabled() bool {
	return m != nil
}

// Connected reports true when the underlying NATS connection is active.
func (m *Manager) Connected() bool {
	return m != nil && m.conn != nil && m.conn.IsConnected()
}

// Status returns connection and stream metadata matching NatsStatusResponse.
func (m *Manager) Status(ctx context.Context) StatusResponse {
	if m == nil {
		return DisabledStatus()
	}
	urlStr := m.cfg.URL
	return StatusResponse{
		Enabled:      true,
		Connected:    m.Connected(),
		URL:          &urlStr,
		EventsStream: m.streamInfo(ctx, m.cfg.EventsStream),
		SendStream:   m.streamInfo(ctx, m.cfg.SendStream),
	}
}

func (m *Manager) streamInfo(ctx context.Context, name string) *StreamInfo {
	callCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	s, err := m.js.Stream(callCtx, name)
	if err != nil {
		return nil
	}
	info, err := s.Info(callCtx)
	if err != nil || info == nil {
		return nil
	}
	return &StreamInfo{
		Name:          name,
		Messages:      info.State.Msgs,
		Bytes:         info.State.Bytes,
		ConsumerCount: info.State.Consumers,
		FirstSeq:      info.State.FirstSeq,
		LastSeq:       info.State.LastSeq,
	}
}

// ListConsumers returns the consumer count for the given stream name.
func (m *Manager) ListConsumers(ctx context.Context, streamName string) (int, error) {
	s, err := m.js.Stream(ctx, streamName)
	if err != nil {
		return 0, fmt.Errorf("NATS error: Stream not found: %w", err)
	}
	info, err := s.Info(ctx)
	if err != nil {
		return 0, fmt.Errorf("NATS error: Failed to get stream info: %w", err)
	}
	return info.State.Consumers, nil
}

// PurgeStream removes all messages from the named JetStream stream.
func (m *Manager) PurgeStream(ctx context.Context, streamName string) error {
	s, err := m.js.Stream(ctx, streamName)
	if err != nil {
		return fmt.Errorf("NATS error: Stream not found: %w", err)
	}
	if err := s.Purge(ctx); err != nil {
		return fmt.Errorf("NATS error: Failed to purge: %w", err)
	}
	return nil
}

// EventSubject builds the JetStream subject for a session event.
func EventSubject(sessionID, eventType string) string {
	return fmt.Sprintf("wa.events.%s.%s", sessionID, eventType)
}

// ExtractSessionID extracts the session ID from a wa.send.{session_id} subject.
func ExtractSessionID(subject string) string {
	rest, ok := strings.CutPrefix(subject, "wa.send.")
	if !ok || rest == "" {
		return "unknown"
	}
	return rest
}

// EnqueueEvent submits a session event to the bounded publisher queue without blocking.
// When the queue is full the event is dropped with a warning log.
func (m *Manager) EnqueueEvent(sessionID, eventType, payload string) {
	if m == nil {
		return
	}
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	if closed {
		return
	}
	select {
	case m.eventCh <- queuedEvent{sessionID: sessionID, eventType: eventType, payload: payload}:
	default:
		if m.logger != nil {
			m.logger.Warn("NATS event queue full; dropping event", "session_id", sessionID, "event", eventType)
		}
	}
}

// PublishEvent synchronously publishes a session event to JetStream and awaits ack.
func (m *Manager) PublishEvent(ctx context.Context, sessionID, eventType, payload string) error {
	subject := EventSubject(sessionID, eventType)
	if _, err := m.js.Publish(ctx, subject, []byte(payload)); err != nil {
		return fmt.Errorf("publish %s: %w", subject, err)
	}
	return nil
}

// Start launches the background event publisher and, when onSend is non-nil,
// the durable wa-send-worker pull consumer on WA_SEND.
func (m *Manager) Start(ctx context.Context, onSend SendHandler) error {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return nil
	}
	workerCtx, cancel := context.WithCancel(ctx)
	m.cancel = cancel
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		m.runPublisher(workerCtx)
	}()

	if onSend == nil {
		return nil
	}

	s, err := m.js.Stream(workerCtx, m.cfg.SendStream)
	if err != nil {
		return fmt.Errorf("open send stream %s: %w", m.cfg.SendStream, err)
	}
	cons, err := s.CreateOrUpdateConsumer(workerCtx, jetstream.ConsumerConfig{
		Durable:       sendConsumerName,
		FilterSubject: "wa.send.>",
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    3,
	})
	if err != nil {
		return fmt.Errorf("create consumer %s: %w", sendConsumerName, err)
	}

	sem := make(chan struct{}, sendConsumerWorkers)
	cc, err := cons.Consume(func(msg jetstream.Msg) {
		select {
		case sem <- struct{}{}:
		case <-workerCtx.Done():
			return
		}
		m.wg.Add(1)
		go func() {
			defer m.wg.Done()
			defer func() { <-sem }()

			sessionID := ExtractSessionID(msg.Subject())
			res, err := onSend(workerCtx, sessionID, msg.Data())
			if err != nil {
				if m.logger != nil {
					m.logger.Error("failed to process NATS outbound command", "session_id", sessionID, "error", err)
				}
				_ = msg.NakWithDelay(5 * time.Second)
				return
			}
			if b, merr := json.Marshal(res); merr == nil {
				pubCtx, pubCancel := context.WithTimeout(workerCtx, 5*time.Second)
				if perr := m.PublishEvent(pubCtx, sessionID, "send_result", string(b)); perr != nil && m.logger != nil {
					m.logger.Warn("failed to publish NATS send_result", "session_id", sessionID, "error", perr)
				}
				pubCancel()
			}
			_ = msg.Ack()
		}()
	})
	if err != nil {
		return fmt.Errorf("consume %s: %w", sendConsumerName, err)
	}

	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		cc.Stop()
		return nil
	}
	m.consumeCtx = cc
	m.mu.Unlock()

	if m.logger != nil {
		m.logger.Info("NATS outbound message consumer started", "consumer", sendConsumerName, "stream", m.cfg.SendStream)
	}
	return nil
}

func (m *Manager) runPublisher(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-m.eventCh:
			pubCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
			if err := m.PublishEvent(pubCtx, ev.sessionID, ev.eventType, ev.payload); err != nil && ctx.Err() == nil && m.logger != nil {
				m.logger.Warn("NATS publish event failed", "subject", EventSubject(ev.sessionID, ev.eventType), "error", err)
			}
			cancel()
		}
	}
}

// Close stops background workers and drains/closes the NATS connection.
func (m *Manager) Close() {
	if m == nil {
		return
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	cancel := m.cancel
	cc := m.consumeCtx
	m.mu.Unlock()

	if cc != nil {
		cc.Stop()
	}
	if cancel != nil {
		cancel()
	}

	done := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}

	if m.conn != nil {
		m.conn.Close()
	}
}
