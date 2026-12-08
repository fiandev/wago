package app

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"time"

	"github.com/google/uuid"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

const (
	blastBatchSize     = 50
	blastProgressEvery = 25
)

// Blast job and recipient statuses.
const (
	BlastPending              = "pending"
	BlastRunning              = "running"
	BlastCompleted            = "completed"
	BlastCompletedWithFailure = "completed_with_failures"
	BlastCancelled            = "cancelled"
	BlastFailed               = "failed"

	BlastRecipientSkippedDup = "skipped_dup"
)

// BlastOptions are the per-job pacing, retry and dedup knobs stored with the job.
type BlastOptions struct {
	DelayMS         uint64 `json:"delay_ms"`
	JitterMS        uint64 `json:"jitter_ms"`
	MaxAttempts     uint32 `json:"max_attempts"`
	DedupAcrossJobs bool   `json:"dedup_across_jobs"`
}

// DefaultBlastOptions returns the defaults applied to unset knobs.
func DefaultBlastOptions() BlastOptions {
	return BlastOptions{DelayMS: 1000, JitterMS: 0, MaxAttempts: 3}
}

// BlastIsTerminal reports whether a job status can no longer change by itself.
func BlastIsTerminal(status string) bool {
	switch status {
	case BlastCompleted, BlastCompletedWithFailure, BlastCancelled, BlastFailed:
		return true
	}
	return false
}

// CreateBlastParams carries a validated create-blast request.
type CreateBlastParams struct {
	Endpoint   string
	Body       json.RawMessage
	Recipients []string
	Options    BlastOptions
	SendAt     *time.Time
}

// CreateBlastResult mirrors CreateBlastResponse.
type CreateBlastResult struct {
	JobID      string
	Total      int
	SkippedDup int
	Status     string
}

// CreateBlast stores a job and its recipient rows; delivery is asynchronous.
func (a *App) CreateBlast(ctx context.Context, sessionID string, p CreateBlastParams) (CreateBlastResult, error) {
	if err := a.ensureSessionExists(ctx, sessionID); err != nil {
		return CreateBlastResult{}, err
	}
	if err := a.ValidateSendBody(p.Endpoint, p.Body); err != nil {
		return CreateBlastResult{}, &model.BadRequestError{Message: err.Error()}
	}
	if len(p.Recipients) == 0 {
		return CreateBlastResult{}, &model.BadRequestError{Message: "recipients must not be empty"}
	}

	var bad, accepted, all []string
	seen := make(map[string]struct{}, len(p.Recipients))
	skippedDup := 0
	for _, raw := range p.Recipients {
		jid, err := model.ParseJID(raw)
		if err != nil {
			bad = append(bad, raw)
			continue
		}
		canonical := jid.String()
		if _, dup := seen[canonical]; dup {
			skippedDup++
			continue
		}
		seen[canonical] = struct{}{}
		accepted = append(accepted, canonical)
		all = append(all, canonical)
	}
	if len(bad) > 0 {
		return CreateBlastResult{}, &model.BadRequestError{Message: "invalid recipients: " + joinComma(bad)}
	}

	var alreadySent map[string]struct{}
	if p.Options.DedupAcrossJobs && len(accepted) > 0 {
		var err error
		alreadySent, err = a.DB.BlastAlreadySent(ctx, sessionID, accepted)
		if err != nil {
			return CreateBlastResult{}, err
		}
		kept := accepted[:0:0]
		for _, r := range accepted {
			if _, sent := alreadySent[r]; !sent {
				kept = append(kept, r)
			}
		}
		skippedDup += len(accepted) - len(kept)
		accepted = kept
	}

	optsJSON, err := json.Marshal(p.Options)
	if err != nil {
		return CreateBlastResult{}, fmt.Errorf("serialize blast options: %w", err)
	}
	id := uuid.NewString()
	if err := a.DB.InsertBlastJob(ctx, id, sessionID, p.Endpoint, string(p.Body), string(optsJSON), int64(len(accepted)), int64(skippedDup), p.SendAt); err != nil {
		return CreateBlastResult{}, err
	}
	rows := make([]store.BlastRecipientInsert, 0, len(all))
	for _, r := range all {
		status := BlastPending
		if _, skip := alreadySent[r]; skip {
			status = BlastRecipientSkippedDup
		}
		rows = append(rows, store.BlastRecipientInsert{Recipient: r, Status: status})
	}
	if err := a.DB.InsertBlastRecipients(ctx, id, sessionID, rows); err != nil {
		return CreateBlastResult{}, err
	}
	return CreateBlastResult{JobID: id, Total: len(accepted), SkippedDup: skippedDup, Status: BlastPending}, nil
}

func joinComma(s []string) string {
	out := ""
	for i, v := range s {
		if i > 0 {
			out += ", "
		}
		out += v
	}
	return out
}

// CancelBlast cancels a pending or running job and returns the updated row.
func (a *App) CancelBlast(ctx context.Context, sessionID, id string) (*store.BlastJobRow, error) {
	row, err := a.DB.GetBlastJobScoped(ctx, sessionID, id)
	if err != nil {
		return nil, err
	}
	if row == nil {
		return nil, &model.NotFoundError{Kind: "Message", ID: "blast job " + id}
	}
	if BlastIsTerminal(row.Status) {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("blast job %s is %s, only pending or running jobs can be cancelled", id, row.Status)}
	}
	ok, err := a.DB.CancelBlastJob(ctx, sessionID, id)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("blast job %s changed state concurrently; try again", id)}
	}
	return a.DB.GetBlastJobScoped(ctx, sessionID, id)
}

// RunBlastWorker is the single sequential blast worker; it blocks until ctx is cancelled.
func (a *App) RunBlastWorker(ctx context.Context) {
	poll := a.Config.BlastPoll
	if poll <= 0 {
		poll = time.Second
	}
	ticker := time.NewTicker(poll)
	defer ticker.Stop()
	a.Logger.Info("blast worker started", "poll_ms", poll.Milliseconds())
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := a.blastTick(ctx); err != nil && ctx.Err() == nil {
				a.Logger.Warn("blast tick failed", "error", err)
			}
		}
	}
}

func (a *App) blastTick(ctx context.Context) error {
	job, err := a.DB.RunningBlast(ctx)
	if err != nil {
		return err
	}
	if job != nil {
		return a.processBlastJob(ctx, job)
	}
	job, err = a.DB.ClaimNextDueBlast(ctx)
	if err != nil || job == nil {
		return err
	}
	if err := a.DB.ResetSendingBlastRecipients(ctx, job.ID); err != nil {
		return err
	}
	return a.processBlastJob(ctx, job)
}

func (a *App) processBlastJob(ctx context.Context, job *store.BlastJobRow) error {
	opts := DefaultBlastOptions()
	_ = json.Unmarshal([]byte(job.Options), &opts)
	maxAttempts := int64(max(opts.MaxAttempts, 1))

	if !json.Valid([]byte(job.Body)) {
		a.Logger.Warn("blast job body is not valid JSON; failing the job", "job", job.ID)
		if err := a.DB.FinishBlastJob(ctx, job.ID, BlastFailed); err != nil {
			return err
		}
		a.broadcastBlastCompleted(ctx, job.ID, job.SessionID, BlastFailed)
		return nil
	}

	sinceProgress := 0
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		status, err := a.DB.BlastJobStatus(ctx, job.ID)
		if err != nil {
			return err
		}
		if status != BlastRunning {
			a.Logger.Info("blast job no longer running; worker stops", "job", job.ID, "status", status)
			return nil
		}
		batch, err := a.DB.PendingBlastRecipients(ctx, job.ID, blastBatchSize)
		if err != nil {
			return err
		}
		if len(batch) == 0 {
			return a.finalizeBlastJob(ctx, job.ID, job.SessionID)
		}
		for _, rec := range batch {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if err := a.DB.MarkBlastRecipientSending(ctx, job.ID, rec.Recipient); err != nil {
				return err
			}
			body, err := buildBlastRecipientBody(job.Body, rec.Recipient)
			if err != nil {
				return err
			}
			resp, sendErr := a.DispatchSend(ctx, job.SessionID, job.Endpoint, body)
			if sendErr == nil {
				msgID := ""
				if resp.MessageID != nil {
					msgID = *resp.MessageID
				}
				if err := a.DB.MarkBlastRecipientSent(ctx, job.ID, rec.Recipient, msgID); err != nil {
					return err
				}
				if err := a.DB.BumpBlastCounter(ctx, job.ID, "sent_count"); err != nil {
					return err
				}
				sinceProgress++
				if sinceProgress >= blastProgressEvery {
					sinceProgress = 0
					a.broadcastBlastProgress(ctx, job.ID, job.SessionID)
				}
			} else {
				if err := a.DB.BumpBlastCounter(ctx, job.ID, "failed_count"); err != nil {
					return err
				}
				if rec.Attempts+1 < maxAttempts {
					err = a.DB.MarkBlastRecipientRetry(ctx, job.ID, rec.Recipient, sendErr.Error())
				} else {
					if err = a.DB.MarkBlastRecipientDLQ(ctx, job.ID, rec.Recipient, sendErr.Error()); err == nil {
						err = a.DB.BumpBlastCounter(ctx, job.ID, "dlq_count")
					}
				}
				if err != nil {
					return err
				}
			}
			if err := sleepCtx(ctx, blastSendDelay(opts)); err != nil {
				return err
			}
		}
	}
}

func (a *App) finalizeBlastJob(ctx context.Context, jobID, sessionID string) error {
	final := BlastCompleted
	if row, err := a.DB.GetBlastJob(ctx, jobID); err != nil {
		return err
	} else if row != nil && row.DLQCount > 0 {
		final = BlastCompletedWithFailure
	}
	if err := a.DB.FinishBlastJob(ctx, jobID, final); err != nil {
		return err
	}
	a.broadcastBlastCompleted(ctx, jobID, sessionID, final)
	return nil
}

func (a *App) blastCounters(ctx context.Context, jobID string) map[string]any {
	row, err := a.DB.GetBlastJob(ctx, jobID)
	if err != nil || row == nil {
		return map[string]any{}
	}
	return map[string]any{
		"total":             row.Total,
		"sent_count":        row.SentCount,
		"failed_count":      row.FailedCount,
		"dlq_count":         row.DLQCount,
		"skipped_dup_count": row.SkippedDupCount,
	}
}

func (a *App) broadcastBlastProgress(ctx context.Context, jobID, sessionID string) {
	a.broadcastRawEvent(sessionID, string(model.EventBlastProgress), map[string]any{
		"job_id":     jobID,
		"session_id": sessionID,
		"counters":   a.blastCounters(ctx, jobID),
	})
}

func (a *App) broadcastBlastCompleted(ctx context.Context, jobID, sessionID, status string) {
	a.broadcastRawEvent(sessionID, string(model.EventBlastCompleted), map[string]any{
		"job_id":     jobID,
		"session_id": sessionID,
		"status":     status,
		"counters":   a.blastCounters(ctx, jobID),
	})
}

// broadcastRawEvent fans out an event whose payload is the bare JSON object (no envelope).
func (a *App) broadcastRawEvent(sessionID, event string, payload any) {
	b, err := json.Marshal(payload)
	if err != nil {
		return
	}
	rt := a.Sessions.Get(sessionID)
	if rt == nil {
		return
	}
	rt.BroadcastEvent(string(b))
	if a.Webhooks != nil {
		a.Webhooks.Enqueue(sessionID, event, rt.GetWebhooks(), string(b))
	}
	a.publishNATS(sessionID, event, string(b))
}

// buildBlastRecipientBody rewrites a stored body for one recipient: `to` becomes
// the recipient and `send_at` is forced to null.
func buildBlastRecipientBody(body, recipient string) ([]byte, error) {
	var obj map[string]any
	if err := json.Unmarshal([]byte(body), &obj); err != nil {
		return nil, fmt.Errorf("decode stored blast body: %w", err)
	}
	obj["to"] = recipient
	obj["send_at"] = nil
	return json.Marshal(obj)
}

func blastSendDelay(o BlastOptions) time.Duration {
	jitter := uint64(0)
	if o.JitterMS > 0 {
		jitter = rand.Uint64N(o.JitterMS + 1)
	}
	return time.Duration(o.DelayMS+jitter) * time.Millisecond
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
