# Pictify Go SDK

Official Go SDK for [Pictify](https://pictify.io) - Generate images from HTML templates.

## Installation

```bash
go get github.com/pictify/pictify-go
```

## Quick Start

```go
package main

import (
    "context"
    "fmt"
    "log"

    "github.com/pictify/pictify-go"
)

func main() {
    client := pictify.NewClient("your-api-key")

    result, err := client.Render(context.Background(), &pictify.RenderOptions{
        TemplateID: "your-template-id",
        Variables: map[string]interface{}{
            "title":    "Hello World",
            "subtitle": "Generated with Pictify",
        },
    })
    if err != nil {
        log.Fatal(err)
    }

    fmt.Println(result.ImageURL)
}
```

## Features

### Render Options

```go
result, err := client.Render(ctx, &pictify.RenderOptions{
    TemplateID:        "your-template-id",
    Variables:         map[string]interface{}{"title": "Hello"},
    Format:            pictify.FormatPNG,  // png, jpg, jpeg, webp, gif, pdf
    Width:             1200,               // Output width
    Height:            630,                // Output height
    DeviceScaleFactor: 2.0,                // Retina images
    Transparent:       true,               // Transparent background
    Quality:           90,                 // JPEG/WebP quality
})
```

### Stream Response

```go
reader, err := client.RenderStream(ctx, &pictify.RenderOptions{
    TemplateID: "your-template-id",
    Variables:  map[string]interface{}{"title": "Hello"},
})
if err != nil {
    log.Fatal(err)
}
defer reader.Close()

// Write to file
file, _ := os.Create("output.png")
defer file.Close()
io.Copy(file, reader)
```

### Batch Rendering

```go
result, err := client.RenderBatch(ctx, &pictify.BatchRenderOptions{
    TemplateID: "your-template-id",
    Items: []pictify.BatchItem{
        {Variables: map[string]interface{}{"title": "Image 1"}},
        {Variables: map[string]interface{}{"title": "Image 2"}},
        {Variables: map[string]interface{}{"title": "Image 3"}},
    },
    Format: pictify.FormatPNG,
})
if err != nil {
    log.Fatal(err)
}

for _, r := range result.Results {
    fmt.Println(r.ImageURL)
}
```

### Template Management

```go
// Get template details
template, err := client.GetTemplate(ctx, "your-template-id")
if err != nil {
    log.Fatal(err)
}
fmt.Printf("Template: %s\n", template.Name)
for _, v := range template.Variables {
    fmt.Printf("  - %s (%s)\n", v.Name, v.Type)
}

// List all templates
templates, err := client.ListTemplates(ctx, 100, 0)
if err != nil {
    log.Fatal(err)
}
for _, t := range templates {
    fmt.Printf("%s: %s\n", t.ID, t.Name)
}
```

## Error Handling

```go
import (
    "errors"
    "github.com/pictify/pictify-go"
)

result, err := client.Render(ctx, opts)
if err != nil {
    var authErr *pictify.AuthenticationError
    var notFoundErr *pictify.TemplateNotFoundError
    var rateLimitErr *pictify.RateLimitError
    var quotaErr *pictify.QuotaExceededError
    var renderErr *pictify.RenderError
    var networkErr *pictify.NetworkError

    switch {
    case errors.As(err, &authErr):
        log.Println("Invalid API key")
    case errors.As(err, &notFoundErr):
        log.Printf("Template not found: %s", notFoundErr.TemplateID)
    case errors.As(err, &rateLimitErr):
        log.Printf("Rate limited. Retry after: %ds", rateLimitErr.RetryAfter)
    case errors.As(err, &quotaErr):
        log.Println("Quota exceeded")
    case errors.As(err, &renderErr):
        log.Printf("Render failed: %s", renderErr.Message)
    case errors.As(err, &networkErr):
        log.Printf("Network error: %v", networkErr.Err)
    default:
        log.Printf("Error: %v", err)
    }
}
```

## Configuration

```go
client := pictify.NewClient(
    "your-api-key",
    pictify.WithBaseURL("https://api.pictify.io/v1"),
    pictify.WithTimeout(30 * time.Second),
    pictify.WithMaxRetries(3),
    pictify.WithHTTPClient(&http.Client{
        Transport: &http.Transport{
            MaxIdleConns:    10,
            IdleConnTimeout: 30 * time.Second,
        },
    }),
)
```

## Framework Examples

### net/http Handler

```go
func ogImageHandler(w http.ResponseWriter, r *http.Request) {
    ctx := r.Context()
    title := r.URL.Query().Get("title")

    reader, err := client.RenderStream(ctx, &pictify.RenderOptions{
        TemplateID: "your-template-id",
        Variables:  map[string]interface{}{"title": title},
        Format:     pictify.FormatPNG,
    })
    if err != nil {
        http.Error(w, err.Error(), http.StatusInternalServerError)
        return
    }
    defer reader.Close()

    w.Header().Set("Content-Type", "image/png")
    io.Copy(w, reader)
}
```

### Gin Handler

```go
func ogImageHandler(c *gin.Context) {
    title := c.Query("title")

    reader, err := client.RenderStream(c.Request.Context(), &pictify.RenderOptions{
        TemplateID: "your-template-id",
        Variables:  map[string]interface{}{"title": title},
    })
    if err != nil {
        c.JSON(500, gin.H{"error": err.Error()})
        return
    }
    defer reader.Close()

    c.DataFromReader(200, -1, "image/png", reader, nil)
}
```

### Echo Handler

```go
func ogImageHandler(c echo.Context) error {
    title := c.QueryParam("title")

    reader, err := client.RenderStream(c.Request().Context(), &pictify.RenderOptions{
        TemplateID: "your-template-id",
        Variables:  map[string]interface{}{"title": title},
    })
    if err != nil {
        return c.JSON(500, map[string]string{"error": err.Error()})
    }
    defer reader.Close()

    return c.Stream(200, "image/png", reader)
}
```

## License

MIT
