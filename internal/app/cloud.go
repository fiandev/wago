package app

import (
	"context"
	"errors"
	"fmt"

	"github.com/fiandev/wago/internal/cloud"
	"github.com/fiandev/wago/internal/model"
	"github.com/fiandev/wago/internal/store"
)

// CloudClient resolves a session's Cloud API credentials and returns a
// request-bound client. The shared guard keeps every cloud feature consistent:
//
//   - unknown session -> the same session-not-found error the Web surface uses;
//   - provider != whatsapp_cloud -> 400 "Not a whatsapp_cloud session";
//   - missing token/phone-number id -> 400.
//
// Cloud sessions never go through lifecycle.go (it deliberately rejects them);
// credentials are read straight from the store.
func (a *App) CloudClient(ctx context.Context, sessionID string) (*cloud.SessionClient, error) {
	sess, err := a.DB.GetSession(ctx, sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, &model.NotFoundError{Kind: "Session", ID: sessionID}
	}
	if sess.Provider != model.ProviderCloud {
		return nil, &model.BadRequestError{Message: "Not a whatsapp_cloud session"}
	}

	creds, err := a.DB.GetCloudCredentials(ctx, sessionID)
	if err != nil {
		if errors.Is(err, store.ErrNoCloudCredentials) {
			return nil, &model.BadRequestError{Message: missingCloudCredentialsMessage(sessionID)}
		}
		return nil, fmt.Errorf("load cloud credentials: %w", err)
	}
	if creds.AccessToken == "" || creds.PhoneNumberID == "" {
		return nil, &model.BadRequestError{Message: missingCloudCredentialsMessage(sessionID)}
	}

	return a.Cloud.NewSessionClient(cloud.Credentials{
		AccessToken:   creds.AccessToken,
		PhoneNumberID: creds.PhoneNumberID,
		WABAID:        creds.WABAID,
	}), nil
}

func missingCloudCredentialsMessage(sessionID string) string {
	return "Cloud credentials are not configured for session: " + sessionID
}
