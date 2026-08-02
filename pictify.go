// Package pictify provides a Go client for the Pictify API.
//
// Pictify generates images, PDFs, and GIFs from raw HTML, live URLs, and
// reusable templates.
//
// Example:
//
//	client := pictify.NewClient("your-api-key")
//
//	img, err := client.RenderHTML(context.Background(), &pictify.RenderHTMLOptions{
//	    HTML:   `<div style="font-size:48px">Hello World</div>`,
//	    Width:  1200,
//	    Height: 630,
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(img.URL)
//
//	// Render a template.
//	res, err := client.Render(context.Background(), &pictify.RenderOptions{
//	    TemplateID: "your-template-uid",
//	    Variables:  map[string]interface{}{"name": "Ada", "company": "Pictify"},
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(res.URL()) // results[0].url
package pictify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// ImageFormat is an output format for image/template renders.
type ImageFormat string

const (
	FormatPNG  ImageFormat = "png"
	FormatJPG  ImageFormat = "jpg"
	FormatJPEG ImageFormat = "jpeg"
	FormatWebP ImageFormat = "webp"
	FormatPDF  ImageFormat = "pdf"
)

// VideoFormat is an output format for video template renders.
type VideoFormat string

const (
	VideoFormatMP4 VideoFormat = "mp4"
	VideoFormatGIF VideoFormat = "gif"
)

// GIFQuality is a GIF quality preset accepted by the /gif endpoint.
type GIFQuality string

const (
	GIFQualityLow    GIFQuality = "low"
	GIFQualityMedium GIFQuality = "medium"
	GIFQualityHigh   GIFQuality = "high"
)

// DefaultBaseURL is the default Pictify API endpoint.
const DefaultBaseURL = "https://api.pictify.io"

// DefaultTimeout is the default per-request timeout.
const DefaultTimeout = 30 * time.Second

// DefaultVideoRenderTimeout is the default per-call timeout for RenderVideo.
// Video renders legitimately run for minutes, so video calls do NOT use the
// client-wide timeout (DefaultTimeout); see RenderVideoOptions.Timeout.
const DefaultVideoRenderTimeout = 5 * time.Minute

// DefaultVideoAuthoringTimeout is the default per-call timeout for
// GenerateVideoTemplate and CreateVideoTemplate (AI generation takes 30-60s;
// the create compile gate bundles the scene server-side).
const DefaultVideoAuthoringTimeout = 3 * time.Minute

// DefaultMaxRetries is the default number of retries for 5xx/network failures.
const DefaultMaxRetries = 3

// sdkVersion is reported in the User-Agent header.
const sdkVersion = "1.1.0"

// Client is the Pictify API client.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	maxRetries int
}

// ClientOption configures a Client.
type ClientOption func(*Client)

// WithBaseURL sets a custom base URL for the API. A trailing slash is trimmed.
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		c.baseURL = strings.TrimRight(baseURL, "/")
	}
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(client *http.Client) ClientOption {
	return func(c *Client) {
		c.httpClient = client
	}
}

// WithTimeout sets the per-request timeout on the client's HTTP client.
//
// Video template calls (RenderVideo / GenerateVideoTemplate /
// CreateVideoTemplate) do NOT use this timeout — they run for minutes and use
// their own per-call defaults, overridable via the Timeout field on their
// options structs (and always cancellable earlier through ctx).
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *Client) {
		c.httpClient.Timeout = timeout
	}
}

// WithMaxRetries sets the maximum number of retries for 5xx/network failures.
func WithMaxRetries(retries int) ClientOption {
	return func(c *Client) {
		c.maxRetries = retries
	}
}

// NewClient creates a new Pictify client. The API key is required; options may
// override the base URL, HTTP client, timeout, and retry count.
func NewClient(apiKey string, opts ...ClientOption) *Client {
	c := &Client{
		apiKey:  apiKey,
		baseURL: DefaultBaseURL,
		httpClient: &http.Client{
			Timeout: DefaultTimeout,
		},
		maxRetries: DefaultMaxRetries,
	}

	for _, opt := range opts {
		opt(c)
	}

	return c
}

// -----------------------------------------------------------------------------
// Image rendering (POST /image)
// -----------------------------------------------------------------------------

// RenderHTMLOptions are the parameters for rendering an image from raw HTML
// (POST /image).
type RenderHTMLOptions struct {
	// HTML is the raw HTML content to render (required).
	HTML string

	// CSS is optional CSS. It is injected into the HTML inside a <style> tag
	// before rendering, since the /image endpoint accepts a single html field.
	CSS string

	// Width is the output width in pixels (default: 1280).
	Width int

	// Height is the output height in pixels (default: 720).
	Height int

	// Selector crops the screenshot to a specific element via a CSS selector.
	Selector string

	// Format is the output format, mapped to fileExtension (default: png).
	Format ImageFormat
}

// RenderURLOptions are the parameters for screenshotting a live URL
// (POST /image with url).
type RenderURLOptions struct {
	// URL is the page to screenshot (required).
	URL string

	// Width is the output width in pixels (default: 1280).
	Width int

	// Height is the output height in pixels (default: 720).
	Height int

	// Selector crops the screenshot to a specific element via a CSS selector.
	Selector string

	// Format is the output format, mapped to fileExtension (default: png).
	Format ImageFormat
}

// ImageResult is the result of an /image render (RenderHTML / RenderURL).
type ImageResult struct {
	// URL is the CDN URL of the rendered image.
	URL string `json:"url"`
	// ID is the unique image ID.
	ID string `json:"id"`
	// CreatedAt is the ISO timestamp of when the image was created.
	CreatedAt string `json:"createdAt"`
}

// RenderHTML renders an image (or PDF) directly from HTML.
//
// POST /image — returns {url, id, createdAt}.
func (c *Client) RenderHTML(ctx context.Context, opts *RenderHTMLOptions) (*ImageResult, error) {
	html := opts.HTML
	if opts.CSS != "" {
		html = "<style>" + opts.CSS + "</style>" + opts.HTML
	}

	fileExtension := string(opts.Format)
	if fileExtension == "" {
		fileExtension = string(FormatPNG)
	}

	body := map[string]interface{}{
		"html":          html,
		"selector":      opts.Selector,
		"fileExtension": fileExtension,
	}
	if opts.Width > 0 {
		body["width"] = opts.Width
	}
	if opts.Height > 0 {
		body["height"] = opts.Height
	}

	var result ImageResult
	if err := c.do(ctx, http.MethodPost, "/image", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// RenderURL screenshots a live URL.
//
// POST /image with url — returns {url, id, createdAt}.
func (c *Client) RenderURL(ctx context.Context, opts *RenderURLOptions) (*ImageResult, error) {
	fileExtension := string(opts.Format)
	if fileExtension == "" {
		fileExtension = string(FormatPNG)
	}

	body := map[string]interface{}{
		"url":           opts.URL,
		"selector":      opts.Selector,
		"fileExtension": fileExtension,
	}
	if opts.Width > 0 {
		body["width"] = opts.Width
	}
	if opts.Height > 0 {
		body["height"] = opts.Height
	}

	var result ImageResult
	if err := c.do(ctx, http.MethodPost, "/image", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// -----------------------------------------------------------------------------
// Template rendering (POST /templates/:uid/render)
// -----------------------------------------------------------------------------

// RenderOptions are the parameters for rendering a template
// (POST /templates/:uid/render).
type RenderOptions struct {
	// TemplateID is the UID of the template to render (required).
	TemplateID string

	// Variables are the values to inject into the template.
	Variables map[string]interface{}

	// Format is the output format (default: png; pdf is supported).
	Format ImageFormat

	// Quality is the render quality for raster/JPEG output (0.1-1.0, default 0.9).
	Quality float64

	// Width is the output width in pixels (10-4096).
	Width int

	// Height is the output height in pixels (10-4096).
	Height int

	// Layout renders a single named layout variant.
	Layout string

	// Layouts renders multiple named layout variants (max 20). Use "default"
	// for the base layout.
	Layouts []string
}

// RenderResultItem is a single rendered item in a template render response.
type RenderResultItem struct {
	// Layout is the layout variant name (e.g. "default", "square", "story").
	Layout string `json:"layout"`
	// URL is the CDN URL of the rendered image.
	URL string `json:"url"`
	// Width is the width of the rendered image in pixels.
	Width int `json:"width"`
	// Height is the height of the rendered image in pixels.
	Height int `json:"height"`
	// Format is the output format.
	Format string `json:"format"`
	// Name is a human-readable name for this variant.
	Name string `json:"name"`
	// ID is the unique render ID for this item.
	ID string `json:"id"`
	// CreatedAt is the ISO timestamp of when this item was created.
	CreatedAt string `json:"createdAt"`
}

// RenderErrorEntry describes a layout that failed to render.
type RenderErrorEntry struct {
	// Layout is the layout variant name that failed.
	Layout string `json:"layout"`
	// Error is the error message.
	Error string `json:"error"`
}

// RenderResult is the result of a template render (Render / RenderLayouts).
//
// The API returns a results[] envelope. Use the URL method for the URL of the
// first rendered item.
type RenderResult struct {
	// Results holds the successfully rendered items.
	Results []RenderResultItem `json:"results"`
	// Errors holds the failures for layouts that did not render.
	Errors []RenderErrorEntry `json:"errors"`
	// TotalLayouts is the number of layouts requested.
	TotalLayouts int `json:"totalLayouts"`
	// TotalRendered is the number of layouts rendered successfully.
	TotalRendered int `json:"totalRendered"`
	// TotalErrors is the number of layout render errors.
	TotalErrors int `json:"totalErrors"`
	// TemplateUID is the template UID used for this render.
	TemplateUID string `json:"templateUid"`
}

// URL returns the CDN URL of the first rendered item, or "" if nothing
// rendered. It is the Go equivalent of the Node SDK's results[0]?.url getter.
func (r *RenderResult) URL() string {
	if len(r.Results) > 0 {
		return r.Results[0].URL
	}
	return ""
}

// Render renders a single image (or PDF) from a template.
//
// POST /templates/:uid/render — returns the results[] envelope; use
// (*RenderResult).URL for the first result's URL.
func (c *Client) Render(ctx context.Context, opts *RenderOptions) (*RenderResult, error) {
	format := string(opts.Format)
	if format == "" {
		format = string(FormatPNG)
	}

	variables := opts.Variables
	if variables == nil {
		variables = map[string]interface{}{}
	}

	body := map[string]interface{}{
		"variables": variables,
		"format":    format,
	}
	if opts.Quality > 0 {
		body["quality"] = opts.Quality
	}
	if opts.Width > 0 {
		body["width"] = opts.Width
	}
	if opts.Height > 0 {
		body["height"] = opts.Height
	}
	if opts.Layout != "" {
		body["layout"] = opts.Layout
	}
	if len(opts.Layouts) > 0 {
		body["layouts"] = opts.Layouts
	}

	path := "/templates/" + url.PathEscape(opts.TemplateID) + "/render"

	var result RenderResult
	if err := c.do(ctx, http.MethodPost, path, body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// RenderLayouts renders multiple layout variants of a template in a single
// call. It is a convenience wrapper around Render that sets opts.Layouts.
//
// POST /templates/:uid/render with layouts — one results[] item per successful
// layout; missing/invalid layouts appear in Errors.
func (c *Client) RenderLayouts(ctx context.Context, opts *RenderOptions, layouts []string) (*RenderResult, error) {
	opts.Layouts = layouts
	return c.Render(ctx, opts)
}

// -----------------------------------------------------------------------------
// GIF rendering (POST /gif)
// -----------------------------------------------------------------------------

// GIFOptions are the parameters for rendering an animated GIF (POST /gif).
//
// Provide exactly one source: HTML, URL, or TemplateID (with optional
// Variables).
type GIFOptions struct {
	// HTML is raw HTML to render into a GIF (must contain CSS animation).
	HTML string

	// URL is a live URL to capture motion from.
	URL string

	// TemplateID is a template UID to render into a GIF.
	TemplateID string

	// Variables are injected when using TemplateID.
	Variables map[string]interface{}

	// Width is the output width in pixels (default: 800).
	Width int

	// Height is the output height in pixels (default: 600).
	Height int

	// Quality is the quality preset (default: medium).
	Quality GIFQuality
}

// GIFResult is the result of a GIF render (RenderGIF). It is flattened from the
// API's {gif: {...}} envelope.
type GIFResult struct {
	// URL is the CDN URL of the rendered GIF.
	URL string `json:"url"`
	// UID is the unique GIF ID.
	UID string `json:"uid"`
	// Width is the width of the rendered GIF in pixels.
	Width int `json:"width"`
	// Height is the height of the rendered GIF in pixels.
	Height int `json:"height"`
	// AnimationLength is the animation length (in milliseconds).
	AnimationLength int `json:"animationLength"`
}

// gifEnvelope is the raw {gif: {...}} response from POST /gif.
type gifEnvelope struct {
	GIF GIFResult `json:"gif"`
}

// RenderGIF renders an animated GIF from raw HTML, a live URL, or a template.
//
// POST /gif — the {gif: {...}} envelope is flattened to a *GIFResult. Provide
// exactly one source: HTML, URL, or TemplateID.
func (c *Client) RenderGIF(ctx context.Context, opts *GIFOptions) (*GIFResult, error) {
	quality := string(opts.Quality)
	if quality == "" {
		quality = string(GIFQualityMedium)
	}

	body := map[string]interface{}{
		"quality": quality,
	}
	if opts.Width > 0 {
		body["width"] = opts.Width
	}
	if opts.Height > 0 {
		body["height"] = opts.Height
	}
	if opts.HTML != "" {
		body["html"] = opts.HTML
	}
	if opts.URL != "" {
		body["url"] = opts.URL
	}
	if opts.TemplateID != "" {
		// The /gif endpoint uses the request key "template" (not "templateId").
		body["template"] = opts.TemplateID
	}
	if opts.Variables != nil {
		body["variables"] = opts.Variables
	}

	var envelope gifEnvelope
	if err := c.do(ctx, http.MethodPost, "/gif", body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.GIF, nil
}

// -----------------------------------------------------------------------------
// Batch rendering (async)
// -----------------------------------------------------------------------------

// BatchOptions are the parameters for an async batch render
// (POST /templates/:uid/batch-render).
type BatchOptions struct {
	// TemplateID is the UID of the template to render (required).
	TemplateID string

	// VariableSets is the list of variable sets — one render per set (max 100).
	VariableSets []map[string]interface{}

	// Format is the output format (default: png).
	Format ImageFormat

	// Quality is the render quality for raster/JPEG output (0.1-1.0, default 0.9).
	Quality float64

	// Concurrency is the maximum number of parallel renders (1-10, default 5).
	Concurrency int

	// Layout renders a single named layout variant for every item.
	Layout string

	// Layouts renders multiple named layout variants for every item (max 20).
	Layouts []string
}

// BatchJob is the result of submitting a batch render. The job runs
// asynchronously — poll GetBatchResults with BatchID to track progress.
type BatchJob struct {
	// BatchID is the unique batch job ID — pass it to GetBatchResults.
	BatchID string `json:"batchId"`
	// Status is the initial job status (typically "pending").
	Status string `json:"status"`
	// TotalItems is the number of items queued.
	TotalItems int `json:"totalItems"`
	// Message is an optional human-readable status message.
	Message string `json:"message"`
}

// RenderBatch submits an async batch render of a template across many variable
// sets.
//
// POST /templates/:uid/batch-render — returns {batchId, status, totalItems}
// immediately (HTTP 202). Poll GetBatchResults to track progress. Rendered
// URLs are NOT returned by the poll endpoint; they are delivered via the
// render.completed webhook.
func (c *Client) RenderBatch(ctx context.Context, opts *BatchOptions) (*BatchJob, error) {
	format := string(opts.Format)
	if format == "" {
		format = string(FormatPNG)
	}

	body := map[string]interface{}{
		"variableSets": opts.VariableSets,
		"format":       format,
	}
	if opts.Quality > 0 {
		body["quality"] = opts.Quality
	}
	if opts.Concurrency > 0 {
		body["concurrency"] = opts.Concurrency
	}
	if opts.Layout != "" {
		body["layout"] = opts.Layout
	}
	if len(opts.Layouts) > 0 {
		body["layouts"] = opts.Layouts
	}

	path := "/templates/" + url.PathEscape(opts.TemplateID) + "/batch-render"

	var job BatchJob
	if err := c.do(ctx, http.MethodPost, path, body, &job); err != nil {
		return nil, err
	}
	return &job, nil
}

// BatchItemStatus is the status of a single item within a batch job.
//
// NOTE: batch results do NOT include rendered URLs — those are delivered via
// the render.completed webhook. Each item reports only its index, success, and
// the variable names it used (plus an error message on failure).
type BatchItemStatus struct {
	// Index is the zero-based index of this item in the batch.
	Index int `json:"index"`
	// Success indicates whether this item rendered successfully.
	Success bool `json:"success"`
	// Variables lists the variable names used for this item.
	Variables []string `json:"variables"`
	// Error is the error message (present on failed items).
	Error string `json:"error"`
}

// BatchResults is the full status and progress of a batch job
// (GET /templates/batch/:batchId/results).
type BatchResults struct {
	// BatchID is the unique batch job ID.
	BatchID string `json:"batchId"`
	// Status is the current job status (pending, processing, completed,
	// failed, partial, cancelled).
	Status string `json:"status"`
	// Progress is the completion percentage (0-100).
	Progress int `json:"progress"`
	// TotalItems is the total number of items in the batch.
	TotalItems int `json:"totalItems"`
	// CompletedItems is the number of items completed so far.
	CompletedItems int `json:"completedItems"`
	// FailedItems is the number of items that failed.
	FailedItems int `json:"failedItems"`
	// Results holds the per-item success records (no URLs).
	Results []BatchItemStatus `json:"results"`
	// Errors holds the per-item failure records.
	Errors []BatchItemStatus `json:"errors"`
	// CreatedAt is the ISO timestamp of when the batch was created.
	CreatedAt string `json:"createdAt"`
	// StartedAt is the ISO timestamp of when processing started.
	StartedAt string `json:"startedAt"`
	// CompletedAt is the ISO timestamp of when the batch completed.
	CompletedAt string `json:"completedAt"`
}

// GetBatchResults gets the status, progress, and per-item results of a batch
// job.
//
// GET /templates/batch/:batchId/results. Results carry {index, success,
// variables} (and error on failures) but NOT rendered URLs.
func (c *Client) GetBatchResults(ctx context.Context, batchID string) (*BatchResults, error) {
	path := "/templates/batch/" + url.PathEscape(batchID) + "/results"

	var results BatchResults
	if err := c.do(ctx, http.MethodGet, path, nil, &results); err != nil {
		return nil, err
	}
	return &results, nil
}

// -----------------------------------------------------------------------------
// Template CRUD
// -----------------------------------------------------------------------------

// TemplateVariableDefinition is a variable declared on a template. Unknown
// engine-specific fields are preserved in Extra.
type TemplateVariableDefinition struct {
	// Name is the variable name (referenced in the template as {{name}}).
	Name string `json:"name"`
	// Type is the variable type.
	Type string `json:"type,omitempty"`
	// DefaultValue is used when the variable is not supplied.
	DefaultValue interface{} `json:"defaultValue,omitempty"`
	// Description is a human-readable description.
	Description string `json:"description,omitempty"`
	// Validation holds validation rules (e.g. required, minLength, maxLength).
	Validation map[string]interface{} `json:"validation,omitempty"`
}

// Template is the template information returned by GetTemplate / CreateTemplate
// / ListTemplates.
//
// The API keys templates by UID (not id) and declares variables in
// VariableDefinitions. Unknown engine fields are preserved in Extra.
type Template struct {
	// UID is the unique template ID.
	UID string `json:"uid"`
	// Name is the template name.
	Name string `json:"name,omitempty"`
	// HTML is the raw HTML body (for html-engine templates).
	HTML string `json:"html,omitempty"`
	// Width is the default width in pixels.
	Width int `json:"width,omitempty"`
	// Height is the default height in pixels.
	Height int `json:"height,omitempty"`
	// Engine is the rendering engine ("html" | "fabric").
	Engine string `json:"engine,omitempty"`
	// OutputFormat is the output format ("image" | "pdf").
	OutputFormat string `json:"outputFormat,omitempty"`
	// Variables is the legacy flat list of variable names discovered in the body.
	Variables []string `json:"variables,omitempty"`
	// VariableDefinitions holds the structured variable definitions.
	VariableDefinitions []TemplateVariableDefinition `json:"variableDefinitions,omitempty"`
	// Thumbnail is the thumbnail URL.
	Thumbnail string `json:"thumbnail,omitempty"`
	// CreatedAt is the creation timestamp.
	CreatedAt string `json:"createdAt,omitempty"`
	// UpdatedAt is the last update timestamp.
	UpdatedAt string `json:"updatedAt,omitempty"`
	// Extra holds any additional pass-through fields the API returns.
	Extra map[string]json.RawMessage `json:"-"`
}

// templateAlias avoids infinite recursion in (Un)marshalJSON for Template.
type templateAlias Template

// UnmarshalJSON decodes a Template, capturing any unknown fields into Extra so
// engine-specific data is never lost.
func (t *Template) UnmarshalJSON(data []byte) error {
	var alias templateAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	*t = Template(alias)

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for _, known := range []string{
		"uid", "name", "html", "width", "height", "engine", "outputFormat",
		"variables", "variableDefinitions", "thumbnail", "createdAt", "updatedAt",
	} {
		delete(raw, known)
	}
	if len(raw) > 0 {
		t.Extra = raw
	}
	return nil
}

// templateEnvelope is the {template: {...}} wrapper returned by GetTemplate /
// CreateTemplate.
type templateEnvelope struct {
	Template Template `json:"template"`
}

// GetTemplate gets a single template by its UID.
//
// GET /templates/:uid — unwraps the {template} envelope.
func (c *Client) GetTemplate(ctx context.Context, uid string) (*Template, error) {
	path := "/templates/" + url.PathEscape(uid)

	var envelope templateEnvelope
	if err := c.do(ctx, http.MethodGet, path, nil, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Template, nil
}

// Pagination is the pagination metadata returned by ListTemplates.
type Pagination struct {
	Page       int  `json:"page"`
	Limit      int  `json:"limit"`
	Total      int  `json:"total"`
	TotalPages int  `json:"totalPages"`
	HasNext    bool `json:"hasNext"`
	HasPrev    bool `json:"hasPrev"`
}

// TemplateList is the result of listing templates (GET /templates).
type TemplateList struct {
	// Templates holds the templates on this page.
	Templates []Template `json:"templates"`
	// Pagination holds the pagination metadata.
	Pagination Pagination `json:"pagination"`
}

// ListTemplatesOptions are the parameters for listing templates
// (GET /templates).
type ListTemplatesOptions struct {
	// Page is the 1-based page number (default: 1).
	Page int
	// Limit is the number of items per page (max 100, default 12).
	Limit int
	// Sort is the sort order ("newest" | "oldest" | "name").
	Sort string
}

// ListTemplates lists templates in your account.
//
// GET /templates — returns {templates, pagination}.
func (c *Client) ListTemplates(ctx context.Context, opts *ListTemplatesOptions) (*TemplateList, error) {
	path := "/templates"
	if opts != nil {
		q := url.Values{}
		if opts.Page > 0 {
			q.Set("page", strconv.Itoa(opts.Page))
		}
		if opts.Limit > 0 {
			q.Set("limit", strconv.Itoa(opts.Limit))
		}
		if opts.Sort != "" {
			q.Set("sort", opts.Sort)
		}
		if encoded := q.Encode(); encoded != "" {
			path += "?" + encoded
		}
	}

	var list TemplateList
	if err := c.do(ctx, http.MethodGet, path, nil, &list); err != nil {
		return nil, err
	}
	return &list, nil
}

// CreateTemplateOptions are the parameters for creating a template
// (POST /templates).
type CreateTemplateOptions struct {
	// HTML is the raw HTML body. Variables are auto-discovered from
	// {{variableName}} tokens when VariableDefinitions is omitted.
	HTML string
	// Name is the template name.
	Name string
	// Width is the default width in pixels.
	Width int
	// Height is the default height in pixels.
	Height int
	// VariableDefinitions are explicit variable definitions (auto-extracted
	// from HTML when omitted).
	VariableDefinitions []TemplateVariableDefinition
	// OutputFormat is the output format ("image" | "pdf", default: image).
	OutputFormat string
}

// CreateTemplate creates a template from HTML. Variables are auto-discovered
// from {{variableName}} tokens in the HTML body.
//
// POST /templates — unwraps the {template} envelope.
func (c *Client) CreateTemplate(ctx context.Context, opts *CreateTemplateOptions) (*Template, error) {
	body := map[string]interface{}{
		"html": opts.HTML,
	}
	if opts.Name != "" {
		body["name"] = opts.Name
	}
	if opts.Width > 0 {
		body["width"] = opts.Width
	}
	if opts.Height > 0 {
		body["height"] = opts.Height
	}
	if len(opts.VariableDefinitions) > 0 {
		body["variableDefinitions"] = opts.VariableDefinitions
	}
	if opts.OutputFormat != "" {
		body["outputFormat"] = opts.OutputFormat
	}

	var envelope templateEnvelope
	if err := c.do(ctx, http.MethodPost, "/templates", body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Template, nil
}

// -----------------------------------------------------------------------------
// Video templates
// -----------------------------------------------------------------------------

// VideoTemplate is the video template information returned by
// ListVideoTemplates / GenerateVideoTemplate / CreateVideoTemplate.
//
// Unknown pass-through fields the API returns are preserved in Extra.
type VideoTemplate struct {
	// UID is the unique video template ID.
	UID string `json:"uid"`
	// Name is the template name.
	Name string `json:"name,omitempty"`
	// Kind is "timeline" (studio-built) or "tsx" (Remotion scene). Both
	// render identically.
	Kind string `json:"kind,omitempty"`
	// Width is the canvas width in pixels.
	Width int `json:"width,omitempty"`
	// Height is the canvas height in pixels.
	Height int `json:"height,omitempty"`
	// FPS is the frame rate.
	FPS int `json:"fps,omitempty"`
	// DurationInFrames is the video length in frames (seconds x fps).
	DurationInFrames int `json:"durationInFrames,omitempty"`
	// PosterURL is the poster/preview image URL, when available.
	PosterURL string `json:"posterUrl,omitempty"`
	// Status is the template status (e.g. "draft").
	Status string `json:"status,omitempty"`
	// VariableDefinitions holds the structured variable definitions.
	VariableDefinitions []TemplateVariableDefinition `json:"variableDefinitions,omitempty"`
	// Extra holds any additional pass-through fields the API returns.
	Extra map[string]json.RawMessage `json:"-"`
}

// videoTemplateAlias avoids infinite recursion in UnmarshalJSON for
// VideoTemplate.
type videoTemplateAlias VideoTemplate

// UnmarshalJSON decodes a VideoTemplate, capturing any unknown fields into
// Extra so nothing the API returns is lost.
func (t *VideoTemplate) UnmarshalJSON(data []byte) error {
	var alias videoTemplateAlias
	if err := json.Unmarshal(data, &alias); err != nil {
		return err
	}
	*t = VideoTemplate(alias)

	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	for _, known := range []string{
		"uid", "name", "kind", "width", "height", "fps", "durationInFrames",
		"posterUrl", "status", "variableDefinitions",
	} {
		delete(raw, known)
	}
	if len(raw) > 0 {
		t.Extra = raw
	}
	return nil
}

// videoTemplateEnvelope is the {template: {...}} wrapper returned by
// GenerateVideoTemplate / CreateVideoTemplate.
type videoTemplateEnvelope struct {
	Template VideoTemplate `json:"template"`
}

// videoTemplatesEnvelope is the {templates: [...]} wrapper returned by
// ListVideoTemplates.
type videoTemplatesEnvelope struct {
	Templates []VideoTemplate `json:"templates"`
}

// ListVideoTemplates lists the video templates in your account.
//
// GET /video/templates — unwraps the {templates} envelope.
func (c *Client) ListVideoTemplates(ctx context.Context) ([]VideoTemplate, error) {
	var envelope videoTemplatesEnvelope
	if err := c.do(ctx, http.MethodGet, "/video/templates", nil, &envelope); err != nil {
		return nil, err
	}
	if envelope.Templates == nil {
		return []VideoTemplate{}, nil
	}
	return envelope.Templates, nil
}

// VideoTemplateVariables describes a video template's variables — what you can
// set when rendering it (GET /video/templates/:uid/variables).
type VideoTemplateVariables struct {
	// TemplateUID is the video template UID.
	TemplateUID string `json:"templateUid"`
	// TemplateName is the video template name.
	TemplateName string `json:"templateName"`
	// Kind is "timeline" or "tsx".
	Kind string `json:"kind"`
	// Variables holds the structured variable definitions.
	Variables []TemplateVariableDefinition `json:"variables"`
	// Referenced lists every variable name the document actually references.
	Referenced []string `json:"referenced"`
}

// GetVideoTemplateVariables gets a video template's variable definitions —
// what you can set when rendering it. Call before RenderVideo to know what to
// pass; omitted variables render their defaults.
//
// GET /video/templates/:uid/variables.
func (c *Client) GetVideoTemplateVariables(ctx context.Context, uid string) (*VideoTemplateVariables, error) {
	path := "/video/templates/" + url.PathEscape(uid) + "/variables"

	var result VideoTemplateVariables
	if err := c.do(ctx, http.MethodGet, path, nil, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// RenderVideoOptions are the parameters for rendering a video template
// (POST /video/templates/:uid/render).
type RenderVideoOptions struct {
	// TemplateID is the UID of the video template to render (required). Use
	// ListVideoTemplates to find one.
	TemplateID string

	// Variables are key-value pairs injected into the template; omitted
	// variables render their defaults. Unknown names are rejected (422).
	Variables map[string]interface{}

	// Format is the output format (default: mp4). "gif" is a
	// palette-optimised animated GIF capped at 15fps / 720px wide — the same
	// render, encoded for places an MP4 cannot autoplay.
	Format VideoFormat

	// Timeout is the per-call timeout (default: DefaultVideoRenderTimeout,
	// 5m). Video renders run for minutes, so the client-wide timeout does not
	// apply to this call; ctx can still cancel earlier.
	Timeout time.Duration
}

// RenderVideoResult is the result of a video render (RenderVideo).
type RenderVideoResult struct {
	// URL is the hosted URL of the finished file.
	URL string `json:"url"`
	// DurationInFrames is the length of the rendered video in frames.
	DurationInFrames int `json:"durationInFrames"`
	// Format is what was actually produced: "mp4" or "gif".
	Format string `json:"format"`
}

// RenderVideo renders a video template to MP4 — or an animated GIF — with
// variables. The request WAITS for the finished file (up to a few minutes) and
// returns its hosted URL. Each render consumes one video credit.
//
// POST /video/templates/:uid/render — returns {url, durationInFrames, format}.
// The call uses its own long per-call timeout (opts.Timeout, default 5m)
// instead of the client-wide one; pass a ctx with a deadline to cancel sooner.
func (c *Client) RenderVideo(ctx context.Context, opts *RenderVideoOptions) (*RenderVideoResult, error) {
	format := string(opts.Format)
	if format == "" {
		format = string(VideoFormatMP4)
	}

	variables := opts.Variables
	if variables == nil {
		variables = map[string]interface{}{}
	}

	body := map[string]interface{}{
		"variables": variables,
		"format":    format,
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultVideoRenderTimeout
	}

	path := "/video/templates/" + url.PathEscape(opts.TemplateID) + "/render"

	var result RenderVideoResult
	if err := c.doWithClient(ctx, c.videoHTTPClient(timeout), http.MethodPost, path, body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// GenerateVideoTemplateOptions are the parameters for AI-generating a video
// template (POST /video/templates/generate).
type GenerateVideoTemplateOptions struct {
	// Prompt describes what the video is for, with any mood/style guidance
	// (required, max 2000 chars).
	Prompt string

	// Width is the canvas width in pixels (default: 1080, sent explicitly).
	Width int

	// Height is the canvas height in pixels (default: 1080, sent explicitly).
	Height int

	// DurationSeconds is the video length in seconds, 1-60 (default: 8, sent
	// explicitly — the backend's own default is 5s).
	DurationSeconds float64

	// BrandColor is an optional brand color (hex) to build the palette around.
	BrandColor string

	// Timeout is the per-call timeout (default: DefaultVideoAuthoringTimeout,
	// 3m). Generation takes 30-60s, so the client-wide timeout does not apply
	// to this call; ctx can still cancel earlier.
	Timeout time.Duration
}

// GenerateVideoTemplateResult is the result of GenerateVideoTemplate.
type GenerateVideoTemplateResult struct {
	// Template is the saved draft template.
	Template VideoTemplate `json:"template"`
	// PreviewURL is a rendered preview frame of the generated scene ("" when
	// unavailable).
	PreviewURL string `json:"previewUrl"`
}

// GenerateVideoTemplate generates a new video template from a prompt using AI.
//
// The service designs a motion brief, writes the scene as code, compiles it,
// renders preview frames and reviews them visually — then saves a draft
// template whose texts, colors and optional image are editable variables.
// Takes 30-60 seconds; metered as one render.
//
// POST /video/templates/generate — returns {template, previewUrl}.
func (c *Client) GenerateVideoTemplate(ctx context.Context, opts *GenerateVideoTemplateOptions) (*GenerateVideoTemplateResult, error) {
	// Explicit defaults: the documented default is 8s at 1080x1080, but the
	// backend's own durationSeconds default is 5 — omitting the fields would
	// silently produce a different video than the docs promise.
	width := opts.Width
	if width <= 0 {
		width = 1080
	}
	height := opts.Height
	if height <= 0 {
		height = 1080
	}
	durationSeconds := opts.DurationSeconds
	if durationSeconds <= 0 {
		durationSeconds = 8
	}

	body := map[string]interface{}{
		"prompt":          opts.Prompt,
		"width":           width,
		"height":          height,
		"durationSeconds": durationSeconds,
	}
	if opts.BrandColor != "" {
		body["brandColor"] = opts.BrandColor
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultVideoAuthoringTimeout
	}

	var result GenerateVideoTemplateResult
	if err := c.doWithClient(ctx, c.videoHTTPClient(timeout), http.MethodPost, "/video/templates/generate", body, &result); err != nil {
		return nil, err
	}
	return &result, nil
}

// CreateVideoTemplateOptions are the parameters for uploading a Remotion scene
// as a video template (POST /video/templates).
type CreateVideoTemplateOptions struct {
	// Name is the template name shown in the dashboard (required).
	Name string

	// TSX is the complete single-file Remotion scene source (required). It
	// must export a zod `schema` (flat fields with defaults — they become the
	// template's variables) and a default React component; imports are
	// limited to `remotion`, `react` and `zod`.
	TSX string

	// Width is the canvas width in pixels (default: 1080).
	Width int

	// Height is the canvas height in pixels (default: 1080).
	Height int

	// FPS is the frame rate (default: 30).
	FPS int

	// DurationSeconds is the video length in seconds (default: 8). The SDK
	// sends durationInFrames = round(DurationSeconds x FPS).
	DurationSeconds float64

	// Timeout is the per-call timeout (default: DefaultVideoAuthoringTimeout,
	// 3m). The compile gate bundles the scene server-side, so the client-wide
	// timeout does not apply to this call; ctx can still cancel earlier.
	Timeout time.Duration
}

// CreateVideoTemplate uploads a Remotion scene you wrote as a new draft video
// template.
//
// The source passes a compile gate BEFORE anything is saved: invalid tsx is
// rejected with 422 (*RenderError, compiler errors in Errors) and NOTHING is
// created, so retrying cannot litter the account with broken templates.
//
// POST /video/templates with kind "tsx" and status "draft" — unwraps the
// {template} envelope.
func (c *Client) CreateVideoTemplate(ctx context.Context, opts *CreateVideoTemplateOptions) (*VideoTemplate, error) {
	width := opts.Width
	if width <= 0 {
		width = 1080
	}
	height := opts.Height
	if height <= 0 {
		height = 1080
	}
	fps := opts.FPS
	if fps <= 0 {
		fps = 30
	}
	durationSeconds := opts.DurationSeconds
	if durationSeconds <= 0 {
		durationSeconds = 8
	}

	body := map[string]interface{}{
		"name":             opts.Name,
		"kind":             "tsx",
		"tsx":              opts.TSX,
		"width":            width,
		"height":           height,
		"fps":              fps,
		"durationInFrames": int(math.Round(durationSeconds * float64(fps))),
		"status":           "draft",
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultVideoAuthoringTimeout
	}

	var envelope videoTemplateEnvelope
	if err := c.doWithClient(ctx, c.videoHTTPClient(timeout), http.MethodPost, "/video/templates", body, &envelope); err != nil {
		return nil, err
	}
	return &envelope.Template, nil
}

// -----------------------------------------------------------------------------
// Internals
// -----------------------------------------------------------------------------

// do performs an authenticated JSON request, decoding a successful response
// into out and mapping HTTP errors to typed PictifyErrors. Nil body fields are
// already stripped by the callers (maps only include set fields), and any nil
// values in the map are removed before sending so the backend applies its
// defaults.
func (c *Client) do(ctx context.Context, method, path string, body map[string]interface{}, out interface{}) error {
	return c.doWithClient(ctx, c.httpClient, method, path, body, out)
}

// doWithClient is do with an explicit HTTP client, so long-running calls
// (video renders) can use a longer per-call timeout than the client-wide one.
func (c *Client) doWithClient(ctx context.Context, hc *http.Client, method, path string, body map[string]interface{}, out interface{}) error {
	var payload []byte
	if body != nil {
		stripNil(body)
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		payload = b
	}

	resp, err := c.doRequest(ctx, hc, method, path, payload)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return &NetworkError{Err: err}
	}

	if resp.StatusCode >= 400 {
		return decodeError(resp.StatusCode, data, resp.Status)
	}

	if out == nil {
		return nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

// videoHTTPClient returns a shallow copy of the configured HTTP client with
// its Timeout raised to timeout. Video renders and template generation
// legitimately run for minutes; reusing the client-wide Timeout (30s by
// default) would abort them mid-render. The copy shares the base client's
// Transport, so connection pooling is preserved, and callers can still cancel
// earlier — or enforce a stricter deadline — through ctx.
func (c *Client) videoHTTPClient(timeout time.Duration) *http.Client {
	hc := *c.httpClient
	hc.Timeout = timeout
	return &hc
}

// doRequest makes a raw HTTP request with auth headers, retrying on 5xx /
// network failures with exponential backoff. 4xx responses are returned for
// typed mapping by the caller and are never retried. Client-side timeouts are
// never retried either — generation endpoints are billed, non-idempotent
// POSTs and the server meters the render even after the client aborts.
func (c *Client) doRequest(ctx context.Context, hc *http.Client, method, path string, body []byte) (*http.Response, error) {
	var lastErr error

	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		var reqBody io.Reader
		if body != nil {
			reqBody = bytes.NewReader(body)
		}

		req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
		if err != nil {
			return nil, fmt.Errorf("create request: %w", err)
		}

		req.Header.Set("Authorization", "Bearer "+c.apiKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", "pictify-go/"+sdkVersion)

		resp, err := hc.Do(req)
		if err != nil {
			// Real context cancellation surfaces immediately as a TimeoutError.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return nil, &TimeoutError{
					PictifyError: PictifyError{Message: ctxErr.Error()},
					Err:          ctxErr,
				}
			}
			// A client-side TIMEOUT (http.Client.Timeout expiry) is NEVER
			// retried. Generation endpoints are billed, non-idempotent POSTs,
			// and the server keeps rendering (and meters the result) after the
			// client aborts — retrying a timed-out render can bill the account
			// up to maxRetries+1 times for one call. A timeout means "still
			// working", not "failed": surface it immediately. Genuine network
			// errors (connection refused, DNS) stay retryable below.
			var uerr *url.Error
			if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &uerr) && uerr.Timeout()) {
				return nil, &TimeoutError{
					PictifyError: PictifyError{Message: err.Error()},
					Err:          err,
				}
			}
			lastErr = &NetworkError{Err: err}
			if attempt < c.maxRetries {
				if !sleepCtx(ctx, backoff(attempt)) {
					return nil, ctxTimeoutErr(ctx)
				}
				continue
			}
			return nil, lastErr
		}

		// Retry on 5xx (server) errors.
		if resp.StatusCode >= 500 && attempt < c.maxRetries {
			resp.Body.Close()
			lastErr = fmt.Errorf("server error: %d", resp.StatusCode)
			if !sleepCtx(ctx, backoff(attempt)) {
				return nil, ctxTimeoutErr(ctx)
			}
			continue
		}

		return resp, nil
	}

	return nil, lastErr
}

// decodeError decodes an error response body and maps it to a typed error.
func decodeError(statusCode int, data []byte, statusText string) error {
	body := &apiErrorBody{}
	if len(data) > 0 {
		// Decode known keys; ignore failures (non-JSON bodies fall back to text).
		_ = json.Unmarshal(data, body)
		var raw map[string]interface{}
		if json.Unmarshal(data, &raw) == nil {
			body.Details = raw
		}
		// If neither error nor message decoded but we have a body, use it as
		// the message (matches "statusText" fallback for non-JSON responses).
		if body.Error == "" && body.Message == "" {
			if trimmed := strings.TrimSpace(string(data)); trimmed != "" && !strings.HasPrefix(trimmed, "{") {
				body.Message = trimmed
			}
		}
	}
	return createErrorFromResponse(statusCode, body, statusText)
}

// stripNil removes keys whose value is nil so the backend applies its defaults.
func stripNil(m map[string]interface{}) {
	for k, v := range m {
		if v == nil {
			delete(m, k)
		}
	}
}

// backoff returns the exponential backoff duration for the given attempt.
func backoff(attempt int) time.Duration {
	return time.Duration(1<<attempt) * time.Second
}

// sleepCtx sleeps for d, returning false if the context is cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// ctxTimeoutErr wraps a cancelled context as a TimeoutError.
func ctxTimeoutErr(ctx context.Context) error {
	err := ctx.Err()
	if err == nil {
		err = context.Canceled
	}
	return &TimeoutError{
		PictifyError: PictifyError{Message: err.Error()},
		Err:          err,
	}
}
