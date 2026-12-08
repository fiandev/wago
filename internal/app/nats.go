package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/natsbus"
)

func (a *App) initNATS() {
	if a.Config == nil || strings.TrimSpace(a.Config.NATSURL) == "" {
		if a.Logger != nil {
			a.Logger.Info("NATS not configured (NATS_URL not set). Running without NATS.")
		}
		return
	}

	cfg := natsbus.Config{
		URL:              a.Config.NATSURL,
		EventsStream:     a.Config.NATSEventsStream,
		SendStream:       a.Config.NATSSendStream,
		EventsMaxAgeDays: a.Config.NATSEventsMaxAgeDays,
		SendMaxAgeDays:   a.Config.NATSSendMaxAgeDays,
		Token:            a.Config.NATSToken,
		CredsFile:        a.Config.NATSCredsFile,
	}

	if a.Logger != nil {
		a.Logger.Info("connecting to NATS", "url", cfg.URL)
	}

	ctx, cancel := context.WithTimeout(a.sessionRootContext(), 10*time.Second)
	defer cancel()

	mgr, err := natsbus.Connect(ctx, cfg, a.Logger)
	if err != nil {
		if a.Logger != nil {
			a.Logger.Error("failed to connect to NATS; continuing without NATS", "error", err)
		}
		return
	}

	if err := mgr.EnsureStreams(ctx); err != nil {
		if a.Logger != nil {
			a.Logger.Error("failed to initialize NATS streams; continuing without NATS", "error", err)
		}
		mgr.Close()
		return
	}

	a.SetNATS(mgr)
	if a.Logger != nil {
		a.Logger.Info("NATS JetStream initialized")
	}
}

func (a *App) startNATS(ctx context.Context) {
	b := a.getNATS()
	if b == nil {
		return
	}
	if err := b.Start(ctx, a.handleNATSSend); err != nil && a.Logger != nil {
		a.Logger.Error("failed to start NATS workers", "error", err)
	}
}

func (a *App) stopNATS() {
	b := a.getNATS()
	if b != nil {
		b.Close()
	}
}

// SetNATS installs a NATS backend (production Manager or test fake).
func (a *App) SetNATS(b natsbus.Backend) {
	a.natsMu.Lock()
	a.nats = b
	a.natsMu.Unlock()
}

func (a *App) getNATS() natsbus.Backend {
	a.natsMu.RLock()
	defer a.natsMu.RUnlock()
	return a.nats
}

func (a *App) publishNATS(sessionID, eventType, payload string) {
	b := a.getNATS()
	if b != nil {
		b.EnqueueEvent(sessionID, eventType, payload)
	}
}

// NATSStatus returns the current NATS JetStream connection and stream status.
func (a *App) NATSStatus(ctx context.Context) natsbus.StatusResponse {
	b := a.getNATS()
	if b == nil {
		return natsbus.DisabledStatus()
	}
	return b.Status(ctx)
}

// NATSListConsumers returns the consumer count for streamName.
func (a *App) NATSListConsumers(ctx context.Context, streamName string) (int, error) {
	b := a.getNATS()
	if b == nil {
		return 0, errors.New("NATS error: NATS is not enabled")
	}
	return b.ListConsumers(ctx, streamName)
}

// NATSPurgeStream removes all messages from streamName.
func (a *App) NATSPurgeStream(ctx context.Context, streamName string) error {
	b := a.getNATS()
	if b == nil {
		return errors.New("NATS error: NATS is not enabled")
	}
	return b.PurgeStream(ctx, streamName)
}

func (a *App) handleNATSSend(ctx context.Context, sessionID string, payload []byte) (natsbus.SendResult, error) {
	cmd, err := natsbus.DecodeOutboundCommand(payload)
	if err != nil {
		return natsbus.SendResult{}, err
	}

	msgID, sendErr := a.dispatchNATSCommand(ctx, sessionID, cmd)
	now := time.Now().UTC().Unix()
	if sendErr == nil {
		return natsbus.SendResult{
			RequestID: cmd.RequestID,
			Success:   true,
			MessageID: &msgID,
			Timestamp: now,
		}, nil
	}

	var ncl *model.NewChatLimitError
	if errors.As(sendErr, &ncl) {
		errMsg := sendErr.Error()
		return natsbus.SendResult{
			RequestID: cmd.RequestID,
			Success:   false,
			Error:     &errMsg,
			Timestamp: now,
		}, nil
	}
	return natsbus.SendResult{}, sendErr
}

func (a *App) dispatchNATSCommand(ctx context.Context, sessionID string, cmd *natsbus.OutboundCommand) (string, error) {
	var resp model.SendResponse
	var err error

	switch cmd.Type {
	case "text":
		lp := cmd.LinkPreview != nil && *cmd.LinkPreview
		resp, err = a.SendText(ctx, sessionID, cmd.To, model.SendTextParams{
			Text: cmd.Text, ReplyTo: cmd.ReplyTo, LinkPreview: lp,
		}, false)
	case "image":
		if cmd.Image == nil {
			return "", fmt.Errorf("missing image field")
		}
		resp, err = a.SendImage(ctx, sessionID, cmd.To, *cmd.Image, cmd.Caption, cmd.ReplyTo, nil)
	case "video":
		if cmd.Video == nil {
			return "", fmt.Errorf("missing video field")
		}
		resp, err = a.SendVideo(ctx, sessionID, cmd.To, *cmd.Video, cmd.Caption, cmd.ReplyTo, nil)
	case "audio":
		if cmd.Audio == nil {
			return "", fmt.Errorf("missing audio field")
		}
		resp, err = a.SendAudio(ctx, sessionID, cmd.To, *cmd.Audio, cmd.PTT, nil, nil, cmd.ReplyTo)
	case "document":
		if cmd.Document == nil {
			return "", fmt.Errorf("missing document field")
		}
		resp, err = a.SendDocument(ctx, sessionID, cmd.To, *cmd.Document, cmd.Filename, cmd.Caption, cmd.ReplyTo, nil)
	case "sticker":
		if cmd.Sticker == nil {
			return "", fmt.Errorf("missing sticker field")
		}
		resp, err = a.SendSticker(ctx, sessionID, cmd.To, *cmd.Sticker, cmd.Pack, cmd.Author, cmd.PackID, cmd.Emojis, cmd.ReplyTo)
	case "location":
		resp, err = a.SendLocation(ctx, sessionID, cmd.To, model.SendLocationParams{
			Latitude: cmd.Latitude, Longitude: cmd.Longitude, Name: strPtrIfNonEmpty(cmd.Name), Address: cmd.Address, ReplyTo: cmd.ReplyTo,
		})
	case "contact":
		if cmd.Contact == nil {
			return "", fmt.Errorf("missing contact field")
		}
		resp, err = a.SendContact(ctx, sessionID, cmd.To, model.SendContactParams{
			Contact: *cmd.Contact, ReplyTo: cmd.ReplyTo,
		})
	case "reaction":
		resp, err = a.SendReaction(ctx, sessionID, cmd.To, cmd.MessageID, cmd.Emoji)
	case "poll":
		sel := cmd.SelectableCount
		if sel <= 0 {
			sel = 1
		}
		resp, err = a.SendPoll(ctx, sessionID, cmd.To, model.SendPollParams{
			Question: cmd.Name, Options: cmd.Options, SelectableCount: sel,
		})
	case "buttons":
		ct := cmd.ContentText
		resp, err = a.SendRich(ctx, sessionID, cmd.To, "buttons", model.SendButtonsParams{
			To: cmd.To, ContentText: cmd.ContentText, Buttons: cmd.Buttons, HeaderText: cmd.HeaderText, Footer: cmd.Footer, ReplyTo: cmd.ReplyTo,
		}, &ct, cmd.ReplyTo, true)
	case "list":
		t := cmd.Title
		resp, err = a.SendRich(ctx, sessionID, cmd.To, "list", model.SendListParams{
			To: cmd.To, Title: cmd.Title, Description: cmd.Description, ButtonText: cmd.ButtonText, Sections: cmd.Sections, Footer: cmd.Footer, ReplyTo: cmd.ReplyTo,
		}, &t, cmd.ReplyTo, true)
	case "interactive":
		bt := cmd.BodyText
		resp, err = a.SendRich(ctx, sessionID, cmd.To, "interactive", model.SendInteractiveParams{
			To: cmd.To, BodyText: cmd.BodyText, Buttons: cmd.NativeButtons, FooterText: cmd.FooterText, ReplyTo: cmd.ReplyTo,
		}, &bt, cmd.ReplyTo, true)
	case "revoke":
		if err := a.RevokeMessage(ctx, sessionID, cmd.To, cmd.MessageID, cmd.OriginalSender); err != nil {
			return "", err
		}
		return cmd.MessageID, nil
	case "edit":
		mr, err := a.EditMessage(ctx, sessionID, cmd.To, cmd.MessageID, cmd.Text)
		if err != nil {
			return "", err
		}
		return mr.MessageID, nil
	case "read":
		if err := a.MarkAsRead(ctx, sessionID, cmd.ChatJID, cmd.Sender, cmd.MessageIDs); err != nil {
			return "", err
		}
		return "read", nil
	default:
		return "", fmt.Errorf("unknown command type: %s", cmd.Type)
	}

	if err != nil {
		return "", err
	}
	if resp.MessageID != nil {
		return *resp.MessageID, nil
	}
	return "", nil
}

func strPtrIfNonEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
