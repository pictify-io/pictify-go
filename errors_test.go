package pictify

import (
	"errors"
	"strings"
	"testing"
)

func TestPictifyError_Error(t *testing.T) {
	withStatus := &PictifyError{Message: "boom", StatusCode: 500}
	if got := withStatus.Error(); got != "[500] boom" {
		t.Errorf("expected '[500] boom', got %q", got)
	}

	noStatus := &PictifyError{Message: "boom"}
	if got := noStatus.Error(); got != "boom" {
		t.Errorf("expected 'boom', got %q", got)
	}
}

func TestRateLimitError_Error(t *testing.T) {
	withRetry := &RateLimitError{
		PictifyError: PictifyError{Message: "slow down", StatusCode: 429},
		RetryAfter:   30,
	}
	if !strings.Contains(withRetry.Error(), "retry after 30s") {
		t.Errorf("expected retry-after detail, got %q", withRetry.Error())
	}

	noRetry := &RateLimitError{PictifyError: PictifyError{Message: "slow down", StatusCode: 429}}
	if got := noRetry.Error(); got != "[429] slow down" {
		t.Errorf("expected base error, got %q", got)
	}
}

func TestNetworkError_Unwrap(t *testing.T) {
	inner := errors.New("connection refused")
	err := &NetworkError{Err: inner}
	if !strings.Contains(err.Error(), "network error") {
		t.Errorf("expected 'network error' prefix, got %q", err.Error())
	}
	if !errors.Is(err, inner) {
		t.Error("expected Unwrap to expose the inner error")
	}
}

func TestTimeoutError(t *testing.T) {
	inner := errors.New("deadline exceeded")
	err := &TimeoutError{PictifyError: PictifyError{Message: "timed out"}, Err: inner}
	if err.Error() != "timed out" {
		t.Errorf("expected 'timed out', got %q", err.Error())
	}
	if !errors.Is(err, inner) {
		t.Error("expected Unwrap to expose the inner error")
	}

	bare := &TimeoutError{}
	if bare.Error() != "request timed out" {
		t.Errorf("expected default timeout message, got %q", bare.Error())
	}
}

func TestCreateErrorFromResponse_StatusMapping(t *testing.T) {
	tests := []struct {
		name   string
		status int
		body   *apiErrorBody
		check  func(error) bool
	}{
		{
			name:   "401 -> AuthenticationError",
			status: 401,
			body:   &apiErrorBody{Message: "Invalid Request"},
			check:  func(e error) bool { var t *AuthenticationError; return errors.As(e, &t) },
		},
		{
			name:   "402 -> QuotaExceededError",
			status: 402,
			body:   &apiErrorBody{Message: "no quota"},
			check:  func(e error) bool { var t *QuotaExceededError; return errors.As(e, &t) },
		},
		{
			name:   "404 -> TemplateNotFoundError",
			status: 404,
			body:   &apiErrorBody{Message: "not found"},
			check:  func(e error) bool { var t *TemplateNotFoundError; return errors.As(e, &t) },
		},
		{
			name:   "422 -> RenderError",
			status: 422,
			body:   &apiErrorBody{Message: "Variable validation failed", Errors: []string{"name required"}},
			check:  func(e error) bool { var t *RenderError; return errors.As(e, &t) },
		},
		{
			name:   "429 default -> RateLimitError",
			status: 429,
			body:   &apiErrorBody{Message: "rate limited"},
			check:  func(e error) bool { var t *RateLimitError; return errors.As(e, &t) },
		},
		{
			name:   "429 quota_exceeded -> QuotaExceededError",
			status: 429,
			body:   &apiErrorBody{Message: "quota", Code: "quota_exceeded"},
			check:  func(e error) bool { var t *QuotaExceededError; return errors.As(e, &t) },
		},
		{
			name:   "400 -> RenderError",
			status: 400,
			body:   &apiErrorBody{Message: "bad request"},
			check:  func(e error) bool { var t *RenderError; return errors.As(e, &t) },
		},
		{
			name:   "500 -> ServerError",
			status: 500,
			body:   &apiErrorBody{Message: "server error"},
			check:  func(e error) bool { var t *ServerError; return errors.As(e, &t) },
		},
		{
			name:   "503 -> ServerError",
			status: 503,
			body:   &apiErrorBody{Message: "unavailable"},
			check:  func(e error) bool { var t *ServerError; return errors.As(e, &t) },
		},
		{
			// Per the Node reference, every 4xx that is not specifically mapped
			// (incl. 418) becomes a RenderError.
			name:   "418 -> RenderError (other 4xx)",
			status: 418,
			body:   &apiErrorBody{Message: "teapot"},
			check:  func(e error) bool { var t *RenderError; return errors.As(e, &t) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := createErrorFromResponse(tt.status, tt.body, "")
			if !tt.check(err) {
				t.Fatalf("createErrorFromResponse(%d) returned wrong type: %T (%v)", tt.status, err, err)
			}
			// Every typed error unwraps to the base PictifyError, so callers can
			// match either the concrete type or *PictifyError with errors.As.
			var base *PictifyError
			if !errors.As(err, &base) {
				t.Errorf("expected errors.As(*PictifyError) to match, got %T", err)
			}
			if base.StatusCode != tt.status {
				t.Errorf("expected StatusCode %d, got %d", tt.status, base.StatusCode)
			}
		})
	}
}

// TestCreateErrorFromResponse_BasePictifyError exercises the non-4xx/5xx
// default branch (returns a bare *PictifyError).
func TestCreateErrorFromResponse_BasePictifyError(t *testing.T) {
	err := createErrorFromResponse(399, &apiErrorBody{Message: "weird"}, "")
	base, ok := err.(*PictifyError)
	if !ok {
		t.Fatalf("expected *PictifyError, got %T", err)
	}
	if base.StatusCode != 399 || base.Message != "weird" {
		t.Errorf("unexpected base error: %+v", base)
	}
}

func TestCreateErrorFromResponse_MessagePrecedence(t *testing.T) {
	// body.error wins over body.message.
	err := createErrorFromResponse(400, &apiErrorBody{Error: "from-error", Message: "from-message"}, "statustext")
	if !strings.Contains(err.Error(), "from-error") {
		t.Errorf("expected body.error to win, got %q", err.Error())
	}

	// body.message used when error is empty.
	err = createErrorFromResponse(400, &apiErrorBody{Message: "from-message"}, "statustext")
	if !strings.Contains(err.Error(), "from-message") {
		t.Errorf("expected body.message, got %q", err.Error())
	}

	// A list of string errors with no error/message joins into the message —
	// the video compile gate's 422 shape, where the strings are the fix
	// instructions.
	err = createErrorFromResponse(422, &apiErrorBody{
		Errors: []interface{}{"Import from x not allowed", "schema missing default"},
	}, "statustext")
	if !strings.Contains(err.Error(), "Import from x not allowed; schema missing default") {
		t.Errorf("expected joined string errors as message, got %q", err.Error())
	}

	// body.message still wins over string errors.
	err = createErrorFromResponse(422, &apiErrorBody{
		Message: "from-message",
		Errors:  []interface{}{"a", "b"},
	}, "")
	if !strings.Contains(err.Error(), "from-message") || strings.Contains(err.Error(), "a; b") {
		t.Errorf("expected body.message to win over string errors, got %q", err.Error())
	}

	// Non-string errors (field-level objects) never join.
	err = createErrorFromResponse(422, &apiErrorBody{
		Errors: []interface{}{map[string]interface{}{"field": "name"}},
	}, "Unprocessable Entity")
	if !strings.Contains(err.Error(), "Unprocessable Entity") {
		t.Errorf("expected statusText fallback for non-string errors, got %q", err.Error())
	}

	// statusText used when both are empty.
	err = createErrorFromResponse(400, &apiErrorBody{}, "Bad Request")
	if !strings.Contains(err.Error(), "Bad Request") {
		t.Errorf("expected statusText fallback, got %q", err.Error())
	}

	// nil body is tolerated.
	err = createErrorFromResponse(500, nil, "Internal Server Error")
	if !strings.Contains(err.Error(), "Internal Server Error") {
		t.Errorf("expected statusText fallback for nil body, got %q", err.Error())
	}
}

func TestRenderError_CarriesValidationErrors(t *testing.T) {
	err := createErrorFromResponse(422, &apiErrorBody{
		Message: "Variable validation failed",
		Errors:  []interface{}{"name is required"},
	}, "")
	var renderErr *RenderError
	if !errors.As(err, &renderErr) {
		t.Fatalf("expected *RenderError, got %T", err)
	}
	if renderErr.Errors == nil {
		t.Error("expected field-level Errors to be carried through")
	}
}

func TestRateLimitError_RetryAfterParsed(t *testing.T) {
	err := createErrorFromResponse(429, &apiErrorBody{Message: "rate", RetryAfter: 12}, "")
	var rl *RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("expected *RateLimitError, got %T", err)
	}
	if rl.RetryAfter != 12 {
		t.Errorf("expected RetryAfter 12, got %d", rl.RetryAfter)
	}
}
