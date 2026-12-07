package model

import (
	"errors"
	"fmt"
)

// Sentinel domain errors mapped once at the HTTP boundary.
var (
	ErrNotAuthenticated = errors.New("Not authenticated")
	ErrForbidden        = errors.New("Forbidden")
	ErrNotConnected     = errors.New("Client not connected")
	ErrAlreadyConnected = errors.New("Client already connected")
	ErrRateLimited      = errors.New("Rate limited")
	ErrNotImplemented   = errors.New("Not implemented")
)

// NotFoundError indicates a missing resource (session, token, webhook, etc.).
type NotFoundError struct {
	Kind string
	ID   string
}

func (e *NotFoundError) Error() string {
	if e.Kind == "" {
		return fmt.Sprintf("Not found: %s", e.ID)
	}
	return fmt.Sprintf("%s not found: %s", e.Kind, e.ID)
}

// BadRequestError indicates invalid caller input.
type BadRequestError struct {
	Message string
}

func (e *BadRequestError) Error() string {
	return e.Message
}

// InvalidJIDError indicates a malformed JID or phone number.
type InvalidJIDError struct {
	Raw string
}

func (e *InvalidJIDError) Error() string {
	return fmt.Sprintf("Invalid JID: %s", e.Raw)
}

// ConflictError indicates a state conflict (409).
type ConflictError struct {
	Message string
}

func (e *ConflictError) Error() string {
	return e.Message
}

// NewChatLimitError indicates the per-session new-chat ceiling was reached (429 + Retry-After).
type NewChatLimitError struct {
	MaxNewChats    int64
	WindowHours    int64
	RetryAfterSecs int64
}

func (e *NewChatLimitError) Error() string {
	return fmt.Sprintf(
		"New-chat limit reached: %d new chats per %d h. Existing chats are not affected. Retry in %d s.",
		e.MaxNewChats, e.WindowHours, e.RetryAfterSecs,
	)
}

// DeferredError indicates a feature intentionally deferred in v1 (501 Not Implemented).
type DeferredError struct {
	Feature string
	Reason  string
}

func (e *DeferredError) Error() string {
	return fmt.Sprintf("%s is not implemented: %s", e.Feature, e.Reason)
}
