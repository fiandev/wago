package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

func parseOptionalInt64(raw string) (*int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, nil
	}
	v, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return nil, &model.BadRequestError{Message: fmt.Sprintf("invalid integer parameter %q", raw)}
	}
	return &v, nil
}

func registerStoreRoutes(api huma.API, a *app.App) {
	sec := []map[string][]string{{"bearer_auth": {}}}
	const base = "/api/v1/sessions/{session_id}/store"

	huma.Register(api, huma.Operation{
		OperationID: "chats",
		Method:      http.MethodGet,
		Path:        base + "/chats",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Archived  bool   `query:"archived" default:"true"`
		Limit     int64  `query:"limit" default:"10000"`
	}) (*struct{ Body []model.WireChat }, error) {
		rows, err := a.StoreChats(ctx, in.SessionID, in.Archived, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireChat{}
		}
		return &struct{ Body []model.WireChat }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "chat",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body any }, error) {
		row, err := a.StoreChat(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return &struct{ Body any }{Body: nil}, nil
		}
		return &struct{ Body any }{Body: row}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "messages",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/messages",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		BeforeMs  string `query:"before_ms"`
		BeforeSeq string `query:"before_seq"`
		Limit     int64  `query:"limit" default:"50"`
	}) (*struct{ Body []model.WireMessage }, error) {
		beforeMs, err := parseOptionalInt64(in.BeforeMs)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		beforeSeq, err := parseOptionalInt64(in.BeforeSeq)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		rows, err := a.StoreMessages(ctx, in.SessionID, in.JID, beforeMs, beforeSeq, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "message",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/messages/{id}",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		ID        string `path:"id"`
	}) (*struct{ Body any }, error) {
		row, err := a.StoreMessage(ctx, in.SessionID, in.JID, in.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return &struct{ Body any }{Body: nil}, nil
		}
		return &struct{ Body any }{Body: row}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "reactions",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/messages/{id}/reactions",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		ID        string `path:"id"`
	}) (*struct{ Body []model.WireReaction }, error) {
		rows, err := a.StoreReactions(ctx, in.SessionID, in.JID, in.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireReaction{}
		}
		return &struct{ Body []model.WireReaction }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "receipts",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/messages/{id}/receipts",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		ID        string `path:"id"`
	}) (*struct{ Body []model.WireReceipt }, error) {
		rows, err := a.StoreReceipts(ctx, in.SessionID, in.JID, in.ID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireReceipt{}
		}
		return &struct{ Body []model.WireReceipt }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "kinds",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/kinds",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Kinds     string `query:"kinds" required:"true"`
		Limit     int64  `query:"limit" default:"200"`
	}) (*struct{ Body []model.WireMessage }, error) {
		rows, err := a.StoreKinds(ctx, in.SessionID, in.JID, in.Kinds, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "links",
		Method:      http.MethodGet,
		Path:        base + "/chats/{jid}/links",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
		Limit     int64  `query:"limit" default:"200"`
	}) (*struct{ Body []model.WireMessage }, error) {
		rows, err := a.StoreLinks(ctx, in.SessionID, in.JID, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "recent",
		Method:      http.MethodGet,
		Path:        base + "/recent",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Kinds     string `query:"kinds" required:"true"`
		Limit     int64  `query:"limit" default:"200"`
	}) (*struct{ Body []model.WireMessage }, error) {
		rows, err := a.StoreRecent(ctx, in.SessionID, in.Kinds, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "starred",
		Method:      http.MethodGet,
		Path:        base + "/starred",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Limit     int64  `query:"limit" default:"500"`
	}) (*struct{ Body []model.WireMessage }, error) {
		rows, err := a.StoreStarred(ctx, in.SessionID, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "search",
		Method:      http.MethodGet,
		Path:        base + "/search",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		Q         string `query:"q" required:"true"`
		Chat      string `query:"chat"`
		Limit     int64  `query:"limit" default:"50"`
	}) (*struct{ Body []model.WireMessage }, error) {
		var chatPtr *string
		if strings.TrimSpace(in.Chat) != "" {
			c := in.Chat
			chatPtr = &c
		}
		rows, err := a.StoreSearch(ctx, in.SessionID, in.Q, chatPtr, in.Limit)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireMessage{}
		}
		return &struct{ Body []model.WireMessage }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "contacts",
		Method:      http.MethodGet,
		Path:        base + "/contacts",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*struct{ Body []model.WireContact }, error) {
		rows, err := a.StoreContacts(ctx, in.SessionID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if rows == nil {
			rows = []model.WireContact{}
		}
		return &struct{ Body []model.WireContact }{Body: rows}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "contact",
		Method:      http.MethodGet,
		Path:        base + "/contacts/{jid}",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
		JID       string `path:"jid"`
	}) (*struct{ Body any }, error) {
		row, err := a.StoreContact(ctx, in.SessionID, in.JID)
		if err != nil {
			return nil, MapError(a.Logger, err)
		}
		if row == nil {
			return &struct{ Body any }{Body: nil}, nil
		}
		return &struct{ Body any }{Body: row}, nil
	})

	huma.Register(api, huma.Operation{
		OperationID: "events",
		Method:      http.MethodGet,
		Path:        base + "/events",
		Summary:     "Store changes and realtime signals for one session, as they happen.\nSurvives reconnects: when the session's store or client goes away the\nstream waits for the new ones.",
		Tags:        []string{"store"},
		Security:    sec,
	}, func(ctx context.Context, in *struct {
		SessionID string `path:"session_id"`
	}) (*huma.StreamResponse, error) {
		return &huma.StreamResponse{
			Body: func(hctx huma.Context) {
				hctx.SetHeader("Content-Type", "text/event-stream")
				hctx.SetHeader("Cache-Control", "no-cache")
				hctx.SetHeader("Connection", "keep-alive")
				w := hctx.BodyWriter()
				flusher, _ := w.(http.Flusher)

				sendData := func(ev model.WireEvent) bool {
					b, err := json.Marshal(ev)
					if err != nil {
						return true
					}
					if _, err := fmt.Fprintf(w, "data: %s\n\n", b); err != nil {
						return false
					}
					if flusher != nil {
						flusher.Flush()
					}
					return true
				}

				evCh, unsub := a.SubscribeStoreEvents(in.SessionID)
				defer unsub()

				if a.StoreSessionConnected(in.SessionID) {
					if !sendData(model.WireEvent{Type: "chats"}) {
						return
					}
				}

				keepalive := time.NewTicker(15 * time.Second)
				defer keepalive.Stop()

				for {
					select {
					case <-ctx.Done():
						return
					case <-keepalive.C:
						if _, err := fmt.Fprint(w, ": keep-alive\n\n"); err != nil {
							return
						}
						if flusher != nil {
							flusher.Flush()
						}
					case ev, ok := <-evCh:
						if !ok {
							return
						}
						if !sendData(ev) {
							return
						}
					}
				}
			},
		}, nil
	})
}
