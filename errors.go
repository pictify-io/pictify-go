package pictify

import (
	"fmt"
	"strings"
)

// Error types for the Pictify SDK.
//
// The Pictify API does not use a unified error envelope: the image/GIF
// endpoints return {error, code, retriable} while the template/CRUD endpoints
// return {message} or {message, errors:[...]}. The SDK reads both keys and
// resolves the message as: body.error -> body.message -> HTTP status text.
//
// HTTP status codes map to typed errors as follows:
//
//	401          -> *AuthenticationError
//	402          -> *QuotaExceededError
//	404          -> *TemplateNotFoundError
//	422          -> *RenderError (validation; carries Errors)
//	429          -> *QuotaExceededError when code == "quota_exceeded", else *RateLimitError
//	other 4xx    -> *RenderError
//	5xx          -> *ServerError (incl. 501 = video rendering not configured
//	                on the server)
//
// All typed errors embed PictifyError, so callers can match either the
// concrete type or the base type with errors.As.

// PictifyError is the base error type for all Pictify API errors.
type PictifyError struct {
	// Message is the human-readable error message.
	Message string
	// StatusCode is the HTTP status code (0 for transport/timeout errors).
	StatusCode int
	// Code is the backend error code, when present (e.g. "quota_exceeded").
	Code string
	// Details carries the raw decoded error body for additional context.
	Details map[string]interface{}
}

func (e *PictifyError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("[%d] %s", e.StatusCode, e.Message)
	}
	return e.Message
}

// AuthenticationError is returned when the API key is invalid or missing (401).
type AuthenticationError struct {
	PictifyError
}

// Unwrap exposes the embedded base error so errors.As(err, &*PictifyError) also
// matches a typed error.
func (e *AuthenticationError) Unwrap() error { return &e.PictifyError }

// TemplateNotFoundError is returned when the requested template (or resource)
// does not exist (404).
type TemplateNotFoundError struct {
	PictifyError
}

// Unwrap exposes the embedded base error.
func (e *TemplateNotFoundError) Unwrap() error { return &e.PictifyError }

// RateLimitError is returned when the request rate limit is exceeded (429
// without a quota_exceeded code).
type RateLimitError struct {
	PictifyError
	// RetryAfter is the number of seconds to wait before retrying, if the API
	// provided it (0 when unknown).
	RetryAfter int
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("[%d] %s (retry after %ds)", e.StatusCode, e.Message, e.RetryAfter)
	}
	return e.PictifyError.Error()
}

// Unwrap exposes the embedded base error.
func (e *RateLimitError) Unwrap() error { return &e.PictifyError }

// QuotaExceededError is returned when the render quota is exhausted (402, or
// 429 with a quota_exceeded code).
type QuotaExceededError struct {
	PictifyError
}

// Unwrap exposes the embedded base error.
func (e *QuotaExceededError) Unwrap() error { return &e.PictifyError }

// RenderError is returned when a render fails or input validation fails (422
// and other non-quota 4xx responses). It carries field-level validation
// errors when the API provides them.
type RenderError struct {
	PictifyError
	// Errors holds the raw field-level validation errors from a 422 response,
	// when present.
	Errors interface{}
}

// Unwrap exposes the embedded base error.
func (e *RenderError) Unwrap() error { return &e.PictifyError }

// ServerError is returned when the Pictify API fails (5xx).
type ServerError struct {
	PictifyError
}

// Unwrap exposes the embedded base error.
func (e *ServerError) Unwrap() error { return &e.PictifyError }

// NetworkError is returned when the HTTP request fails to reach the API
// (transport-level failure).
type NetworkError struct {
	Err error
}

func (e *NetworkError) Error() string {
	return fmt.Sprintf("network error: %v", e.Err)
}

func (e *NetworkError) Unwrap() error {
	return e.Err
}

// TimeoutError is returned when a request exceeds the configured timeout or the
// context deadline.
type TimeoutError struct {
	PictifyError
	Err error
}

func (e *TimeoutError) Error() string {
	if e.Message != "" {
		return e.Message
	}
	return "request timed out"
}

func (e *TimeoutError) Unwrap() error {
	return e.Err
}

// apiErrorBody mirrors the (non-unified) error response shapes returned by the
// Pictify API. Image/GIF endpoints use {error, code, retriable}; template/CRUD
// endpoints use {message} or {message, errors}.
type apiErrorBody struct {
	Error      string                 `json:"error"`
	Message    string                 `json:"message"`
	Code       string                 `json:"code"`
	Errors     interface{}            `json:"errors"`
	RetryAfter int                    `json:"retryAfter"`
	Details    map[string]interface{} `json:"-"`
}

// joinStringErrors joins an errors value that is a non-empty list of strings
// with "; ". Any other shape (field-level objects, mixed types) returns "".
func joinStringErrors(errs interface{}) string {
	list, ok := errs.([]interface{})
	if !ok || len(list) == 0 {
		return ""
	}
	parts := make([]string, 0, len(list))
	for _, e := range list {
		s, ok := e.(string)
		if !ok {
			return ""
		}
		parts = append(parts, s)
	}
	return strings.Join(parts, "; ")
}

// createErrorFromResponse maps an HTTP error response to a typed PictifyError.
//
// Message precedence: body.error -> body.message -> joined string errors ->
// statusText.
func createErrorFromResponse(statusCode int, body *apiErrorBody, statusText string) error {
	if body == nil {
		body = &apiErrorBody{}
	}

	message := body.Error
	if message == "" {
		message = body.Message
	}
	if message == "" {
		// The video compile gate returns 422 {errors: ["..."]} with no
		// message/error key — those strings ARE the fix instructions, so
		// join them into the message rather than falling back to the
		// status text.
		message = joinStringErrors(body.Errors)
	}
	if message == "" {
		message = statusText
	}
	if message == "" {
		message = "an unexpected error occurred"
	}

	base := PictifyError{
		Message:    message,
		StatusCode: statusCode,
		Code:       body.Code,
		Details:    body.Details,
	}

	switch statusCode {
	case 401:
		return &AuthenticationError{PictifyError: base}
	case 402:
		return &QuotaExceededError{PictifyError: base}
	case 404:
		return &TemplateNotFoundError{PictifyError: base}
	case 422:
		return &RenderError{PictifyError: base, Errors: body.Errors}
	case 429:
		if body.Code == "quota_exceeded" {
			return &QuotaExceededError{PictifyError: base}
		}
		return &RateLimitError{PictifyError: base, RetryAfter: body.RetryAfter}
	default:
		if statusCode >= 500 {
			return &ServerError{PictifyError: base}
		}
		if statusCode >= 400 {
			return &RenderError{PictifyError: base, Errors: body.Errors}
		}
		base.Code = "UNKNOWN_ERROR"
		return &base
	}
}
