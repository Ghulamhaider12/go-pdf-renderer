package constants

import "time"

// Server
const (
	DefaultServerPort = "8083"

	ServerReadTimeout = 30 * time.Second
	// Writes are generous because the response is a rendered document, not a
	// JSON blob: it must outlast the slowest render this service permits.
	ServerWriteTimeout    = 3 * time.Minute
	ServerIdleTimeout     = 60 * time.Second
	ServerShutdownTimeout = 30 * time.Second

	MaxHeaderBytes = 1 << 20 // 1 MB
	// MaxRequestBodySize bounds the document HTML accepted for one render.
	MaxRequestBodySize = 8 << 20 // 8 MB
	// MaxPDFBytes bounds the rendered result, so a document engineered to
	// paginate forever fails loudly rather than exhausting the instance.
	MaxPDFBytes = 64 << 20 // 64 MB
)

// Rendering
const (
	// RenderTimeout is the hard ceiling on one render, browser launch
	// included. It must stay below the caller's own timeout so the failure is
	// reported here, with a reason, rather than as a client-side deadline.
	RenderTimeout       = 60 * time.Second
	BrowserStartTimeout = 20 * time.Second

	// RenderSettleDelay lets layout and font shaping finish before the page is
	// printed. It is a fixed wait rather than a document.fonts.ready poll
	// because script execution is disabled: with every font bundled locally
	// and no network, layout is complete almost immediately, and a constant
	// delay is more reproducible than waiting on a promise anyway.
	RenderSettleDelay = 250 * time.Millisecond

	// MaxConcurrentRenders caps simultaneous browsers. Each render gets its
	// own Chrome process, so this is the real memory ceiling of the service.
	MaxConcurrentRenders = 4
)

// Page geometry. Chrome's print API works in inches; settings arrive in
// millimetres, so conversion happens at the boundary.
const (
	MillimetersPerInch = 25.4

	// A4 with one-inch margins.
	DefaultPageWidthInches  = 8.27
	DefaultPageHeightInches = 11.69
	DefaultMarginInches     = 1.0

	// Sanity bounds. A page outside these is a malformed setting rather than
	// an intentional one, and is ignored in favour of the default.
	MinPageInches   = 1.0
	MaxPageInches   = 200.0
	MaxMarginInches = 10.0
)

// Content
const (
	ContentTypeHTML = "text/html"

	// DataURIScheme is the only resource scheme a document may reference.
	// Everything else is blocked at the browser, so an embedded image has to
	// travel inside the snapshot that was hashed.
	DataURIScheme = "data:"
)

// Environment keys
const (
	EnvPort                 = "PORT" // takes precedence over SERVER_PORT
	EnvServerPort           = "SERVER_PORT"
	EnvServerHost           = "SERVER_HOST"
	EnvLogLevel             = "LOG_LEVEL"
	EnvEnvironment          = "ENVIRONMENT"
	EnvChromePath           = "CHROME_PATH"
	EnvMaxConcurrentRenders = "MAX_CONCURRENT_RENDERS"
)

// Log fields
const (
	LogFieldContentHash = "content_hash"
	LogFieldContentSize = "content_bytes"
	LogFieldPDFSize     = "pdf_bytes"
	LogFieldDuration    = "duration_ms"
	LogFieldBlockedURL  = "blocked_url"
)
