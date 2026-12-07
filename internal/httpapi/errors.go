package httpapi

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/danielgtaylor/huma/v2"

	"github.com/fiandev/wago/internal/model"
)

func init() {
	huma.NewError = func(status int, msg string, errs ...error) huma.StatusError {
		if status == http.StatusUnprocessableEntity {
			status = http.StatusBadRequest
		}
		if len(errs) > 0 && errs[0] != nil {
			var se huma.StatusError
			if errors.As(errs[0], &se) {
				return se
			}
			msg = fmtHumaDetail(msg, errs)
		}
		return &APIError{
			Success: false,
			Detail: ErrorDetail{
				Code:    status,
				Message: msg,
			},
		}
	}
}

func fmtHumaDetail(msg string, errs []error) string {
	var parts []string
	for _, e := range errs {
		if e != nil {
			parts = append(parts, e.Error())
		}
	}
	if len(parts) == 0 {
		return msg
	}
	if msg == "" || msg == "validation failed" {
		return strings.Join(parts, "; ")
	}
	return msg + ": " + strings.Join(parts, "; ")
}

// ErrorDetail matches the Rust error envelope's inner error object.
type ErrorDetail struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ErrorEnvelope matches the Rust error envelope:
// { "success": false, "error": { "code": 404, "message": "..." } }.
type ErrorEnvelope struct {
	Success bool        `json:"success"`
	Error   ErrorDetail `json:"error"`
}

// APIError implements huma.StatusError and serializes as ErrorEnvelope.
type APIError struct {
	Success bool        `json:"success"`
	Detail  ErrorDetail `json:"error"`
}

// GetStatus returns the HTTP status code for Huma.
func (e *APIError) GetStatus() int {
	return e.Detail.Code
}

// Error returns the human-readable error message.
func (e *APIError) Error() string {
	return e.Detail.Message
}

// SuccessResponse matches the Rust SuccessResponse schema.
type SuccessResponse struct {
	Success bool    `json:"success"`
	Message *string `json:"message,omitempty"`
}

func newSuccessMessage(msg string) SuccessResponse {
	return SuccessResponse{Success: true, Message: &msg}
}

func apiErr(code int, msg string) *APIError {
	return &APIError{
		Success: false,
		Detail: ErrorDetail{
			Code:    code,
			Message: msg,
		},
	}
}

// MapError converts domain errors into HTTP APIError values once at the boundary.
func MapError(logger *slog.Logger, err error) error {
	if err == nil {
		return nil
	}
	var existing *APIError
	if errors.As(err, &existing) {
		return existing
	}

	var notFound *model.NotFoundError
	if errors.As(err, &notFound) {
		return apiErr(http.StatusNotFound, notFound.Error())
	}
	var badReq *model.BadRequestError
	if errors.As(err, &badReq) {
		return apiErr(http.StatusBadRequest, badReq.Error())
	}
	var invalidJID *model.InvalidJIDError
	if errors.As(err, &invalidJID) {
		return apiErr(http.StatusBadRequest, invalidJID.Error())
	}
	var conflict *model.ConflictError
	if errors.As(err, &conflict) {
		return apiErr(http.StatusConflict, conflict.Error())
	}
	var newChatLimit *model.NewChatLimitError
	if errors.As(err, &newChatLimit) {
		hdrs := http.Header{}
		hdrs.Set("Retry-After", strconv.FormatInt(newChatLimit.RetryAfterSecs, 10))
		return huma.ErrorWithHeaders(apiErr(http.StatusTooManyRequests, newChatLimit.Error()), hdrs)
	}
	var deferred *model.DeferredError
	if errors.As(err, &deferred) {
		return apiErr(http.StatusNotImplemented, deferred.Error())
	}

	switch {
	case errors.Is(err, model.ErrNotAuthenticated):
		return apiErr(http.StatusUnauthorized, err.Error())
	case errors.Is(err, model.ErrForbidden):
		return apiErr(http.StatusForbidden, err.Error())
	case errors.Is(err, model.ErrNotConnected):
		return apiErr(http.StatusServiceUnavailable, err.Error())
	case errors.Is(err, model.ErrAlreadyConnected):
		return apiErr(http.StatusConflict, err.Error())
	case errors.Is(err, model.ErrRateLimited):
		return apiErr(http.StatusTooManyRequests, err.Error())
	case errors.Is(err, model.ErrNotImplemented):
		return apiErr(http.StatusNotImplemented, err.Error())
	default:
		if logger != nil {
			logger.Error("internal api error", "error", err)
		}
		return apiErr(http.StatusInternalServerError, err.Error())
	}
}

func writeError(w http.ResponseWriter, code int, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(ErrorEnvelope{
		Success: false,
		Error: ErrorDetail{
			Code:    code,
			Message: message,
		},
	})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
