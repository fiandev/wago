package metrics

import (
	"net/http"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Registry holds the Prometheus registry and collectors matching waxum metric names.
type Registry struct {
	Reg *prometheus.Registry

	mu           sync.Mutex
	scrapeHook   func(*Registry)
	seenSessions map[string]struct{}

	SessionsTotal          prometheus.Gauge
	SessionsLive           prometheus.Gauge
	SessionSocketAlive     *prometheus.GaugeVec
	ProcessThreads         prometheus.Gauge
	ProcessOpenFDs         prometheus.Gauge
	WebhookCircuitsOpen    prometheus.Gauge
	SessionDevicesUnkeyed  *prometheus.GaugeVec
	SessionSocketDrops     *prometheus.CounterVec
	SessionReconnects      *prometheus.CounterVec
	HTTPRequestsTotal      *prometheus.CounterVec
	HTTPRequestDuration    *prometheus.HistogramVec
	WebhookDeliveriesTotal *prometheus.CounterVec
	WebhookQueueDepth      prometheus.Gauge
	SchedulerClaimedTotal  prometheus.Counter
	BlastRecipientsTotal   *prometheus.CounterVec
	WAEventsTotal          *prometheus.CounterVec
	WAEventDroppedTotal    *prometheus.CounterVec
}

// New creates a dedicated Prometheus registry with standard Go/process collectors and waxum metrics.
func New() *Registry {
	reg := prometheus.NewRegistry()
	reg.MustRegister(collectors.NewGoCollector())
	reg.MustRegister(collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))

	r := &Registry{
		Reg: reg,
		SessionsTotal: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_sessions_total",
			Help: "Total number of known sessions.",
		}),
		SessionsLive: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_sessions_live",
			Help: "Number of sessions with an active socket.",
		}),
		SessionSocketAlive: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "waxum_session_socket_alive",
			Help: "Whether the session socket is currently alive (1 or 0).",
		}, []string{"session_id"}),
		ProcessThreads: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_process_threads",
			Help: "Number of OS threads / runtime workers.",
		}),
		ProcessOpenFDs: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_process_open_fds",
			Help: "Number of open file descriptors.",
		}),
		WebhookCircuitsOpen: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_webhook_circuits_open",
			Help: "Number of open webhook circuit breakers.",
		}),
		SessionDevicesUnkeyed: prometheus.NewGaugeVec(prometheus.GaugeOpts{
			Name: "waxum_session_devices_unkeyed_total",
			Help: "Number of unkeyed session devices.",
		}, []string{"session_id", "reason"}),
		SessionSocketDrops: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_session_socket_drops_total",
			Help: "Total session socket drops.",
		}, []string{"session_id"}),
		SessionReconnects: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_session_reconnects_total",
			Help: "Total session reconnect attempts.",
		}, []string{"session_id"}),
		HTTPRequestsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_http_requests_total",
			Help: "Total HTTP requests handled.",
		}, []string{"route", "method", "status"}),
		HTTPRequestDuration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "waxum_http_request_duration_seconds",
			Help:    "HTTP request duration in seconds.",
			Buckets: prometheus.DefBuckets,
		}, []string{"route", "method"}),
		WebhookDeliveriesTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_webhook_deliveries_total",
			Help: "Total webhook delivery attempts by result.",
		}, []string{"result"}),
		WebhookQueueDepth: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "waxum_webhook_queue_depth",
			Help: "Current depth of the webhook delivery queue.",
		}),
		SchedulerClaimedTotal: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "waxum_scheduler_claimed_total",
			Help: "Total scheduled messages claimed by the dispatcher.",
		}),
		BlastRecipientsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_blast_recipients_total",
			Help: "Total blast recipients processed by status.",
		}, []string{"status"}),
		WAEventsTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_wa_events_total",
			Help: "Total WhatsApp events received.",
		}, []string{"event"}),
		WAEventDroppedTotal: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "waxum_wa_event_dropped_total",
			Help: "Total WhatsApp events dropped.",
		}, []string{"reason"}),
	}

	reg.MustRegister(
		r.SessionsTotal,
		r.SessionsLive,
		r.SessionSocketAlive,
		r.ProcessThreads,
		r.ProcessOpenFDs,
		r.WebhookCircuitsOpen,
		r.SessionDevicesUnkeyed,
		r.SessionSocketDrops,
		r.SessionReconnects,
		r.HTTPRequestsTotal,
		r.HTTPRequestDuration,
		r.WebhookDeliveriesTotal,
		r.WebhookQueueDepth,
		r.SchedulerClaimedTotal,
		r.BlastRecipientsTotal,
		r.WAEventsTotal,
		r.WAEventDroppedTotal,
	)

	return r
}

// SetScrapeHook registers a callback invoked on each /metrics scrape before gathering.
func (r *Registry) SetScrapeHook(fn func(*Registry)) {
	r.mu.Lock()
	r.scrapeHook = fn
	r.mu.Unlock()
}

// RecordSessionDrop increments waxum_session_socket_drops_total for sessionID.
func (r *Registry) RecordSessionDrop(sessionID string) {
	r.SessionSocketDrops.WithLabelValues(sessionID).Inc()
}

// RecordSessionReconnect increments waxum_session_reconnects_total for sessionID.
func (r *Registry) RecordSessionReconnect(sessionID string) {
	r.SessionReconnects.WithLabelValues(sessionID).Inc()
}

// PruneStaleSessions removes per-session series for sessions no longer in currentIDs.
func (r *Registry) PruneStaleSessions(currentIDs map[string]struct{}) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.seenSessions {
		if _, ok := currentIDs[id]; !ok {
			r.SessionSocketAlive.DeleteLabelValues(id)
			r.SessionSocketDrops.DeleteLabelValues(id)
			r.SessionReconnects.DeleteLabelValues(id)
		}
	}
	r.seenSessions = currentIDs
}

// Handler returns the Prometheus HTTP exposition handler.
func (r *Registry) Handler() http.Handler {
	h := promhttp.HandlerFor(r.Reg, promhttp.HandlerOpts{})
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		r.mu.Lock()
		hook := r.scrapeHook
		r.mu.Unlock()
		if hook != nil {
			hook(r)
		}
		h.ServeHTTP(w, req)
	})
}
