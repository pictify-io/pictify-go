package pictify

import (
	"strings"
	"testing"
)

func TestPictifyError(t *testing.T) {
	err := &PictifyError{
		Message:    "Test error",
		StatusCode: 500,
	}

	if err.Error() != "[500] Test error" {
		t.Errorf("expected '[500] Test error', got '%s'", err.Error())
	}
	if err.StatusCode != 500 {
		t.Errorf("expected status 500, got %d", err.StatusCode)
	}
}

func TestPictifyErrorWithoutStatusCode(t *testing.T) {
	err := &PictifyError{
		Message: "Test error",
	}

	if err.Error() != "Test error" {
		t.Errorf("expected 'Test error', got '%s'", err.Error())
	}
}

func TestAuthenticationError(t *testing.T) {
	err := &AuthenticationError{
		PictifyError: PictifyError{
			Message:    "Invalid API key",
			StatusCode: 401,
		},
	}

	if err.StatusCode != 401 {
		t.Errorf("expected status 401, got %d", err.StatusCode)
	}
	if !strings.Contains(err.Error(), "Invalid API key") {
		t.Errorf("error should contain 'Invalid API key'")
	}
}

func TestTemplateNotFoundError(t *testing.T) {
	err := &TemplateNotFoundError{
		PictifyError: PictifyError{
			Message:    "Template not found: tmpl_123",
			StatusCode: 404,
		},
		TemplateID: "tmpl_123",
	}

	if err.TemplateID != "tmpl_123" {
		t.Errorf("expected template ID 'tmpl_123', got '%s'", err.TemplateID)
	}
	if !strings.Contains(err.Error(), "tmpl_123") {
		t.Errorf("error message should contain template ID")
	}
}

func TestRateLimitError(t *testing.T) {
	err := &RateLimitError{
		PictifyError: PictifyError{
			Message:    "Rate limit exceeded",
			StatusCode: 429,
		},
		RetryAfter: 60,
	}

	if err.StatusCode != 429 {
		t.Errorf("expected status 429, got %d", err.StatusCode)
	}
	if err.RetryAfter != 60 {
		t.Errorf("expected retry_after 60, got %d", err.RetryAfter)
	}
	if !strings.Contains(err.Error(), "retry after 60s") {
		t.Errorf("error should contain retry_after info, got '%s'", err.Error())
	}
}

func TestRateLimitErrorWithoutRetryAfter(t *testing.T) {
	err := &RateLimitError{
		PictifyError: PictifyError{
			Message:    "Rate limit exceeded",
			StatusCode: 429,
		},
	}

	if !strings.Contains(err.Error(), "Rate limit exceeded") {
		t.Errorf("error should contain message")
	}
}

func TestQuotaExceededError(t *testing.T) {
	err := &QuotaExceededError{
		PictifyError: PictifyError{
			Message:    "Quota exceeded",
			StatusCode: 402,
		},
	}

	if err.StatusCode != 402 {
		t.Errorf("expected status 402, got %d", err.StatusCode)
	}
}

func TestRenderError(t *testing.T) {
	err := &RenderError{
		PictifyError: PictifyError{
			Message:    "Render failed",
			StatusCode: 500,
		},
		RenderID: "render_123",
	}

	if err.StatusCode != 500 {
		t.Errorf("expected status 500, got %d", err.StatusCode)
	}
	if err.RenderID != "render_123" {
		t.Errorf("expected render ID 'render_123', got '%s'", err.RenderID)
	}
}

func TestNetworkError(t *testing.T) {
	originalErr := &PictifyError{Message: "Connection refused"}
	err := &NetworkError{
		Err: originalErr,
	}

	if !strings.Contains(err.Error(), "network error") {
		t.Errorf("error should contain 'network error'")
	}
	if err.Unwrap() != originalErr {
		t.Errorf("Unwrap should return original error")
	}
}

func TestTimeoutError(t *testing.T) {
	err := &TimeoutError{
		PictifyError: PictifyError{
			Message: "Request timed out",
		},
	}

	if !strings.Contains(err.Error(), "timed out") {
		t.Errorf("error should mention timeout")
	}
}

func TestCreateError(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		message   string
		checkType func(error) bool
	}{
		{
			name:    "401 creates AuthenticationError",
			status:  401,
			message: "Invalid key",
			checkType: func(err error) bool {
				_, ok := err.(*AuthenticationError)
				return ok
			},
		},
		{
			name:    "402 creates QuotaExceededError",
			status:  402,
			message: "Quota exceeded",
			checkType: func(err error) bool {
				_, ok := err.(*QuotaExceededError)
				return ok
			},
		},
		{
			name:    "404 creates TemplateNotFoundError",
			status:  404,
			message: "Not found",
			checkType: func(err error) bool {
				_, ok := err.(*TemplateNotFoundError)
				return ok
			},
		},
		{
			name:    "429 creates RateLimitError",
			status:  429,
			message: "Rate limit",
			checkType: func(err error) bool {
				_, ok := err.(*RateLimitError)
				return ok
			},
		},
		{
			name:    "500 creates RenderError",
			status:  500,
			message: "Server error",
			checkType: func(err error) bool {
				_, ok := err.(*RenderError)
				return ok
			},
		},
		{
			name:    "502 creates RenderError",
			status:  502,
			message: "Bad gateway",
			checkType: func(err error) bool {
				_, ok := err.(*RenderError)
				return ok
			},
		},
		{
			name:    "unknown status creates PictifyError",
			status:  418,
			message: "I'm a teapot",
			checkType: func(err error) bool {
				_, ok := err.(*PictifyError)
				return ok
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := createError(tt.status, tt.message, "", "", 0)
			if !tt.checkType(err) {
				t.Errorf("createError(%d) returned wrong type: %T", tt.status, err)
			}
		})
	}
}

func TestCreateErrorWithDefaultMessage(t *testing.T) {
	// Test that default messages are applied when message is empty
	authErr := createError(401, "", "", "", 0)
	if !strings.Contains(authErr.Error(), "Invalid or missing API key") {
		t.Errorf("expected default auth message, got '%s'", authErr.Error())
	}

	quotaErr := createError(402, "", "", "", 0)
	if !strings.Contains(quotaErr.Error(), "quota exceeded") {
		t.Errorf("expected default quota message, got '%s'", quotaErr.Error())
	}

	rateLimitErr := createError(429, "", "", "", 0)
	if !strings.Contains(rateLimitErr.Error(), "Rate limit exceeded") {
		t.Errorf("expected default rate limit message, got '%s'", rateLimitErr.Error())
	}

	renderErr := createError(500, "", "", "", 0)
	if !strings.Contains(renderErr.Error(), "Render failed") {
		t.Errorf("expected default render message, got '%s'", renderErr.Error())
	}
}

func TestCreateErrorWithRetryAfter(t *testing.T) {
	err := createError(429, "Rate limited", "", "", 60)
	rateLimitErr, ok := err.(*RateLimitError)
	if !ok {
		t.Fatal("expected RateLimitError")
	}
	if rateLimitErr.RetryAfter != 60 {
		t.Errorf("expected retry_after 60, got %d", rateLimitErr.RetryAfter)
	}
}

func TestCreateErrorWithTemplateID(t *testing.T) {
	err := createError(404, "Not found", "tmpl_123", "", 0)
	templateErr, ok := err.(*TemplateNotFoundError)
	if !ok {
		t.Fatal("expected TemplateNotFoundError")
	}
	if templateErr.TemplateID != "tmpl_123" {
		t.Errorf("expected template ID 'tmpl_123', got '%s'", templateErr.TemplateID)
	}
}

func TestCreateErrorWithRenderID(t *testing.T) {
	err := createError(500, "Render failed", "", "render_123", 0)
	renderErr, ok := err.(*RenderError)
	if !ok {
		t.Fatal("expected RenderError")
	}
	if renderErr.RenderID != "render_123" {
		t.Errorf("expected render ID 'render_123', got '%s'", renderErr.RenderID)
	}
}
