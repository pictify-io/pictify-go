package pictify

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// Test helpers

func newTestServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(handler)
}

func newTestClient(t *testing.T, server *httptest.Server) *Client {
	t.Helper()
	return NewClient("test-api-key", WithBaseURL(server.URL), WithMaxRetries(0))
}

func jsonResponse(t *testing.T, w http.ResponseWriter, status int, body interface{}) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(body)
}

var mockRenderResult = map[string]interface{}{
	"image_url":   "https://cdn.pictify.io/renders/abc123.png",
	"render_id":   "render_abc123",
	"width":       1200,
	"height":      630,
	"size":        45678,
	"format":      "png",
	"render_time": 234,
}

var mockTemplate = map[string]interface{}{
	"id":          "tmpl_abc123",
	"name":        "OG Image Template",
	"description": "Template for Open Graph images",
	"width":       1200,
	"height":      630,
	"variables": []map[string]interface{}{
		{"name": "title", "type": "string", "required": true},
	},
	"preview_url": "https://cdn.pictify.io/previews/tmpl_abc123.png",
	"created_at":  "2024-01-15T10:30:00Z",
	"updated_at":  "2024-01-15T10:30:00Z",
}

var mockBatchResult = map[string]interface{}{
	"results": []interface{}{
		map[string]interface{}{
			"index":     0,
			"success":   true,
			"variables": []interface{}{"title"},
			"results": []interface{}{
				map[string]interface{}{
					"layout": "default",
					"name":   "Default",
					"url":    "https://cdn.pictify.io/renders/abc123.png",
					"width":  1200,
					"height": 630,
					"format": "png",
					"id":     "img_abc123",
				},
			},
			"errors": []interface{}{},
		},
	},
	"total_time":    500,
	"success_count": 1,
	"failed_count":  0,
}

var mockGifResult = map[string]interface{}{
	"gif_url":     "https://cdn.pictify.io/renders/abc123.gif",
	"render_id":   "render_abc123",
	"width":       800,
	"height":      600,
	"size":        123456,
	"frame_count": 3,
	"duration":    300,
	"render_time": 1234,
}

// Constructor tests

func TestNewClient(t *testing.T) {
	client := NewClient("test-api-key")

	if client.apiKey != "test-api-key" {
		t.Errorf("expected apiKey 'test-api-key', got '%s'", client.apiKey)
	}
	if client.baseURL != "https://api.pictify.io" {
		t.Errorf("expected default baseURL, got '%s'", client.baseURL)
	}
	if client.httpClient.Timeout != 30*time.Second {
		t.Errorf("expected default timeout 30s, got %v", client.httpClient.Timeout)
	}
	if client.maxRetries != 3 {
		t.Errorf("expected default maxRetries 3, got %d", client.maxRetries)
	}
}

func TestNewClientWithOptions(t *testing.T) {
	client := NewClient("test-api-key",
		WithBaseURL("https://custom.api.com"),
		WithTimeout(60*time.Second),
		WithMaxRetries(5),
	)

	if client.baseURL != "https://custom.api.com" {
		t.Errorf("expected custom baseURL, got '%s'", client.baseURL)
	}
	if client.httpClient.Timeout != 60*time.Second {
		t.Errorf("expected timeout 60s, got %v", client.httpClient.Timeout)
	}
	if client.maxRetries != 5 {
		t.Errorf("expected maxRetries 5, got %d", client.maxRetries)
	}
}

func TestWithBaseURL(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"https://api.example.com", "https://api.example.com"},
	}

	for _, tt := range tests {
		client := NewClient("key", WithBaseURL(tt.input))
		if client.baseURL != tt.expected {
			t.Errorf("WithBaseURL(%s) = %s, want %s", tt.input, client.baseURL, tt.expected)
		}
	}
}

func TestWithTimeout(t *testing.T) {
	client := NewClient("key", WithTimeout(45*time.Second))
	if client.httpClient.Timeout != 45*time.Second {
		t.Errorf("expected timeout 45s, got %v", client.httpClient.Timeout)
	}
}

func TestWithMaxRetries(t *testing.T) {
	client := NewClient("key", WithMaxRetries(10))
	if client.maxRetries != 10 {
		t.Errorf("expected maxRetries 10, got %d", client.maxRetries)
	}
}

func TestWithHTTPClient(t *testing.T) {
	customClient := &http.Client{Timeout: 100 * time.Second}
	client := NewClient("key", WithHTTPClient(customClient))
	if client.httpClient != customClient {
		t.Error("expected custom HTTP client to be set")
	}
}

// Render tests

func TestRender(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" {
			t.Errorf("expected POST, got %s", r.Method)
		}
		if !strings.HasSuffix(r.URL.Path, "/render") {
			t.Errorf("expected path ending with /render, got %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-api-key" {
			t.Errorf("expected Bearer token, got %s", r.Header.Get("Authorization"))
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("expected application/json, got %s", r.Header.Get("Content-Type"))
		}

		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.Render(context.Background(), &RenderOptions{
		TemplateID: "tmpl_123",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ImageURL != "https://cdn.pictify.io/renders/abc123.png" {
		t.Errorf("unexpected image URL: %s", result.ImageURL)
	}
}

func TestRender_AllOptions(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)

		if body["template_id"] != "tmpl_123" {
			t.Errorf("expected template_id tmpl_123, got %v", body["template_id"])
		}
		if body["format"] != "jpg" {
			t.Errorf("expected format jpg, got %v", body["format"])
		}
		if body["width"] != float64(1200) {
			t.Errorf("expected width 1200, got %v", body["width"])
		}
		if body["height"] != float64(630) {
			t.Errorf("expected height 630, got %v", body["height"])
		}

		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.Render(context.Background(), &RenderOptions{
		TemplateID: "tmpl_123",
		Variables:  map[string]interface{}{"title": "Hello"},
		Format:     FormatJPG,
		Width:      1200,
		Height:     630,
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// Error handling tests

func TestRender_Errors(t *testing.T) {
	tests := []struct {
		name      string
		status    int
		body      string
		wantError string
	}{
		{"401 returns AuthenticationError", 401, `{"message":"Invalid API key"}`, "invalid"},
		{"404 returns TemplateNotFoundError", 404, `{"message":"Template not found"}`, "template"},
		{"429 returns RateLimitError", 429, `{"message":"Rate limit exceeded"}`, "rate"},
		{"500 returns RenderError", 500, `{"message":"Server error"}`, "server"},
		{"502 returns RenderError", 502, `{"message":"Bad gateway"}`, "gateway"},
		{"503 returns RenderError", 503, `{"message":"Unavailable"}`, "unavailable"},
		{"504 returns RenderError", 504, `{"message":"Gateway timeout"}`, "timeout"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tt.status)
				w.Write([]byte(tt.body))
			})
			defer server.Close()

			client := NewClient("test-key", WithBaseURL(server.URL), WithMaxRetries(0))
			_, err := client.Render(context.Background(), &RenderOptions{TemplateID: "tmpl_123"})

			if err == nil {
				t.Fatal("expected error, got nil")
			}

			errMsg := strings.ToLower(err.Error())
			if !strings.Contains(errMsg, tt.wantError) {
				t.Errorf("expected error containing '%s', got '%s'", tt.wantError, err.Error())
			}
		})
	}
}

// Render stream tests

func TestRenderStream(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(200)
		w.Write([]byte("chunk1"))
		w.Write([]byte("chunk2"))
		w.Write([]byte("chunk3"))
	})
	defer server.Close()

	client := newTestClient(t, server)
	reader, err := client.RenderStream(context.Background(), &RenderOptions{
		TemplateID: "tmpl_123",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	defer reader.Close()

	buf := make([]byte, 1024)
	n, _ := reader.Read(buf)

	if n == 0 {
		t.Error("expected to read some bytes")
	}
}

func TestRenderStream_Error(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 500, map[string]string{"message": "Server error"})
	})
	defer server.Close()

	client := NewClient("test-key", WithBaseURL(server.URL), WithMaxRetries(0))
	_, err := client.RenderStream(context.Background(), &RenderOptions{
		TemplateID: "tmpl_123",
	})

	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

// Batch render tests

func TestRenderBatch(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 200, mockBatchResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.RenderBatch(context.Background(), &BatchRenderOptions{
		TemplateID: "tmpl_123",
		Items: []BatchItem{
			{Variables: map[string]interface{}{"title": "Test"}},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.SuccessCount != 1 {
		t.Errorf("expected success_count 1, got %d", result.SuccessCount)
	}
}

func TestRenderBatch_SingleItem(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)

		items := body["items"].([]interface{})
		if len(items) != 1 {
			t.Errorf("expected 1 item, got %d", len(items))
		}

		jsonResponse(t, w, 200, mockBatchResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.RenderBatch(context.Background(), &BatchRenderOptions{
		TemplateID: "tmpl_123",
		Items: []BatchItem{
			{Variables: map[string]interface{}{"title": "Single"}},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// HTML render tests

func TestRenderHTML(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)

		if body["html"] != "<div>Hello</div>" {
			t.Errorf("expected html '<div>Hello</div>', got %v", body["html"])
		}

		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.RenderHTML(context.Background(), &HTMLRenderOptions{
		HTML: "<div>Hello</div>",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ImageURL == "" {
		t.Error("expected image URL")
	}
}

func TestRenderHTML_DefaultDimensions(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		var body map[string]interface{}
		json.NewDecoder(r.Body).Decode(&body)

		if body["width"] != float64(1200) {
			t.Errorf("expected default width 1200, got %v", body["width"])
		}
		if body["height"] != float64(630) {
			t.Errorf("expected default height 630, got %v", body["height"])
		}

		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.RenderHTML(context.Background(), &HTMLRenderOptions{
		HTML: "<div>Hello</div>",
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

// GIF render tests

func TestRenderGIF(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 200, mockGifResult)
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.RenderGIF(context.Background(), &GIFRenderOptions{
		TemplateID: "tmpl_123",
		Frames: []GIFFrame{
			{Variables: map[string]interface{}{"text": "Frame 1"}},
			{Variables: map[string]interface{}{"text": "Frame 2"}},
		},
	})

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.GIFURL != "https://cdn.pictify.io/renders/abc123.gif" {
		t.Errorf("unexpected GIF URL: %s", result.GIFURL)
	}
}

func TestRenderGIF_EmptyFrames(t *testing.T) {
	client := NewClient("test-key")
	_, err := client.RenderGIF(context.Background(), &GIFRenderOptions{
		TemplateID: "tmpl_123",
		Frames:     []GIFFrame{},
	})

	if err == nil {
		t.Fatal("expected error for empty frames")
	}
	if !strings.Contains(err.Error(), "frame") {
		t.Errorf("expected error about frames, got: %v", err)
	}
}

func TestRenderGIF_TooManyFrames(t *testing.T) {
	client := NewClient("test-key")
	frames := make([]GIFFrame, 101)
	for i := range frames {
		frames[i] = GIFFrame{Variables: map[string]interface{}{}}
	}

	_, err := client.RenderGIF(context.Background(), &GIFRenderOptions{
		TemplateID: "tmpl_123",
		Frames:     frames,
	})

	if err == nil {
		t.Fatal("expected error for too many frames")
	}
	if !strings.Contains(err.Error(), "100") {
		t.Errorf("expected error about 100 frame limit, got: %v", err)
	}
}

// Template tests

func TestGetTemplate(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/templates/tmpl_123") {
			t.Errorf("expected path /templates/tmpl_123, got %s", r.URL.Path)
		}
		jsonResponse(t, w, 200, mockTemplate)
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.GetTemplate(context.Background(), "tmpl_123")

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result.ID != "tmpl_abc123" {
		t.Errorf("unexpected template ID: %s", result.ID)
	}
	if result.Name != "OG Image Template" {
		t.Errorf("unexpected template name: %s", result.Name)
	}
}

func TestGetTemplate_NotFound(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 404, map[string]string{"message": "Template not found"})
	})
	defer server.Close()

	client := newTestClient(t, server)
	_, err := client.GetTemplate(context.Background(), "nonexistent")

	if err == nil {
		t.Fatal("expected error, got nil")
	}
}

func TestListTemplates(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 200, map[string]interface{}{
			"templates": []interface{}{mockTemplate},
		})
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.ListTemplates(context.Background(), 100, 0)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 template, got %d", len(result))
	}
}

func TestListTemplates_Empty(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		jsonResponse(t, w, 200, map[string]interface{}{
			"templates": []interface{}{},
		})
	})
	defer server.Close()

	client := newTestClient(t, server)
	result, err := client.ListTemplates(context.Background(), 100, 0)

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 0 {
		t.Errorf("expected 0 templates, got %d", len(result))
	}
}

// Retry logic tests

func TestRetryLogic(t *testing.T) {
	callCount := 0
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount < 3 {
			jsonResponse(t, w, 500, map[string]string{"message": "Server error"})
			return
		}
		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := NewClient("test-key", WithBaseURL(server.URL), WithMaxRetries(3))
	result, err := client.Render(context.Background(), &RenderOptions{TemplateID: "tmpl_123"})

	if err != nil {
		t.Fatalf("unexpected error after retries: %v", err)
	}
	if result.ImageURL == "" {
		t.Error("expected image URL")
	}
	if callCount != 3 {
		t.Errorf("expected 3 calls, got %d", callCount)
	}
}

func TestRetryLogic_MaxRetries(t *testing.T) {
	callCount := 0
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		jsonResponse(t, w, 500, map[string]string{"message": "Server error"})
	})
	defer server.Close()

	client := NewClient("test-key", WithBaseURL(server.URL), WithMaxRetries(2))
	_, err := client.Render(context.Background(), &RenderOptions{TemplateID: "tmpl_123"})

	if err == nil {
		t.Fatal("expected error after max retries")
	}
	if callCount != 3 { // initial + 2 retries
		t.Errorf("expected 3 calls (1 initial + 2 retries), got %d", callCount)
	}
}

func TestRetryLogic_NoRetryOn4xx(t *testing.T) {
	callCount := 0
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		callCount++
		jsonResponse(t, w, 400, map[string]string{"message": "Bad request"})
	})
	defer server.Close()

	client := NewClient("test-key", WithBaseURL(server.URL), WithMaxRetries(3))
	_, err := client.Render(context.Background(), &RenderOptions{TemplateID: "tmpl_123"})

	if err == nil {
		t.Fatal("expected error")
	}
	if callCount != 1 {
		t.Errorf("expected 1 call (no retries for 4xx), got %d", callCount)
	}
}

// Context cancellation tests

func TestContextCancellation(t *testing.T) {
	server := newTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(100 * time.Millisecond)
		jsonResponse(t, w, 200, mockRenderResult)
	})
	defer server.Close()

	client := newTestClient(t, server)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()

	_, err := client.Render(ctx, &RenderOptions{TemplateID: "tmpl_123"})

	if err == nil {
		t.Fatal("expected context cancellation error")
	}
}
