# Pictify Go SDK

Official Go SDK for [Pictify](https://pictify.io) — generate images, PDFs, and GIFs from raw HTML, live URLs, and reusable templates.

## Installation

```bash
go get github.com/pictify-io/pictify-go
```

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/pictify-io/pictify-go"
)

func main() {
    client := pictify.NewClient("your-api-key")

    // Render raw HTML to a PNG.
    img, err := client.RenderHTML(context.Background(), &pictify.RenderHTMLOptions{
        HTML:   `<div style="font-size:48px;padding:40px">Hello World</div>`,
        Width:  1200,
        Height: 630,
    })
    if err != nil {
        log.Fatal(err)
    }
    fmt.Println(img.URL)
}
```

## API

The SDK talks to the Pictify API at `https://api.pictify.io`. Every call sends `Authorization: Bearer <api-key>`.

| Method | Endpoint | Returns |
|---|---|---|
| `RenderHTML` | `POST /image` | `*ImageResult` `{URL, ID, CreatedAt}` |
| `RenderURL` | `POST /image` | `*ImageResult` |
| `Render` | `POST /templates/{uid}/render` | `*RenderResult` (results[] envelope) |
| `RenderLayouts` | `POST /templates/{uid}/render` | `*RenderResult` |
| `RenderGIF` | `POST /gif` | `*GIFResult` (flattened) |
| `RenderBatch` | `POST /templates/{uid}/batch-render` | `*BatchJob` (async, HTTP 202) |
| `GetBatchResults` | `GET /templates/batch/{id}/results` | `*BatchResults` |
| `GetTemplate` | `GET /templates/{uid}` | `*Template` (unwrapped) |
| `ListTemplates` | `GET /templates` | `*TemplateList` `{Templates, Pagination}` |
| `CreateTemplate` | `POST /templates` | `*Template` (unwrapped) |
| `ListVideoTemplates` | `GET /video/templates` | `[]VideoTemplate` (unwrapped) |
| `GetVideoTemplateVariables` | `GET /video/templates/{uid}/variables` | `*VideoTemplateVariables` |
| `RenderVideo` | `POST /video/templates/{uid}/render` | `*RenderVideoResult` `{URL, DurationInFrames, Format}` |
| `GenerateVideoTemplate` | `POST /video/templates/generate` | `*GenerateVideoTemplateResult` `{Template, PreviewURL}` |
| `CreateVideoTemplate` | `POST /video/templates` | `*VideoTemplate` (unwrapped) |

## Render an image from HTML

`POST /image` — returns `{URL, ID, CreatedAt}`.

```go
img, err := client.RenderHTML(ctx, &pictify.RenderHTMLOptions{
    HTML:     `<div class="card">Hello</div>`,
    CSS:      ".card { padding: 40px; color: #0ea5e9; }", // injected as <style> before <html>
    Width:    1200,                                       // default 1280
    Height:   630,                                        // default 720
    Selector: ".card",                                    // optional: crop to an element
    Format:   pictify.FormatPNG,                          // png (default), jpg, jpeg, webp, pdf
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(img.URL)
```

The `/image` endpoint accepts a single `html` field, so any `CSS` you pass is injected into a `<style>` tag prepended to the HTML. `Format` maps to the endpoint's `fileExtension`.

## Screenshot a live URL

`POST /image` with a `url`.

```go
img, err := client.RenderURL(ctx, &pictify.RenderURLOptions{
    URL:    "https://example.com",
    Width:  1280,
    Height: 720,
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(img.URL)
```

## Render a template

`POST /templates/{uid}/render` — returns a `results[]` envelope. Use `result.URL()` for the first result's URL.

```go
result, err := client.Render(ctx, &pictify.RenderOptions{
    TemplateID: "your-template-uid",
    Variables:  map[string]interface{}{"name": "Ada", "company": "Pictify"},
    Format:     pictify.FormatPNG, // template renders also support pdf
    Quality:    0.9,               // 0.1–1.0 for raster output
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(result.URL())          // results[0].url
for _, item := range result.Results {
    fmt.Printf("%s: %s (%dx%d)\n", item.Layout, item.URL, item.Width, item.Height)
}
```

### Layout variants

Templates can have multiple layout variants (e.g. landscape, square, story) created via AI Resize in the Pictify editor. Render several at once with `RenderLayouts` (max 20). Use `"default"` for the base layout. Layouts that can't be rendered are returned in `result.Errors` rather than failing the whole call.

```go
result, err := client.RenderLayouts(ctx, &pictify.RenderOptions{
    TemplateID: "your-template-uid",
    Variables:  map[string]interface{}{"name": "Ada", "company": "Pictify"},
}, []string{"default", "twitter-post", "instagram-story"})
if err != nil {
    log.Fatal(err)
}
for _, item := range result.Results {
    fmt.Printf("%s: %s\n", item.Layout, item.URL)
}
for _, e := range result.Errors {
    fmt.Printf("layout %s failed: %s\n", e.Layout, e.Error)
}
```

## Render an animated GIF

`POST /gif` — provide exactly one source (`HTML`, `URL`, or `TemplateID`). The API's nested `{gif: {...}}` envelope is flattened into `*GIFResult`.

```go
gif, err := client.RenderGIF(ctx, &pictify.GIFOptions{
    HTML: `<style>@keyframes p{0%{opacity:.2}50%{opacity:1}100%{opacity:.2}}` +
        `div{font-size:40px;padding:30px;animation:p 2s infinite}</style>` +
        `<div>Hi</div>`,
    Width:   400,                     // default 800
    Height:  200,                     // default 600
    Quality: pictify.GIFQualityLow,   // low | medium (default) | high
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(gif.URL, gif.UID, gif.AnimationLength)
```

To render a GIF from a template, set `TemplateID` (and optionally `Variables`). The source must be animated; a static source returns a render error.

## Batch rendering (async)

`POST /templates/{uid}/batch-render` returns immediately (HTTP 202) with a `BatchID`. The job runs asynchronously — poll `GetBatchResults` to track progress.

> Rendered URLs are **not** returned by the poll endpoint; they are delivered via the `render.completed` webhook. The poll response reports each item's `Index`, `Success`, and variable names (plus an `Error` on failures).

```go
job, err := client.RenderBatch(ctx, &pictify.BatchOptions{
    TemplateID: "your-template-uid",
    VariableSets: []map[string]interface{}{
        {"name": "Ada", "company": "Pictify"},
        {"name": "Grace", "company": "Pictify"},
    },
    Format:      pictify.FormatPNG,
    Concurrency: 5, // 1–10, default 5
})
if err != nil {
    log.Fatal(err)
}
fmt.Printf("batch %s: %s (%d items)\n", job.BatchID, job.Status, job.TotalItems)

results, err := client.GetBatchResults(ctx, job.BatchID)
if err != nil {
    log.Fatal(err)
}
fmt.Printf("status=%s completed=%d/%d failed=%d\n",
    results.Status, results.CompletedItems, results.TotalItems, results.FailedItems)
```

## Template management

```go
// Create a template from HTML. Variables are auto-discovered from {{name}} tokens.
tmpl, err := client.CreateTemplate(ctx, &pictify.CreateTemplateOptions{
    HTML:   `<div style="padding:20px">Hi {{firstName}}</div>`,
    Name:   "Welcome Card",
    Width:  600,
    Height: 200,
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(tmpl.UID)
for _, v := range tmpl.VariableDefinitions {
    fmt.Printf("  - %s (%s)\n", v.Name, v.Type)
}

// Fetch a single template by UID.
tmpl, err = client.GetTemplate(ctx, "your-template-uid")
if err != nil {
    log.Fatal(err)
}
fmt.Printf("%s: %s (%dx%d)\n", tmpl.UID, tmpl.Name, tmpl.Width, tmpl.Height)

// List templates with pagination.
list, err := client.ListTemplates(ctx, &pictify.ListTemplatesOptions{
    Page:  1,
    Limit: 20,           // max 100, default 12
    Sort:  "newest",     // newest | oldest | name
})
if err != nil {
    log.Fatal(err)
}
for _, t := range list.Templates {
    fmt.Printf("%s: %s\n", t.UID, t.Name)
}
fmt.Printf("page %d of %d (%d total)\n",
    list.Pagination.Page, list.Pagination.TotalPages, list.Pagination.Total)
```

`Template` keys by `UID` (not `id`) and declares variables in `VariableDefinitions`. Any unknown engine-specific fields are preserved in `Template.Extra` (a `map[string]json.RawMessage`).

## Video templates

Video templates render MP4 (or animated GIF) server-side. Renders are LONG
requests — the request waits for the finished file, up to a few minutes — so
video calls do **not** use the client-wide timeout (`WithTimeout`, default
30s). Each call has its own long default (`RenderVideo`: 5m;
`GenerateVideoTemplate` / `CreateVideoTemplate`: 3m), overridable per call via
the `Timeout` option field; a `ctx` deadline can always cancel sooner.

```go
// Find a video template and see what variables it takes.
templates, err := client.ListVideoTemplates(ctx)
if err != nil {
    log.Fatal(err)
}
vars, err := client.GetVideoTemplateVariables(ctx, templates[0].UID)
if err != nil {
    log.Fatal(err)
}
for _, v := range vars.Variables {
    fmt.Printf("  - %s (%s), default %v\n", v.Name, v.Type, v.DefaultValue)
}

// Render it. Waits for the finished file; consumes one video credit.
video, err := client.RenderVideo(ctx, &pictify.RenderVideoOptions{
    TemplateID: templates[0].UID,
    Variables:  map[string]interface{}{"title": "Welcome, Maya!"},
    Format:     pictify.VideoFormatMP4, // or VideoFormatGIF (15fps, ≤720px wide)
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(video.URL, video.DurationInFrames, video.Format)

// Generate a new draft template from a prompt (30-60s; metered as one render).
gen, err := client.GenerateVideoTemplate(ctx, &pictify.GenerateVideoTemplateOptions{
    Prompt:     "Product launch teaser for a coffee brand",
    BrandColor: "#6633ff",
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(gen.Template.UID, gen.PreviewURL)

// Or upload a Remotion scene you wrote. The tsx passes a compile gate BEFORE
// anything is saved: invalid source is rejected with 422 (*RenderError, the
// compiler errors in .Errors) and nothing is created — retries are safe.
tmpl, err := client.CreateVideoTemplate(ctx, &pictify.CreateVideoTemplateOptions{
    Name: "My Scene",
    TSX:  sceneSource, // exports a zod `schema` + default React component
    // Width/Height default 1080x1080, FPS 30, DurationSeconds 8.
})
if err != nil {
    log.Fatal(err)
}
fmt.Println(tmpl.UID) // status "draft"
```

## Error handling

HTTP errors are mapped to typed errors. Each one embeds `*PictifyError`, so you can match either the concrete type or the base with `errors.As`. The error message resolves as `body.error` → `body.message` → HTTP status text.

| Status | Error type |
|---|---|
| 401 | `*AuthenticationError` |
| 402 | `*QuotaExceededError` |
| 404 | `*TemplateNotFoundError` |
| 422 / other 4xx | `*RenderError` (422 carries field-level `Errors`) |
| 429 | `*QuotaExceededError` (when `code == "quota_exceeded"`) or `*RateLimitError` |
| 5xx | `*ServerError` |
| transport failure | `*NetworkError` |
| timeout / context deadline | `*TimeoutError` |

```go
import (
    "errors"

    "github.com/pictify-io/pictify-go"
)

result, err := client.Render(ctx, opts)
if err != nil {
    var authErr *pictify.AuthenticationError
    var notFoundErr *pictify.TemplateNotFoundError
    var rateLimitErr *pictify.RateLimitError
    var quotaErr *pictify.QuotaExceededError
    var renderErr *pictify.RenderError
    var serverErr *pictify.ServerError
    var networkErr *pictify.NetworkError

    switch {
    case errors.As(err, &authErr):
        log.Println("invalid API key")
    case errors.As(err, &notFoundErr):
        log.Println("template not found")
    case errors.As(err, &rateLimitErr):
        log.Printf("rate limited; retry after %ds", rateLimitErr.RetryAfter)
    case errors.As(err, &quotaErr):
        log.Println("render quota exceeded")
    case errors.As(err, &renderErr):
        log.Printf("render failed: %s (%v)", renderErr.Message, renderErr.Errors)
    case errors.As(err, &serverErr):
        log.Printf("server error: %s", serverErr.Message)
    case errors.As(err, &networkErr):
        log.Printf("network error: %v", networkErr.Err)
    default:
        log.Printf("error: %v", err)
    }
}
```

Only 5xx and network failures are retried (with exponential backoff); 4xx responses are never retried.

## Configuration

```go
client := pictify.NewClient(
    "your-api-key",
    pictify.WithBaseURL("https://api.pictify.io"),
    pictify.WithTimeout(30*time.Second),
    pictify.WithMaxRetries(3),
    pictify.WithHTTPClient(&http.Client{
        Transport: &http.Transport{
            MaxIdleConns:    10,
            IdleConnTimeout: 30 * time.Second,
        },
    }),
)
```

## Testing

```bash
# Unit tests (mocked, no network).
go test ./...

# Integration tests (real API; consumes quota). Excluded from the default run
# by the `integration` build tag.
PICTIFY_API_KEY=sk_xxx PICTIFY_TEMPLATE_ID=your-template-uid \
  go test -tags=integration -v ./...
```

## License

MIT
