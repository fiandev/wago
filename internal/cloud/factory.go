package cloud

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
)

// SessionClient pairs a Client with one session's credentials. Feature
// handlers receive it from app.CloudClient and never need to touch the raw
// access token themselves.
type SessionClient struct {
	client *Client
	creds  Credentials
}

// NewSessionClient binds credentials to a client.
func NewSessionClient(client *Client, creds Credentials) *SessionClient {
	if client == nil {
		client = New(Config{})
	}
	return &SessionClient{client: client, creds: creds}
}

// Credentials returns a copy of the bound credentials (callers should not need
// the secret; it is exposed only for webhook/flow plumbing that Meta defines).
func (s *SessionClient) Credentials() Credentials { return s.creds }

// PhoneNumberID returns the Meta phone number ID for this session.
func (s *SessionClient) PhoneNumberID() string { return s.creds.PhoneNumberID }

// MessagesPath is the relative Graph path for message sends,
// "{phone_number_id}/messages".
func (s *SessionClient) MessagesPath() string {
	return strings.Trim(s.creds.PhoneNumberID, "/") + "/messages"
}

// Do performs one Graph request with this session's credentials.
func (s *SessionClient) Do(ctx context.Context, req Request) (json.RawMessage, error) {
	return s.client.Do(ctx, s.creds, req)
}

// Get is the bound-credential form of Client.Get.
func (s *SessionClient) Get(ctx context.Context, path string, query url.Values) (json.RawMessage, error) {
	return s.client.Get(ctx, s.creds, path, query)
}

// Post is the bound-credential form of Client.Post.
func (s *SessionClient) Post(ctx context.Context, path string, query url.Values, body any) (json.RawMessage, error) {
	return s.client.Post(ctx, s.creds, path, query, body)
}

// PostJSON is the bound-credential form of Client.PostJSON.
func (s *SessionClient) PostJSON(ctx context.Context, path string, query url.Values, body any) (json.RawMessage, error) {
	return s.client.PostJSON(ctx, s.creds, path, query, body)
}

// Delete is the bound-credential form of Client.Delete.
func (s *SessionClient) Delete(ctx context.Context, path string, query url.Values, body any) (json.RawMessage, error) {
	return s.client.Delete(ctx, s.creds, path, query, body)
}

// PostMultipart is the bound-credential form of Client.PostMultipart.
func (s *SessionClient) PostMultipart(ctx context.Context, path string, query url.Values, mp *Multipart) (json.RawMessage, error) {
	return s.client.PostMultipart(ctx, s.creds, path, query, mp)
}

// RawUpload is the bound-credential form of Client.RawUpload.
func (s *SessionClient) RawUpload(ctx context.Context, absoluteURL string, headers map[string]string, body []byte, contentType string) (json.RawMessage, error) {
	return s.client.RawUpload(ctx, s.creds, absoluteURL, headers, body, contentType)
}

// Factory builds SessionClients sharing one HTTP transport and config.
type Factory struct {
	client *Client
}

// NewFactory builds a Factory. The zero Config is valid.
func NewFactory(cfg Config) *Factory {
	return &Factory{client: New(cfg)}
}

// Client returns the shared Graph client (used by flows/webhook plumbing that
// needs absolute-URL calls without a session-bound wrapper).
func (f *Factory) Client() *Client {
	if f == nil || f.client == nil {
		return New(Config{})
	}
	return f.client
}

// NewSessionClient binds creds to the shared client.
func (f *Factory) NewSessionClient(creds Credentials) *SessionClient {
	return NewSessionClient(f.Client(), creds)
}
