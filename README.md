# PDF renderer

A small Go service that turns untrusted HTML into a PDF using headless Chrome.

```
POST /render
{ "content": "<h1>Agreement</h1>", "content_type": "text/html",
  "content_hash": "<sha256 hex>", "page_settings": { "pageSize": "A4" } }
→ 200 application/pdf
```

Only `content` is required. When `content_hash` is present it is checked before
rendering, so corrupted content is refused.

## Where to look first

| File | What it does |
|---|---|
| `services/renderer.go` | Browser lifecycle, concurrency limit, timeouts, network blocking |
| `services/sanitize.go` | Parses the HTML and removes anything active or remote |
| `services/page.go` | Reads page settings, falling back safely on bad input |
| `handlers/render_handler.go` | HTTP contract and error mapping |

## Security

The HTML is written by users and opened in a browser inside the network, so a
document must not be able to run code or make requests. Three layers enforce it:

1. The sanitizer removes scripts, frames, forms and remote resource URLs.
2. Script execution is disabled in Chrome.
3. Every network request except `data:` is intercepted and refused.

The service has no authentication of its own. Run it on a private network,
behind a platform that authenticates callers. Chrome's own sandbox is turned
off, so run it in a container.

## Run

```bash
go run .          # uses an installed Chrome; listens on :8083
```

```bash
docker build -t pdf-renderer .
docker run --rm -p 8080:8080 pdf-renderer
```

## Test

```bash
go test ./...
```

The tests in `services/renderer_test.go` drive a real browser, and skip if
Chrome is not installed.

## Page settings

`pageSize` accepts A3, A4, A5, Letter, Legal and Tabloid. `width`, `height` and
`margins` are in millimetres. `landscape` swaps the axes. Unrecognised values
fall back to A4 with one-inch margins and are logged.
