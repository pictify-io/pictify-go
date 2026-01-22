package pictify

import "fmt"

// Error types for the Pictify SDK.

// PictifyError is the base error type for all Pictify errors.
type PictifyError struct {
	Message    string
	StatusCode int
}

func (e *PictifyError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("[%d] %s", e.StatusCode, e.Message)
	}
	return e.Message
}

// AuthenticationError is returned when the API key is invalid or missing.
type AuthenticationError struct {
	PictifyError
}

// TemplateNotFoundError is returned when the specified template does not exist.
type TemplateNotFoundError struct {
	PictifyError
	TemplateID string
}

func (e *TemplateNotFoundError) Error() string {
	return fmt.Sprintf("[%d] Template not found: %s", e.StatusCode, e.TemplateID)
}

// RateLimitError is returned when the rate limit is exceeded.
type RateLimitError struct {
	PictifyError
	RetryAfter int // Seconds to wait before retrying
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("[%d] %s (retry after %ds)", e.StatusCode, e.Message, e.RetryAfter)
	}
	return e.PictifyError.Error()
}

// QuotaExceededError is returned when the account quota is exceeded.
type QuotaExceededError struct {
	PictifyError
}

// RenderError is returned when rendering fails.
type RenderError struct {
	PictifyError
	RenderID string
}

// NetworkError is returned when a network error occurs.
type NetworkError struct {
	Err error
}

func (e *NetworkError) Error() string {
	return fmt.Sprintf("network error: %v", e.Err)
}

func (e *NetworkError) Unwrap() error {
	return e.Err
}

// TimeoutError is returned when a request times out.
type TimeoutError struct {
	PictifyError
}

// createError creates the appropriate error type based on status code.
func createError(statusCode int, message, templateID, renderID string, retryAfter int) error {
	base := PictifyError{
		Message:    message,
		StatusCode: statusCode,
	}

	switch statusCode {
	case 401:
		if message == "" {
			base.Message = "Invalid or missing API key"
		}
		return &AuthenticationError{PictifyError: base}
	case 402:
		if message == "" {
			base.Message = "Account quota exceeded"
		}
		return &QuotaExceededError{PictifyError: base}
	case 404:
		return &TemplateNotFoundError{
			PictifyError: base,
			TemplateID:   templateID,
		}
	case 429:
		if message == "" {
			base.Message = "Rate limit exceeded"
		}
		return &RateLimitError{
			PictifyError: base,
			RetryAfter:   retryAfter,
		}
	default:
		if statusCode >= 500 {
			if message == "" {
				base.Message = "Render failed"
			}
			return &RenderError{
				PictifyError: base,
				RenderID:     renderID,
			}
		}
		return &base
	}
}
