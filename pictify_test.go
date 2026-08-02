package pictify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// -----------------------------------------------------------------------------
// Test helpers
// -----------------------------------------------------------------------------

// recordingHandler captures the last request method, path, headers, and body.
type recordingHandler struct {
	method string
	path   string
	auth   string
	ct     string
	body   map[string]interface{}
	rawErr error
}

func newServer(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return srv
}

func newClient(t *testing.T, srv *httptest.Server) *Client {
	t.Helper()
	return NewClient("test-api-key", WithBaseURL(srv.URL), WithMaxRetries(0))
}

func writeJSON(t *testing.T, w http.ResponseWriter, status int, body interface{}) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		t.Fatalf("encode mock body: %v", err)
	}
}

// capture builds a handler that records the inbound request into rec and then
// responds with the provided status/body.
func capture(t *testing.T, rec *recordingHandler, status int, body interface{}) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		rec.method = r.Method
		rec.path = r.URL.Path
		rec.auth = r.Header.Get("Authorization")
		rec.ct = r.Header.Get("Content-Type")
		if r.Body != nil {
			data, _ := io.ReadAll(r.Body)
			if len(data) > 0 {
				rec.body = map[string]interface{}{}
				if err := json.Unmarshal(data, &rec.body); err != nil {
					rec.rawErr = err
				}
			}
		}
		writeJSON(t, w, status, body)
	}
}

// -----------------------------------------------------------------------------
// Constructor / options
// -----------------------------------------------------------------------------

func TestNewClient_Defaults(t *testing.T) {
	c := NewClient("test-api-key")
	if c.apiKey != "test-api-key" {
		t.Errorf("apiKey = %q", c.apiKey)
	}
	if c.baseURL != DefaultBaseURL {
		t.Errorf("baseURL = %q, want %q", c.baseURL, DefaultBaseURL)
	}
	if c.httpClient.Timeout != DefaultTimeout {
		t.Errorf("timeout = %v, want %v", c.httpClient.Timeout, DefaultTimeout)
	}
	if c.maxRetries != DefaultMaxRetries {
		t.Errorf("maxRetries = %d, want %d", c.maxRetries, DefaultMaxRetries)
	}
}

func TestNewClient_Options(t *testing.T) {
	custom := &http.Client{Timeout: 99 * time.Second}
	c := NewClient("k",
		WithBaseURL("https://custom.example.com/"),
		WithMaxRetries(7),
		WithHTTPClient(custom),
	)
	if c.baseURL != "https://custom.example.com" {
		t.Errorf("WithBaseURL did not trim trailing slash: %q", c.baseURL)
	}
	if c.maxRetries != 7 {
		t.Errorf("maxRetries = %d, want 7", c.maxRetries)
	}
	if c.httpClient != custom {
		t.Error("WithHTTPClient did not set the custom client")
	}
}

func TestWithTimeout(t *testing.T) {
	c := NewClient("k", WithTimeout(45*time.Second))
	if c.httpClient.Timeout != 45*time.Second {
		t.Errorf("timeout = %v, want 45s", c.httpClient.Timeout)
	}
}

// -----------------------------------------------------------------------------
// RenderHTML (POST /image)
// -----------------------------------------------------------------------------

func TestRenderHTML(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"url":       "https://cdn.pictify.io/img/abc.png",
		"id":        "img_abc",
		"createdAt": "2026-06-08T00:00:00Z",
	}))

	res, err := newClient(t, srv).RenderHTML(context.Background(), &RenderHTMLOptions{
		HTML:   "<div>Hi</div>",
		CSS:    "div{color:red}",
		Width:  600,
		Height: 300,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	// Endpoint + auth.
	if rec.method != http.MethodPost || rec.path != "/image" {
		t.Errorf("expected POST /image, got %s %s", rec.method, rec.path)
	}
	if rec.auth != "Bearer test-api-key" {
		t.Errorf("auth = %q", rec.auth)
	}
	if rec.ct != "application/json" {
		t.Errorf("content-type = %q", rec.ct)
	}

	// CSS prepended into html as <style>.
	html, _ := rec.body["html"].(string)
	if !strings.HasPrefix(html, "<style>div{color:red}</style>") {
		t.Errorf("expected CSS prepended to html, got %q", html)
	}
	// fileExtension default png, no format/quality leaked.
	if rec.body["fileExtension"] != "png" {
		t.Errorf("fileExtension = %v, want png", rec.body["fileExtension"])
	}
	if _, leaked := rec.body["format"]; leaked {
		t.Error("/image body must not contain 'format'")
	}
	if _, leaked := rec.body["quality"]; leaked {
		t.Error("/image body must not contain 'quality'")
	}
	if rec.body["width"] != float64(600) || rec.body["height"] != float64(300) {
		t.Errorf("dimensions wrong: %v x %v", rec.body["width"], rec.body["height"])
	}

	// Response decoded.
	if res.URL != "https://cdn.pictify.io/img/abc.png" || res.ID != "img_abc" || res.CreatedAt == "" {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestRenderHTML_FormatMapsToFileExtension(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{"url": "u", "id": "i", "createdAt": "c"}))

	_, err := newClient(t, srv).RenderHTML(context.Background(), &RenderHTMLOptions{
		HTML:   "<div>x</div>",
		Format: FormatPDF,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.body["fileExtension"] != "pdf" {
		t.Errorf("expected fileExtension=pdf, got %v", rec.body["fileExtension"])
	}
	// No CSS -> html unchanged.
	if rec.body["html"] != "<div>x</div>" {
		t.Errorf("html mutated unexpectedly: %v", rec.body["html"])
	}
}

func TestRenderHTML_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 422, map[string]string{"error": "render failed"})
	})
	_, err := newClient(t, srv).RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	var re *RenderError
	if !errors.As(err, &re) {
		t.Fatalf("expected *RenderError, got %T: %v", err, err)
	}
	if !strings.Contains(re.Message, "render failed") {
		t.Errorf("expected body.error message, got %q", re.Message)
	}
}

// -----------------------------------------------------------------------------
// RenderURL (POST /image)
// -----------------------------------------------------------------------------

func TestRenderURL(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"url": "https://cdn.pictify.io/shot.png", "id": "img_2", "createdAt": "t",
	}))

	res, err := newClient(t, srv).RenderURL(context.Background(), &RenderURLOptions{
		URL:    "https://example.com",
		Width:  800,
		Height: 600,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.path != "/image" {
		t.Errorf("expected /image, got %s", rec.path)
	}
	if rec.body["url"] != "https://example.com" {
		t.Errorf("url = %v", rec.body["url"])
	}
	if rec.body["fileExtension"] != "png" {
		t.Errorf("fileExtension = %v", rec.body["fileExtension"])
	}
	if res.URL != "https://cdn.pictify.io/shot.png" {
		t.Errorf("result url = %q", res.URL)
	}
}

func TestRenderURL_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 401, map[string]string{"message": "Invalid Request"})
	})
	_, err := newClient(t, srv).RenderURL(context.Background(), &RenderURLOptions{URL: "https://x.com"})
	var ae *AuthenticationError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *AuthenticationError, got %T: %v", err, err)
	}
}

// -----------------------------------------------------------------------------
// Render (POST /templates/:uid/render)
// -----------------------------------------------------------------------------

var mockRenderEnvelope = map[string]interface{}{
	"results": []interface{}{
		map[string]interface{}{
			"layout": "default", "url": "https://cdn.pictify.io/r/1.png",
			"width": 600, "height": 200, "format": "png", "name": "Default",
			"id": "r1", "createdAt": "t",
		},
	},
	"errors":        []interface{}{},
	"totalLayouts":  1,
	"totalRendered": 1,
	"totalErrors":   0,
	"templateUid":   "XL13XACH2V",
}

func TestRender(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, mockRenderEnvelope))

	res, err := newClient(t, srv).Render(context.Background(), &RenderOptions{
		TemplateID: "XL13XACH2V",
		Variables:  map[string]interface{}{"name": "Ada"},
		Format:     FormatPNG,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.path != "/templates/XL13XACH2V/render" {
		t.Errorf("expected /templates/XL13XACH2V/render, got %s", rec.path)
	}
	if rec.body["format"] != "png" {
		t.Errorf("format = %v", rec.body["format"])
	}
	vars, ok := rec.body["variables"].(map[string]interface{})
	if !ok || vars["name"] != "Ada" {
		t.Errorf("variables = %v", rec.body["variables"])
	}
	if res.URL() != "https://cdn.pictify.io/r/1.png" {
		t.Errorf("URL() = %q", res.URL())
	}
	if res.TemplateUID != "XL13XACH2V" {
		t.Errorf("templateUid = %q", res.TemplateUID)
	}
	if res.TotalRendered != 1 {
		t.Errorf("totalRendered = %d", res.TotalRendered)
	}
}

func TestRender_AllOptions(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, mockRenderEnvelope))

	_, err := newClient(t, srv).Render(context.Background(), &RenderOptions{
		TemplateID: "abc",
		Variables:  map[string]interface{}{"name": "Ada"},
		Format:     FormatPDF,
		Quality:    0.7,
		Width:      800,
		Height:     400,
		Layout:     "square",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.body["format"] != "pdf" {
		t.Errorf("format = %v, want pdf", rec.body["format"])
	}
	if rec.body["quality"] != 0.7 {
		t.Errorf("quality = %v, want 0.7", rec.body["quality"])
	}
	if rec.body["width"] != float64(800) || rec.body["height"] != float64(400) {
		t.Errorf("dimensions wrong: %v x %v", rec.body["width"], rec.body["height"])
	}
	if rec.body["layout"] != "square" {
		t.Errorf("layout = %v", rec.body["layout"])
	}
	// Single layout omits the layouts[] key.
	if _, ok := rec.body["layouts"]; ok {
		t.Error("expected no layouts[] when only layout is set")
	}
}

func TestRender_DefaultsEmptyVariables(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, mockRenderEnvelope))

	_, err := newClient(t, srv).Render(context.Background(), &RenderOptions{TemplateID: "abc"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// variables defaults to {} (present, empty) so the backend gets an object.
	v, ok := rec.body["variables"].(map[string]interface{})
	if !ok {
		t.Fatalf("expected variables object, got %v", rec.body["variables"])
	}
	if len(v) != 0 {
		t.Errorf("expected empty variables, got %v", v)
	}
}

func TestRender_PathEscaped(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, mockRenderEnvelope))

	_, err := newClient(t, srv).Render(context.Background(), &RenderOptions{TemplateID: "weird id/with spaces"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// The server sees the decoded path; the key check is the request succeeded
	// and the segment is preserved (no premature splitting on the raw space).
	if !strings.HasPrefix(rec.path, "/templates/") || !strings.HasSuffix(rec.path, "/render") {
		t.Errorf("unexpected escaped path: %s", rec.path)
	}
	if !strings.Contains(rec.path, "weird id/with spaces") {
		t.Errorf("expected decoded id in path, got %s", rec.path)
	}
}

func TestRender_DecodeError(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(200)
		w.Write([]byte("not json"))
	})
	_, err := newClient(t, srv).Render(context.Background(), &RenderOptions{TemplateID: "abc"})
	if err == nil || !strings.Contains(err.Error(), "decode response") {
		t.Fatalf("expected decode error, got %v", err)
	}
}

func TestRender_NotFound(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]string{"message": "Template not found"})
	})
	_, err := newClient(t, srv).Render(context.Background(), &RenderOptions{TemplateID: "nope"})
	var nf *TemplateNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *TemplateNotFoundError, got %T: %v", err, err)
	}
}

// -----------------------------------------------------------------------------
// RenderLayouts
// -----------------------------------------------------------------------------

func TestRenderLayouts(t *testing.T) {
	rec := &recordingHandler{}
	layoutEnvelope := map[string]interface{}{
		"results": []interface{}{
			map[string]interface{}{"layout": "default", "url": "https://cdn.pictify.io/d.png", "width": 1, "height": 1, "format": "png", "name": "d", "id": "1", "createdAt": "t"},
		},
		"errors": []interface{}{
			map[string]interface{}{"layout": "bogus", "error": "unknown layout"},
		},
		"totalLayouts":  2,
		"totalRendered": 1,
		"totalErrors":   1,
		"templateUid":   "abc",
	}
	srv := newServer(t, capture(t, rec, 200, layoutEnvelope))

	opts := &RenderOptions{TemplateID: "abc", Variables: map[string]interface{}{"name": "x"}}
	res, err := newClient(t, srv).RenderLayouts(context.Background(), opts, []string{"default", "bogus"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// layouts sent in body.
	got, ok := rec.body["layouts"].([]interface{})
	if !ok || len(got) != 2 {
		t.Errorf("expected 2 layouts in body, got %v", rec.body["layouts"])
	}
	// opts.Layouts mutated (documented convenience behavior).
	if len(opts.Layouts) != 2 {
		t.Errorf("expected opts.Layouts set, got %d", len(opts.Layouts))
	}
	// errors[] surfaced.
	if len(res.Errors) != 1 || res.Errors[0].Layout != "bogus" {
		t.Errorf("expected bogus layout in errors, got %+v", res.Errors)
	}
	if res.URL() != "https://cdn.pictify.io/d.png" {
		t.Errorf("URL() = %q", res.URL())
	}
}

func TestRenderLayouts_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 500, map[string]string{"message": "server error"})
	})
	_, err := newClient(t, srv).RenderLayouts(context.Background(), &RenderOptions{TemplateID: "abc"}, []string{"default"})
	var se *ServerError
	if !errors.As(err, &se) {
		t.Fatalf("expected *ServerError, got %T: %v", err, err)
	}
}

func TestRenderResult_URL_Empty(t *testing.T) {
	r := &RenderResult{}
	if r.URL() != "" {
		t.Errorf("expected empty URL for no results, got %q", r.URL())
	}
}

// -----------------------------------------------------------------------------
// RenderGIF (POST /gif)
// -----------------------------------------------------------------------------

func TestRenderGIF_FromHTML(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"gif": map[string]interface{}{
			"url": "https://cdn.pictify.io/g.gif", "uid": "gif_1",
			"width": 400, "height": 200, "animationLength": 2000,
		},
		"_meta": map[string]interface{}{"processingTime": 1234},
	}))

	res, err := newClient(t, srv).RenderGIF(context.Background(), &GIFOptions{
		HTML:    "<div>anim</div>",
		Width:   400,
		Height:  200,
		Quality: GIFQualityLow,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.path != "/gif" {
		t.Errorf("expected /gif, got %s", rec.path)
	}
	if rec.body["quality"] != "low" {
		t.Errorf("quality = %v", rec.body["quality"])
	}
	if rec.body["html"] != "<div>anim</div>" {
		t.Errorf("html = %v", rec.body["html"])
	}
	// Flattened from {gif:{...}}.
	if res.URL != "https://cdn.pictify.io/g.gif" || res.UID != "gif_1" || res.AnimationLength != 2000 {
		t.Errorf("unexpected flattened gif: %+v", res)
	}
}

func TestRenderGIF_FromTemplateUsesTemplateKey(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"gif": map[string]interface{}{"url": "u", "uid": "x", "width": 1, "height": 1, "animationLength": 1},
	}))

	_, err := newClient(t, srv).RenderGIF(context.Background(), &GIFOptions{
		TemplateID: "tmpl_1",
		Variables:  map[string]interface{}{"name": "x"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// /gif uses request key "template" (not templateId).
	if rec.body["template"] != "tmpl_1" {
		t.Errorf("expected template=tmpl_1, got %v", rec.body["template"])
	}
	if _, leaked := rec.body["templateId"]; leaked {
		t.Error("/gif body must not contain 'templateId'")
	}
	// quality defaults to medium.
	if rec.body["quality"] != "medium" {
		t.Errorf("quality default = %v, want medium", rec.body["quality"])
	}
}

func TestRenderGIF_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 422, map[string]string{"error": "source is not animated"})
	})
	_, err := newClient(t, srv).RenderGIF(context.Background(), &GIFOptions{HTML: "<div>static</div>"})
	var re *RenderError
	if !errors.As(err, &re) {
		t.Fatalf("expected *RenderError, got %T: %v", err, err)
	}
}

// -----------------------------------------------------------------------------
// RenderBatch + GetBatchResults
// -----------------------------------------------------------------------------

func TestRenderBatch(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 202, map[string]interface{}{
		"batchId":    "batch_1",
		"status":     "pending",
		"totalItems": 2,
	}))

	job, err := newClient(t, srv).RenderBatch(context.Background(), &BatchOptions{
		TemplateID: "tmpl_1",
		VariableSets: []map[string]interface{}{
			{"name": "A"}, {"name": "B"},
		},
		Format: FormatPNG,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.path != "/templates/tmpl_1/batch-render" {
		t.Errorf("expected /templates/tmpl_1/batch-render, got %s", rec.path)
	}
	sets, ok := rec.body["variableSets"].([]interface{})
	if !ok || len(sets) != 2 {
		t.Errorf("expected 2 variableSets, got %v", rec.body["variableSets"])
	}
	if job.BatchID != "batch_1" || job.Status != "pending" || job.TotalItems != 2 {
		t.Errorf("unexpected job: %+v", job)
	}
}

func TestRenderBatch_WithLayouts(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 202, map[string]interface{}{"batchId": "b", "status": "pending", "totalItems": 1}))

	_, err := newClient(t, srv).RenderBatch(context.Background(), &BatchOptions{
		TemplateID:   "tmpl_1",
		VariableSets: []map[string]interface{}{{"name": "A"}},
		Layouts:      []string{"default", "square"},
		Concurrency:  3,
		Quality:      0.8,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if l, ok := rec.body["layouts"].([]interface{}); !ok || len(l) != 2 {
		t.Errorf("expected 2 layouts, got %v", rec.body["layouts"])
	}
	if rec.body["concurrency"] != float64(3) {
		t.Errorf("concurrency = %v", rec.body["concurrency"])
	}
	if rec.body["quality"] != 0.8 {
		t.Errorf("quality = %v", rec.body["quality"])
	}
}

func TestRenderBatch_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 402, map[string]string{"message": "quota exceeded"})
	})
	_, err := newClient(t, srv).RenderBatch(context.Background(), &BatchOptions{
		TemplateID:   "tmpl_1",
		VariableSets: []map[string]interface{}{{"name": "A"}},
	})
	var qe *QuotaExceededError
	if !errors.As(err, &qe) {
		t.Fatalf("expected *QuotaExceededError, got %T: %v", err, err)
	}
}

func TestGetBatchResults(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"batchId":        "batch_1",
		"status":         "processing",
		"progress":       50,
		"totalItems":     2,
		"completedItems": 1,
		"failedItems":    0,
		"results": []interface{}{
			map[string]interface{}{"index": 0, "success": true, "variables": []interface{}{"name"}},
		},
		"errors": []interface{}{},
	}))

	res, err := newClient(t, srv).GetBatchResults(context.Background(), "batch_1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodGet || rec.path != "/templates/batch/batch_1/results" {
		t.Errorf("expected GET /templates/batch/batch_1/results, got %s %s", rec.method, rec.path)
	}
	if res.BatchID != "batch_1" || res.Status != "processing" || res.TotalItems != 2 {
		t.Errorf("unexpected results: %+v", res)
	}
	if len(res.Results) != 1 || !res.Results[0].Success || res.Results[0].Index != 0 {
		t.Errorf("unexpected per-item results: %+v", res.Results)
	}
}

func TestGetBatchResults_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]string{"message": "batch not found"})
	})
	_, err := newClient(t, srv).GetBatchResults(context.Background(), "missing")
	var nf *TemplateNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *TemplateNotFoundError, got %T: %v", err, err)
	}
}

// -----------------------------------------------------------------------------
// GetTemplate / ListTemplates / CreateTemplate
// -----------------------------------------------------------------------------

func TestGetTemplate_UnwrapsEnvelope(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template": map[string]interface{}{
			"uid":    "XL13XACH2V",
			"name":   "Card",
			"width":  600,
			"height": 200,
			"engine": "html",
			"variableDefinitions": []interface{}{
				map[string]interface{}{"name": "name", "type": "string"},
			},
			// Unknown engine field -> Extra.
			"customEngineField": "preserve-me",
		},
	}))

	tmpl, err := newClient(t, srv).GetTemplate(context.Background(), "XL13XACH2V")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.path != "/templates/XL13XACH2V" {
		t.Errorf("expected /templates/XL13XACH2V, got %s", rec.path)
	}
	if tmpl.UID != "XL13XACH2V" || tmpl.Name != "Card" || tmpl.Engine != "html" {
		t.Errorf("unexpected template: %+v", tmpl)
	}
	if len(tmpl.VariableDefinitions) != 1 || tmpl.VariableDefinitions[0].Name != "name" {
		t.Errorf("unexpected variableDefinitions: %+v", tmpl.VariableDefinitions)
	}
	// Pass-through of unknown fields.
	raw, ok := tmpl.Extra["customEngineField"]
	if !ok {
		t.Fatal("expected unknown field captured in Extra")
	}
	if string(raw) != `"preserve-me"` {
		t.Errorf("Extra value = %s", string(raw))
	}
}

func TestGetTemplate_NotFound(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]string{"message": "Template not found"})
	})
	_, err := newClient(t, srv).GetTemplate(context.Background(), "missing")
	var nf *TemplateNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *TemplateNotFoundError, got %T: %v", err, err)
	}
}

func TestListTemplates(t *testing.T) {
	rec := &recordingHandler{}
	var query string
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		capture(t, rec, 200, map[string]interface{}{
			"templates": []interface{}{
				map[string]interface{}{"uid": "a", "name": "A"},
				map[string]interface{}{"uid": "b", "name": "B"},
			},
			"pagination": map[string]interface{}{
				"page": 1, "limit": 5, "total": 2, "totalPages": 1, "hasNext": false, "hasPrev": false,
			},
		})(w, r)
	})

	list, err := newClient(t, srv).ListTemplates(context.Background(), &ListTemplatesOptions{
		Page:  1,
		Limit: 5,
		Sort:  "newest",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(query, "page=1") || !strings.Contains(query, "limit=5") || !strings.Contains(query, "sort=newest") {
		t.Errorf("unexpected query: %s", query)
	}
	if len(list.Templates) != 2 {
		t.Errorf("expected 2 templates, got %d", len(list.Templates))
	}
	if list.Pagination.Total != 2 || list.Pagination.Limit != 5 {
		t.Errorf("unexpected pagination: %+v", list.Pagination)
	}
}

func TestListTemplates_NilOptions(t *testing.T) {
	var query string
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		writeJSON(t, w, 200, map[string]interface{}{
			"templates":  []interface{}{},
			"pagination": map[string]interface{}{"page": 1, "limit": 12, "total": 0},
		})
	})

	list, err := newClient(t, srv).ListTemplates(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if query != "" {
		t.Errorf("expected no query string for nil options, got %q", query)
	}
	if len(list.Templates) != 0 {
		t.Errorf("expected empty templates, got %d", len(list.Templates))
	}
}

func TestListTemplates_Error(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 401, map[string]string{"message": "Invalid Request"})
	})
	_, err := newClient(t, srv).ListTemplates(context.Background(), &ListTemplatesOptions{Limit: 5})
	var ae *AuthenticationError
	if !errors.As(err, &ae) {
		t.Fatalf("expected *AuthenticationError, got %T: %v", err, err)
	}
}

func TestCreateTemplate(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template": map[string]interface{}{
			"uid":    "new_tmpl",
			"name":   "Welcome",
			"engine": "html",
			"variableDefinitions": []interface{}{
				map[string]interface{}{"name": "firstName", "type": "string"},
			},
		},
		"addedVariables": []interface{}{"firstName"},
	}))

	tmpl, err := newClient(t, srv).CreateTemplate(context.Background(), &CreateTemplateOptions{
		HTML:   "<div>Hi {{firstName}}</div>",
		Name:   "Welcome",
		Width:  400,
		Height: 150,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodPost || rec.path != "/templates" {
		t.Errorf("expected POST /templates, got %s %s", rec.method, rec.path)
	}
	if rec.body["html"] != "<div>Hi {{firstName}}</div>" {
		t.Errorf("html = %v", rec.body["html"])
	}
	if rec.body["name"] != "Welcome" {
		t.Errorf("name = %v", rec.body["name"])
	}
	if tmpl.UID != "new_tmpl" {
		t.Errorf("uid = %q", tmpl.UID)
	}
	if len(tmpl.VariableDefinitions) != 1 || tmpl.VariableDefinitions[0].Name != "firstName" {
		t.Errorf("unexpected variableDefinitions: %+v", tmpl.VariableDefinitions)
	}
}

func TestCreateTemplate_ValidationError(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 422, map[string]interface{}{
			"message": "Variable validation failed",
			"errors":  []interface{}{"html is required"},
		})
	})
	_, err := newClient(t, srv).CreateTemplate(context.Background(), &CreateTemplateOptions{HTML: ""})
	var re *RenderError
	if !errors.As(err, &re) {
		t.Fatalf("expected *RenderError, got %T: %v", err, err)
	}
	if re.Errors == nil {
		t.Error("expected validation Errors to be carried")
	}
}

// -----------------------------------------------------------------------------
// Video templates
// -----------------------------------------------------------------------------

func TestListVideoTemplates_UnwrapsEnvelope(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"templates": []interface{}{
			map[string]interface{}{
				"uid": "vt_1", "name": "Promo", "kind": "tsx",
				"width": 1080, "height": 1080, "fps": 30, "durationInFrames": 240,
				"posterUrl": "https://cdn.pictify.io/poster.png",
				"variableDefinitions": []interface{}{
					map[string]interface{}{"name": "title", "type": "string"},
				},
				// Unknown field -> Extra.
				"createdAt": "2026-08-01T00:00:00Z",
			},
			map[string]interface{}{"uid": "vt_2", "name": "Story", "kind": "timeline"},
		},
	}))

	templates, err := newClient(t, srv).ListVideoTemplates(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodGet || rec.path != "/video/templates" {
		t.Errorf("expected GET /video/templates, got %s %s", rec.method, rec.path)
	}
	if len(templates) != 2 {
		t.Fatalf("expected 2 templates, got %d", len(templates))
	}
	vt := templates[0]
	if vt.UID != "vt_1" || vt.Kind != "tsx" || vt.FPS != 30 || vt.DurationInFrames != 240 {
		t.Errorf("unexpected template: %+v", vt)
	}
	if vt.PosterURL != "https://cdn.pictify.io/poster.png" {
		t.Errorf("posterUrl = %q", vt.PosterURL)
	}
	if len(vt.VariableDefinitions) != 1 || vt.VariableDefinitions[0].Name != "title" {
		t.Errorf("unexpected variableDefinitions: %+v", vt.VariableDefinitions)
	}
	// Pass-through of unknown fields.
	if raw, ok := vt.Extra["createdAt"]; !ok || string(raw) != `"2026-08-01T00:00:00Z"` {
		t.Errorf("expected createdAt captured in Extra, got %v", vt.Extra)
	}
}

func TestListVideoTemplates_MissingKeyReturnsEmptySlice(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 200, map[string]interface{}{})
	})
	templates, err := newClient(t, srv).ListVideoTemplates(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if templates == nil || len(templates) != 0 {
		t.Errorf("expected non-nil empty slice, got %#v", templates)
	}
}

func TestGetVideoTemplateVariables(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"templateUid":  "vt_1",
		"templateName": "Promo",
		"kind":         "tsx",
		"variables": []interface{}{
			map[string]interface{}{
				"name": "title", "type": "string", "defaultValue": "Hello",
				"description": "Headline text",
				"validation":  map[string]interface{}{"maxLength": 80},
			},
		},
		"referenced": []interface{}{"title"},
	}))

	vars, err := newClient(t, srv).GetVideoTemplateVariables(context.Background(), "vt_1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodGet || rec.path != "/video/templates/vt_1/variables" {
		t.Errorf("expected GET /video/templates/vt_1/variables, got %s %s", rec.method, rec.path)
	}
	if vars.TemplateUID != "vt_1" || vars.TemplateName != "Promo" || vars.Kind != "tsx" {
		t.Errorf("unexpected result: %+v", vars)
	}
	if len(vars.Variables) != 1 || vars.Variables[0].Name != "title" || vars.Variables[0].DefaultValue != "Hello" {
		t.Errorf("unexpected variables: %+v", vars.Variables)
	}
	if len(vars.Referenced) != 1 || vars.Referenced[0] != "title" {
		t.Errorf("unexpected referenced: %+v", vars.Referenced)
	}
}

func TestGetVideoTemplateVariables_NotFound(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 404, map[string]string{"message": "Template not found"})
	})
	_, err := newClient(t, srv).GetVideoTemplateVariables(context.Background(), "missing")
	var nf *TemplateNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *TemplateNotFoundError, got %T: %v", err, err)
	}
}

func TestRenderVideo(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"url":              "https://cdn.pictify.io/v/1.mp4",
		"durationInFrames": 240,
		"format":           "mp4",
	}))

	res, err := newClient(t, srv).RenderVideo(context.Background(), &RenderVideoOptions{
		TemplateID: "vt_1",
		Variables:  map[string]interface{}{"title": "Welcome, Maya!"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodPost || rec.path != "/video/templates/vt_1/render" {
		t.Errorf("expected POST /video/templates/vt_1/render, got %s %s", rec.method, rec.path)
	}
	// format defaults to mp4.
	if rec.body["format"] != "mp4" {
		t.Errorf("format = %v, want mp4", rec.body["format"])
	}
	vars, ok := rec.body["variables"].(map[string]interface{})
	if !ok || vars["title"] != "Welcome, Maya!" {
		t.Errorf("variables = %v", rec.body["variables"])
	}
	if res.URL != "https://cdn.pictify.io/v/1.mp4" || res.DurationInFrames != 240 || res.Format != "mp4" {
		t.Errorf("unexpected result: %+v", res)
	}
}

func TestRenderVideo_GIFFormatAndEmptyVariables(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"url": "https://cdn.pictify.io/v/1.gif", "durationInFrames": 120, "format": "gif",
	}))

	res, err := newClient(t, srv).RenderVideo(context.Background(), &RenderVideoOptions{
		TemplateID: "vt_1",
		Format:     VideoFormatGIF,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.body["format"] != "gif" {
		t.Errorf("format = %v, want gif", rec.body["format"])
	}
	// variables defaults to {} (present, empty) so the backend gets an object.
	v, ok := rec.body["variables"].(map[string]interface{})
	if !ok || len(v) != 0 {
		t.Errorf("expected empty variables object, got %v", rec.body["variables"])
	}
	if res.Format != "gif" {
		t.Errorf("format = %q", res.Format)
	}
}

func TestRenderVideo_PathEscaped(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"url": "u", "durationInFrames": 1, "format": "mp4",
	}))

	_, err := newClient(t, srv).RenderVideo(context.Background(), &RenderVideoOptions{
		TemplateID: "weird id/with spaces",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.HasPrefix(rec.path, "/video/templates/") || !strings.HasSuffix(rec.path, "/render") {
		t.Errorf("unexpected escaped path: %s", rec.path)
	}
	if !strings.Contains(rec.path, "weird id/with spaces") {
		t.Errorf("expected decoded id in path, got %s", rec.path)
	}
}

func TestRenderVideo_NotBoundByClientTimeout(t *testing.T) {
	// The client-wide timeout is far shorter than the server's response time;
	// the render must still succeed because video calls use their own
	// long per-call timeout.
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		writeJSON(t, w, 200, map[string]interface{}{
			"url": "u", "durationInFrames": 1, "format": "mp4",
		})
	})

	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(0), WithTimeout(50*time.Millisecond))
	res, err := c.RenderVideo(context.Background(), &RenderVideoOptions{TemplateID: "vt_1"})
	if err != nil {
		t.Fatalf("expected long video timeout to apply, got error: %v", err)
	}
	if res.URL != "u" {
		t.Errorf("url = %q", res.URL)
	}
}

func TestRenderVideo_PerCallTimeout(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		writeJSON(t, w, 200, map[string]interface{}{
			"url": "u", "durationInFrames": 1, "format": "mp4",
		})
	})

	_, err := newClient(t, srv).RenderVideo(context.Background(), &RenderVideoOptions{
		TemplateID: "vt_1",
		Timeout:    50 * time.Millisecond,
	})
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("expected *TimeoutError, got %T: %v", err, err)
	}
}

func TestRenderVideo_ContextDeadlineStillWins(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		writeJSON(t, w, 200, map[string]interface{}{
			"url": "u", "durationInFrames": 1, "format": "mp4",
		})
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	_, err := newClient(t, srv).RenderVideo(ctx, &RenderVideoOptions{TemplateID: "vt_1"})
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("expected *TimeoutError, got %T: %v", err, err)
	}
}

func TestRenderVideo_QuotaError(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 429, map[string]string{"message": "Video render quota exceeded", "code": "quota_exceeded"})
	})
	_, err := newClient(t, srv).RenderVideo(context.Background(), &RenderVideoOptions{TemplateID: "vt_1"})
	var qe *QuotaExceededError
	if !errors.As(err, &qe) {
		t.Fatalf("expected *QuotaExceededError, got %T: %v", err, err)
	}
}

func TestGenerateVideoTemplate(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template": map[string]interface{}{
			"uid": "vt_new", "name": "Launch teaser", "kind": "tsx",
			"width": 1920, "height": 1080, "fps": 30, "durationInFrames": 300,
			"status": "draft",
		},
		"previewUrl": "https://cdn.pictify.io/preview.png",
	}))

	res, err := newClient(t, srv).GenerateVideoTemplate(context.Background(), &GenerateVideoTemplateOptions{
		Prompt:          "Product launch teaser for a coffee brand",
		Width:           1920,
		Height:          1080,
		DurationSeconds: 10,
		BrandColor:      "#6633ff",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodPost || rec.path != "/video/templates/generate" {
		t.Errorf("expected POST /video/templates/generate, got %s %s", rec.method, rec.path)
	}
	if rec.body["prompt"] != "Product launch teaser for a coffee brand" {
		t.Errorf("prompt = %v", rec.body["prompt"])
	}
	if rec.body["width"] != float64(1920) || rec.body["height"] != float64(1080) {
		t.Errorf("dimensions wrong: %v x %v", rec.body["width"], rec.body["height"])
	}
	if rec.body["durationSeconds"] != float64(10) {
		t.Errorf("durationSeconds = %v", rec.body["durationSeconds"])
	}
	if rec.body["brandColor"] != "#6633ff" {
		t.Errorf("brandColor = %v", rec.body["brandColor"])
	}
	if res.Template.UID != "vt_new" || res.Template.Status != "draft" {
		t.Errorf("unexpected template: %+v", res.Template)
	}
	if res.PreviewURL != "https://cdn.pictify.io/preview.png" {
		t.Errorf("previewUrl = %q", res.PreviewURL)
	}
}

func TestGenerateVideoTemplate_SendsExplicitDefaults(t *testing.T) {
	// The documented default is 8s at 1080x1080, but the backend's own
	// durationSeconds default is 5 — the SDK must send the defaults
	// explicitly rather than omitting the fields.
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template":   map[string]interface{}{"uid": "vt_new"},
		"previewUrl": nil,
	}))

	res, err := newClient(t, srv).GenerateVideoTemplate(context.Background(), &GenerateVideoTemplateOptions{
		Prompt: "Minimal prompt",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.body["width"] != float64(1080) || rec.body["height"] != float64(1080) {
		t.Errorf("expected explicit 1080x1080 defaults, got %v x %v", rec.body["width"], rec.body["height"])
	}
	if rec.body["durationSeconds"] != float64(8) {
		t.Errorf("durationSeconds = %v, want explicit 8", rec.body["durationSeconds"])
	}
	if _, leaked := rec.body["brandColor"]; leaked {
		t.Error("body must not contain brandColor when unset")
	}
	// null previewUrl decodes to "".
	if res.PreviewURL != "" {
		t.Errorf("previewUrl = %q, want empty", res.PreviewURL)
	}
}

func TestCreateVideoTemplate_Defaults(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template": map[string]interface{}{
			"uid": "vt_created", "name": "My Scene", "kind": "tsx",
			"width": 1080, "height": 1080, "fps": 30, "durationInFrames": 240,
			"status": "draft",
		},
	}))

	tsx := "export const schema = z.object({}); export default () => null;"
	tmpl, err := newClient(t, srv).CreateVideoTemplate(context.Background(), &CreateVideoTemplateOptions{
		Name: "My Scene",
		TSX:  tsx,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rec.method != http.MethodPost || rec.path != "/video/templates" {
		t.Errorf("expected POST /video/templates, got %s %s", rec.method, rec.path)
	}
	if rec.body["name"] != "My Scene" || rec.body["tsx"] != tsx {
		t.Errorf("name/tsx wrong: %v / %v", rec.body["name"], rec.body["tsx"])
	}
	if rec.body["kind"] != "tsx" {
		t.Errorf("kind = %v, want tsx", rec.body["kind"])
	}
	if rec.body["status"] != "draft" {
		t.Errorf("status = %v, want draft", rec.body["status"])
	}
	// Defaults: 1080x1080, 30fps, 8s -> 240 frames.
	if rec.body["width"] != float64(1080) || rec.body["height"] != float64(1080) {
		t.Errorf("dimensions wrong: %v x %v", rec.body["width"], rec.body["height"])
	}
	if rec.body["fps"] != float64(30) {
		t.Errorf("fps = %v, want 30", rec.body["fps"])
	}
	if rec.body["durationInFrames"] != float64(240) {
		t.Errorf("durationInFrames = %v, want 240", rec.body["durationInFrames"])
	}
	// durationSeconds is an SDK-level input, never sent on the wire.
	if _, leaked := rec.body["durationSeconds"]; leaked {
		t.Error("body must not contain 'durationSeconds'")
	}
	// {template} envelope unwrapped.
	if tmpl.UID != "vt_created" || tmpl.Status != "draft" {
		t.Errorf("unexpected template: %+v", tmpl)
	}
}

func TestCreateVideoTemplate_RoundsDurationInFrames(t *testing.T) {
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{
		"template": map[string]interface{}{"uid": "vt_created"},
	}))

	_, err := newClient(t, srv).CreateVideoTemplate(context.Background(), &CreateVideoTemplateOptions{
		Name:            "Fractional",
		TSX:             "scene",
		FPS:             24,
		DurationSeconds: 2.51,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// round(2.51 * 24) = round(60.24) = 60.
	if rec.body["fps"] != float64(24) {
		t.Errorf("fps = %v, want 24", rec.body["fps"])
	}
	if rec.body["durationInFrames"] != float64(60) {
		t.Errorf("durationInFrames = %v, want 60", rec.body["durationInFrames"])
	}
}

func TestCreateVideoTemplate_CompileGate422(t *testing.T) {
	// The compile gate rejects invalid tsx with the compiler errors and saves
	// nothing. The REAL backend sends {errors: [...]} with NO message key —
	// those strings are the fix instructions, so they join into the message
	// (and stay available raw on RenderError.Errors).
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(t, w, 422, map[string]interface{}{
			"errors": []interface{}{
				"TS2304: Cannot find name 'Sequnce'.",
				"schema field 'title' is missing a default",
			},
		})
	})
	_, err := newClient(t, srv).CreateVideoTemplate(context.Background(), &CreateVideoTemplateOptions{
		Name: "Broken",
		TSX:  "not tsx",
	})
	var re *RenderError
	if !errors.As(err, &re) {
		t.Fatalf("expected *RenderError, got %T: %v", err, err)
	}
	want := "TS2304: Cannot find name 'Sequnce'.; schema field 'title' is missing a default"
	if re.Message != want {
		t.Errorf("expected joined compile errors as message, got %q", re.Message)
	}
	compileErrs, ok := re.Errors.([]interface{})
	if !ok || len(compileErrs) != 2 || compileErrs[0] != "TS2304: Cannot find name 'Sequnce'." {
		t.Errorf("expected compiler errors carried on Errors, got %v", re.Errors)
	}
}

// -----------------------------------------------------------------------------
// Transport behavior: retries, network errors, context cancellation, body strip
// -----------------------------------------------------------------------------

func TestRetry_On5xxThenSuccess(t *testing.T) {
	var calls int
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls < 3 {
			writeJSON(t, w, 503, map[string]string{"message": "unavailable"})
			return
		}
		writeJSON(t, w, 200, map[string]interface{}{"url": "u", "id": "i", "createdAt": "c"})
	})

	// Short backoff is fine: attempt 0 sleeps 1s, attempt 1 sleeps 2s. Keep
	// retries but accept the small delay (test budget allows it).
	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(3))
	res, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	if err != nil {
		t.Fatalf("unexpected error after retries: %v", err)
	}
	if res.URL != "u" {
		t.Errorf("url = %q", res.URL)
	}
	if calls != 3 {
		t.Errorf("expected 3 calls, got %d", calls)
	}
}

func TestRetry_ExhaustedReturnsServerError(t *testing.T) {
	var calls int
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(t, w, 500, map[string]string{"message": "server error"})
	})

	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(1))
	_, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	var se *ServerError
	if !errors.As(err, &se) {
		t.Fatalf("expected *ServerError, got %T: %v", err, err)
	}
	if calls != 2 { // initial + 1 retry
		t.Errorf("expected 2 calls, got %d", calls)
	}
}

func TestNoRetry_On4xx(t *testing.T) {
	var calls int
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		writeJSON(t, w, 400, map[string]string{"error": "bad request"})
	})

	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(3))
	_, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 1 {
		t.Errorf("expected 1 call (no retry on 4xx), got %d", calls)
	}
}

func TestNetworkError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := srv.URL
	srv.Close() // force connection failure

	c := NewClient("k", WithBaseURL(url), WithMaxRetries(0))
	_, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	var ne *NetworkError
	if !errors.As(err, &ne) {
		t.Fatalf("expected *NetworkError, got %T: %v", err, err)
	}
}

func TestContextCancellation(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		writeJSON(t, w, 200, map[string]interface{}{"url": "u", "id": "i", "createdAt": "c"})
	})

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()

	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(0))
	_, err := c.RenderHTML(ctx, &RenderHTMLOptions{HTML: "<div>x</div>"})
	if err == nil {
		t.Fatal("expected context cancellation error")
	}
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("expected *TimeoutError on context deadline, got %T: %v", err, err)
	}
}

func TestClientTimeout_NeverRetried(t *testing.T) {
	// Generation endpoints are billed, non-idempotent POSTs — the server
	// keeps rendering (and meters) after the client aborts, so each retry of
	// a timed-out call could bill another render. Exactly ONE request must be
	// made even with retries configured.
	var calls int32
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"url":"u"}`))
	})

	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(2), WithTimeout(50*time.Millisecond))
	_, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	var te *TimeoutError
	if !errors.As(err, &te) {
		t.Fatalf("expected *TimeoutError, got %T: %v", err, err)
	}
	// A would-be retry fires after the 1s backoff — wait past it to prove no
	// second request is ever made.
	time.Sleep(1200 * time.Millisecond)
	if n := atomic.LoadInt32(&calls); n != 1 {
		t.Errorf("expected exactly 1 request on client timeout, got %d", n)
	}
}

func TestStripNil(t *testing.T) {
	m := map[string]interface{}{
		"keep":     "value",
		"keepZero": 0,
		"drop":     nil,
	}
	stripNil(m)
	if _, ok := m["drop"]; ok {
		t.Error("expected nil value to be stripped")
	}
	if _, ok := m["keep"]; !ok {
		t.Error("expected non-nil value to be kept")
	}
	if _, ok := m["keepZero"]; !ok {
		t.Error("expected zero (non-nil) value to be kept")
	}
}

func TestRenderHTML_NilBodyFieldStripped(t *testing.T) {
	// Selector is empty -> nil-equivalent omission is not asserted here (it is
	// sent as ""), but confirm an explicitly-nil map value is dropped end to
	// end via a render with no optional fields set.
	rec := &recordingHandler{}
	srv := newServer(t, capture(t, rec, 200, map[string]interface{}{"url": "u", "id": "i", "createdAt": "c"}))
	_, err := newClient(t, srv).RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// width/height were never set (0) and are therefore omitted from the body.
	if _, ok := rec.body["width"]; ok {
		t.Error("expected width omitted when unset")
	}
	if _, ok := rec.body["height"]; ok {
		t.Error("expected height omitted when unset")
	}
}

func TestNonJSONErrorBodyUsedAsMessage(t *testing.T) {
	srv := newServer(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(500)
		w.Write([]byte("upstream exploded"))
	})
	c := NewClient("k", WithBaseURL(srv.URL), WithMaxRetries(0))
	_, err := c.RenderHTML(context.Background(), &RenderHTMLOptions{HTML: "<div>x</div>"})
	var se *ServerError
	if !errors.As(err, &se) {
		t.Fatalf("expected *ServerError, got %T: %v", err, err)
	}
	if !strings.Contains(se.Message, "upstream exploded") {
		t.Errorf("expected non-JSON body used as message, got %q", se.Message)
	}
}
