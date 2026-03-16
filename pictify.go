// Package pictify provides a Go client for the Pictify API.
//
// Pictify enables you to generate images from HTML templates programmatically.
//
// Example:
//
//	client := pictify.NewClient("your-api-key")
//
//	result, err := client.Render(ctx, &pictify.RenderOptions{
//	    TemplateID: "your-template-id",
//	    Variables: map[string]interface{}{
//	        "title": "Hello World",
//	    },
//	})
//	if err != nil {
//	    log.Fatal(err)
//	}
//	fmt.Println(result.ImageURL)
package pictify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ImageFormat represents the output format for rendered images.
type ImageFormat string

const (
	FormatPNG  ImageFormat = "png"
	FormatJPG  ImageFormat = "jpg"
	FormatJPEG ImageFormat = "jpeg"
	FormatWebP ImageFormat = "webp"
	FormatGIF  ImageFormat = "gif"
	FormatPDF  ImageFormat = "pdf"
)

// DefaultBaseURL is the default Pictify API endpoint.
const DefaultBaseURL = "https://api.pictify.io"

// DefaultTimeout is the default request timeout.
const DefaultTimeout = 30 * time.Second

// Client is the Pictify API client.
type Client struct {
	apiKey     string
	baseURL    string
	httpClient *http.Client
	maxRetries int
}

// ClientOption is a function that configures a Client.
type ClientOption func(*Client)

// WithBaseURL sets a custom base URL for the API.
func WithBaseURL(url string) ClientOption {
	return func(c *Client) {
		c.baseURL = url
	}
}

// WithHTTPClient sets a custom HTTP client.
func WithHTTPClient(client *http.Client) ClientOption {
	return func(c *Client) {
		c.httpClient = client
	}
}

// WithTimeout sets the request timeout.
func WithTimeout(timeout time.Duration) ClientOption {
	return func(c *Client) {
		c.httpClient.Timeout = timeout
	}
}

// WithMaxRetries sets the maximum number of retries.
func WithMaxRetries(retries int) ClientOption {
	return func(c *Client) {
		c.maxRetries = retries
	}
}

// NewClient creates a new Pictify client.
func NewClient(apiKey string, opts ...ClientOption) *Client {
	c := &Client{
		apiKey:  apiKey,
		baseURL: DefaultBaseURL,
		httpClient: &http.Client{
			Timeout: DefaultTimeout,
		},
		maxRetries: 3,
	}

	for _, opt := range opts {
		opt(c)
	}

	return c
}

// RenderOptions contains the parameters for rendering an image.
type RenderOptions struct {
	// TemplateID is the ID of the template to render (required).
	TemplateID string `json:"template_id"`

	// Variables are the template variables to inject.
	Variables map[string]interface{} `json:"variables,omitempty"`

	// Format is the output format (default: png).
	Format ImageFormat `json:"format,omitempty"`

	// Width is the output width in pixels.
	Width int `json:"width,omitempty"`

	// Height is the output height in pixels.
	Height int `json:"height,omitempty"`

	// Download returns image bytes instead of URL.
	Download bool `json:"download,omitempty"`

	// DeviceScaleFactor is the scale factor for retina images (default: 1.0).
	DeviceScaleFactor float64 `json:"device_scale_factor,omitempty"`

	// Transparent enables transparent background (PNG only).
	Transparent bool `json:"transparent,omitempty"`

	// Quality is the JPEG/WebP quality (1-100, default: 90).
	Quality int `json:"quality,omitempty"`

	// Layout is the name of a single layout variant to render.
	Layout string `json:"layout,omitempty"`

	// Layouts is a list of layout variant names to render.
	Layouts []string `json:"layouts,omitempty"`
}

// RenderResultItem represents a single rendered layout variant in the result.
type RenderResultItem struct {
	// Layout is the layout variant name.
	Layout string `json:"layout"`

	// Name is the display name of the layout variant.
	Name string `json:"name"`

	// URL is the URL of the rendered image.
	URL string `json:"url"`

	// Width is the width of the rendered image.
	Width int `json:"width"`

	// Height is the height of the rendered image.
	Height int `json:"height"`

	// Format is the output format.
	Format string `json:"format"`

	// ID is the unique render identifier.
	ID string `json:"id"`
}

// RenderResult contains the result of a render operation.
type RenderResult struct {
	// ImageURL is the URL of the generated image (single-render response).
	ImageURL string `json:"image_url,omitempty"`

	// RenderID is the unique render identifier (single-render response).
	RenderID string `json:"render_id,omitempty"`

	// Width is the width of the generated image (single-render response).
	Width int `json:"width,omitempty"`

	// Height is the height of the generated image (single-render response).
	Height int `json:"height,omitempty"`

	// Size is the file size in bytes (single-render response).
	Size int `json:"size,omitempty"`

	// Format is the output format (single-render response).
	Format ImageFormat `json:"format,omitempty"`

	// RenderTime is the time taken to render in milliseconds (single-render response).
	RenderTime int `json:"render_time,omitempty"`

	// Results contains the rendered layout variants (layout-render response).
	Results []RenderResultItem `json:"results,omitempty"`

	// Errors contains any errors from layout rendering.
	Errors []RenderError `json:"errors,omitempty"`

	// TotalLayouts is the number of layout variants requested.
	TotalLayouts int `json:"total_layouts,omitempty"`

	// TotalRendered is the number of layouts successfully rendered.
	TotalRendered int `json:"total_rendered,omitempty"`

	// TotalErrors is the number of layouts that failed to render.
	TotalErrors int `json:"total_errors,omitempty"`

	// TemplateUID is the template identifier (layout-render response).
	TemplateUID string `json:"template_uid,omitempty"`
}

// URL returns the URL of the first rendered result. For single renders,
// it returns ImageURL. For layout renders, it returns the URL of the first
// result item. This provides backward compatibility for callers that
// previously accessed ImageURL directly.
func (r *RenderResult) URL() string {
	if r.ImageURL != "" {
		return r.ImageURL
	}
	if len(r.Results) > 0 {
		return r.Results[0].URL
	}
	return ""
}

// BatchItem represents a single item in a batch render request.
type BatchItem struct {
	// Variables are the template variables for this item.
	Variables map[string]interface{} `json:"variables"`

	// Filename is an optional filename for this render.
	Filename string `json:"filename,omitempty"`
}

// BatchRenderOptions contains the parameters for batch rendering.
type BatchRenderOptions struct {
	// TemplateID is the ID of the template to use for all items.
	TemplateID string `json:"template_id"`

	// Items are the individual items to render.
	Items []BatchItem `json:"items"`

	// Format is the output format for all items.
	Format ImageFormat `json:"format,omitempty"`

	// Width is the output width for all items.
	Width int `json:"width,omitempty"`

	// Height is the output height for all items.
	Height int `json:"height,omitempty"`

	// Layout is the layout variant to use for all batch items.
	Layout string `json:"layout,omitempty"`

	// Layouts is a list of layout variant names to render for all batch items.
	Layouts []string `json:"layouts,omitempty"`
}

// BatchItemError represents an error for a specific layout within a batch item.
type BatchItemError struct {
	// Layout is the layout variant name that failed.
	Layout string `json:"layout"`

	// Error is the error message.
	Error string `json:"error"`
}

// BatchItemResult represents the result of a single item in a batch render.
type BatchItemResult struct {
	// Index is the zero-based index of this item in the batch.
	Index int `json:"index"`

	// Success indicates whether this batch item rendered successfully.
	Success bool `json:"success"`

	// Variables lists the variable names used for this item.
	Variables []string `json:"variables,omitempty"`

	// Results contains rendered images, one per requested layout.
	Results []RenderResultItem `json:"results,omitempty"`

	// Errors contains errors for layouts that failed to render for this item.
	Errors []BatchItemError `json:"errors,omitempty"`
}

// BatchRenderResult contains the result of a batch render operation.
type BatchRenderResult struct {
	// Results are the individual batch item results.
	Results []BatchItemResult `json:"results"`

	// TotalTime is the total time taken for the batch.
	TotalTime int `json:"total_time"`

	// SuccessCount is the number of successful renders.
	SuccessCount int `json:"success_count"`

	// FailedCount is the number of failed renders.
	FailedCount int `json:"failed_count"`
}

// TemplateVariable represents a variable defined in a template.
type TemplateVariable struct {
	// Name is the variable name.
	Name string `json:"name"`

	// Type is the variable type (string, number, boolean, image, color).
	Type string `json:"type"`

	// DefaultValue is the default value.
	DefaultValue interface{} `json:"default_value,omitempty"`

	// Required indicates if the variable is required.
	Required bool `json:"required"`

	// Description is the variable description.
	Description string `json:"description,omitempty"`
}

// Template represents a Pictify template.
type Template struct {
	// ID is the unique template identifier.
	ID string `json:"id"`

	// Name is the template name.
	Name string `json:"name"`

	// Description is the template description.
	Description string `json:"description,omitempty"`

	// Width is the default width.
	Width int `json:"width"`

	// Height is the default height.
	Height int `json:"height"`

	// Variables are the template variables.
	Variables []TemplateVariable `json:"variables,omitempty"`

	// PreviewURL is the preview image URL.
	PreviewURL string `json:"preview_url,omitempty"`

	// CreatedAt is the creation timestamp.
	CreatedAt time.Time `json:"created_at"`

	// UpdatedAt is the last update timestamp.
	UpdatedAt time.Time `json:"updated_at"`
}

// ListTemplatesResponse contains the response from listing templates.
type ListTemplatesResponse struct {
	Templates []Template `json:"templates"`
}

// HTMLRenderOptions contains the parameters for rendering HTML directly.
type HTMLRenderOptions struct {
	// HTML is the raw HTML content to render (required).
	HTML string `json:"html"`

	// CSS is optional CSS to apply.
	CSS string `json:"css,omitempty"`

	// Format is the output format (default: png).
	Format ImageFormat `json:"format,omitempty"`

	// Width is the output width in pixels (default: 1200).
	Width int `json:"width,omitempty"`

	// Height is the output height in pixels (default: 630).
	Height int `json:"height,omitempty"`

	// DeviceScaleFactor is the scale factor for retina images (default: 1.0).
	DeviceScaleFactor float64 `json:"device_scale_factor,omitempty"`

	// Transparent enables transparent background (PNG only).
	Transparent bool `json:"transparent,omitempty"`

	// Quality is the JPEG/WebP quality (1-100, default: 90).
	Quality int `json:"quality,omitempty"`

	// Download returns image bytes instead of URL.
	Download bool `json:"download,omitempty"`
}

// GIFFrame represents a single frame in a GIF animation.
type GIFFrame struct {
	// Variables are the template variables for this frame (when using template).
	Variables map[string]interface{} `json:"variables,omitempty"`

	// HTML is the HTML content for this frame (when using raw HTML).
	HTML string `json:"html,omitempty"`

	// Delay is the delay for this specific frame in ms (overrides global delay).
	Delay int `json:"delay,omitempty"`
}

// GIFRenderOptions contains the parameters for rendering a GIF animation.
type GIFRenderOptions struct {
	// TemplateID is the ID of the template to use (if using template).
	TemplateID string `json:"template_id,omitempty"`

	// HTML is the raw HTML content to render (if not using template).
	HTML string `json:"html,omitempty"`

	// CSS is optional CSS to apply (when using html).
	CSS string `json:"css,omitempty"`

	// Frames are the frame configurations (required).
	Frames []GIFFrame `json:"frames"`

	// Width is the output width in pixels.
	Width int `json:"width,omitempty"`

	// Height is the output height in pixels.
	Height int `json:"height,omitempty"`

	// Delay is the delay between frames in milliseconds (default: 100).
	Delay int `json:"delay,omitempty"`

	// Loop is the number of times to loop (0 = infinite, default: 0).
	Loop int `json:"loop,omitempty"`

	// Quality is the quality (1-100, default: 80).
	Quality int `json:"quality,omitempty"`
}

// GIFRenderResult contains the result of a GIF render operation.
type GIFRenderResult struct {
	// GIFURL is the URL of the generated GIF.
	GIFURL string `json:"gif_url,omitempty"`

	// RenderID is the unique render identifier.
	RenderID string `json:"render_id"`

	// Width is the width of the generated GIF.
	Width int `json:"width"`

	// Height is the height of the generated GIF.
	Height int `json:"height"`

	// Size is the file size in bytes.
	Size int `json:"size"`

	// FrameCount is the number of frames.
	FrameCount int `json:"frame_count"`

	// Duration is the total duration in milliseconds.
	Duration int `json:"duration"`

	// RenderTime is the time taken to render in milliseconds.
	RenderTime int `json:"render_time"`
}

// Render generates an image from a template.
func (c *Client) Render(ctx context.Context, opts *RenderOptions) (*RenderResult, error) {
	body, err := json.Marshal(opts)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	resp, err := c.doRequest(ctx, "POST", "/render", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result RenderResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &result, nil
}

// RenderLayouts renders multiple layout variants for a template in a single call.
// It is a convenience wrapper around Render that sets the Layouts field.
func (c *Client) RenderLayouts(ctx context.Context, opts *RenderOptions, layouts []string) (*RenderResult, error) {
	opts.Layouts = layouts
	return c.Render(ctx, opts)
}

// RenderStream renders and returns a reader for streaming the image bytes.
func (c *Client) RenderStream(ctx context.Context, opts *RenderOptions) (io.ReadCloser, error) {
	payload := map[string]interface{}{
		"template_id":         opts.TemplateID,
		"variables":           opts.Variables,
		"format":              opts.Format,
		"stream":              true,
		"device_scale_factor": opts.DeviceScaleFactor,
		"transparent":         opts.Transparent,
		"quality":             opts.Quality,
	}
	if opts.Width > 0 {
		payload["width"] = opts.Width
	}
	if opts.Height > 0 {
		payload["height"] = opts.Height
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	resp, err := c.doRequest(ctx, "POST", "/render/stream", body)
	if err != nil {
		return nil, err
	}

	return resp.Body, nil
}

// RenderBatch renders multiple images in a batch.
func (c *Client) RenderBatch(ctx context.Context, opts *BatchRenderOptions) (*BatchRenderResult, error) {
	body, err := json.Marshal(opts)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	resp, err := c.doRequest(ctx, "POST", "/render/batch", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result BatchRenderResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &result, nil
}

// RenderHTML renders an image directly from HTML without using a template.
func (c *Client) RenderHTML(ctx context.Context, opts *HTMLRenderOptions) (*RenderResult, error) {
	if opts.Width == 0 {
		opts.Width = 1200
	}
	if opts.Height == 0 {
		opts.Height = 630
	}

	body, err := json.Marshal(opts)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	resp, err := c.doRequest(ctx, "POST", "/render/html", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result RenderResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &result, nil
}

// RenderGIF renders an animated GIF from a template or raw HTML.
func (c *Client) RenderGIF(ctx context.Context, opts *GIFRenderOptions) (*GIFRenderResult, error) {
	if len(opts.Frames) == 0 {
		return nil, fmt.Errorf("at least one frame is required")
	}
	if len(opts.Frames) > 100 {
		return nil, fmt.Errorf("GIF cannot exceed 100 frames")
	}

	if opts.Delay == 0 {
		opts.Delay = 100
	}

	body, err := json.Marshal(opts)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	resp, err := c.doRequest(ctx, "POST", "/render/gif", body)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result GIFRenderResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &result, nil
}

// GetTemplate retrieves template information.
func (c *Client) GetTemplate(ctx context.Context, templateID string) (*Template, error) {
	resp, err := c.doRequest(ctx, "GET", "/templates/"+templateID, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var template Template
	if err := json.NewDecoder(resp.Body).Decode(&template); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return &template, nil
}

// ListTemplates retrieves all templates.
func (c *Client) ListTemplates(ctx context.Context, limit, offset int) ([]Template, error) {
	path := fmt.Sprintf("/templates?limit=%d&offset=%d", limit, offset)
	resp, err := c.doRequest(ctx, "GET", path, nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	var result ListTemplatesResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}

	return result.Templates, nil
}

func (c *Client) doRequest(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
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
		req.Header.Set("User-Agent", "pictify-go/1.0.0")

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = &NetworkError{Err: err}
			if attempt < c.maxRetries {
				time.Sleep(time.Duration(1<<attempt) * time.Second)
				continue
			}
			return nil, lastErr
		}

		if resp.StatusCode >= 400 {
			defer resp.Body.Close()

			bodyBytes, _ := io.ReadAll(resp.Body)
			var errResp struct {
				Message    string `json:"message"`
				Error      string `json:"error"`
				TemplateID string `json:"template_id"`
				RetryAfter int    `json:"retry_after"`
				RenderID   string `json:"render_id"`
			}
			json.Unmarshal(bodyBytes, &errResp)

			message := errResp.Message
			if message == "" {
				message = errResp.Error
			}
			if message == "" {
				message = string(bodyBytes)
			}

			// Retry on 5xx or rate limit
			if (resp.StatusCode >= 500 || resp.StatusCode == 429) && attempt < c.maxRetries {
				delay := time.Duration(1<<attempt) * time.Second
				if errResp.RetryAfter > 0 {
					delay = time.Duration(errResp.RetryAfter) * time.Second
				}
				time.Sleep(delay)
				continue
			}

			lastErr = createError(resp.StatusCode, message, errResp.TemplateID, errResp.RenderID, errResp.RetryAfter)
			return nil, lastErr
		}

		return resp, nil
	}

	return nil, lastErr
}
