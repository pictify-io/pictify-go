package pictify

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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
