package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

// anyJSON is an arbitrary JSON value preserved byte-for-byte.
type anyJSON json.RawMessage

// UnmarshalJSON stores the raw value.
func (a *anyJSON) UnmarshalJSON(b []byte) error {
	*a = append((*a)[:0], b...)
	return nil
}

// MarshalJSON emits the raw value.
func (a anyJSON) MarshalJSON() ([]byte, error) {
	if len(a) == 0 {
		return []byte("null"), nil
	}
	return a, nil
}

// Schema declares an unconstrained schema.
func (anyJSON) Schema(huma.Registry) *huma.Schema { return &huma.Schema{} }

// BlastOptionsBody matches the OpenAPI BlastOptions schema.
type BlastOptionsBody struct {
	DelayMS         uint64 `json:"delay_ms" minimum:"0" doc:"Base pause between consecutive sends, in milliseconds."`
	JitterMS        uint64 `json:"jitter_ms" minimum:"0" doc:"Random extra pause drawn from 0..=jitter_ms per send."`
	MaxAttempts     uint32 `json:"max_attempts" minimum:"0" doc:"Total send attempts per recipient before it lands in the DLQ."`
	DedupAcrossJobs bool   `json:"dedup_across_jobs" doc:"Skip recipients any previous blast of the same session already delivered to."`
}

// CreateBlastRequest matches the OpenAPI CreateBlastRequest schema.
type CreateBlastRequest struct {
	Endpoint        string     `json:"endpoint" required:"true" example:"text"`
	Body            anyJSON    `json:"body" required:"true"`
	Recipients      []string   `json:"recipients" required:"true"`
	DelayMS         *uint64    `json:"delay_ms,omitempty" nullable:"true" minimum:"0"`
	JitterMS        *uint64    `json:"jitter_ms,omitempty" nullable:"true" minimum:"0"`
	MaxAttempts     *uint32    `json:"max_attempts,omitempty" nullable:"true" minimum:"0"`
	DedupAcrossJobs *bool      `json:"dedup_across_jobs,omitempty" nullable:"true"`
	SendAt          *time.Time `json:"send_at,omitempty" nullable:"true"`
}

// CreateBlastResponse matches the OpenAPI CreateBlastResponse schema.
type CreateBlastResponse struct {
	JobID      string `json:"job_id"`
	Total      int    `json:"total"`
	SkippedDup int    `json:"skipped_dup"`
	Status     string `json:"status"`
}

// BlastJobBody matches the OpenAPI BlastJob schema.
type BlastJobBody struct {
	ID              string           `json:"id"`
	SessionID       string           `json:"session_id"`
	Endpoint        string           `json:"endpoint"`
	Status          string           `json:"status" enum:"pending,running,completed,completed_with_failures,cancelled,failed"`
	Options         BlastOptionsBody `json:"options"`
	Total           int64            `json:"total"`
	SentCount       int64            `json:"sent_count"`
	FailedCount     int64            `json:"failed_count"`
	DLQCount        int64            `json:"dlq_count"`
	SkippedDupCount int64            `json:"skipped_dup_count"`
	SendAt          *time.Time       `json:"send_at"`
	CreatedAt       time.Time        `json:"created_at"`
	StartedAt       *time.Time       `json:"started_at"`
	FinishedAt      *time.Time       `json:"finished_at"`
}

// BlastJobListResponse matches the OpenAPI BlastJobListResponse schema.
type BlastJobListResponse struct {
	Jobs  []BlastJobBody `json:"jobs"`
	Count int            `json:"count"`
}

// BlastRecipientBody matches the OpenAPI BlastRecipient schema.
type BlastRecipientBody struct {
	ID        int64     `json:"id"`
	Recipient string    `json:"recipient"`
	Status    string    `json:"status" enum:"pending,sending,sent,failed,dlq,skipped_dup"`
	Attempts  int64     `json:"attempts"`
	LastError *string   `json:"last_error"`
	MessageID *string   `json:"message_id"`
	UpdatedAt time.Time `json:"updated_at"`
}

// BlastRecipientListResponse matches the OpenAPI BlastRecipientListResponse schema.
type BlastRecipientListResponse struct {
	Recipients []BlastRecipientBody `json:"recipients"`
	Count      int                  `json:"count"`
}

func parseStoredTS(s string) time.Time {
	for _, layout := range []string{"2006-01-02 15:04:05", "2006-01-02 15:04:05.999999999", time.RFC3339Nano} {
		if t, err := time.ParseInLocation(layout, s, time.UTC); err == nil {
			return t.UTC()
		}
	}
	return time.Unix(0, 0).UTC()
}

func parseStoredTSPtr(s *string) *time.Time {
	if s == nil {
		return nil
	}
	t := parseStoredTS(*s)
	return &t
}

func blastJobToBody(r *store.BlastJobRow) BlastJobBody {
	opts := app.DefaultBlastOptions()
	if err := json.Unmarshal([]byte(r.Options), &opts); err != nil {
		opts = app.BlastOptions{}
	}
	return BlastJobBody{
		ID: r.ID, SessionID: r.SessionID, Endpoint: r.Endpoint, Status: r.Status,
		Options: BlastOptionsBody{
			DelayMS: opts.DelayMS, JitterMS: opts.JitterMS,
			MaxAttempts: opts.MaxAttempts, DedupAcrossJobs: opts.DedupAcrossJobs,
		},
		Total: r.Total, SentCount: r.SentCount, FailedCount: r.FailedCount,
		DLQCount: r.DLQCount, SkippedDupCount: r.SkippedDupCount,
		SendAt: parseStoredTSPtr(r.SendAt), CreatedAt: parseStoredTS(r.CreatedAt),
		StartedAt: parseStoredTSPtr(r.StartedAt), FinishedAt: parseStoredTSPtr(r.FinishedAt),
	}
}

func blastJobList(rows []store.BlastJobRow) BlastJobListResponse {
	jobs := make([]BlastJobBody, len(rows))
	for i := range rows {
		jobs[i] = blastJobToBody(&rows[i])
	}
	return BlastJobListResponse{Jobs: jobs, Count: len(jobs)}
}

func blastNotFound(id string) error {
	return &model.NotFoundError{Kind: "Message", ID: "blast job " + id}
}

func registerBlastRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}

	huma.Register(api, huma.Operation{
		OperationID: "create_blast",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/blast",
		Tags:        []string{"blast"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Body      CreateBlastRequest
	}) (*struct{ Body CreateBlastResponse }, error) {
		opts := app.DefaultBlastOptions()
		if v := input.Body.DelayMS; v != nil {
			opts.DelayMS = *v
		}
		if v := input.Body.JitterMS; v != nil {
			opts.JitterMS = *v
		}
		if v := input.Body.MaxAttempts; v != nil {
			opts.MaxAttempts = *v
		}
		if v := input.Body.DedupAcrossJobs; v != nil {
			opts.DedupAcrossJobs = *v
		}
		res, err := a.CreateBlast(ctx, input.SessionID, app.CreateBlastParams{
			Endpoint: input.Body.Endpoint, Body: json.RawMessage(input.Body.Body),
			Recipients: input.Body.Recipients, Options: opts, SendAt: input.Body.SendAt,
		})
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body CreateBlastResponse }{Body: CreateBlastResponse{
			JobID: res.JobID, Total: res.Total, SkippedDup: res.SkippedDup, Status: res.Status,
		}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_session_blasts",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/blasts",
		Tags:        []string{"blast"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		Status    string `query:"status" doc:"Only return jobs with this status."`
	}) (*struct{ Body BlastJobListResponse }, error) {
		rows, err := a.DB.ListBlastJobs(ctx, input.SessionID, input.Status)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		return &struct{ Body BlastJobListResponse }{Body: blastJobList(rows)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "get_blast",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/blasts/{id}",
		Tags:        []string{"blast"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		ID        string `path:"id"`
	}) (*struct{ Body BlastJobBody }, error) {
		row, err := a.DB.GetBlastJobScoped(ctx, input.SessionID, input.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return nil, MapError(a.Logger, blastNotFound(input.ID))
		}
		return &struct{ Body BlastJobBody }{Body: blastJobToBody(row)}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "list_blast_recipients",
		Method:      http.MethodGet,
		Path:        "/api/v1/sessions/{session_id}/blasts/{id}/recipients",
		Tags:        []string{"blast"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		ID        string `path:"id"`
		Status    string `query:"status" doc:"Only return recipients with this status."`
		Limit     int64  `query:"limit" default:"100" doc:"Page size (default 100, max 1000)."`
		Offset    int64  `query:"offset" default:"0" doc:"Rows to skip (default 0)."`
	}) (*struct{ Body BlastRecipientListResponse }, error) {
		row, err := a.DB.GetBlastJobScoped(ctx, input.SessionID, input.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return nil, MapError(a.Logger, blastNotFound(input.ID))
		}
		limit := min(max(input.Limit, 1), 1000)
		offset := max(input.Offset, 0)
		rows, err := a.DB.ListBlastRecipients(ctx, input.ID, input.Status, int(limit), int(offset))
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		out := make([]BlastRecipientBody, len(rows))
		for i, r := range rows {
			out[i] = BlastRecipientBody{
				ID: r.ID, Recipient: r.Recipient, Status: r.Status, Attempts: r.Attempts,
				LastError: r.LastError, MessageID: r.MessageID, UpdatedAt: parseStoredTS(r.UpdatedAt),
			}
		}
		return &struct{ Body BlastRecipientListResponse }{Body: BlastRecipientListResponse{Recipients: out, Count: len(out)}}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "cancel_blast",
		Method:      http.MethodPost,
		Path:        "/api/v1/sessions/{session_id}/blasts/{id}/cancel",
		Tags:        []string{"blast"},
		Security:    sec,
	}, func(ctx context.Context, input *struct {
		SessionID string `path:"session_id"`
		ID        string `path:"id"`
	}) (*struct{ Body BlastJobBody }, error) {
		row, err := a.CancelBlast(ctx, input.SessionID, input.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return nil, MapError(a.Logger, blastNotFound(input.ID))
		}
		return &struct{ Body BlastJobBody }{Body: blastJobToBody(row)}, nil
	})
}
