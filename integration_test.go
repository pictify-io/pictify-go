//go:build integration

// Package pictify integration tests — exercise every exported method against
// the REAL Pictify API at https://api.pictify.io. They are excluded from the
// normal `go test ./...` run by the `integration` build tag above.
//
// Run them live:
//
//	PICTIFY_API_KEY=sk_xxx PICTIFY_TEMPLATE_ID=XL13XACH2V \
//	  go test -tags=integration -v ./...
//
// Optional environment variables:
//
//	PICTIFY_TEMPLATE_ID  - a real template UID (variables: name, company) used
//	                       by Render, RenderLayouts, GetTemplate, RenderBatch.
//	                       Also accepts the legacy PICTIFY_TEST_TEMPLATE_ID.
//	                       Template-dependent tests skip when unset.
//	PICTIFY_BASE_URL     - override the API base URL (defaults to the SDK
//	                       default, https://api.pictify.io).
//
// Every test calls t.Skip(...) when PICTIFY_API_KEY is empty so the suite is a
// no-op in CI without credentials. These make real network calls and create
// real renders (consuming quota) — the set is intentionally tight.
package pictify

import (
	"context"
	"errors"
	"os"
	"regexp"
	"testing"
	"time"
)

var urlRE = regexp.MustCompile(`^https?://`)

func apiKey(t *testing.T) string {
	t.Helper()
	key := os.Getenv("PICTIFY_API_KEY")
	if key == "" {
		t.Skip("PICTIFY_API_KEY not set; skipping integration test")
	}
	return key
}

func templateID(t *testing.T) string {
	t.Helper()
	id := os.Getenv("PICTIFY_TEMPLATE_ID")
	if id == "" {
		id = os.Getenv("PICTIFY_TEST_TEMPLATE_ID")
	}
	if id == "" {
		t.Skip("PICTIFY_TEMPLATE_ID not set; skipping template-based integration test")
	}
	return id
}

func integrationClient(t *testing.T) *Client {
	t.Helper()
	key := apiKey(t)
	opts := []ClientOption{WithTimeout(90 * time.Second)}
	if baseURL := os.Getenv("PICTIFY_BASE_URL"); baseURL != "" {
		opts = append(opts, WithBaseURL(baseURL))
	}
	return NewClient(key, opts...)
}

func testCtx(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// --- RenderHTML ---

func TestIntegration_RenderHTML(t *testing.T) {
	client := integrationClient(t)
	res, err := client.RenderHTML(testCtx(t), &RenderHTMLOptions{
		HTML:   `<div style="font-size:48px;padding:40px;background:#fff">Integration test (Go)</div>`,
		Width:  600,
		Height: 300,
	})
	if err != nil {
		t.Fatalf("RenderHTML failed: %v", err)
	}
	if !urlRE.MatchString(res.URL) {
		t.Errorf("expected a real URL, got %q", res.URL)
	}
	if res.ID == "" || res.CreatedAt == "" {
		t.Errorf("expected id and createdAt, got %+v", res)
	}
	t.Logf("[integration] RenderHTML -> %s", res.URL)
}

// --- RenderURL ---

func TestIntegration_RenderURL(t *testing.T) {
	client := integrationClient(t)
	res, err := client.RenderURL(testCtx(t), &RenderURLOptions{
		URL:    "https://example.com",
		Width:  800,
		Height: 600,
	})
	if err != nil {
		t.Fatalf("RenderURL failed: %v", err)
	}
	if !urlRE.MatchString(res.URL) {
		t.Errorf("expected a real URL, got %q", res.URL)
	}
	t.Logf("[integration] RenderURL -> %s", res.URL)
}

// --- Render (template) ---

func TestIntegration_Render(t *testing.T) {
	client := integrationClient(t)
	id := templateID(t)

	res, err := client.Render(testCtx(t), &RenderOptions{
		TemplateID: id,
		Variables:  map[string]interface{}{"name": "Ada", "company": "Pictify"},
		Format:     FormatPNG,
	})
	if err != nil {
		t.Fatalf("Render failed: %v", err)
	}
	if len(res.Results) == 0 {
		t.Fatal("expected at least one rendered result")
	}
	if !urlRE.MatchString(res.URL()) {
		t.Errorf("expected a real URL, got %q", res.URL())
	}
	if res.TemplateUID != id {
		t.Errorf("expected templateUid %q, got %q", id, res.TemplateUID)
	}
	t.Logf("[integration] Render -> %s", res.URL())
}

// --- RenderLayouts (bogus layout routes into Errors[]) ---

func TestIntegration_RenderLayouts(t *testing.T) {
	client := integrationClient(t)
	id := templateID(t)

	res, err := client.RenderLayouts(testCtx(t), &RenderOptions{
		TemplateID: id,
		Variables:  map[string]interface{}{"name": "Ada", "company": "Pictify"},
	}, []string{"default", "definitely-not-a-real-layout"})
	if err != nil {
		t.Fatalf("RenderLayouts failed: %v", err)
	}

	// 'default' should render.
	var defaultURL string
	for _, item := range res.Results {
		if item.Layout == "default" {
			defaultURL = item.URL
		}
	}
	if !urlRE.MatchString(defaultURL) {
		t.Errorf("expected default layout to render, got %q", defaultURL)
	}

	// The bogus layout should land in Errors[].
	if len(res.Errors) == 0 {
		t.Error("expected at least one layout error")
	}
	foundBogus := false
	for _, e := range res.Errors {
		if e.Layout == "definitely-not-a-real-layout" {
			foundBogus = true
		}
	}
	if !foundBogus {
		t.Errorf("expected bogus layout in Errors[], got %+v", res.Errors)
	}
	t.Logf("[integration] RenderLayouts -> default:%s errors:%d", defaultURL, len(res.Errors))
}

// --- RenderGIF (from raw HTML) ---

func TestIntegration_RenderGIF(t *testing.T) {
	client := integrationClient(t)

	res, err := client.RenderGIF(testCtx(t), &GIFOptions{
		HTML: `<style>@keyframes p{0%{opacity:.2}50%{opacity:1}100%{opacity:.2}}` +
			`div{font-size:40px;padding:30px;background:#fff;animation:p 2s infinite}</style>` +
			`<div>gif test</div>`,
		Width:   400,
		Height:  200,
		Quality: GIFQualityLow,
	})
	if err != nil {
		t.Fatalf("RenderGIF failed: %v", err)
	}
	if !urlRE.MatchString(res.URL) {
		t.Errorf("expected a real GIF URL, got %q", res.URL)
	}
	if res.UID == "" {
		t.Error("expected a GIF uid")
	}
	if res.AnimationLength <= 0 {
		t.Errorf("expected animationLength > 0, got %d", res.AnimationLength)
	}
	t.Logf("[integration] RenderGIF -> %s", res.URL)
}

// --- ListTemplates ---

func TestIntegration_ListTemplates(t *testing.T) {
	client := integrationClient(t)

	list, err := client.ListTemplates(testCtx(t), &ListTemplatesOptions{Limit: 5})
	if err != nil {
		t.Fatalf("ListTemplates failed: %v", err)
	}
	t.Logf("[integration] ListTemplates -> total:%d pageSize:%d", list.Pagination.Total, len(list.Templates))
}

// --- GetTemplate ---

func TestIntegration_GetTemplate(t *testing.T) {
	client := integrationClient(t)
	id := templateID(t)

	tmpl, err := client.GetTemplate(testCtx(t), id)
	if err != nil {
		t.Fatalf("GetTemplate failed: %v", err)
	}
	if tmpl.UID != id {
		t.Errorf("expected uid %q, got %q", id, tmpl.UID)
	}
	t.Logf("[integration] GetTemplate -> %s (%s)", tmpl.UID, tmpl.Name)
}

// --- CreateTemplate (throwaway) ---

func TestIntegration_CreateTemplate(t *testing.T) {
	client := integrationClient(t)

	tmpl, err := client.CreateTemplate(testCtx(t), &CreateTemplateOptions{
		HTML:   `<div style="padding:20px;font-size:24px">Hi {{firstName}}</div>`,
		Name:   "Go SDK integration throwaway " + time.Now().Format(time.RFC3339Nano),
		Width:  400,
		Height: 150,
	})
	if err != nil {
		t.Fatalf("CreateTemplate failed: %v", err)
	}
	if tmpl.UID == "" {
		t.Fatal("expected a template uid")
	}
	// Variables auto-extracted from {{firstName}}.
	found := false
	for _, v := range tmpl.VariableDefinitions {
		if v.Name == "firstName" {
			found = true
		}
	}
	if !found {
		t.Errorf("expected firstName in variableDefinitions, got %+v", tmpl.VariableDefinitions)
	}
	t.Logf("[integration] CreateTemplate -> uid:%s", tmpl.UID)
}

// --- RenderBatch + GetBatchResults (tolerant of pending) ---

func TestIntegration_RenderBatchAndResults(t *testing.T) {
	client := integrationClient(t)
	id := templateID(t)

	job, err := client.RenderBatch(testCtx(t), &BatchOptions{
		TemplateID: id,
		VariableSets: []map[string]interface{}{
			{"name": "A", "company": "X"},
			{"name": "B", "company": "Y"},
		},
		Format: FormatPNG,
	})
	if err != nil {
		t.Fatalf("RenderBatch failed: %v", err)
	}
	if job.BatchID == "" {
		t.Fatal("expected a batchId")
	}
	if job.TotalItems != 2 {
		t.Errorf("expected totalItems 2, got %d", job.TotalItems)
	}
	t.Logf("[integration] RenderBatch -> batchId:%s status:%s", job.BatchID, job.Status)

	// Poll once; the job may still be pending — assert tolerantly.
	results, err := client.GetBatchResults(testCtx(t), job.BatchID)
	if err != nil {
		t.Fatalf("GetBatchResults failed: %v", err)
	}
	if results.BatchID != job.BatchID {
		t.Errorf("expected batchId %q, got %q", job.BatchID, results.BatchID)
	}
	if results.TotalItems != 2 {
		t.Errorf("expected totalItems 2, got %d", results.TotalItems)
	}
	validStatus := map[string]bool{
		"pending": true, "processing": true, "completed": true,
		"partial": true, "failed": true, "cancelled": true,
	}
	if !validStatus[results.Status] {
		t.Errorf("unexpected batch status: %q", results.Status)
	}
	t.Logf("[integration] GetBatchResults -> status:%s completed:%d", results.Status, results.CompletedItems)
}

// --- Error path: typed TemplateNotFoundError against the real API ---

func TestIntegration_NotFound(t *testing.T) {
	client := integrationClient(t)

	_, err := client.GetTemplate(testCtx(t), "definitely-not-a-real-template-id-xyz")
	if err == nil {
		t.Fatal("expected an error for a non-existent template")
	}
	var nf *TemplateNotFoundError
	if !errors.As(err, &nf) {
		t.Fatalf("expected *TemplateNotFoundError, got %T: %v", err, err)
	}
	t.Logf("[integration] not-found -> %v", err)
}

// --- Error path: typed AuthenticationError with a bad key ---

func TestIntegration_AuthError(t *testing.T) {
	_ = apiKey(t) // skip-guard: only run when credentials are configured
	opts := []ClientOption{WithMaxRetries(0)}
	if baseURL := os.Getenv("PICTIFY_BASE_URL"); baseURL != "" {
		opts = append(opts, WithBaseURL(baseURL))
	}
	client := NewClient("sk_definitely_invalid_key", opts...)

	_, err := client.ListTemplates(testCtx(t), &ListTemplatesOptions{Limit: 1})
	if err == nil {
		t.Fatal("expected an error with an invalid API key")
	}
	t.Logf("[integration] invalid key -> %v", err)
}
