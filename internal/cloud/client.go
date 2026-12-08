// Package cloud implements the outbound WhatsApp Cloud API (Meta Graph API)
// transport. Every call is a plain authenticated REST request; there is no
// persistent connection to maintain, unlike the whatsapp_web protocol client.
package cloud

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

// Defaults matching the Rust baseline (src/cloud/client.rs).
const (
	DefaultBaseURL            = "https://graph.facebook.com"
	DefaultVersion            = "v21.0"
	DefaultTimeout            = 30 * time.Second
	DefaultMaxResponseBytes   = int64(8 << 20) // 8 MiB
	defaultContentTypeJSON    = "application/json"
	defaultContentTypeBinary  = "application/octet-stream"
	defaultMultipartFieldName = "file"
)

// Config controls a Client. The zero value is usable: New fills in default
// base URL, API version, timeout and response cap.
type Config struct {
	// BaseURL is the Graph host root, e.g. https://graph.facebook.com.
	BaseURL string
	// Version is the Graph API version segment, e.g. v21.0.
	Version string
	// Timeout bounds each request (including body read). Zero uses DefaultTimeout.
	Timeout time.Duration
	// MaxResponseBytes caps how much of a response body is read. Zero uses
	// DefaultMaxResponseBytes.
	MaxResponseBytes int64
	// HTTPClient is injectable for tests. When nil a plain http.Client is used;
	// per-request timeouts come from Timeout, not http.Client.Timeout.
	HTTPClient *http.Client
}

// Credentials is the minimum set of per-session Cloud API secrets needed to
// sign requests. They are loaded from the sessions table and never serialized
// into SessionInfo.
type Credentials struct {
	AccessToken   string
	PhoneNumberID string
	WABAID        string
}

// APIError is returned when Meta answers with a non-2xx status. The message
// format mirrors the Rust API error ("Meta rejected the request (<status>):
// <body>"). Transport failures are returned as wrapped errors instead, so
// callers can tell a network problem from a Graph rejection; 5xx responses
// remain APIError values with Status >= 500.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Meta rejected the request (%d): %s", e.Status, e.Body)
}

// MultipartFile is one binary part of a multipart/form-data request.
type MultipartFile struct {
	Field       string
	Filename    string
	ContentType string
	Data        []byte
}

// Multipart describes a multipart/form-data body. Fields are emitted in
// lexicographic order so requests are deterministic in tests; files keep the
// caller's slice order.
type Multipart struct {
	Fields map[string]string
	Files  []MultipartFile
}

// Request is the method-agnostic description of one Graph call.
//
// Path is relative to /{version}/ (e.g. "123/messages"). AbsoluteURL bypasses
// the base URL and version prefix entirely; Meta's resumable-upload endpoint
// returns absolute URLs that must be used verbatim.
type Request struct {
	Method      string
	Path        string
	AbsoluteURL string
	Query       url.Values
	JSON        any
	RawBody     []byte
	ContentType string
	// Headers override the defaults set by Do, including Authorization. This
	// lets callers send Meta's "OAuth <token>" scheme for resumable uploads.
	Headers   map[string]string
	Multipart *Multipart
}

// Client sends Graph API requests bound to one base URL/version/timeout.
// A Client is safe for concurrent use; credentials are passed per call.
type Client struct {
	baseURL          string
	version          string
	timeout          time.Duration
	maxResponseBytes int64
	http             *http.Client
}

// New builds a Client, applying defaults for omitted Config fields.
func New(cfg Config) *Client {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	version := strings.Trim(strings.TrimSpace(cfg.Version), "/")
	if version == "" {
		version = DefaultVersion
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	maxBytes := cfg.MaxResponseBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxResponseBytes
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{
		baseURL:          baseURL,
		version:          version,
		timeout:          timeout,
		maxResponseBytes: maxBytes,
		http:             httpClient,
	}
}

// BaseURL returns the configured Graph root without a trailing slash.
func (c *Client) BaseURL() string { return c.baseURL }

// Version returns the configured Graph API version segment.
func (c *Client) Version() string { return c.version }

// Do performs one Graph request and returns Meta's JSON body untouched.
// Success statuses are 2xx. Non-2xx responses yield *APIError. The access
// token is sent as a Bearer credential and is never logged.
func (c *Client) Do(ctx context.Context, creds Credentials, req Request) (json.RawMessage, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if req.Method == "" {
		req.Method = http.MethodGet
	}
	target, err := c.buildURL(req)
	if err != nil {
		return nil, err
	}

	body, contentType, err := encodeBody(req)
	if err != nil {
		return nil, err
	}

	timeout := c.timeout
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}

	httpReq, err := http.NewRequestWithContext(ctx, req.Method, target, body)
	if err != nil {
		return nil, fmt.Errorf("build cloud request: %w", err)
	}
	if contentType != "" {
		httpReq.Header.Set("Content-Type", contentType)
	}
	if creds.AccessToken != "" {
		httpReq.Header.Set("Authorization", "Bearer "+creds.AccessToken)
	}
	httpReq.Header.Set("Accept", "application/json")
	for k, v := range req.Headers {
		httpReq.Header.Set(k, v)
	}

	resp, err := c.http.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("cloud api request failed: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	data, err := io.ReadAll(io.LimitReader(resp.Body, c.maxResponseBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read cloud response: %w", err)
	}
	if int64(len(data)) > c.maxResponseBytes {
		return nil, fmt.Errorf("cloud response exceeds %d bytes", c.maxResponseBytes)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &APIError{Status: resp.StatusCode, Body: string(data)}
	}
	return json.RawMessage(data), nil
}

// Get sends GET path with query parameters.
func (c *Client) Get(ctx context.Context, creds Credentials, path string, query url.Values) (json.RawMessage, error) {
	return c.Do(ctx, creds, Request{Method: http.MethodGet, Path: path, Query: query})
}

// Post sends POST path with an optional JSON body (nil means no body).
func (c *Client) Post(ctx context.Context, creds Credentials, path string, query url.Values, body any) (json.RawMessage, error) {
	return c.Do(ctx, creds, Request{Method: http.MethodPost, Path: path, Query: query, JSON: body})
}

// PostJSON is the explicit JSON-body spelling of Post. It exists so call sites
// that build a Meta payload read clearly; behaviour is identical.
func (c *Client) PostJSON(ctx context.Context, creds Credentials, path string, query url.Values, body any) (json.RawMessage, error) {
	return c.Post(ctx, creds, path, query, body)
}

// Delete sends DELETE path with an optional JSON body. Meta requires a body
// for a few delete endpoints (for example unblocking users).
func (c *Client) Delete(ctx context.Context, creds Credentials, path string, query url.Values, body any) (json.RawMessage, error) {
	return c.Do(ctx, creds, Request{Method: http.MethodDelete, Path: path, Query: query, JSON: body})
}

// PostMultipart sends POST path as multipart/form-data (migrate_flows).
func (c *Client) PostMultipart(ctx context.Context, creds Credentials, path string, query url.Values, mp *Multipart) (json.RawMessage, error) {
	return c.Do(ctx, creds, Request{Method: http.MethodPost, Path: path, Query: query, Multipart: mp})
}

// RawUpload POSTs raw bytes to an absolute URL, for Meta's resumable upload
// API. Headers override defaults (callers pass "Authorization: OAuth <token>").
func (c *Client) RawUpload(ctx context.Context, creds Credentials, absoluteURL string, headers map[string]string, body []byte, contentType string) (json.RawMessage, error) {
	return c.Do(ctx, creds, Request{
		Method:      http.MethodPost,
		AbsoluteURL: absoluteURL,
		Headers:     headers,
		RawBody:     body,
		ContentType: contentType,
	})
}

func (c *Client) buildURL(req Request) (string, error) {
	raw := strings.TrimSpace(req.AbsoluteURL)
	if raw == "" {
		path := strings.TrimLeft(strings.TrimSpace(req.Path), "/")
		if path == "" {
			return "", fmt.Errorf("cloud request has neither Path nor AbsoluteURL")
		}
		raw = c.baseURL + "/" + c.version + "/" + path
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("parse cloud url: %w", err)
	}
	if len(req.Query) > 0 {
		q := u.Query()
		for key, values := range req.Query {
			q.Del(key)
			for _, v := range values {
				q.Add(key, v)
			}
		}
		u.RawQuery = q.Encode()
	}
	return u.String(), nil
}

func encodeBody(req Request) (io.Reader, string, error) {
	switch {
	case req.Multipart != nil:
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		fields := make([]string, 0, len(req.Multipart.Fields))
		for name := range req.Multipart.Fields {
			fields = append(fields, name)
		}
		sort.Strings(fields)
		for _, name := range fields {
			if err := mw.WriteField(name, req.Multipart.Fields[name]); err != nil {
				return nil, "", fmt.Errorf("write multipart field %q: %w", name, err)
			}
		}
		for _, file := range req.Multipart.Files {
			field := file.Field
			if field == "" {
				field = defaultMultipartFieldName
			}
			name := file.Filename
			if name == "" {
				name = field
			}
			part, err := mw.CreateFormFile(field, name)
			if err != nil {
				return nil, "", fmt.Errorf("create multipart part %q: %w", field, err)
			}
			if _, err := part.Write(file.Data); err != nil {
				return nil, "", fmt.Errorf("write multipart part %q: %w", field, err)
			}
		}
		if err := mw.Close(); err != nil {
			return nil, "", fmt.Errorf("close multipart body: %w", err)
		}
		return &buf, mw.FormDataContentType(), nil
	case req.JSON != nil:
		if raw, ok := req.JSON.(json.RawMessage); ok {
			return bytes.NewReader(raw), defaultContentTypeJSON, nil
		}
		data, err := json.Marshal(req.JSON)
		if err != nil {
			return nil, "", fmt.Errorf("encode json body: %w", err)
		}
		return bytes.NewReader(data), defaultContentTypeJSON, nil
	case req.RawBody != nil:
		contentType := strings.TrimSpace(req.ContentType)
		if contentType == "" {
			contentType = defaultContentTypeBinary
		}
		return bytes.NewReader(req.RawBody), contentType, nil
	default:
		return nil, strings.TrimSpace(req.ContentType), nil
	}
}
