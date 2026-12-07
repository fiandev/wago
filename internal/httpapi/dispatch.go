package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/app"
	"github.com/fiandev/wago/internal/model"
)

// registerSendDispatch registers typed handlers keyed by endpoint so stored
// bodies can be replayed by the blast worker without going through HTTP.
func registerSendDispatch[T any](api huma.API, a *app.App, endpoint string, send func(ctx context.Context, sessionID string, body T) (model.SendResponse, error)) {
	a.RegisterSendHandler(endpoint, app.SendHandler{
		Validate: func(raw []byte) error {
			var v T
			if err := json.Unmarshal(raw, &v); err != nil {
				return err
			}
			return validateAgainstSchema(api, reflect.TypeFor[T](), raw)
		},
		Send: func(ctx context.Context, sessionID string, raw []byte) (model.SendResponse, error) {
			var v T
			if err := json.Unmarshal(raw, &v); err != nil {
				return model.SendResponse{}, &model.BadRequestError{Message: "stored body no longer deserializes: " + err.Error()}
			}
			return send(ctx, sessionID, v)
		},
	})
}

func registerBasicSendDispatch(api huma.API, a *app.App) {
	registerSendDispatch(api, a, "text", func(ctx context.Context, sid string, b SendTextRequest) (model.SendResponse, error) {
		mentionAll := b.MentionAll != nil && *b.MentionAll
		linkPreview := b.LinkPreview != nil && *b.LinkPreview
		return a.SendText(ctx, sid, b.To, model.SendTextParams{
			Text: b.Text, ReplyTo: b.ReplyTo, ReplyChat: b.ReplyChat, Mentions: b.Mentions,
			FakeReply: b.FakeReply, LinkPreview: linkPreview,
		}, mentionAll)
	})
	registerSendDispatch(api, a, "location", func(ctx context.Context, sid string, b SendLocationRequest) (model.SendResponse, error) {
		return a.SendLocation(ctx, sid, b.To, model.SendLocationParams{
			Latitude: b.Latitude, Longitude: b.Longitude, Name: b.Name, Address: b.Address, ReplyTo: b.ReplyTo,
		})
	})
	registerSendDispatch(api, a, "contact", func(ctx context.Context, sid string, b SendContactRequest) (model.SendResponse, error) {
		return a.SendContact(ctx, sid, b.To, model.SendContactParams{Contact: b.Contact, ReplyTo: b.ReplyTo})
	})
	registerSendDispatch(api, a, "poll", func(ctx context.Context, sid string, b SendPollRequest) (model.SendResponse, error) {
		sel := b.SelectableCount
		if sel <= 0 {
			sel = 1
		}
		return a.SendPoll(ctx, sid, b.To, model.SendPollParams{Question: b.Name, Options: b.Options, SelectableCount: sel})
	})
	registerSendDispatch(api, a, "forward", func(ctx context.Context, sid string, b ForwardMessageRequest) (model.SendResponse, error) {
		return a.ForwardMessage(ctx, sid, b.To, b.Text)
	})
	registerSendDispatch(api, a, "image", func(ctx context.Context, sid string, b SendImageRequest) (model.SendResponse, error) {
		return a.SendImage(ctx, sid, b.To, b.Image, b.Caption, b.ReplyTo, b.FakeReply)
	})
	registerSendDispatch(api, a, "video", func(ctx context.Context, sid string, b SendVideoRequest) (model.SendResponse, error) {
		return a.SendVideo(ctx, sid, b.To, b.Video, b.Caption, b.ReplyTo, b.FakeReply)
	})
	registerSendDispatch(api, a, "audio", func(ctx context.Context, sid string, b SendAudioRequest) (model.SendResponse, error) {
		return a.SendAudio(ctx, sid, b.To, b.Audio, b.PTT, b.Seconds, b.Waveform, b.ReplyTo)
	})
	registerSendDispatch(api, a, "document", func(ctx context.Context, sid string, b SendDocumentRequest) (model.SendResponse, error) {
		return a.SendDocument(ctx, sid, b.To, b.Document, b.Filename, b.Caption, b.ReplyTo, b.FakeReply)
	})
	registerSendDispatch(api, a, "sticker", func(ctx context.Context, sid string, b SendStickerRequest) (model.SendResponse, error) {
		return a.SendSticker(ctx, sid, b.To, b.Sticker, b.Pack, b.Author, b.PackID, b.Emojis, b.ReplyTo)
	})
}

// validateAgainstSchema applies the same schema rules the HTTP layer enforces
// (required fields, enums, bounds) to a stored body.
func validateAgainstSchema(api huma.API, t reflect.Type, raw []byte) error {
	registry := api.OpenAPI().Components.Schemas
	schema := registry.Schema(t, true, "")
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	var res huma.ValidateResult
	huma.Validate(registry, schema, huma.NewPathBuffer([]byte(""), 0), huma.ModeWriteToServer, value, &res)
	if len(res.Errors) == 0 {
		return nil
	}
	msgs := make([]string, 0, len(res.Errors))
	for _, e := range res.Errors {
		msgs = append(msgs, e.Error())
	}
	return fmt.Errorf("%s", strings.Join(msgs, "; "))
}
